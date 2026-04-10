package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// NotificationHandler handles HTTP requests for notification resources.
type NotificationHandler struct {
	svc *services.NotificationService
}

// NewNotificationHandler returns a NotificationHandler backed by the given service.
func NewNotificationHandler(svc *services.NotificationService) *NotificationHandler {
	requireNonNilDependency("NewNotificationHandler", "NotificationService", svc)
	return &NotificationHandler{svc: svc}
}

// List returns a paginated list of notifications with optional unread filter.
func (h *NotificationHandler) List(c echo.Context) error {
	limit, offset := parsePagination(c)
	unreadOnly := c.QueryParam("unread") == "true"

	notifications, total, err := h.svc.List(c.Request().Context(), limit, offset, unreadOnly)
	if err != nil {
		return handleError(c, err)
	}
	if notifications == nil {
		notifications = []models.Notification{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Notification]{
		Data: notifications,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetByID returns a single notification by ID.
func (h *NotificationHandler) GetByID(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	notification, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Notification]{Data: *notification})
}

// Stream handles the SSE endpoint for real-time notification delivery.
func (h *NotificationHandler) Stream(c echo.Context) error {
	c.Response().Header().Set("Content-Type", "text/event-stream")
	c.Response().Header().Set("Cache-Control", "no-cache")
	c.Response().Header().Set("Connection", "keep-alive")
	c.Response().Header().Set("X-Accel-Buffering", "no")

	clientID, ch := h.svc.Subscribe()
	defer h.svc.Unsubscribe(clientID)

	ctx := c.Request().Context()
	flusher, ok := c.Response().Writer.(http.Flusher)
	if !ok {
		return echo.NewHTTPError(http.StatusInternalServerError, "streaming not supported")
	}

	writeSSE := func(msg string) error {
		if _, err := fmt.Fprint(c.Response(), msg); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	// Send initial keepalive.
	if err := writeSSE(": keepalive\n\n"); err != nil {
		c.Logger().Warnf("notifications stream: initial keepalive write failed: %v", err)
		return nil
	}

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case notification, ok := <-ch:
			if !ok {
				return nil
			}
			data, err := json.Marshal(notification)
			if err != nil {
				c.Logger().Errorf("notifications stream: marshal notification %d failed: %v", notification.ID, err)
				continue
			}
			if err := writeSSE(fmt.Sprintf("event: notification\ndata: %s\n\n", data)); err != nil {
				c.Logger().Warnf("notifications stream: event write failed for notification %d: %v", notification.ID, err)
				return nil
			}
		case <-ticker.C:
			if err := writeSSE(": keepalive\n\n"); err != nil {
				c.Logger().Warnf("notifications stream: keepalive write failed: %v", err)
				return nil
			}
		}
	}
}

// MarkAsRead marks a single notification as read.
func (h *NotificationHandler) MarkAsRead(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.MarkAsRead(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// MarkAllAsRead marks all unread notifications as read.
func (h *NotificationHandler) MarkAllAsRead(c echo.Context) error {
	if err := h.svc.MarkAllAsRead(c.Request().Context()); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// Delete removes a notification by ID.
func (h *NotificationHandler) Delete(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// UnreadCount returns the count of unread notifications.
func (h *NotificationHandler) UnreadCount(c echo.Context) error {
	count, err := h.svc.UnreadCount(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[CountPayload]{
		Data: CountPayload{Count: count},
	})
}
