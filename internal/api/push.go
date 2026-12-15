package api

import (
	"net/http"
	"net/url"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/notifications"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// PushHandler handles HTTP requests for web push subscription management.
type PushHandler struct {
	svc *notifications.WebPushService
}

// NewPushHandler returns a PushHandler backed by the given WebPushService.
func NewPushHandler(svc *notifications.WebPushService) *PushHandler {
	requireNonNilDependency("NewPushHandler", "WebPushService", svc)
	return &PushHandler{svc: svc}
}

// GetVAPIDKey returns the public VAPID key for frontend subscription.
func (h *PushHandler) GetVAPIDKey(c *echo.Context) error {
	key, err := h.svc.GetVAPIDPublicKey(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[PublicKeyPayload]{
		Data: PublicKeyPayload{PublicKey: key},
	})
}

// Subscribe registers a new push subscription.
func (h *PushHandler) Subscribe(c *echo.Context) error {
	var req struct {
		Endpoint  string `json:"endpoint"`
		KeyP256dh string `json:"keyP256dh"`
		KeyAuth   string `json:"keyAuth"`
	}
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	if req.Endpoint == "" || req.KeyP256dh == "" || req.KeyAuth == "" {
		return handleError(c, &services.ValidationError{Field: "body", Message: "endpoint, keyP256dh, and keyAuth are required"})
	}

	u, err := url.Parse(req.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return handleError(c, &services.ValidationError{Field: "endpoint", Message: "must be a valid HTTPS URL"})
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	sub := &models.PushSubscription{
		Endpoint:  req.Endpoint,
		KeyP256dh: req.KeyP256dh,
		KeyAuth:   req.KeyAuth,
		UserAgent: c.Request().UserAgent(),
	}

	id, err := h.svc.Subscribe(c.Request().Context(), sub, principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[IDPayload]{
		Data: IDPayload{ID: id},
	})
}

// Unsubscribe removes a push subscription by endpoint.
func (h *PushHandler) Unsubscribe(c *echo.Context) error {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	if req.Endpoint == "" {
		return handleError(c, &services.ValidationError{Field: "endpoint", Message: "is required"})
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.UnsubscribeForUser(c.Request().Context(), req.Endpoint, principal.User.ID); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// subscriptionSummary is a redacted view of a push subscription that excludes
// cryptographic keys.
type subscriptionSummary struct {
	ID        int64           `json:"id"`
	Endpoint  string          `json:"endpoint"`
	UserAgent string          `json:"userAgent,omitempty"`
	CreatedAt models.UnixTime `json:"createdAt"`
}

// ListSubscriptions returns the caller's own push subscriptions with keys redacted.
func (h *PushHandler) ListSubscriptions(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	subs, err := h.svc.ListSubscriptionsForUser(c.Request().Context(), principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}
	summaries := make([]subscriptionSummary, len(subs))
	for i, s := range subs {
		summaries[i] = subscriptionSummary{
			ID:        s.ID,
			Endpoint:  s.Endpoint,
			UserAgent: s.UserAgent,
			CreatedAt: s.CreatedAt,
		}
	}
	return c.JSON(http.StatusOK, ListResponse[subscriptionSummary]{
		Data: summaries,
		Meta: unpagedListMetadata(len(summaries)),
	})
}

// TestPush sends a test notification to push-enabled subscribers.
// Route middleware protects this endpoint with unsafe-admin access checks and
// rate limiting; see RegisterRoutes for policy configuration.
func (h *PushHandler) TestPush(c *echo.Context) error {
	payload := &notifications.PushPayload{
		Title:    "Test Notification",
		Body:     "Web push is working!",
		Category: "info",
	}

	if err := h.svc.SendNotification(c.Request().Context(), payload); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{
		Data: StatusPayload{Status: "sent"},
	})
}
