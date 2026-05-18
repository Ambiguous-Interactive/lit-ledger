package api

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

const recoveryTokenHeader = "X-Recovery-Token"

const recoverySessionCooldown = 10 * time.Second

type bootstrapAdminRequest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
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
	ID        int64            `json:"id"`
	UserID    int64            `json:"userId"`
	ExpiresAt models.UnixTime  `json:"expiresAt"`
	RevokedAt *models.UnixTime `json:"revokedAt,omitempty"`
	UserAgent string           `json:"userAgent,omitempty"`
	IPAddress string           `json:"ipAddress,omitempty"`
	CreatedAt models.UnixTime  `json:"createdAt"`
	UpdatedAt models.UnixTime  `json:"updatedAt"`
}

type authPrincipalPayload struct {
	User          authUserPayload    `json:"user"`
	Session       authSessionPayload `json:"session"`
	InstanceAdmin bool               `json:"instanceAdmin"`
}

type bootstrapAdminPayload struct {
	authPrincipalPayload
	SessionToken string `json:"sessionToken"`
}

type invitationPayload struct {
	ID               int64            `json:"id"`
	TargetEmail      string           `json:"targetEmail,omitempty"`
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
	svc                 *services.IdentityService
	recoveryToken       string
	recoveryLimiterOnce sync.Once
	recoveryRateLimiter *resetRateLimiter
}

// NewAuthHandler returns an AuthHandler backed by the given identity service.
func NewAuthHandler(svc *services.IdentityService, cfg *config.Config) *AuthHandler {
	requireNonNilDependency("NewAuthHandler", "IdentityService", svc)
	requireNonNilDependency("NewAuthHandler", "Config", cfg)
	return &AuthHandler{
		svc:           svc,
		recoveryToken: strings.TrimSpace(cfg.RecoveryToken),
	}
}

// BootstrapFirstAdmin creates the first instance admin and initial session.
func (h *AuthHandler) BootstrapFirstAdmin(c echo.Context) error {
	completed, err := h.svc.BootstrapStatus(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if completed {
		return handleError(c, services.ErrBootstrapAlreadyCompleted)
	}

	var req bootstrapAdminRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	result, err := h.svc.BootstrapFirstAdmin(c.Request().Context(), services.BootstrapAdminInput{
		DisplayName: req.DisplayName,
		Email:       req.Email,
		UserAgent:   c.Request().UserAgent(),
		IPAddress:   requestRemoteIdentifier(c.Request()),
	})
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[bootstrapAdminPayload]{
		Data: bootstrapAdminPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// Me returns the authenticated principal for the bearer session.
func (h *AuthHandler) Me(c echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[authPrincipalPayload]{Data: principalPayload(*principal)})
}

// CreateRecoverySession creates a short-lived session for an active instance admin.
func (h *AuthHandler) CreateRecoverySession(c echo.Context) error {
	if header, ok := forwardedClientHeader(c.Request()); ok {
		c.Logger().Warnf("blocked recovery session request with forwarded client header %q", header)
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	clientIP, ok := requestRemoteIP(c.Request())
	if !ok || !isLoopbackAddr(clientIP) {
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	if h.rejectRecoveryRateLimited(c) {
		return nil
	}

	rawProvided := c.Request().Header.Get(recoveryTokenHeader)
	if len(rawProvided) > maxAdminTokenHeaderBytes {
		c.Logger().Warnf(
			"blocked recovery session request due to oversized %q header length=%d limit=%d",
			recoveryTokenHeader,
			len(rawProvided),
			maxAdminTokenHeaderBytes,
		)
		return handleError(c, services.ErrUnauthenticated)
	}

	provided := strings.TrimSpace(rawProvided)
	if h.recoveryToken == "" || provided == "" || !secureStringsEqual(provided, h.recoveryToken) {
		return handleError(c, services.ErrUnauthenticated)
	}

	result, err := h.svc.CreateRecoverySession(c.Request().Context(), services.RecoverySessionInput{
		UserAgent: c.Request().UserAgent(),
		IPAddress: requestRemoteIdentifier(c.Request()),
	})
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[bootstrapAdminPayload]{
		Data: bootstrapAdminPayload{
			authPrincipalPayload: principalPayload(result.Principal),
			SessionToken:         result.SessionToken,
		},
	})
}

// CreateInvitation creates a one-time invitation token for an instance admin.
func (h *AuthHandler) CreateInvitation(c echo.Context) error {
	principal, err := h.authenticateInstanceAdmin(c)
	if err != nil {
		return err
	}
	if principal == nil {
		return nil
	}

	var req createInvitationRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	result, err := h.svc.CreateInvitation(c.Request().Context(), services.CreateInvitationInput{
		TargetEmail:  req.TargetEmail,
		Label:        req.Label,
		LibraryScope: req.LibraryScope,
		Role:         req.Role,
		ExpiresAt:    req.ExpiresAt,
		CreatedByID:  principal.User.ID,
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

// ListInvitations lists invitations for an instance admin.
func (h *AuthHandler) ListInvitations(c echo.Context) error {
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
func (h *AuthHandler) RevokeInvitation(c echo.Context) error {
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

	if err := h.svc.RevokeInvitation(c.Request().Context(), req.ID); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
}

func (h *AuthHandler) recoveryLimiter() *resetRateLimiter {
	h.recoveryLimiterOnce.Do(func() {
		h.recoveryRateLimiter = newResetRateLimiter(recoverySessionCooldown)
	})
	return h.recoveryRateLimiter
}

func (h *AuthHandler) rejectRecoveryRateLimited(c echo.Context) bool {
	// Bucket-key, not raw IP: the recovery endpoint is already loopback-only
	// and refuses forwarded headers earlier in the handler, so the canonical
	// bucket-key collapses 127/8 and ::1 into one identifier and prevents
	// loopback-family alternation from doubling the cooldown budget. The
	// audit-log IP field (RecoverySessionInput.IPAddress above) still uses
	// requestRemoteIdentifier so admin observers see the real address.
	identifier := requestRateLimitIdentifier(c.Request(), false, nil)
	if h.recoveryLimiter().allow(identifier) {
		return false
	}
	c.Logger().Warnf("rate limited recovery session request: identifier=%q", identifier)
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().Errorf("failed to write JSON 429 response: %v", err)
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
func (h *AuthHandler) Logout(c echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.LogoutPrincipal(c.Request().Context(), principal); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
}

func (h *AuthHandler) authenticateInstanceAdmin(c echo.Context) (*services.AuthPrincipal, error) {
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

func requireAuthenticatedPrincipal(c echo.Context) (*services.AuthPrincipal, error) {
	principal, ok := AuthenticatedPrincipal(c)
	if !ok {
		return nil, services.ErrUnauthenticated
	}
	return principal, nil
}

func bearerToken(c echo.Context) string {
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
			ID:        principal.Session.ID,
			UserID:    principal.Session.UserID,
			ExpiresAt: principal.Session.ExpiresAt,
			RevokedAt: principal.Session.RevokedAt,
			UserAgent: principal.Session.UserAgent,
			IPAddress: principal.Session.IPAddress,
			CreatedAt: principal.Session.CreatedAt,
			UpdatedAt: principal.Session.UpdatedAt,
		},
		InstanceAdmin: principal.InstanceAdmin,
	}
}

func invitationResponsePayload(invitation services.InvitationView) invitationPayload {
	return invitationPayload{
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
