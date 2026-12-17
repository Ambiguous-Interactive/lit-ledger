package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/notifications"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// SNSHandler handles HTTP requests for mobile push device registration via AWS SNS.
type SNSHandler struct {
	svc *notifications.SNSService
}

// NewSNSHandler returns an SNSHandler backed by the given SNSService.
func NewSNSHandler(svc *notifications.SNSService) *SNSHandler {
	requireNonNilDependency("NewSNSHandler", "SNSService", svc)
	return &SNSHandler{svc: svc}
}

// RegisterDevice registers a mobile device for push notifications.
func (h *SNSHandler) RegisterDevice(c *echo.Context) error {
	var req struct {
		DeviceToken string `json:"deviceToken"`
		Platform    string `json:"platform"`
		DeviceName  string `json:"deviceName"`
	}
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	if req.DeviceToken == "" {
		return handleError(c, &services.ValidationError{Field: "deviceToken", Message: "is required"})
	}
	if len(req.DeviceToken) > maxDeviceTokenBytes {
		return handleError(c, &services.ValidationError{Field: "deviceToken", Message: "exceeds maximum length"})
	}
	if req.Platform != "android" && req.Platform != "ios" {
		return handleError(c, &services.ValidationError{Field: "platform", Message: "must be android or ios"})
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	reg := &models.DeviceRegistration{
		DeviceToken: req.DeviceToken,
		Platform:    req.Platform,
		DeviceName:  req.DeviceName,
	}

	id, err := h.svc.RegisterDevice(c.Request().Context(), reg, principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[IDPayload]{
		Data: IDPayload{ID: id},
	})
}

// deviceSummary is a redacted view of a device registration that excludes SNS ARNs.
type deviceSummary struct {
	ID          int64           `json:"id"`
	DeviceToken string          `json:"deviceToken"`
	Platform    string          `json:"platform"`
	DeviceName  string          `json:"deviceName,omitempty"`
	CreatedAt   models.UnixTime `json:"createdAt"`
	UpdatedAt   models.UnixTime `json:"updatedAt"`
}

// ListDevices returns the caller's own registered devices with SNS ARNs redacted.
func (h *SNSHandler) ListDevices(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	devices, err := h.svc.ListDevicesForUser(c.Request().Context(), principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}

	summaries := make([]deviceSummary, len(devices))
	for i, d := range devices {
		summaries[i] = deviceSummary{
			ID:          d.ID,
			DeviceToken: maskDeviceToken(d.DeviceToken),
			Platform:    d.Platform,
			DeviceName:  d.DeviceName,
			CreatedAt:   d.CreatedAt,
			UpdatedAt:   d.UpdatedAt,
		}
	}
	return c.JSON(http.StatusOK, ListResponse[deviceSummary]{
		Data: summaries,
		Meta: unpagedListMetadata(len(summaries)),
	})
}

// maskDeviceToken returns a redacted device token.
//
// Tokens longer than 4 characters keep only the last 4. Shorter tokens are
// fully redacted as "...****".
func maskDeviceToken(token string) string {
	if len(token) <= 4 {
		return "...****"
	}
	return "..." + token[len(token)-4:]
}

// DeleteDevice removes one of the caller's own device registrations by ID.
// Another user's device id resolves to ErrNotFound (404) so devices are never
// deletable across users.
func (h *SNSHandler) DeleteDevice(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteDeviceForUser(c.Request().Context(), id, principal.User.ID); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// TestPush sends a test push notification to push-enabled registered devices.
// Route middleware protects this endpoint with unsafe-admin access checks and
// rate limiting; see RegisterRoutes for policy configuration.
func (h *SNSHandler) TestPush(c *echo.Context) error {
	payload := &notifications.SNSPushPayload{
		Title:    "Test Notification",
		Body:     "Mobile push is working!",
		Category: "info",
	}

	if err := h.svc.SendNotification(c.Request().Context(), payload); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{
		Data: StatusPayload{Status: "sent"},
	})
}
