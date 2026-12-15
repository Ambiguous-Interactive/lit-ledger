package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/oidcurl"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

const recoveryTokenHeader = "X-Recovery-Token"

const oidcBrowserCookiePrefix = "lit_ledger_oidc_browser_"
const oidcInvitationCookiePrefix = "lit_ledger_oidc_invite_"
const oidcCallbackPath = "/api/auth/oidc/callback"

const recoverySessionCooldown = 10 * time.Second

// redeemInvitationCooldown caps invitation-redemption attempts so an
// attacker spraying invitation tokens against the public redeem endpoint
// is bucket-throttled per canonical client identifier. The cooldown is
// deliberately longer than the bootstrap cooldown because invitation
// guessing is a credential-stuffing-shaped attack rather than the
// once-per-install bootstrap flow.
const redeemInvitationCooldown = 5 * time.Second

// bootstrapCooldown rate-limits the public first-admin bootstrap
// endpoint. Bootstrap is single-shot in practice (the second call
// returns 409 before body parsing), but the limiter prevents an
// unauthenticated attacker from amplifying CPU/disk traffic via the
// pre-bootstrap status check + JSON decode + repository transaction
// path before the singleton guard fires.
const bootstrapCooldown = 2 * time.Second

const oidcLoginCooldown = 2 * time.Second
const oidcCallbackCooldown = 2 * time.Second

// sessionRefreshCooldown rate-limits the authenticated session-refresh
// endpoint per principal. A correct single-flight client refreshes far less
// often than this; the cooldown bounds a buggy or hostile client that spins
// rotation (each refresh revokes + inserts a row).
const sessionRefreshCooldown = 2 * time.Second

type bootstrapAdminRequest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
}

type redeemInvitationRequest struct {
	InvitationToken string `json:"invitationToken"`
	DisplayName     string `json:"displayName,omitempty"`
	Email           string `json:"email,omitempty"`
}

type oidcCallbackRequest struct {
	Code                  string `json:"code"`
	State                 string `json:"state"`
	NativeHandoffVerifier string `json:"nativeHandoffVerifier,omitempty"`
}

type oidcNativeStartRequest struct {
	RedirectURI string `json:"redirectUri"`
}

type oidcInvitationStartRequest struct {
	InvitationToken string `json:"invitationToken"`
}

type createInvitationRequest struct {
	TargetEmail  string           `json:"targetEmail,omitempty"`
	Label        string           `json:"label,omitempty"`
	LibraryScope string           `json:"libraryScope,omitempty"`
	Role         string           `json:"role"`
	ExpiresAt    *models.UnixTime `json:"expiresAt,omitempty"`
}

type revokeInvitationRequest struct {
	ID int64 `json:"id"`
}

type authUserPayload struct {
	ID             int64           `json:"id"`
	DisplayName    string          `json:"displayName"`
	Email          string          `json:"email,omitempty"`
	AvatarURL      string          `json:"avatarUrl,omitempty"`
	AvatarAssetRef string          `json:"avatarAssetRef,omitempty"`
	Status         string          `json:"status"`
	CreatedAt      models.UnixTime `json:"createdAt"`
	UpdatedAt      models.UnixTime `json:"updatedAt"`
}

type authSessionPayload struct {
	ID                int64            `json:"id"`
	UserID            int64            `json:"userId"`
	ExpiresAt         models.UnixTime  `json:"expiresAt"`
	RevokedAt         *models.UnixTime `json:"revokedAt,omitempty"`
	AbsoluteExpiresAt *models.UnixTime `json:"absoluteExpiresAt,omitempty"`
	UserAgent         string           `json:"userAgent,omitempty"`
	IPAddress         string           `json:"ipAddress,omitempty"`
	CreatedAt         models.UnixTime  `json:"createdAt"`
	UpdatedAt         models.UnixTime  `json:"updatedAt"`
}

type authPrincipalPayload struct {
	User          authUserPayload    `json:"user"`
	Session       authSessionPayload `json:"session"`
	InstanceAdmin bool               `json:"instanceAdmin"`
	LibraryRoles  map[int64]string   `json:"libraryRoles"`
}

type bootstrapAdminPayload struct {
	authPrincipalPayload
	SessionToken string `json:"sessionToken"`
}

type redeemInvitationPayload struct {
	authPrincipalPayload
	SessionToken string `json:"sessionToken"`
}

type oidcStartPayload struct {
	AuthorizationURL      string `json:"authorizationUrl"`
	NativeHandoffVerifier string `json:"nativeHandoffVerifier,omitempty"`
}

type authStatusPayload struct {
	BootstrapRequired bool `json:"bootstrapRequired"`
	OIDCEnabled       bool `json:"oidcEnabled"`
}

type oidcCallbackPayload struct {
	authPrincipalPayload
	SessionToken string `json:"sessionToken"`
}

type refreshSessionPayload struct {
	authPrincipalPayload
	SessionToken string `json:"sessionToken"`
}

type invitationPayload struct {
	ID               int64            `json:"id"`
	TargetEmail      string           `json:"targetEmail,omitempty"`
	RequireOIDC      bool             `json:"requireOidc,omitempty"`
	Label            string           `json:"label,omitempty"`
	LibraryScope     string           `json:"libraryScope,omitempty"`
	Role             string           `json:"role"`
	ExpiresAt        models.UnixTime  `json:"expiresAt"`
	RedeemedAt       *models.UnixTime `json:"redeemedAt,omitempty"`
	RedeemedByUserID *int64           `json:"redeemedByUserId,omitempty"`
	RevokedAt        *models.UnixTime `json:"revokedAt,omitempty"`
	CreatedByUserID  *int64           `json:"createdByUserId,omitempty"`
	CreatedAt        models.UnixTime  `json:"createdAt"`
	UpdatedAt        models.UnixTime  `json:"updatedAt"`
}

type createInvitationPayload struct {
	invitationPayload
	InvitationToken string `json:"invitationToken"`
}

// AuthHandler handles bootstrap and bearer-session requests.
type AuthHandler struct {
	svc                    *services.IdentityService
	auditRepo              *db.AuditEventRepository
	recoveryToken          string
	trustProxyHeaders      bool
	trustedProxyCIDRs      []netip.Prefix
	recoveryLimiterOnce    sync.Once
	recoveryRateLimiter    *resetRateLimiter
	redeemLimiterOnce      sync.Once
	redeemRateLimiter      *resetRateLimiter
	oidcLimiterOnce        sync.Once
	oidcRateLimiter        *resetRateLimiter
	oidcCallbackOnce       sync.Once
	oidcCallbackLimiter    *resetRateLimiter
	bootstrapLimiterOnce   sync.Once
	bootstrapRateLimiter   *resetRateLimiter
	refreshLimiterOnce     sync.Once
	refreshRateLimiter     *resetRateLimiter
	oidcRedirectURL        string
	oidcNativeRedirectURLs []string
}

// NewAuthHandler returns an AuthHandler backed by the given identity service.
func NewAuthHandler(svc *services.IdentityService, cfg *config.Config) *AuthHandler {
	requireNonNilDependency("NewAuthHandler", "IdentityService", svc)
	requireNonNilDependency("NewAuthHandler", "Config", cfg)
	return &AuthHandler{
		svc:                    svc,
		recoveryToken:          strings.TrimSpace(cfg.RecoveryToken),
		trustProxyHeaders:      cfg.TrustProxyHeaders,
		trustedProxyCIDRs:      cfg.TrustedProxyCIDRs,
		oidcRedirectURL:        strings.TrimSpace(cfg.OIDCRedirectURL),
		oidcNativeRedirectURLs: append([]string(nil), cfg.OIDCNativeRedirectURLs...),
	}
}

// WithAudit wires audit-event recording for security and membership actions.
func (h *AuthHandler) WithAudit(repo *db.AuditEventRepository) *AuthHandler {
	h.auditRepo = repo
	return h
}

// BootstrapFirstAdmin creates the first instance admin and initial session.
//
// The rate-limit check fires before BootstrapStatus + body parsing so an
// unauthenticated flood cannot amplify CPU/disk traffic on the
// pre-singleton-check path. To avoid throttling a legitimate operator
// whose first attempt 400s on a typo, the bucket is refunded on
// validation failures (malformed JSON or a service-layer ValidationError).
// Successful bootstrap, singleton-already-completed, and unexpected
// internal failures all keep the cooldown so a real flood is still bounded.
func (h *AuthHandler) BootstrapFirstAdmin(c *echo.Context) error {
	if h.rejectBootstrapRateLimited(c) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventFirstAdminBootstrapped,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetUser,
			TargetID:   "bootstrap_admin",
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}
	refundBucket := func() {
		identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
		h.bootstrapLimiter().refund(identifier)
	}
	completed, err := h.svc.BootstrapStatus(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if completed {
		return handleError(c, services.ErrBootstrapAlreadyCompleted)
	}

	var req bootstrapAdminRequest
	if err := c.Bind(&req); err != nil {
		refundBucket()
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	result, err := h.svc.BootstrapFirstAdmin(c.Request().Context(), services.BootstrapAdminInput{
		DisplayName: req.DisplayName,
		Email:       req.Email,
		UserAgent:   c.Request().UserAgent(),
		IPAddress:   requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			refundBucket()
		}
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[bootstrapAdminPayload]{
		Data: bootstrapAdminPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// RedeemInvitation consumes a single-use invitation token, materializes
// the invitee account, and returns a one-time raw bearer session token
// for the new account.
func (h *AuthHandler) RedeemInvitation(c *echo.Context) error {
	if h.rejectRedeemRateLimited(c) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventInvitationRedeemed,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetInvitation,
			TargetID:   "unknown",
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}

	var req redeemInvitationRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	result, err := h.svc.RedeemInvitation(c.Request().Context(), services.RedeemInvitationInput{
		InvitationToken: req.InvitationToken,
		DisplayName:     req.DisplayName,
		Email:           req.Email,
		UserAgent:       c.Request().UserAgent(),
		IPAddress:       requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	if err != nil {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventInvitationRedeemed,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetInvitation,
			TargetID:   "unknown",
			Metadata: map[string]string{
				"reason": auditFailureReason(err),
			},
		})
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[redeemInvitationPayload]{
		Data: redeemInvitationPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// AuthStatus reports the instance's auth posture so an unauthenticated client
// can route a fresh install to first-admin bootstrap versus a returning user
// to OIDC login. It exposes only low-sensitivity booleans (no secrets, no
// PII): whether first-admin bootstrap is still required and whether OIDC login
// is configured. No rate limiting is applied because this is a trivial single
// indexed read with no secrets or side effects, mirroring /api/health.
func (h *AuthHandler) AuthStatus(c *echo.Context) error {
	completed, err := h.svc.BootstrapStatus(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	enabled := h.svc.OIDCEnabled()
	return c.JSON(http.StatusOK, ItemResponse[authStatusPayload]{
		Data: authStatusPayload{
			BootstrapRequired: !completed,
			OIDCEnabled:       enabled,
		},
	})
}

// StartOIDCLogin creates a one-use OIDC authorization-code flow.
func (h *AuthHandler) StartOIDCLogin(c *echo.Context) error {
	if h.rejectOIDCRateLimited(c) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventOIDCLoginStarted,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetSession,
			TargetID:   "oidc_start",
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}
	result, err := h.svc.StartOIDCLogin(c.Request().Context(), services.OIDCStartInput{
		RedirectURI: h.oidcRedirectURL,
		UserAgent:   c.Request().UserAgent(),
		IPAddress:   requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	if err != nil {
		return handleError(c, err)
	}
	return h.startOIDCBrowserResponse(c, result, oidcBrowserCookiePrefix)
}

// StartOIDCInvitation starts browser sign-in for a targeted library invitation.
func (h *AuthHandler) StartOIDCInvitation(c *echo.Context) error {
	if h.rejectOIDCRateLimited(c) {
		return nil
	}
	var req oidcInvitationStartRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	result, err := h.svc.StartOIDCInvitation(c.Request().Context(), services.OIDCStartInput{
		RedirectURI: h.oidcRedirectURL,
		UserAgent:   c.Request().UserAgent(),
		IPAddress:   requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	}, req.InvitationToken)
	if err != nil {
		return handleError(c, err)
	}
	return h.startOIDCBrowserResponse(c, result, oidcInvitationCookiePrefix)
}

func (h *AuthHandler) startOIDCBrowserResponse(c *echo.Context, result *services.OIDCStartResult, cookiePrefix string) error {
	//#nosec G124 -- the cookie factory only permits non-Secure cookies for validated loopback HTTP redirects.
	proof := h.oidcBrowserCookie(cookiePrefix, result.StateHash)
	proof.Value = result.HandoffVerifier
	proof.Expires = result.ExpiresAt.Time
	http.SetCookie(c.Response(), &proof)
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[oidcStartPayload]{
		Data: oidcStartPayload{AuthorizationURL: result.AuthorizationURL},
	})
}

func (h *AuthHandler) oidcBrowserCookie(prefix, stateHash string) http.Cookie {
	redirect, err := oidcurl.Setting(h.oidcRedirectURL, true)
	secure := err != nil || redirect.Scheme != "http"
	path := oidcCallbackPath
	if secure && prefix == oidcBrowserCookiePrefix {
		// Browsers enforce host-only issuance for this prefix on HTTPS.
		prefix = "__Host-" + prefix
		path = "/"
	}
	//#nosec G124 -- HTTPS cookies are Secure and validated loopback HTTP is a supported development origin.
	return http.Cookie{
		Name:     prefix + strings.TrimPrefix(stateHash, models.IdentityTokenHashPrefix),
		Path:     path,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

type oidcBrowserProof struct {
	stateHash    string
	cookiePrefix string
	value        string
}

func (h *AuthHandler) readOIDCBrowserProof(c *echo.Context, state string) oidcBrowserProof {
	stateHash, err := models.HashOIDCState(strings.TrimSpace(state))
	if err != nil {
		return oidcBrowserProof{}
	}
	if proof := h.readOIDCCookie(c, oidcBrowserCookiePrefix, stateHash); proof.cookiePrefix != "" {
		return proof
	}
	// Keep the invitation cookie and verifier compatible with older servers.
	return h.readOIDCCookie(c, oidcInvitationCookiePrefix, stateHash)
}

func (h *AuthHandler) readOIDCCookie(c *echo.Context, prefix, stateHash string) oidcBrowserProof {
	cookie, err := c.Request().Cookie(h.oidcBrowserCookie(prefix, stateHash).Name)
	if err != nil {
		return oidcBrowserProof{}
	}
	return oidcBrowserProof{stateHash: stateHash, cookiePrefix: prefix, value: cookie.Value}
}

func (h *AuthHandler) expireOIDCBrowserProof(c *echo.Context, proof oidcBrowserProof) {
	//#nosec G124 -- the expiry cookie uses the same flags as the cookie it clears.
	expired := h.oidcBrowserCookie(proof.cookiePrefix, proof.stateHash)
	expired.MaxAge = -1
	expired.Expires = time.Unix(1, 0)
	http.SetCookie(c.Response(), &expired)
}

// StartNativeOIDCLogin creates a one-use OIDC flow for an allowlisted native
// redirect URI and returns a callback-time handoff verifier.
func (h *AuthHandler) StartNativeOIDCLogin(c *echo.Context) error {
	if !h.nativeOIDCConfigured() {
		return handleError(c, services.ErrOIDCNotConfigured)
	}
	if h.rejectOIDCRateLimited(c) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventOIDCLoginStarted,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetSession,
			TargetID:   "oidc_start",
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}
	var req oidcNativeStartRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}
	redirectURI := strings.TrimSpace(req.RedirectURI)
	if !h.oidcNativeRedirectAllowed(redirectURI) {
		return handleError(c, &services.ValidationError{
			Field:   "redirectUri",
			Message: "redirect URI is not allowed",
			Detail:  "native OIDC redirect URI was not present in OIDC_NATIVE_REDIRECT_URLS",
		})
	}
	result, err := h.svc.StartOIDCLogin(c.Request().Context(), services.OIDCStartInput{
		RedirectURI:   redirectURI,
		UserAgent:     c.Request().UserAgent(),
		IPAddress:     requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
		NativeHandoff: true,
	})
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[oidcStartPayload]{
		Data: oidcStartPayload{
			AuthorizationURL:      result.AuthorizationURL,
			NativeHandoffVerifier: result.HandoffVerifier,
		},
	})
}

func (h *AuthHandler) nativeOIDCConfigured() bool {
	if !h.svc.OIDCEnabled() {
		return false
	}
	for _, allowed := range h.oidcNativeRedirectURLs {
		if strings.TrimSpace(allowed) != "" {
			return true
		}
	}
	return false
}

func (h *AuthHandler) oidcNativeRedirectAllowed(redirectURI string) bool {
	if redirectURI == "" {
		return false
	}
	for _, allowed := range h.oidcNativeRedirectURLs {
		if redirectURI == strings.TrimSpace(allowed) {
			return true
		}
	}
	return false
}

// CompleteOIDCCallback exchanges an OIDC authorization code and returns a
// one-time bearer session token.
func (h *AuthHandler) CompleteOIDCCallback(c *echo.Context) error {
	if h.rejectOIDCCallbackRateLimited(c) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventOIDCLoginCompleted,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetSession,
			TargetID:   "oidc_callback",
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}
	var req oidcCallbackRequest
	if err := c.Bind(&req); err != nil {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventOIDCLoginCompleted,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetSession,
			TargetID:   "oidc_callback",
			Metadata: map[string]string{
				"reason": "invalid_request_body",
			},
		})
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}
	handoffVerifier := req.NativeHandoffVerifier
	var proof oidcBrowserProof
	if handoffVerifier == "" && strings.TrimSpace(req.Code) != "" {
		proof = h.readOIDCBrowserProof(c, req.State)
		handoffVerifier = proof.value
	}
	result, err := h.svc.CompleteOIDCCallback(c.Request().Context(), services.OIDCCallbackInput{
		Code:            req.Code,
		State:           req.State,
		HandoffVerifier: handoffVerifier,
		BrowserHandoff:  proof.cookiePrefix == oidcBrowserCookiePrefix,
		UserAgent:       c.Request().UserAgent(),
		IPAddress:       requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	stateStoreUnavailable := errors.Is(err, services.ErrOIDCStateStoreUnavailable) || errors.Is(err, services.ErrOIDCNotConfigured)
	if proof.cookiePrefix != "" && !stateStoreUnavailable {
		h.expireOIDCBrowserProof(c, proof)
	}
	if err != nil {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:  models.AuditEventOIDCLoginCompleted,
			Outcome:    models.AuditOutcomeFailure,
			TargetType: models.AuditTargetSession,
			TargetID:   "oidc_callback",
			Metadata: map[string]string{
				"reason": auditFailureReason(err),
			},
		})
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[oidcCallbackPayload]{
		Data: oidcCallbackPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// Me returns the authenticated principal for the bearer session.
func (h *AuthHandler) Me(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[authPrincipalPayload]{Data: principalPayload(*principal)})
}

// CreateRecoverySession creates a short-lived session for an active instance admin.
func (h *AuthHandler) CreateRecoverySession(c *echo.Context) error {
	if header, ok := forwardedClientHeader(c.Request()); ok {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("blocked recovery session request with forwarded client header %q", header))
		h.recordRecoveryFailureAudit(c, "forwarded_client_header")
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	clientIP, ok := requestRemoteIP(c.Request())
	if !ok || !isLoopbackAddr(clientIP) {
		h.recordRecoveryFailureAudit(c, "non_loopback_remote")
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	if h.rejectRecoveryRateLimited(c) {
		h.recordRecoveryFailureAudit(c, "rate_limited")
		return nil
	}

	rawProvided := c.Request().Header.Get(recoveryTokenHeader)
	if len(rawProvided) > maxAdminTokenHeaderBytes {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"blocked recovery session request due to oversized %q header length=%d limit=%d",
			recoveryTokenHeader,
			len(rawProvided),
			maxAdminTokenHeaderBytes,
		))
		h.recordRecoveryFailureAudit(c, "oversized_recovery_token_header")
		return handleError(c, services.ErrUnauthenticated)
	}

	provided := strings.TrimSpace(rawProvided)
	if h.recoveryToken == "" || provided == "" || !secureStringsEqual(provided, h.recoveryToken) {
		h.recordRecoveryFailureAudit(c, "invalid_recovery_token")
		return handleError(c, services.ErrUnauthenticated)
	}

	result, err := h.svc.CreateRecoverySession(c.Request().Context(), services.RecoverySessionInput{
		UserAgent: c.Request().UserAgent(),
		IPAddress: requestRemoteIdentifier(c.Request()),
	})
	if err != nil {
		h.recordRecoveryFailureAudit(c, "recovery_session_create_failed")
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[bootstrapAdminPayload]{
		Data: bootstrapAdminPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// CreateInvitation creates a one-time invitation token for an authorized admin.
func (h *AuthHandler) CreateInvitation(c *echo.Context) error {
	return h.createInvitation(c, false)
}

// CreateOIDCInvitation creates a library invitation that requires provider sign-in.
func (h *AuthHandler) CreateOIDCInvitation(c *echo.Context) error {
	return h.createInvitation(c, true)
}

func (h *AuthHandler) createInvitation(c *echo.Context, requireOIDC bool) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req createInvitationRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}
	if err := requireInvitationCreatePermission(principal, req); err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.CreateInvitation(c.Request().Context(), services.CreateInvitationInput{
		TargetEmail:  req.TargetEmail,
		RequireOIDC:  requireOIDC,
		Label:        req.Label,
		LibraryScope: req.LibraryScope,
		Role:         req.Role,
		ExpiresAt:    req.ExpiresAt,
		CreatedByID:  principal.User.ID,
		UserAgent:    c.Request().UserAgent(),
		IPAddress:    requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[createInvitationPayload]{
		Data: createInvitationPayload{
			invitationPayload: invitationResponsePayload(result.Invitation),
			InvitationToken:   result.InvitationToken,
		},
	})
}

func requireInvitationCreatePermission(principal *services.AuthPrincipal, req createInvitationRequest) error {
	if principal == nil {
		return services.ErrUnauthenticated
	}
	if principal.InstanceAdmin {
		return nil
	}

	role := strings.TrimSpace(req.Role)
	if role == models.InvitationRoleInstanceAdmin {
		return services.ErrForbidden
	}

	libraryScope := strings.TrimSpace(req.LibraryScope)
	if libraryScope == "" {
		return &services.ValidationError{Field: "libraryScope", Message: "is required for library role invitations"}
	}
	libraryID, err := models.ParseLibraryScopeID(libraryScope)
	if err != nil {
		return &services.ValidationError{Field: "libraryScope", Message: "must be a valid library scope", Detail: err.Error()}
	}
	if !principal.IsLibraryAdminOf(libraryID) {
		return services.ErrForbidden
	}
	return nil
}

// ListInvitations lists invitations for an instance admin.
func (h *AuthHandler) ListInvitations(c *echo.Context) error {
	principal, err := h.authenticateInstanceAdmin(c)
	if err != nil {
		return err
	}
	if principal == nil {
		return nil
	}

	limit, offset := parsePagination(c)
	invitations, total, err := h.svc.ListInvitations(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}

	payloads := make([]invitationPayload, 0, len(invitations))
	for _, invitation := range invitations {
		payloads = append(payloads, invitationResponsePayload(invitation))
	}
	return c.JSON(http.StatusOK, ListResponse[invitationPayload]{
		Data: payloads,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// RevokeInvitation revokes an invitation by ID.
func (h *AuthHandler) RevokeInvitation(c *echo.Context) error {
	principal, err := h.authenticateInstanceAdmin(c)
	if err != nil {
		return err
	}
	if principal == nil {
		return nil
	}

	var req revokeInvitationRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	if _, err := h.svc.RevokeInvitationWithAudit(c.Request().Context(), services.RevokeInvitationInput{
		ID:          req.ID,
		ActorUserID: &principal.User.ID,
		UserAgent:   c.Request().UserAgent(),
		IPAddress:   requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	}); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
}

func (h *AuthHandler) recordAuditEventBestEffort(c *echo.Context, event models.AuditEvent) {
	recordAuditEventBestEffort(c, h.auditRepo, event, h.trustProxyHeaders, h.trustedProxyCIDRs)
}

func (h *AuthHandler) recordRecoveryFailureAudit(c *echo.Context, reason string) {
	h.recordAuditEventBestEffort(c, models.AuditEvent{
		EventType:  models.AuditEventRecoverySessionCreated,
		Outcome:    models.AuditOutcomeFailure,
		TargetType: models.AuditTargetSession,
		TargetID:   "recovery_session",
		IPAddress:  requestRemoteIdentifier(c.Request()),
		Metadata: map[string]string{
			"reason": reason,
		},
	})
}

func auditFailureReason(err error) string {
	var validationErr *services.ValidationError
	switch {
	case errors.As(err, &validationErr):
		return "validation_failed"
	case errors.Is(err, services.ErrUnauthenticated):
		return "unauthenticated"
	case errors.Is(err, services.ErrForbidden):
		return "forbidden"
	case errors.Is(err, services.ErrInvitationAlreadyRedeemed):
		return "invitation_already_redeemed"
	case errors.Is(err, services.ErrInvitationGone):
		return "invitation_unavailable"
	case errors.Is(err, services.ErrOIDCNotConfigured):
		return "oidc_not_configured"
	default:
		return "failed"
	}
}

func (h *AuthHandler) recoveryLimiter() *resetRateLimiter {
	h.recoveryLimiterOnce.Do(func() {
		h.recoveryRateLimiter = newResetRateLimiter(recoverySessionCooldown)
	})
	return h.recoveryRateLimiter
}

func (h *AuthHandler) rejectRecoveryRateLimited(c *echo.Context) bool {
	// Bucket-key, not raw IP: the recovery endpoint is already loopback-only
	// and refuses forwarded headers earlier in the handler, so the canonical
	// bucket-key collapses 127/8 and ::1 into one identifier and prevents
	// loopback-family alternation from doubling the cooldown budget. The
	// audit-log IP field (RecoverySessionInput.IPAddress above) still uses
	// requestRemoteIdentifier so admin observers see the real address.
	//
	// trustProxyHeaders is deliberately hardcoded to false here (NOT routed
	// through h.trustProxyHeaders) because the recovery endpoint already
	// rejects every forwarded-client header earlier in the handler chain
	// (forwardedClientHeader). Trusting proxy headers on this limiter would
	// re-open the bypass via X-Forwarded-For even though the actual request
	// would 403 — but a remote attacker could still flood-trigger 429s on
	// every loopback caller. Keep this loopback-only.
	identifier := requestRateLimitIdentifier(c.Request(), false, nil)
	if h.recoveryLimiter().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited recovery session request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func (h *AuthHandler) redeemLimiter() *resetRateLimiter {
	h.redeemLimiterOnce.Do(func() {
		h.redeemRateLimiter = newResetRateLimiter(redeemInvitationCooldown)
	})
	return h.redeemRateLimiter
}

func (h *AuthHandler) oidcLimiter() *resetRateLimiter {
	h.oidcLimiterOnce.Do(func() {
		h.oidcRateLimiter = newResetRateLimiter(oidcLoginCooldown)
	})
	return h.oidcRateLimiter
}

func (h *AuthHandler) rejectOIDCRateLimited(c *echo.Context) bool {
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if h.oidcLimiter().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited oidc auth request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func (h *AuthHandler) oidcCallbackRateLimit() *resetRateLimiter {
	h.oidcCallbackOnce.Do(func() {
		h.oidcCallbackLimiter = newResetRateLimiter(oidcCallbackCooldown)
	})
	return h.oidcCallbackLimiter
}

func (h *AuthHandler) rejectOIDCCallbackRateLimited(c *echo.Context) bool {
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if h.oidcCallbackRateLimit().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited oidc callback request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func (h *AuthHandler) rejectRedeemRateLimited(c *echo.Context) bool {
	// Public, internet-facing endpoint: route through the handler's
	// reverse-proxy configuration so a deployment behind a trusted proxy
	// buckets the real client IP rather than collapsing every caller onto
	// the proxy's RemoteAddr. The canonical bucket-key still collapses
	// loopback families and groups IPv6 callers by /64 so an attacker
	// cannot alternate equivalent representations to multiply the budget.
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if h.redeemLimiter().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited invitation redemption request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func (h *AuthHandler) bootstrapLimiter() *resetRateLimiter {
	h.bootstrapLimiterOnce.Do(func() {
		h.bootstrapRateLimiter = newResetRateLimiter(bootstrapCooldown)
	})
	return h.bootstrapRateLimiter
}

func (h *AuthHandler) rejectBootstrapRateLimited(c *echo.Context) bool {
	// Bucket-key on the canonical helper so loopback aliases and IPv6
	// /64 neighbours share one cooldown window. Bootstrap is single-shot
	// in practice; the limiter still defends the pre-singleton-check
	// status read + transaction path from an unauthenticated flood.
	// Route through the handler's reverse-proxy configuration so a
	// deployment behind a trusted proxy buckets the real client IP rather
	// than the proxy's RemoteAddr.
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if h.bootstrapLimiter().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited bootstrap request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func (h *AuthHandler) refreshLimiter() *resetRateLimiter {
	h.refreshLimiterOnce.Do(func() {
		h.refreshRateLimiter = newResetRateLimiter(sessionRefreshCooldown)
	})
	return h.refreshRateLimiter
}

func (h *AuthHandler) rejectRefreshRateLimited(c *echo.Context, principal *services.AuthPrincipal) bool {
	// Authenticated endpoint: bucket per user, not per IP. The route is
	// unreachable without a valid bearer principal (middleware 401s
	// first), so the abuse subject is the principal. Per-user keying also
	// avoids NAT/proxy neighbours throttling each other.
	identifier := fmt.Sprintf("user:%d", principal.User.ID)
	if h.refreshLimiter().allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited session refresh request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{Code: http.StatusTooManyRequests, Message: "too many requests"},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

func forwardedClientHeader(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	for header := range r.Header {
		normalized := strings.ToLower(header)
		switch {
		case strings.EqualFold(header, "Forwarded"):
			return header, true
		case strings.HasPrefix(normalized, "x-forwarded-"):
			return header, true
		case strings.EqualFold(header, "X-Real-IP"):
			return header, true
		case strings.EqualFold(header, "X-Client-IP"):
			return header, true
		case strings.EqualFold(header, "CF-Connecting-IP"):
			return header, true
		case strings.EqualFold(header, "True-Client-IP"):
			return header, true
		case strings.EqualFold(header, "Fastly-Client-IP"):
			return header, true
		}
	}
	return "", false
}

// Logout revokes the current bearer session.
func (h *AuthHandler) Logout(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.LogoutPrincipalWithAudit(c.Request().Context(), principal, services.AuditRequestInput{
		UserAgent: c.Request().UserAgent(),
		IPAddress: requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	}); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
}

// RefreshSession rotates the caller's bearer session: it revokes the
// current session and issues a fresh token with sliding expiry capped at
// the session's absolute lifetime. The previous token is invalid
// immediately on success, so clients MUST single-flight refresh and swap
// the stored token before issuing further requests; a concurrent request
// carrying the superseded token triggers reuse detection and full logout.
func (h *AuthHandler) RefreshSession(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if h.rejectRefreshRateLimited(c, principal) {
		h.recordAuditEventBestEffort(c, models.AuditEvent{
			EventType:      models.AuditEventSessionRefreshed,
			Outcome:        models.AuditOutcomeFailure,
			ActorUserID:    &principal.User.ID,
			ActorSessionID: &principal.Session.ID,
			TargetUserID:   &principal.User.ID,
			TargetType:     models.AuditTargetSession,
			TargetID:       fmt.Sprintf("%d", principal.Session.ID),
			Metadata: map[string]string{
				"reason": "rate_limited",
			},
		})
		return nil
	}
	result, err := h.svc.RefreshSession(c.Request().Context(), principal, services.RefreshSessionInput{
		UserAgent: c.Request().UserAgent(),
		IPAddress: requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs),
	})
	if errors.Is(err, services.ErrSessionRefreshNotStarted) {
		return respondSessionRefreshNotStarted(c, err)
	}
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[refreshSessionPayload]{
		Data: refreshSessionPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

func respondSessionRefreshNotStarted(c *echo.Context, err error) error {
	c.Logger().ErrorContext(c.Request().Context(), "could not prepare session renewal", "error", err)
	return c.JSON(http.StatusServiceUnavailable, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusServiceUnavailable,
			Message: "session renewal did not start",
		},
	})
}

func (h *AuthHandler) authenticateInstanceAdmin(c *echo.Context) (*services.AuthPrincipal, error) {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return nil, handleError(c, err)
	}
	if !principal.InstanceAdmin {
		return nil, c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}
	return principal, nil
}

func requireAuthenticatedPrincipal(c *echo.Context) (*services.AuthPrincipal, error) {
	principal, ok := AuthenticatedPrincipal(c)
	if !ok {
		return nil, services.ErrUnauthenticated
	}
	return principal, nil
}

// requireLibraryAdmin returns the authenticated principal only when it may
// administer libraryID — an instance admin, or an active library_admin of that
// specific library. Legacy read-side library id 0 is normalized by
// AuthPrincipal.IsLibraryAdminOf, so callers should pass the resource's raw
// owner id rather than duplicating that rule. It is the handler-level half of
// the dual-layer admin_scope:library enforcement: the route middleware admits
// any principal who can administer SOME library (IsLibraryAdminOfAny), and this
// narrows the grant to the resource's own library so a library_admin of library
// A cannot touch library B's source configs or imports. Returns
// ErrUnauthenticated when no principal is attached and ErrForbidden when the
// principal lacks the role.
func requireLibraryAdmin(c *echo.Context, libraryID int64) (*services.AuthPrincipal, error) {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return nil, err
	}
	if !principal.IsLibraryAdminOf(libraryID) {
		return nil, services.ErrForbidden
	}
	return principal, nil
}

// authorizeExistingLibraryResource authorizes the caller against the library of
// an already-fetched resource, HIDING the resource's existence from callers who
// cannot administer that library: a resource in another library is reported as
// db.ErrNotFound (404), indistinguishable from a genuinely missing id. This
// matches the catalog read convention (a book outside the caller's libraries is
// a 404, not a 403) so a library_admin of one library cannot enumerate which
// source-config / import-history ids exist in libraries they do not administer.
// Legacy read-side library id 0 is normalized by AuthPrincipal.IsLibraryAdminOf,
// so callers should pass the resource's raw owner id rather than duplicating
// that rule.
//
// Use this for lookups of an EXISTING resource by id. For caller-named target
// libraries (create, import-to-library) use requireLibraryAdmin, where a
// forbidden target is a deliberate 403 — the caller chose the library and no
// pre-existing resource's existence is being revealed.
func authorizeExistingLibraryResource(c *echo.Context, libraryID int64) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return err
	}
	if !principal.IsLibraryAdminOf(libraryID) {
		return db.ErrNotFound
	}
	return nil
}

func bearerToken(c *echo.Context) string {
	authz := strings.TrimSpace(c.Request().Header.Get(echo.HeaderAuthorization))
	if authz == "" {
		return ""
	}
	scheme, token, ok := strings.Cut(authz, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func principalPayload(principal services.AuthPrincipal) authPrincipalPayload {
	libraryRoles := principal.LibraryRoles
	if libraryRoles == nil {
		libraryRoles = map[int64]string{}
	}
	return authPrincipalPayload{
		User: authUserPayload{
			ID:             principal.User.ID,
			DisplayName:    principal.User.DisplayName,
			Email:          principal.User.Email,
			AvatarURL:      principal.User.AvatarURL,
			AvatarAssetRef: principal.User.AvatarAssetRef,
			Status:         principal.User.Status,
			CreatedAt:      principal.User.CreatedAt,
			UpdatedAt:      principal.User.UpdatedAt,
		},
		Session: authSessionPayload{
			ID:                principal.Session.ID,
			UserID:            principal.Session.UserID,
			ExpiresAt:         principal.Session.ExpiresAt,
			RevokedAt:         principal.Session.RevokedAt,
			AbsoluteExpiresAt: principal.Session.AbsoluteExpiresAt,
			UserAgent:         principal.Session.UserAgent,
			IPAddress:         principal.Session.IPAddress,
			CreatedAt:         principal.Session.CreatedAt,
			UpdatedAt:         principal.Session.UpdatedAt,
		},
		InstanceAdmin: principal.InstanceAdmin,
		LibraryRoles:  libraryRoles,
	}
}

func invitationResponsePayload(invitation services.InvitationView) invitationPayload {
	return invitationPayload{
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
