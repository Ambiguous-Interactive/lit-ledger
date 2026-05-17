package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type bootstrapAdminRequest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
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

// AuthHandler handles bootstrap and bearer-session requests.
type AuthHandler struct {
	svc *services.IdentityService
}

// NewAuthHandler returns an AuthHandler backed by the given identity service.
func NewAuthHandler(svc *services.IdentityService) *AuthHandler {
	requireNonNilDependency("NewAuthHandler", "IdentityService", svc)
	return &AuthHandler{svc: svc}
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
	principal, err := h.svc.AuthenticateBearerToken(c.Request().Context(), bearerToken(c))
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[authPrincipalPayload]{Data: principalPayload(*principal)})
}

// Logout revokes the current bearer session.
func (h *AuthHandler) Logout(c echo.Context) error {
	if err := h.svc.Logout(c.Request().Context(), bearerToken(c)); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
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
