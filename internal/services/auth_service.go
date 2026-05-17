package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ErrUnauthenticated is returned when a request has no valid authenticated principal.
var ErrUnauthenticated = errors.New("unauthenticated")

// ErrBootstrapAlreadyCompleted is returned after first-admin bootstrap is complete.
var ErrBootstrapAlreadyCompleted = errors.New("identity bootstrap already completed")

const bootstrapSessionTTL = 7 * 24 * time.Hour

// BootstrapAdminInput carries the first-admin profile and request metadata.
type BootstrapAdminInput struct {
	DisplayName string
	Email       string
	UserAgent   string
	IPAddress   string
}

// AuthPrincipal is the authenticated user/session tuple used by auth endpoints.
type AuthPrincipal struct {
	User          models.User
	Session       models.Session
	InstanceAdmin bool
}

// BootstrapAdminResult is returned after first-admin bootstrap succeeds.
type BootstrapAdminResult struct {
	Principal    AuthPrincipal
	SessionToken string
}

// IdentityService owns first-admin bootstrap and bearer-session validation.
type IdentityService struct {
	bootstrapRepo *db.IdentityBootstrapRepository
	userRepo      *db.UserRepository
	sessionRepo   *db.SessionRepository
	adminRepo     *db.InstanceAdminRepository
	now           func() models.UnixTime
	token         func() (string, error)
}

// NewIdentityService returns an IdentityService backed by identity repositories.
func NewIdentityService(
	bootstrapRepo *db.IdentityBootstrapRepository,
	userRepo *db.UserRepository,
	sessionRepo *db.SessionRepository,
	adminRepo *db.InstanceAdminRepository,
) *IdentityService {
	return &IdentityService{
		bootstrapRepo: bootstrapRepo,
		userRepo:      userRepo,
		sessionRepo:   sessionRepo,
		adminRepo:     adminRepo,
		now:           models.Now,
		token:         newSessionToken,
	}
}

// BootstrapStatus reports whether first-admin bootstrap has already completed.
func (s *IdentityService) BootstrapStatus(ctx context.Context) (bool, error) {
	return s.bootstrapRepo.Status(ctx)
}

// BootstrapFirstAdmin atomically creates the first instance admin and returns
// a one-time raw bearer token for the initial web session.
func (s *IdentityService) BootstrapFirstAdmin(ctx context.Context, input BootstrapAdminInput) (*BootstrapAdminResult, error) {
	completed, err := s.bootstrapRepo.Status(ctx)
	if err != nil {
		return nil, err
	}
	if completed {
		return nil, ErrBootstrapAlreadyCompleted
	}

	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		return nil, &ValidationError{Field: "displayName", Message: "must not be empty"}
	}
	email, err := normalizeOptionalEmail(input.Email)
	if err != nil {
		return nil, err
	}

	rawToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating bootstrap session token: %w", err)
	}
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		return nil, fmt.Errorf("hashing bootstrap session token: %w", err)
	}

	now := s.now()
	user := &models.User{
		DisplayName: displayName,
		Email:       email,
		Status:      models.UserStatusActive,
	}
	session := &models.Session{
		TokenHash: tokenHash,
		ExpiresAt: models.UnixTime{Time: now.Time.Add(bootstrapSessionTTL)},
		UserAgent: strings.TrimSpace(input.UserAgent),
		IPAddress: strings.TrimSpace(input.IPAddress),
	}

	admin, err := s.bootstrapRepo.BootstrapFirstAdmin(ctx, user, session)
	if err != nil {
		if errors.Is(err, db.ErrDuplicate) {
			return nil, ErrBootstrapAlreadyCompleted
		}
		return nil, err
	}
	return &BootstrapAdminResult{
		Principal: AuthPrincipal{
			User:          *user,
			Session:       *session,
			InstanceAdmin: admin != nil,
		},
		SessionToken: rawToken,
	}, nil
}

// AuthenticateBearerToken returns the active principal for rawToken.
func (s *IdentityService) AuthenticateBearerToken(ctx context.Context, rawToken string) (*AuthPrincipal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, ErrUnauthenticated
	}
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	session, err := s.sessionRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	now := s.now()
	if session.RevokedAt != nil || !session.ExpiresAt.Time.After(now.Time) {
		return nil, ErrUnauthenticated
	}

	user, err := s.userRepo.GetByID(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	if user.Status != models.UserStatusActive {
		return nil, ErrUnauthenticated
	}

	_, adminErr := s.adminRepo.GetByUserID(ctx, user.ID)
	if adminErr != nil && !errors.Is(adminErr, db.ErrNotFound) {
		return nil, adminErr
	}
	return &AuthPrincipal{
		User:          *user,
		Session:       *session,
		InstanceAdmin: adminErr == nil,
	}, nil
}

// Logout revokes the active bearer session.
func (s *IdentityService) Logout(ctx context.Context, rawToken string) error {
	principal, err := s.AuthenticateBearerToken(ctx, rawToken)
	if err != nil {
		return err
	}
	if err := s.sessionRepo.Revoke(ctx, principal.Session.TokenHash, s.now()); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrUnauthenticated
		}
		return err
	}
	return nil
}

func normalizeOptionalEmail(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address == "" {
		return "", &ValidationError{Field: "email", Message: "must be a valid email address"}
	}
	return strings.ToLower(addr.Address), nil
}

func newSessionToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
