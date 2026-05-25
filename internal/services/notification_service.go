package services

import (
	"context"
	"encoding/json"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/notifications"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// validCategories lists the allowed notification category values.
var validCategories = map[string]bool{
	"book_saved":           true,
	"import_complete":      true,
	"loan_overdue":         true,
	"loan_returned":        true,
	"backup_complete":      true,
	"backup_failed":        true,
	"calibre_sync":         true,
	"recommendation_ready": true,
	"ebook_ingested":       true,
}

// validNotificationTypes lists the allowed notification type values.
var validNotificationTypes = map[string]bool{
	"success": true,
	"error":   true,
	"warning": true,
	"info":    true,
}

// NotificationService manages notifications and SSE client subscriptions.
type NotificationService struct {
	repo         *db.NotificationRepository
	webPush      *notifications.WebPushService
	snsPush      *notifications.SNSService
	mu           sync.RWMutex
	clients      map[int64]chan *models.Notification
	nextClientID atomic.Int64
	// bus is optional; when non-nil, broadcast also publishes a generic
	// event on [eventbus.TopicNotifications] so the universal /api/events
	// SSE endpoint and the realtime invalidation hooks pick the change up
	// without bespoke wiring on each consumer page.
	bus    *eventbus.Bus
	logger *slog.Logger
}

// NotificationServiceOption is retained as a type alias of the shared
// [Option] for source compatibility with callers that still reference
// the original notification-specific type. New code SHOULD use [Option]
// directly so the same option slice can be threaded through every
// service constructor.
type NotificationServiceOption = Option

// setBus implements the package-private busSetter interface so the
// shared [WithBus] option can wire an [eventbus.Bus] into the service
// at construction time.
func (s *NotificationService) setBus(bus *eventbus.Bus) {
	s.bus = bus
}

// setLogger implements the package-private loggerSetter interface so
// the shared [WithLogger] option can wire a [*slog.Logger] into the
// service at construction time. The default is a no-op logger so call
// sites can rely on a non-nil receiver without nil checks.
func (s *NotificationService) setLogger(logger *slog.Logger) {
	s.logger = logger
}

// NewNotificationService returns a NotificationService backed by the given repository.
// The optional webPush and snsPush parameters, when non-nil, cause newly created
// notifications to also be delivered via Web Push and AWS SNS respectively.
func NewNotificationService(repo *db.NotificationRepository, webPush *notifications.WebPushService, snsPush *notifications.SNSService, opts ...Option) *NotificationService {
	svc := &NotificationService{
		repo:    repo,
		webPush: webPush,
		snsPush: snsPush,
		clients: make(map[int64]chan *models.Notification),
		logger:  discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// Create validates and persists a notification, then broadcasts it to all SSE clients.
func (s *NotificationService) Create(ctx context.Context, notification *models.Notification) (int64, error) {
	if notification.Title == "" {
		return 0, &ValidationError{Field: "title", Message: "is required"}
	}
	if !validNotificationTypes[notification.Type] {
		return 0, &ValidationError{Field: "type", Message: "must be one of: success, error, warning, info"}
	}
	if !validCategories[notification.Category] {
		return 0, &ValidationError{Field: "category", Message: "must be a valid notification category"}
	}

	id, err := s.repo.Create(ctx, notification)
	if err != nil {
		return 0, err
	}

	s.broadcast(notification)

	if s.webPush != nil {
		runAsyncNotificationSend(s.logger, "web push", func() error {
			return s.webPush.SendNotificationFromModel(context.Background(), notification)
		})
	}

	if s.snsPush != nil {
		runAsyncNotificationSend(s.logger, "sns push", func() error {
			return s.snsPush.SendNotificationFromModel(context.Background(), notification)
		})
	}

	return id, nil
}

// GetByID retrieves a notification by its ID, computing the IsRead flag for the
// given user.
func (s *NotificationService) GetByID(ctx context.Context, userID, id int64) (*models.Notification, error) {
	return s.repo.GetByID(ctx, userID, id)
}

// List returns paginated notifications for the given user, optionally filtered
// to unread only. The unread flag is computed per user.
func (s *NotificationService) List(ctx context.Context, userID int64, limit, offset int, unreadOnly bool) ([]models.Notification, int, error) {
	return s.repo.List(ctx, userID, limit, offset, unreadOnly)
}

// UnreadCount returns the number of notifications the given user has not read.
func (s *NotificationService) UnreadCount(ctx context.Context, userID int64) (int, error) {
	return s.repo.UnreadCount(ctx, userID)
}

// MarkAsRead marks a single notification as read for the given user.
func (s *NotificationService) MarkAsRead(ctx context.Context, userID, id int64) error {
	if err := s.repo.MarkAsRead(ctx, userID, id); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionUpdated, &id, nil)
	return nil
}

// MarkAllAsRead marks all of the given user's unread notifications as read.
func (s *NotificationService) MarkAllAsRead(ctx context.Context, userID int64) error {
	if err := s.repo.MarkAllAsRead(ctx, userID); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionUpdated, nil, nil)
	return nil
}

// Delete hides a notification from the given user's notification views.
func (s *NotificationService) Delete(ctx context.Context, userID, id int64) error {
	if err := s.repo.HideForUser(ctx, userID, id); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionDeleted, &id, nil)
	return nil
}

// DeleteOlderThan removes notifications created before the given time.
func (s *NotificationService) DeleteOlderThan(ctx context.Context, before models.UnixTime) (int64, error) {
	count, err := s.repo.DeleteOlderThan(ctx, before)
	if err != nil {
		return 0, err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionDeleted, nil, &count)
	return count, nil
}

// publishNotificationLifecycle emits a [eventbus.TopicNotifications]
// event for non-Create lifecycle transitions (MarkAsRead, MarkAllAsRead,
// Delete, DeleteOlderThan). When id is non-nil the event carries a
// resource pointer; when count is non-nil the payload includes a
// `{count: n}` summary so consumers can surface how many rows were
// affected by a bulk operation.
//
// This event is deliberately GLOBAL even though read state is now per-user:
// it carries no per-user payload, only invalidation hints. Every connected
// client refetches its OWN per-user state (List / UnreadCount, both scoped by
// the caller's user id) in response. That is slightly chatty — a user marking
// a notification read nudges other users' clients to refetch — but always
// correct, never leaks another user's state, and keeps the fan-out path
// unchanged from the global era.
func (s *NotificationService) publishNotificationLifecycle(ctx context.Context, action string, id *int64, count *int64) {
	if s.bus == nil {
		return
	}
	opts := []eventbus.Option{
		eventbus.WithInvalidate(
			[]string{"notifications"},
			[]string{"notifications", "unread-count"},
			[]string{"notifications", "list"},
		),
	}
	if id != nil {
		opts = append(opts, eventbus.WithResource("notification", strconv.FormatInt(*id, 10)))
	}
	if count != nil {
		opts = append(opts, eventbus.WithPayload(map[string]any{"count": *count}))
	}
	evt := eventbus.MustNewEvent(eventbus.TopicNotifications, action, opts...)
	s.bus.Publish(ctx, evt)
}

// Subscribe registers a new SSE client and returns its ID and a read-only
// channel that will receive notifications.
func (s *NotificationService) Subscribe() (int64, <-chan *models.Notification) {
	clientID := s.nextClientID.Add(1)
	ch := make(chan *models.Notification, 64)

	s.mu.Lock()
	s.clients[clientID] = ch
	s.mu.Unlock()

	return clientID, ch
}

// Unsubscribe removes an SSE client and closes its channel.
func (s *NotificationService) Unsubscribe(clientID int64) {
	s.mu.Lock()
	if ch, ok := s.clients[clientID]; ok {
		delete(s.clients, clientID)
		close(ch)
	}
	s.mu.Unlock()
}

// broadcast sends a notification to all connected SSE clients. Slow clients
// that cannot receive immediately are skipped to prevent blocking.
//
// When the service has been wired with [WithBus], broadcast ALSO publishes
// a generic event on [eventbus.TopicNotifications] so the universal SSE
// endpoint and realtime-invalidation hooks observe the change. The legacy
// in-process subscriber channels keep working unchanged so
// /api/notifications/stream continues to function.
func (s *NotificationService) broadcast(notification *models.Notification) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ch := range s.clients {
		select {
		case ch <- notification:
		default:
			// Skip slow clients to avoid blocking.
		}
	}

	if s.bus != nil {
		s.publishToBus(notification)
	}
}

// publishToBus emits a small notification-summary event so external
// consumers (the universal /api/events stream, ring-buffer dashboard, and
// query-cache invalidator) can react without depending on the legacy
// per-service SSE plumbing. The payload is intentionally slim — id, kind —
// so unbounded-size notification bodies do not bloat every fan-out frame.
// Read state is deliberately omitted: it is per-user (tracked in
// notification_read_state), not a property of the broadcast row, so it cannot
// be represented in a single global fan-out frame. Consumers refetch their own
// per-user state via the [eventbus.WithInvalidate] hints below.
func (s *NotificationService) publishToBus(notification *models.Notification) {
	if notification == nil {
		return
	}
	payload := struct {
		ID       int64  `json:"id"`
		Type     string `json:"type"`
		Category string `json:"category"`
	}{
		ID:       notification.ID,
		Type:     notification.Type,
		Category: notification.Category,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		s.logger.Error("notification_service: marshal bus payload",
			slog.Int64("id", notification.ID),
			slog.Any("err", err),
		)
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicNotifications,
		eventbus.ActionCreated,
		eventbus.WithResource("notification", strconv.FormatInt(notification.ID, 10)),
		eventbus.WithInvalidate(
			[]string{"notifications"},
			[]string{"notifications", "unread-count"},
		),
		eventbus.WithPayload(json.RawMessage(raw)),
	)
	s.bus.Publish(context.Background(), evt)
}

func runAsyncNotificationSend(logger *slog.Logger, channel string, send func() error) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				logger.Error("notification channel panic recovered",
					slog.String("channel", channel),
					slog.Any("panic", r),
					slog.String("stack", string(stack)),
				)
			}
		}()

		if err := send(); err != nil {
			logger.Error("notification channel send error",
				slog.String("channel", channel),
				slog.Any("err", err),
			)
		}
	}()
}
