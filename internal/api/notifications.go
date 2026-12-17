package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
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
func (h *NotificationHandler) List(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	unreadOnly := c.QueryParam("unread") == "true"

	notifications, total, err := h.svc.ListForPrincipal(c.Request().Context(), principal, limit, offset, unreadOnly)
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
func (h *NotificationHandler) GetByID(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	notification, err := h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Notification]{Data: *notification})
}

// Stream handles the SSE endpoint for real-time notification delivery.
//
// The visibility scope is computed once at connect from the authenticated
// principal: instance admins receive every notification; other principals
// receive only notifications scoped to a library they are an active member of.
// SYSTEM (NULL library) notifications are delivered only to instance admins.
// Keepalive frames are always sent regardless of scope.
func (h *NotificationHandler) Stream(c *echo.Context) error {
	// The route is classified `authenticated`, so routeAuthenticationMiddleware
	// has already authenticated it before this handler runs; read the principal
	// it attached and fail closed defensively if it is somehow absent.
	principal, ok := AuthenticatedPrincipal(c)
	if !ok {
		return handleError(c, services.ErrUnauthenticated)
	}

	ctx := c.Request().Context()
	visibilitySet, unrestricted, err := h.svc.StreamVisibilityForPrincipal(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}

	c.Response().Header().Set("Content-Type", "text/event-stream")
	c.Response().Header().Set("Cache-Control", "no-cache")
	c.Response().Header().Set("Connection", "keep-alive")
	c.Response().Header().Set("X-Accel-Buffering", "no")

	clientID, ch := h.svc.Subscribe()
	defer h.svc.Unsubscribe(clientID)

	flusher, ok := streamFlusher(c)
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
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("notifications stream: initial keepalive write failed: %v", err))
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
			if !h.svc.NotificationVisibleToStreamScope(notification, visibilitySet, unrestricted) {
				continue
			}
			data, err := json.Marshal(notification)
			if err != nil {
				c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("notifications stream: marshal notification %d failed: %v", notification.ID, err))
				continue
			}
			if err := writeSSE(fmt.Sprintf("event: notification\ndata: %s\n\n", data)); err != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("notifications stream: event write failed for notification %d: %v", notification.ID, err))
				return nil
			}
		case <-ticker.C:
			if err := writeSSE(": keepalive\n\n"); err != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("notifications stream: keepalive write failed: %v", err))
				return nil
			}
		}
	}
}

// MarkAsRead marks a single notification as read.
func (h *NotificationHandler) MarkAsRead(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.MarkAsReadForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// MarkAllAsRead marks all unread notifications as read.
func (h *NotificationHandler) MarkAllAsRead(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.MarkAllAsReadForPrincipal(c.Request().Context(), principal); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// Delete hides a notification by ID for the authenticated caller.
func (h *NotificationHandler) Delete(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// UnreadCount returns the count of unread notifications.
func (h *NotificationHandler) UnreadCount(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	count, err := h.svc.UnreadCountForPrincipal(c.Request().Context(), principal)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[CountPayload]{
		Data: CountPayload{Count: count},
	})
}
