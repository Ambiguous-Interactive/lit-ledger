package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ErrUnauthenticated is returned when a request has no valid authenticated principal.
var ErrUnauthenticated = errors.New("unauthenticated")

// ErrForbidden is returned when an authenticated principal lacks permission.
var ErrForbidden = errors.New("forbidden")

// ErrBootstrapAlreadyCompleted is returned after first-admin bootstrap is complete.
var ErrBootstrapAlreadyCompleted = errors.New("identity bootstrap already completed")

// ErrInvitationGone is returned when an invitation is expired, revoked,
// or otherwise no longer usable. Distinct from ErrInvitationAlreadyRedeemed
// so the API layer can map to HTTP 410 vs 409.
var ErrInvitationGone = errors.New("invitation expired or revoked")

// ErrInvitationAlreadyRedeemed is returned when an invitation has already
// been consumed by a prior redemption. Distinct from ErrInvitationGone so
// the API layer can map to HTTP 409.
var ErrInvitationAlreadyRedeemed = errors.New("invitation already redeemed")

const sessionTTL = 7 * 24 * time.Hour          // sliding per-session window
const sessionMaxLifetime = 30 * 24 * time.Hour // absolute cap for refreshable sessions
const recoverySessionTTL = 15 * time.Minute
const invitationTTL = 7 * 24 * time.Hour
const oidcAuthStateTTL = 10 * time.Minute

// ErrOIDCNotConfigured is returned when OIDC login is requested without a
// configured provider.
var ErrOIDCNotConfigured = errors.New("oidc login is not configured")

// ErrOIDCStateStoreUnavailable means state consumption could not be confirmed.
var ErrOIDCStateStoreUnavailable = errors.New("oidc state store unavailable")

// ErrSessionNotRefreshable is returned when a refresh is attempted on a
// session that is not eligible for rotation (e.g. emergency recovery
// sessions, or legacy sessions created before refresh support).
var ErrSessionNotRefreshable = errors.New("session is not refreshable")

// ErrSessionAuthenticationReadFailed indicates a bearer lookup or active principal read failed.
var ErrSessionAuthenticationReadFailed = errors.New("session authentication read failed")

// ErrSessionRefreshNotStarted indicates preparation failed before the session rotation was attempted.
var ErrSessionRefreshNotStarted = errors.New("session renewal did not start")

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
	// LibraryRoles maps library_id → the user's active (non-revoked) role in
	// that library. Revoked memberships are excluded at load time, so a key's
	// presence implies an active grant. nil/empty when the user has no active
	// memberships. Populated by AuthenticateBearerToken when the membership
	// repository is wired (WithMemberships); a nil map degrades safely to
	// "no library memberships" so the principal still authenticates and
	// instance-admin behavior is unaffected.
	LibraryRoles map[int64]string
}

// LibraryRole returns the principal's active role in libraryID and whether an
// active membership exists. Legacy read-side library id 0 is normalized to the
// shared default library before lookup; persisted memberships are still keyed by
// canonical positive library ids. Instance-admin status is intentionally NOT
// folded in here: callers that want the "may administer" decision should use
// IsLibraryAdminOf, which treats instance admins as administrators of every
// library.
func (p *AuthPrincipal) LibraryRole(libraryID int64) (string, bool) {
	if p == nil || p.LibraryRoles == nil {
		return "", false
	}
	libraryID = models.NormalizeLibraryIDForRead(libraryID)
	role, ok := p.LibraryRoles[libraryID]
	return role, ok
}

// IsLibraryAdminOf reports whether the principal may act as an administrator of
// libraryID. Legacy read-side library id 0 is treated as the shared default
// library. Instance admins always may; otherwise the user must hold an active
// library_admin membership in that specific library. This is the per-resource
// enforcement gate handlers call after the coarse middleware admits the request.
func (p *AuthPrincipal) IsLibraryAdminOf(libraryID int64) bool {
	if p == nil {
		return false
	}
	if p.InstanceAdmin {
		return true
	}
	role, ok := p.LibraryRole(libraryID)
	return ok && role == models.InvitationRoleLibraryAdmin
}

// IsLibraryAdminOfAny reports whether the principal can administer at least one
// library: an instance admin, or a library_admin of some library. The route
// middleware uses this as the coarse gate for admin_scope:library routes before
// handler-level per-library enforcement narrows access to the specific target
// library.
func (p *AuthPrincipal) IsLibraryAdminOfAny() bool {
	if p == nil {
		return false
	}
	if p.InstanceAdmin {
		return true
	}
	for _, role := range p.LibraryRoles {
		if role == models.InvitationRoleLibraryAdmin {
			return true
		}
	}
	return false
}

// AdminLibraryIDs returns the sorted set of library ids the principal holds an
// active library_admin membership in. Instance admins are deliberately NOT
// represented here — their administrative scope is "every library", which has
// no finite id list — so list/filter callers must branch on InstanceAdmin
// before falling back to this set.
func (p *AuthPrincipal) AdminLibraryIDs() []int64 {
	if p == nil || len(p.LibraryRoles) == 0 {
		return nil
	}
	var ids []int64
	for libraryID, role := range p.LibraryRoles {
		if role == models.InvitationRoleLibraryAdmin {
			ids = append(ids, libraryID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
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
	ID                int64
	UserID            int64
	ExpiresAt         models.UnixTime
	RevokedAt         *models.UnixTime
	AbsoluteExpiresAt *models.UnixTime
	UserAgent         string
	IPAddress         string
	CreatedAt         models.UnixTime
	UpdatedAt         models.UnixTime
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

// AuditRequestInput carries request metadata for transactional audit rows.
type AuditRequestInput struct {
	UserAgent string
	IPAddress string
}

// CreateInvitationInput carries invitation metadata.
type CreateInvitationInput struct {
	TargetEmail  string
	RequireOIDC  bool
	Label        string
	LibraryScope string
	Role         string
	ExpiresAt    *models.UnixTime
	CreatedByID  int64
	UserAgent    string
	IPAddress    string
}

// CreateInvitationResult is returned after an invitation is created.
type CreateInvitationResult struct {
	Invitation      InvitationView
	InvitationToken string
}

// RevokeInvitationResult is returned after an invitation is revoked.
type RevokeInvitationResult struct {
	Invitation InvitationView
}

// RevokeInvitationInput carries revocation target and audit metadata.
type RevokeInvitationInput struct {
	ID          int64
	ActorUserID *int64
	UserAgent   string
	IPAddress   string
}

// OIDCStartInput carries request metadata for a new OIDC auth-code flow.
type OIDCStartInput struct {
	RedirectURI   string
	UserAgent     string
	IPAddress     string
	NativeHandoff bool
}

// OIDCStartResult is returned after creating an OIDC auth-code flow.
type OIDCStartResult struct {
	AuthorizationURL string
	HandoffVerifier  string
	StateHash        string
	ExpiresAt        models.UnixTime
}

// OIDCCallbackInput carries the provider authorization-code callback.
type OIDCCallbackInput struct {
	Code            string
	State           string
	HandoffVerifier string
	BrowserHandoff  bool
	UserAgent       string
	IPAddress       string
}

// OIDCCallbackResult carries the authenticated principal and one-time raw
// bearer session token issued after a successful OIDC callback.
type OIDCCallbackResult struct {
	Principal    AuthPrincipal
	SessionToken string
}

// RefreshSessionInput carries request metadata for a session refresh.
type RefreshSessionInput struct {
	UserAgent string
	IPAddress string
}

// RefreshSessionResult carries the rotated principal and the one-time raw
// bearer session token for the successor session.
type RefreshSessionResult struct {
	Principal    AuthPrincipal
	SessionToken string
}

// OIDCExchangeInput is passed to the configured OIDC provider.
type OIDCExchangeInput struct {
	Code         string
	CodeVerifier string
	RedirectURI  string
	Invitation   bool
}

// OIDCProviderIdentity is the stable identity extracted from a verified ID
// token.
type OIDCProviderIdentity struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	DisplayName   string
	Nonce         string
}

// OIDCProvider defines the provider operations IdentityService needs for an
// authorization-code + PKCE login flow.
type OIDCProvider interface {
	AuthCodeURL(ctx context.Context, state, nonce, codeChallenge, redirectURI string) (string, error)
	Exchange(ctx context.Context, input OIDCExchangeInput) (OIDCProviderIdentity, error)
}

// InvitationView is an invitation representation safe for service callers.
type InvitationView struct {
	ID               int64
	TargetEmail      string
	RequireOIDC      bool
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
	libraryRepo    *db.LibraryRepository
	membershipRepo *db.LibraryMembershipRepository
	identityRepo   *db.ExternalIdentityRepository
	oidcStateRepo  *db.OIDCAuthStateRepository
	oidcProvider   OIDCProvider
	now            func() models.UnixTime
	token          func() (string, error)
	// invitationLookupFn defaults to invitationRepo.GetByTokenHash and
	// is overridable in tests so the redemption guard's re-fetch error
	// path can be exercised without spinning down the live database.
	invitationLookupFn func(ctx context.Context, tokenHash string) (*models.Invitation, error)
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
		bootstrapRepo:      bootstrapRepo,
		userRepo:           userRepo,
		sessionRepo:        sessionRepo,
		adminRepo:          adminRepo,
		invitationRepo:     invitationRepo,
		now:                models.Now,
		token:              newSessionToken,
		invitationLookupFn: invitationRepo.GetByTokenHash,
	}
}

// WithOIDC enables OIDC login for this service. It returns s for constructor
// chaining at router setup.
func (s *IdentityService) WithOIDC(identityRepo *db.ExternalIdentityRepository, stateRepo *db.OIDCAuthStateRepository, provider OIDCProvider) *IdentityService {
	s.identityRepo = identityRepo
	s.oidcStateRepo = stateRepo
	s.oidcProvider = provider
	return s
}

// WithLibraries enables library-scope existence checks for invitation creation.
func (s *IdentityService) WithLibraries(libraryRepo *db.LibraryRepository) *IdentityService {
	s.libraryRepo = libraryRepo
	return s
}

// WithMemberships enables per-library role resolution on authenticated
// principals. When wired, AuthenticateBearerToken eager-loads the user's active
// (non-revoked) library memberships into AuthPrincipal.LibraryRoles so route
// middleware and handlers can authorize admin_scope:library surfaces by
// library_admin role. It returns s for constructor chaining at router setup.
func (s *IdentityService) WithMemberships(membershipRepo *db.LibraryMembershipRepository) *IdentityService {
	s.membershipRepo = membershipRepo
	return s
}

// loadLibraryRoles returns the user's active (non-revoked) library role map.
// It returns nil when no membership repository is wired or the user holds no
// active memberships. A revoked membership is excluded so a revoked user is
// treated identically to a non-member by every IsLibraryAdmin* helper.
func (s *IdentityService) loadLibraryRoles(ctx context.Context, userID int64) (map[int64]string, error) {
	if s.membershipRepo == nil {
		return nil, nil
	}
	memberships, err := s.membershipRepo.ListByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("loading library memberships for user %d: %w", userID, err)
	}
	if len(memberships) == 0 {
		return nil, nil
	}
	roles := make(map[int64]string, len(memberships))
	for _, m := range memberships {
		if m.RevokedAt != nil || m.Role == models.InvitationRoleRevoked {
			continue
		}
		roles[m.LibraryID] = m.Role
	}
	if len(roles) == 0 {
		return nil, nil
	}
	return roles, nil
}

// BootstrapStatus reports whether first-admin bootstrap has already completed.
func (s *IdentityService) BootstrapStatus(ctx context.Context) (bool, error) {
	return s.bootstrapRepo.Status(ctx)
}

// OIDCEnabled reports whether OIDC login can be started for this service. It
// mirrors StartOIDCLogin's not-configured precondition (provider + state repo
// both wired by WithOIDC) so a true result means an unauthenticated client may
// begin an OIDC flow; both are nil when OIDC_ISSUER_URL is unset.
func (s *IdentityService) OIDCEnabled() bool {
	return s.oidcProvider != nil && s.oidcStateRepo != nil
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
		TokenHash:         tokenHash,
		ExpiresAt:         models.UnixTime{Time: now.Time.Add(sessionTTL)},
		AbsoluteExpiresAt: &models.UnixTime{Time: now.Time.Add(sessionMaxLifetime)},
		UserAgent:         strings.TrimSpace(input.UserAgent),
		IPAddress:         strings.TrimSpace(input.IPAddress),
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
	hash, err := models.HashSessionToken(strings.TrimSpace(rawToken))
	if err != nil {
		return nil, ErrUnauthenticated
	}
	session, err := s.sessionByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", ErrSessionAuthenticationReadFailed, err)
	}
	if session.RevokedAt != nil {
		// Reuse of a revoked credential. If the rotation family still has an
		// active successor, revoke it: replaying a superseded token is treated
		// as potential theft and collapses the whole family. Idempotent —
		// once the family is dead, further replays affect zero rows.
		root := session.ID
		if session.LineageID != nil {
			root = *session.LineageID
		}
		if _, revokeErr := s.sessionRepo.RevokeFamily(ctx, root, s.now()); revokeErr != nil {
			return nil, revokeErr
		}
		return nil, ErrUnauthenticated
	}
	principal, err := s.activeSessionPrincipal(ctx, session)
	if err != nil && !errors.Is(err, ErrUnauthenticated) {
		return nil, fmt.Errorf("%w: %w", ErrSessionAuthenticationReadFailed, err)
	}
	return principal, err
}

// RevalidateSession checks the credential bound to an authenticated
// principal before sending data on a long-lived response. A rotated session
// ends the response without treating an existing connection as replay.
func (s *IdentityService) RevalidateSession(ctx context.Context, previous *AuthPrincipal, verifier string) (*AuthPrincipal, error) {
	if previous == nil || verifier == "" {
		return nil, ErrUnauthenticated
	}
	session, err := s.sessionByHash(ctx, verifier)
	if err != nil {
		return nil, err
	}
	if session.ID != previous.Session.ID || session.UserID != previous.User.ID {
		return nil, ErrUnauthenticated
	}
	return s.activeSessionPrincipal(ctx, session)
}

func (s *IdentityService) sessionByHash(ctx context.Context, hash string) (*models.Session, error) {
	session, err := s.sessionRepo.GetByTokenHash(ctx, hash)
	if errors.Is(err, db.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	return session, err
}

func (s *IdentityService) activeSessionPrincipal(ctx context.Context, session *models.Session) (*AuthPrincipal, error) {
	if session.RevokedAt != nil || !session.ExpiresAt.Time.After(s.now().Time) {
		return nil, ErrUnauthenticated
	}
	user, err := s.activeAuthUserByID(ctx, session.UserID)
	if err != nil {
		return nil, err
	}

	principal, err := s.principalForUser(ctx, user)
	if err != nil {
		return nil, err
	}
	principal.Session = sessionView(*session)
	return principal, nil
}

// CreateRecoverySession issues a short-lived bearer session for an existing
// active instance admin.
func (s *IdentityService) CreateRecoverySession(ctx context.Context, input RecoverySessionInput) (*BootstrapAdminResult, error) {
	userID, err := s.adminRepo.GetFirstActiveUserID(ctx)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	user, err := s.activeAuthUserByID(ctx, userID)
	if err != nil {
		return nil, err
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
	// Recovery sessions are deliberately NOT refreshable: AbsoluteExpiresAt
	// stays nil so RefreshSession returns ErrSessionNotRefreshable. An
	// emergency loopback-only recovery credential must expire on its short
	// fixed TTL and force a full re-auth rather than be slid forward.
	session := &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.UnixTime{Time: now.Time.Add(recoverySessionTTL)},
		UserAgent: strings.TrimSpace(input.UserAgent),
		IPAddress: strings.TrimSpace(input.IPAddress),
	}
	if _, err := s.sessionRepo.CreateForActiveUserWithAudit(ctx, session, models.AuditEventRecoverySessionCreated); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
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

// LogoutPrincipalWithAudit revokes the authenticated principal and records the
// logout audit row in the same transaction.
func (s *IdentityService) LogoutPrincipalWithAudit(ctx context.Context, principal *AuthPrincipal, input AuditRequestInput) error {
	if principal == nil || principal.Session.ID <= 0 {
		return ErrUnauthenticated
	}
	if err := s.sessionRepo.RevokeByIDWithAudit(ctx, principal.Session.ID, s.now(), models.AuditEvent{
		EventType:      models.AuditEventSessionLoggedOut,
		Outcome:        models.AuditOutcomeSuccess,
		ActorUserID:    &principal.User.ID,
		ActorSessionID: &principal.Session.ID,
		TargetUserID:   &principal.User.ID,
		TargetType:     models.AuditTargetSession,
		TargetID:       auditServiceTargetID(principal.Session.ID),
		IPAddress:      strings.TrimSpace(input.IPAddress),
		UserAgent:      strings.TrimSpace(input.UserAgent),
	}); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrUnauthenticated
		}
		return err
	}
	return nil
}

// RefreshSession rotates the authenticated principal's bearer session: it
// revokes the current session and issues a fresh successor token with a
// sliding expiry capped at the session's absolute lifetime. The current
// token is invalid immediately on success; a later request carrying the
// superseded token triggers reuse detection in AuthenticateBearerToken and
// collapses the whole rotation family.
func (s *IdentityService) RefreshSession(ctx context.Context, principal *AuthPrincipal, input RefreshSessionInput) (*RefreshSessionResult, error) {
	if principal == nil || principal.Session.ID <= 0 {
		return nil, ErrUnauthenticated
	}

	current, err := s.sessionRepo.GetByID(ctx, principal.Session.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}

	now := s.now()
	if current.RevokedAt != nil || !current.ExpiresAt.Time.After(now.Time) {
		return nil, ErrUnauthenticated
	}
	if current.AbsoluteExpiresAt == nil {
		return nil, ErrSessionNotRefreshable
	}
	if !current.AbsoluteExpiresAt.Time.After(now.Time) {
		// Past the absolute cap; the session can no longer be slid forward
		// and the caller must fully re-authenticate.
		return nil, ErrUnauthenticated
	}

	user, err := s.activeAuthUserByID(ctx, current.UserID)
	if err != nil {
		return nil, err
	}

	newExpiry := models.UnixTime{Time: now.Time.Add(sessionTTL)}
	if newExpiry.Time.After(current.AbsoluteExpiresAt.Time) {
		newExpiry = *current.AbsoluteExpiresAt
	}

	lineageRoot := current.ID
	if current.LineageID != nil {
		lineageRoot = *current.LineageID
	}

	rawToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating refreshed session token: %w", err)
	}
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		return nil, fmt.Errorf("hashing refreshed session token: %w", err)
	}

	successor := &models.Session{
		TokenHash:         tokenHash,
		UserID:            current.UserID,
		ExpiresAt:         newExpiry,
		LineageID:         &lineageRoot,
		AbsoluteExpiresAt: current.AbsoluteExpiresAt,
		UserAgent:         strings.TrimSpace(input.UserAgent),
		IPAddress:         strings.TrimSpace(input.IPAddress),
	}

	// A principal read failure must leave the caller's current bearer usable.
	p, err := s.principalForUser(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSessionRefreshNotStarted, err)
	}
	rotated, err := s.sessionRepo.RotateWithAudit(ctx, current.ID, successor, now)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}

	p.Session = sessionView(*rotated)
	return &RefreshSessionResult{Principal: *p, SessionToken: rawToken}, nil
}

// StartOIDCLogin creates a one-use authorization-code flow and returns the
// provider authorization URL.
func (s *IdentityService) StartOIDCLogin(ctx context.Context, input OIDCStartInput) (*OIDCStartResult, error) {
	return s.startOIDCLogin(ctx, input, "")
}

// StartOIDCInvitation binds a targeted library invitation to a browser OIDC flow.
func (s *IdentityService) StartOIDCInvitation(ctx context.Context, input OIDCStartInput, invitationToken string) (*OIDCStartResult, error) {
	if !s.OIDCEnabled() {
		return nil, ErrOIDCNotConfigured
	}
	tokenHash, err := models.HashInvitationToken(strings.TrimSpace(invitationToken))
	if err != nil {
		return nil, ErrUnauthenticated
	}
	invitation, err := s.pendingInvitation(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if invitation.TargetEmail == "" || !models.IsRedeemableLibraryRole(invitation.Role) || input.NativeHandoff {
		return nil, ErrForbidden
	}
	return s.startOIDCLogin(ctx, input, tokenHash)
}

func (s *IdentityService) startOIDCLogin(ctx context.Context, input OIDCStartInput, invitationTokenHash string) (*OIDCStartResult, error) {
	if s.oidcProvider == nil || s.oidcStateRepo == nil {
		return nil, ErrOIDCNotConfigured
	}
	redirectURI := strings.TrimSpace(input.RedirectURI)
	if redirectURI == "" {
		return nil, ErrOIDCNotConfigured
	}

	rawState, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating oidc state: %w", err)
	}
	stateHash, err := models.HashOIDCState(rawState)
	if err != nil {
		return nil, fmt.Errorf("hashing oidc state: %w", err)
	}
	rawNonce, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating oidc nonce: %w", err)
	}
	nonceHash, err := models.HashOIDCState(rawNonce)
	if err != nil {
		return nil, fmt.Errorf("hashing oidc nonce: %w", err)
	}
	codeVerifier, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating oidc code verifier: %w", err)
	}
	codeChallenge := pkceS256Challenge(codeVerifier)
	handoffVerifier, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating oidc handoff verifier: %w", err)
	}
	regularWebLogin := !input.NativeHandoff && invitationTokenHash == ""
	handoffVerifierHash, err := hashOIDCHandoffVerifier(handoffVerifier, regularWebLogin)
	if err != nil {
		return nil, fmt.Errorf("hashing oidc handoff verifier: %w", err)
	}

	// Build the authorization URL BEFORE persisting the state row. If
	// AuthCodeURL fails (discovery/network), an early Create would leave an
	// orphaned auth-state row holding a PKCE verifier that no callback can
	// ever consume; persisting only once the URL is in hand avoids that.
	authURL, err := s.oidcProvider.AuthCodeURL(ctx, rawState, rawNonce, codeChallenge, redirectURI)
	if err != nil {
		return nil, fmt.Errorf("building oidc authorization url: %w", err)
	}

	now := s.now()
	state := &models.OIDCAuthState{
		StateHash:                 stateHash,
		NonceHash:                 nonceHash,
		CodeVerifier:              codeVerifier,
		RedirectURI:               redirectURI,
		NativeHandoffVerifierHash: handoffVerifierHash,
		InvitationTokenHash:       invitationTokenHash,
		ExpiresAt:                 models.UnixTime{Time: now.Time.Add(oidcAuthStateTTL)},
		UserAgent:                 strings.TrimSpace(input.UserAgent),
		IPAddress:                 strings.TrimSpace(input.IPAddress),
	}
	if _, err := s.oidcStateRepo.Create(ctx, state); err != nil {
		return nil, err
	}
	return &OIDCStartResult{
		AuthorizationURL: authURL,
		HandoffVerifier:  handoffVerifier,
		StateHash:        state.StateHash,
		ExpiresAt:        state.ExpiresAt,
	}, nil
}

func hashOIDCHandoffVerifier(verifier string, browser bool) (string, error) {
	// Regular browser proofs must come from a cookie. Keep the existing hash
	// for native and invitation handoffs across server versions.
	if strings.ContainsRune(verifier, ':') {
		return "", fmt.Errorf("invalid OIDC handoff verifier")
	}
	if browser && verifier != "" {
		verifier = "browser:" + verifier
	}
	return models.HashOIDCNativeHandoffVerifier(verifier)
}

// CompleteOIDCCallback validates a one-use OIDC callback state, resolves the
// stable external identity, and issues a bearer session.
func (s *IdentityService) CompleteOIDCCallback(ctx context.Context, input OIDCCallbackInput) (*OIDCCallbackResult, error) {
	if s.oidcProvider == nil || s.oidcStateRepo == nil || s.identityRepo == nil {
		return nil, ErrOIDCNotConfigured
	}
	code := strings.TrimSpace(input.Code)
	rawState := strings.TrimSpace(input.State)
	if code == "" {
		return nil, &ValidationError{Field: "code", Message: "must not be empty"}
	}
	if rawState == "" {
		return nil, ErrUnauthenticated
	}
	stateHash, err := models.HashOIDCState(rawState)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	handoffVerifierHash, err := hashOIDCHandoffVerifier(strings.TrimSpace(input.HandoffVerifier), input.BrowserHandoff)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	// Consume before Exchange: once verifier material is used for a callback
	// attempt, provider exchange failures must restart the OIDC flow rather
	// than leaving reusable PKCE state behind.
	state, err := s.oidcStateRepo.ConsumeWithNativeHandoffVerifierHash(ctx, stateHash, handoffVerifierHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, fmt.Errorf("%w: %w", ErrOIDCStateStoreUnavailable, err)
	}

	identity, err := s.oidcProvider.Exchange(ctx, OIDCExchangeInput{
		Code:         code,
		CodeVerifier: state.CodeVerifier,
		RedirectURI:  state.RedirectURI,
		Invitation:   state.InvitationTokenHash != "",
	})
	if err != nil {
		return nil, fmt.Errorf("oidc exchange: %w", err)
	}
	identity, err = validateOIDCProviderIdentity(identity)
	if err != nil {
		return nil, err
	}
	nonceHash, err := models.HashOIDCState(identity.Nonce)
	if err != nil || nonceHash != state.NonceHash {
		return nil, ErrUnauthenticated
	}

	rawSessionToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating oidc session token: %w", err)
	}
	sessionTokenHash, err := models.HashSessionToken(rawSessionToken)
	if err != nil {
		return nil, fmt.Errorf("hashing oidc session token: %w", err)
	}

	var principal *AuthPrincipal
	if state.InvitationTokenHash == "" {
		principal, err = s.completeOIDCIdentityLogin(ctx, identity, sessionTokenHash, input.UserAgent, input.IPAddress)
	} else {
		principal, err = s.redeemOIDCInvitation(ctx, state.InvitationTokenHash, identity, sessionTokenHash, input.UserAgent, input.IPAddress)
	}
	if err != nil {
		return nil, err
	}
	return &OIDCCallbackResult{Principal: *principal, SessionToken: rawSessionToken}, nil
}

func (s *IdentityService) redeemOIDCInvitation(ctx context.Context, tokenHash string, identity OIDCProviderIdentity, sessionTokenHash, userAgent, ipAddress string) (*AuthPrincipal, error) {
	invitation, err := s.pendingInvitation(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if !identity.EmailVerified || identity.Email == "" || identity.Email != invitation.TargetEmail ||
		!models.IsRedeemableLibraryRole(invitation.Role) {
		return nil, ErrUnauthenticated
	}
	session := s.invitationSession(sessionTokenHash, userAgent, ipAddress)
	principal, err := s.redeemOIDCInvitationForIdentity(ctx, invitation, identity, session)
	if errors.Is(err, db.ErrDuplicate) {
		// Another invitation linked the same subject while this transaction
		// was starting. The failed transaction rolled back its grant and use.
		return s.redeemOIDCInvitationForIdentity(ctx, invitation, identity, session)
	}
	return principal, err
}

func (s *IdentityService) redeemOIDCInvitationForIdentity(ctx context.Context, invitation *models.Invitation, identity OIDCProviderIdentity, session *models.Session) (*AuthPrincipal, error) {
	link := models.ExternalIdentity{Provider: "oidc", Issuer: identity.Issuer, Subject: identity.Subject, EmailSnapshot: identity.Email}
	user := &models.User{
		DisplayName: invitationDisplayName(identity.DisplayName, invitation.Label),
		Email:       identity.Email,
		Status:      models.UserStatusActive,
	}
	var principal AuthPrincipal
	existing, err := s.identityRepo.GetByProviderIssuerSubject(ctx, link.Provider, link.Issuer, link.Subject)
	switch {
	case err == nil:
		link.ID = existing.ID
		user, err = s.activeAuthUserByID(ctx, existing.UserID)
		if err != nil {
			return nil, err
		}
		loadedPrincipal, err := s.principalForUser(ctx, user)
		if err != nil {
			return nil, err
		}
		principal = *loadedPrincipal
	case !errors.Is(err, db.ErrNotFound):
		return nil, err
	}
	grant, err := s.bootstrapRepo.RedeemOIDCInvitation(ctx, invitation.TokenHash, user, session, invitation.CreatedByUserID, link)
	if err != nil {
		return nil, s.classifyInvitationWrite(ctx, invitation.TokenHash, err)
	}
	principal.User = userView(*user)
	principal.Session = sessionView(*session)
	if principal.LibraryRoles == nil {
		principal.LibraryRoles = make(map[int64]string, 1)
	}
	principal.LibraryRoles[grant.LibraryMembership.LibraryID] = grant.LibraryMembership.Role
	return &principal, nil
}

func (s *IdentityService) completeOIDCIdentityLogin(ctx context.Context, providerIdentity OIDCProviderIdentity, sessionTokenHash, userAgent, ipAddress string) (*AuthPrincipal, error) {
	now := s.now()
	existing, err := s.identityRepo.GetByProviderIssuerSubject(ctx, "oidc", providerIdentity.Issuer, providerIdentity.Subject)
	if err == nil {
		user, err := s.activeAuthUserByID(ctx, existing.UserID)
		if err != nil {
			return nil, err
		}
		session := &models.Session{
			TokenHash:         sessionTokenHash,
			UserID:            user.ID,
			ExpiresAt:         models.UnixTime{Time: now.Time.Add(sessionTTL)},
			AbsoluteExpiresAt: &models.UnixTime{Time: now.Time.Add(sessionMaxLifetime)},
			UserAgent:         strings.TrimSpace(userAgent),
			IPAddress:         strings.TrimSpace(ipAddress),
		}
		principal, err := s.principalForUser(ctx, user)
		if err != nil {
			return nil, err
		}
		if err := s.identityRepo.CompleteOIDCLoginWithAudit(ctx, existing.ID, providerIdentity.Email, now, session); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, ErrUnauthenticated
			}
			return nil, err
		}
		principal.Session = sessionView(*session)
		return principal, nil
	}
	if errors.Is(err, db.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	return nil, err
}

func (s *IdentityService) activeAuthUserByID(ctx context.Context, userID int64) (*models.User, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrUnauthenticated
		}
		return nil, err
	}
	if user.Status != models.UserStatusActive {
		return nil, ErrUnauthenticated
	}
	return user, nil
}

func (s *IdentityService) principalForUser(ctx context.Context, user *models.User) (*AuthPrincipal, error) {
	_, adminErr := s.adminRepo.GetByUserID(ctx, user.ID)
	if adminErr != nil && !errors.Is(adminErr, db.ErrNotFound) {
		return nil, adminErr
	}
	libraryRoles, err := s.loadLibraryRoles(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return &AuthPrincipal{
		User:          userView(*user),
		InstanceAdmin: adminErr == nil,
		LibraryRoles:  libraryRoles,
	}, nil
}

// RedeemInvitationInput carries an invitation redemption request along
// with the optional invitee profile overrides and request metadata.
type RedeemInvitationInput struct {
	InvitationToken string
	DisplayName     string
	Email           string
	UserAgent       string
	IPAddress       string
}

// RedeemInvitationResult carries the materialized principal and the
// one-time raw bearer session token issued to the new account.
type RedeemInvitationResult struct {
	Principal    AuthPrincipal
	Invitation   InvitationView
	SessionToken string
}

// RedeemInvitation consumes a single-use invitation token, materializes the
// invitee account, and issues an initial bearer session. Instance-admin
// invitations write an instance-admin row; library-role invitations write the
// matching library_memberships row. Both grant types are atomic with the
// user/session insert and invitation state update.
func (s *IdentityService) RedeemInvitation(ctx context.Context, input RedeemInvitationInput) (*RedeemInvitationResult, error) {
	rawToken := strings.TrimSpace(input.InvitationToken)
	if rawToken == "" {
		return nil, ErrUnauthenticated
	}
	tokenHash, err := models.HashInvitationToken(rawToken)
	if err != nil {
		// Hashing only fails for empty input; an empty rawToken was already
		// rejected above. Collapse any unexpected error into the same
		// caller-facing response shape so we never leak malformed-vs-unknown.
		return nil, ErrUnauthenticated
	}

	invitation, err := s.pendingInvitation(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if invitation.RequireOIDC {
		return nil, ErrForbidden
	}

	email, err := redeemInvitationEmail(invitation, input.Email)
	if err != nil {
		return nil, err
	}

	rawSessionToken, err := s.token()
	if err != nil {
		return nil, fmt.Errorf("generating redemption session token: %w", err)
	}
	sessionTokenHash, err := models.HashSessionToken(rawSessionToken)
	if err != nil {
		return nil, fmt.Errorf("hashing redemption session token: %w", err)
	}

	user := &models.User{
		DisplayName: invitationDisplayName(input.DisplayName, invitation.Label),
		Email:       email,
		Status:      models.UserStatusActive,
	}
	session := s.invitationSession(sessionTokenHash, input.UserAgent, input.IPAddress)

	grantInstanceAdmin := invitation.Role == models.InvitationRoleInstanceAdmin
	grantedBy := invitation.CreatedByUserID

	grant, err := s.bootstrapRepo.RedeemInvitation(ctx, tokenHash, user, session, grantInstanceAdmin, grantedBy)
	if err != nil {
		return nil, s.classifyInvitationWrite(ctx, tokenHash, err)
	}
	// The new account only has the grant created during redemption. Reading
	// it again could fail after the invitation has already been consumed.
	var libraryRoles map[int64]string
	if membership := grant.LibraryMembership; membership != nil {
		libraryRoles = map[int64]string{membership.LibraryID: membership.Role}
	}

	return &RedeemInvitationResult{
		Principal: AuthPrincipal{
			User:          userView(*user),
			Session:       sessionView(*session),
			InstanceAdmin: grant.InstanceAdmin != nil,
			LibraryRoles:  libraryRoles,
		},
		Invitation:   invitationView(*invitation),
		SessionToken: rawSessionToken,
	}, nil
}

func (s *IdentityService) pendingInvitation(ctx context.Context, tokenHash string) (*models.Invitation, error) {
	invitation, err := s.invitationLookupFn(ctx, tokenHash)
	if errors.Is(err, db.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if invitation.RevokedAt != nil || !invitation.ExpiresAt.Time.After(s.now().Time) {
		return nil, ErrInvitationGone
	}
	if invitation.RedeemedAt != nil {
		return nil, ErrInvitationAlreadyRedeemed
	}
	if !validInvitationRole(invitation.Role) {
		return nil, ErrInvitationGone
	}
	return invitation, nil
}

func (s *IdentityService) classifyInvitationWrite(ctx context.Context, tokenHash string, err error) error {
	if !errors.Is(err, db.ErrNotFound) {
		return err
	}
	fresh, err := s.invitationLookupFn(ctx, tokenHash)
	if errors.Is(err, db.ErrNotFound) {
		return ErrInvitationGone
	}
	if err != nil {
		return fmt.Errorf("classify redemption guard failure: %w", err)
	}
	if fresh.RedeemedAt != nil {
		return ErrInvitationAlreadyRedeemed
	}
	return ErrInvitationGone
}

func (s *IdentityService) invitationSession(tokenHash, userAgent, ipAddress string) *models.Session {
	now := s.now().Time
	return &models.Session{
		TokenHash:         tokenHash,
		ExpiresAt:         models.UnixTime{Time: now.Add(sessionTTL)},
		AbsoluteExpiresAt: &models.UnixTime{Time: now.Add(sessionMaxLifetime)},
		UserAgent:         strings.TrimSpace(userAgent),
		IPAddress:         strings.TrimSpace(ipAddress),
	}
}

func invitationDisplayName(name, label string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	if label = strings.TrimSpace(label); label != "" {
		return label
	}
	return "Invited User"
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
	if input.RequireOIDC {
		if targetEmail == "" {
			return nil, &ValidationError{Field: "targetEmail", Message: "is required for single sign-on invitations"}
		}
		if !models.IsRedeemableLibraryRole(role) {
			return nil, &ValidationError{Field: "role", Message: "single sign-on invitations require a library role"}
		}
		if !s.OIDCEnabled() {
			return nil, ErrOIDCNotConfigured
		}
	}
	libraryScope := strings.TrimSpace(input.LibraryScope)
	if role == models.InvitationRoleInstanceAdmin {
		if libraryScope != "" {
			return nil, &ValidationError{Field: "libraryScope", Message: "must be empty for instance admin invitations"}
		}
	} else if libraryScope == "" {
		return nil, &ValidationError{Field: "libraryScope", Message: "is required for library role invitations"}
	} else if libraryID, err := models.ParseLibraryScopeID(libraryScope); err != nil {
		return nil, &ValidationError{
			Field:   "libraryScope",
			Message: "must be a valid library scope",
			Detail:  err.Error(),
		}
	} else if s.libraryRepo != nil {
		if _, err := s.libraryRepo.GetByID(ctx, libraryID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, &ValidationError{Field: "libraryScope", Message: "must reference an existing library"}
			}
			return nil, err
		}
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
		RequireOIDC:     input.RequireOIDC,
		Label:           label,
		LibraryScope:    libraryScope,
		Role:            role,
		TokenHash:       tokenHash,
		ExpiresAt:       expiresAt,
		CreatedByUserID: ptrInt64(input.CreatedByID),
	}
	if _, err := s.invitationRepo.CreateWithAudit(ctx, invitation, strings.TrimSpace(input.IPAddress), strings.TrimSpace(input.UserAgent)); err != nil {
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
func (s *IdentityService) RevokeInvitation(ctx context.Context, invitationID int64) (*RevokeInvitationResult, error) {
	return s.revokeInvitation(ctx, RevokeInvitationInput{ID: invitationID}, false)
}

// RevokeInvitationWithAudit revokes an active invitation and writes its audit
// row in the same transaction.
func (s *IdentityService) RevokeInvitationWithAudit(ctx context.Context, input RevokeInvitationInput) (*RevokeInvitationResult, error) {
	return s.revokeInvitation(ctx, input, true)
}

func (s *IdentityService) revokeInvitation(ctx context.Context, input RevokeInvitationInput, audit bool) (*RevokeInvitationResult, error) {
	invitationID := input.ID
	if invitationID <= 0 {
		return nil, &ValidationError{Field: "id", Message: "must be greater than zero"}
	}
	if audit {
		invitation, err := s.invitationRepo.RevokeByIDWithAudit(
			ctx,
			invitationID,
			s.now(),
			input.ActorUserID,
			strings.TrimSpace(input.IPAddress),
			strings.TrimSpace(input.UserAgent),
		)
		if err != nil {
			return nil, err
		}
		return &RevokeInvitationResult{Invitation: invitationView(*invitation)}, nil
	}
	invitation, err := s.invitationRepo.GetByID(ctx, invitationID)
	if err != nil {
		return nil, err
	}
	if err := s.invitationRepo.RevokeByID(ctx, invitationID, s.now()); err != nil {
		return nil, err
	}
	return &RevokeInvitationResult{Invitation: invitationView(*invitation)}, nil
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

func auditServiceTargetID(value int64) string {
	return strconv.FormatInt(value, 10)
}

func normalizeOptionalEmail(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address == "" {
		return "", &ValidationError{Field: clientValidationField(field), Message: "must be a valid email address"}
	}
	return strings.ToLower(addr.Address), nil
}

func redeemInvitationEmail(invitation *models.Invitation, inputEmail string) (string, error) {
	email, err := normalizeOptionalEmail(inputEmail, "email")
	if err != nil {
		return "", err
	}
	targetEmail, err := normalizeOptionalEmail(invitation.TargetEmail, "email")
	if err != nil {
		return "", ErrInvitationGone
	}
	if targetEmail == "" {
		return email, nil
	}
	if email == "" {
		return targetEmail, nil
	}
	if email != targetEmail {
		return "", &ValidationError{Field: "email", Message: "must match invitation target email"}
	}
	return targetEmail, nil
}

func validateOIDCProviderIdentity(identity OIDCProviderIdentity) (OIDCProviderIdentity, error) {
	if strings.TrimSpace(identity.Issuer) == "" {
		return OIDCProviderIdentity{}, ErrUnauthenticated
	}
	if strings.TrimSpace(identity.Subject) == "" {
		return OIDCProviderIdentity{}, ErrUnauthenticated
	}
	if strings.TrimSpace(identity.Nonce) == "" {
		return OIDCProviderIdentity{}, ErrUnauthenticated
	}
	if identity.Email != "" {
		email, err := normalizeOptionalEmail(identity.Email, "email")
		if err != nil {
			return OIDCProviderIdentity{}, ErrUnauthenticated
		}
		identity.Email = email
	}
	return identity, nil
}

func pkceS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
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
		ID:                session.ID,
		UserID:            session.UserID,
		ExpiresAt:         session.ExpiresAt,
		RevokedAt:         session.RevokedAt,
		AbsoluteExpiresAt: session.AbsoluteExpiresAt,
		UserAgent:         session.UserAgent,
		IPAddress:         session.IPAddress,
		CreatedAt:         session.CreatedAt,
		UpdatedAt:         session.UpdatedAt,
	}
}

func invitationView(invitation models.Invitation) InvitationView {
	return InvitationView{
		ID:               invitation.ID,
		TargetEmail:      invitation.TargetEmail,
		RequireOIDC:      invitation.RequireOIDC,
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
