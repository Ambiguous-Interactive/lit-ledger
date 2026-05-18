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
const recoverySessionTTL = 15 * time.Minute
const invitationTTL = 7 * 24 * time.Hour

// BootstrapAdminInput carries the first-admin profile and request metadata.
type BootstrapAdminInput struct {
	DisplayName string
	Email       string
	UserAgent   string
	IPAddress   string
}

// AuthPrincipal is the authenticated user/session tuple used by auth endpoints.
type AuthPrincipal struct {
	User          UserView
	Session       SessionView
	InstanceAdmin bool
}

// UserView is a user representation safe for service callers.
type UserView struct {
	ID             int64
	DisplayName    string
	Email          string
	AvatarURL      string
	AvatarAssetRef string
	Status         string
	CreatedAt      models.UnixTime
	UpdatedAt      models.UnixTime
}

// SessionView is a bearer session representation safe for service callers.
type SessionView struct {
	ID        int64
	UserID    int64
	ExpiresAt models.UnixTime
	RevokedAt *models.UnixTime
	UserAgent string
	IPAddress string
	CreatedAt models.UnixTime
	UpdatedAt models.UnixTime
}

// BootstrapAdminResult is returned after first-admin bootstrap succeeds.
type BootstrapAdminResult struct {
	Principal    AuthPrincipal
	SessionToken string
}

// RecoverySessionInput carries request metadata for an emergency recovery session.
type RecoverySessionInput struct {
	UserAgent string
	IPAddress string
}

// CreateInvitationInput carries instance-admin invitation metadata.
type CreateInvitationInput struct {
	TargetEmail  string
	Label        string
	LibraryScope string
	Role         string
	ExpiresAt    *models.UnixTime
	CreatedByID  int64
}

// CreateInvitationResult is returned after an invitation is created.
type CreateInvitationResult struct {
	Invitation      InvitationView
	InvitationToken string
}

// InvitationView is an invitation representation safe for service callers.
type InvitationView struct {
	ID               int64
	TargetEmail      string
	Label            string
	LibraryScope     string
	Role             string
	ExpiresAt        models.UnixTime
	RedeemedAt       *models.UnixTime
	RedeemedByUserID *int64
	RevokedAt        *models.UnixTime
	CreatedByUserID  *int64
	CreatedAt        models.UnixTime
	UpdatedAt        models.UnixTime
}

// IdentityService owns first-admin bootstrap and bearer-session validation.
type IdentityService struct {
	bootstrapRepo  *db.IdentityBootstrapRepository
	userRepo       *db.UserRepository
	sessionRepo    *db.SessionRepository
	adminRepo      *db.InstanceAdminRepository
	invitationRepo *db.InvitationRepository
	now            func() models.UnixTime
	token          func() (string, error)
}

// NewIdentityService returns an IdentityService backed by identity repositories.
func NewIdentityService(
	bootstrapRepo *db.IdentityBootstrapRepository,
	userRepo *db.UserRepository,
	sessionRepo *db.SessionRepository,
	adminRepo *db.InstanceAdminRepository,
	invitationRepo *db.InvitationRepository,
) *IdentityService {
	return &IdentityService{
		bootstrapRepo:  bootstrapRepo,
		userRepo:       userRepo,
		sessionRepo:    sessionRepo,
		adminRepo:      adminRepo,
		invitationRepo: invitationRepo,
		now:            models.Now,
		token:          newSessionToken,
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
	email, err := normalizeOptionalEmail(input.Email, "email")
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
			User:          userView(*user),
			Session:       sessionView(*session),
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
		User:          userView(*user),
		Session:       sessionView(*session),
		InstanceAdmin: adminErr == nil,
	}, nil
}

// CreateRecoverySession issues a short-lived bearer session for an existing
// active instance admin.
func (s *IdentityService) CreateRecoverySession(ctx context.Context, input RecoverySessionInput) (*BootstrapAdminResult, error) {
	userID, err := s.adminRepo.GetFirstActiveUserID(ctx)
	if err != nil {
		return nil, err
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.Status != models.UserStatusActive {
		return nil, db.ErrNotFound
	}

	rawToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating recovery session token: %w", err)
	}
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		return nil, fmt.Errorf("hashing recovery session token: %w", err)
	}

	now := s.now()
	session := &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.UnixTime{Time: now.Time.Add(recoverySessionTTL)},
		UserAgent: strings.TrimSpace(input.UserAgent),
		IPAddress: strings.TrimSpace(input.IPAddress),
	}
	if _, err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, err
	}

	return &BootstrapAdminResult{
		Principal: AuthPrincipal{
			User:          userView(*user),
			Session:       sessionView(*session),
			InstanceAdmin: true,
		},
		SessionToken: rawToken,
	}, nil
}

// LogoutPrincipal revokes the authenticated principal's bearer session.
func (s *IdentityService) LogoutPrincipal(ctx context.Context, principal *AuthPrincipal) error {
	if principal == nil || principal.Session.ID <= 0 {
		return ErrUnauthenticated
	}
	if err := s.sessionRepo.RevokeByID(ctx, principal.Session.ID, s.now()); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrUnauthenticated
		}
		return err
	}
	return nil
}

// CreateInvitation creates an invitation and returns the one-time raw token.
func (s *IdentityService) CreateInvitation(ctx context.Context, input CreateInvitationInput) (*CreateInvitationResult, error) {
	targetEmail, err := normalizeOptionalEmail(input.TargetEmail, "targetEmail")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(input.Label)
	if targetEmail == "" && label == "" {
		return nil, &ValidationError{Field: "targetEmail", Message: "targetEmail or label is required"}
	}

	role := strings.TrimSpace(input.Role)
	if !validInvitationRole(role) {
		return nil, &ValidationError{Field: "role", Message: "must be a valid invitation role"}
	}
	libraryScope := strings.TrimSpace(input.LibraryScope)
	if role == models.InvitationRoleInstanceAdmin {
		if libraryScope != "" {
			return nil, &ValidationError{Field: "libraryScope", Message: "must be empty for instance admin invitations"}
		}
	} else if libraryScope == "" {
		return nil, &ValidationError{Field: "libraryScope", Message: "is required for library role invitations"}
	}

	now := s.now()
	expiresAt := models.UnixTime{Time: now.Time.Add(invitationTTL)}
	if input.ExpiresAt != nil && !input.ExpiresAt.Time.IsZero() {
		expiresAt = *input.ExpiresAt
	}
	if !expiresAt.Time.After(now.Time) {
		return nil, &ValidationError{Field: "expiresAt", Message: "must be in the future"}
	}

	rawToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating invitation token: %w", err)
	}
	tokenHash, err := models.HashInvitationToken(rawToken)
	if err != nil {
		return nil, fmt.Errorf("hashing invitation token: %w", err)
	}

	invitation := &models.Invitation{
		TargetEmail:     targetEmail,
		Label:           label,
		LibraryScope:    libraryScope,
		Role:            role,
		TokenHash:       tokenHash,
		ExpiresAt:       expiresAt,
		CreatedByUserID: ptrInt64(input.CreatedByID),
	}
	if _, err := s.invitationRepo.Create(ctx, invitation); err != nil {
		return nil, err
	}
	return &CreateInvitationResult{
		Invitation:      invitationView(*invitation),
		InvitationToken: rawToken,
	}, nil
}

// ListInvitations returns invitations without exposing token verifier material.
func (s *IdentityService) ListInvitations(ctx context.Context, limit, offset int) ([]InvitationView, int, error) {
	invitations, total, err := s.invitationRepo.List(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	views := make([]InvitationView, 0, len(invitations))
	for _, invitation := range invitations {
		views = append(views, invitationView(invitation))
	}
	return views, total, nil
}

// RevokeInvitation revokes an active invitation by ID.
func (s *IdentityService) RevokeInvitation(ctx context.Context, invitationID int64) error {
	if invitationID <= 0 {
		return &ValidationError{Field: "id", Message: "must be greater than zero"}
	}
	return s.invitationRepo.RevokeByID(ctx, invitationID, s.now())
}

func validInvitationRole(role string) bool {
	switch role {
	case models.InvitationRoleInstanceAdmin,
		models.InvitationRoleLibraryAdmin,
		models.InvitationRoleContributor,
		models.InvitationRoleReader:
		return true
	default:
		return false
	}
}

func ptrInt64(value int64) *int64 {
	if value == 0 {
		return nil
	}
	return &value
}

func normalizeOptionalEmail(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address == "" {
		return "", &ValidationError{Field: field, Message: "must be a valid email address"}
	}
	return strings.ToLower(addr.Address), nil
}

func userView(user models.User) UserView {
	return UserView{
		ID:             user.ID,
		DisplayName:    user.DisplayName,
		Email:          user.Email,
		AvatarURL:      user.AvatarURL,
		AvatarAssetRef: user.AvatarAssetRef,
		Status:         user.Status,
		CreatedAt:      user.CreatedAt,
		UpdatedAt:      user.UpdatedAt,
	}
}

func sessionView(session models.Session) SessionView {
	return SessionView{
		ID:        session.ID,
		UserID:    session.UserID,
		ExpiresAt: session.ExpiresAt,
		RevokedAt: session.RevokedAt,
		UserAgent: session.UserAgent,
		IPAddress: session.IPAddress,
		CreatedAt: session.CreatedAt,
		UpdatedAt: session.UpdatedAt,
	}
}

func invitationView(invitation models.Invitation) InvitationView {
	return InvitationView{
		ID:               invitation.ID,
		TargetEmail:      invitation.TargetEmail,
		Label:            invitation.Label,
		LibraryScope:     invitation.LibraryScope,
		Role:             invitation.Role,
		ExpiresAt:        invitation.ExpiresAt,
		RedeemedAt:       invitation.RedeemedAt,
		RedeemedByUserID: invitation.RedeemedByUserID,
		RevokedAt:        invitation.RevokedAt,
		CreatedByUserID:  invitation.CreatedByUserID,
		CreatedAt:        invitation.CreatedAt,
		UpdatedAt:        invitation.UpdatedAt,
	}
}

func newSessionToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
