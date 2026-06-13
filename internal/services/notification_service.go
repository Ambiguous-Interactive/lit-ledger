package services

import (
	"context"
	"encoding/json"
	"fmt"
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
	repo           *db.NotificationRepository
	membershipRepo *db.LibraryMembershipRepository
	webPush        *notifications.WebPushService
	snsPush        *notifications.SNSService
	mu             sync.RWMutex
	clients        map[int64]chan *models.Notification
	nextClientID   atomic.Int64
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

// NewNotificationService returns a NotificationService backed by the given
// repository. membershipRepo is REQUIRED: it backs the Stream visibility set so
// SSE delivery can be membership-filtered. The optional webPush and snsPush
// parameters, when non-nil, cause newly created notifications to also be
// delivered via Web Push and AWS SNS respectively.
func NewNotificationService(repo *db.NotificationRepository, membershipRepo *db.LibraryMembershipRepository, webPush *notifications.WebPushService, snsPush *notifications.SNSService, opts ...Option) *NotificationService {
	if repo == nil {
		panic("NewNotificationService: NotificationRepository must not be nil")
	}
	if membershipRepo == nil {
		panic("NewNotificationService: LibraryMembershipRepository must not be nil")
	}
	svc := &NotificationService{
		repo:           repo,
		membershipRepo: membershipRepo,
		webPush:        webPush,
		snsPush:        snsPush,
		clients:        make(map[int64]chan *models.Notification),
		logger:         discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// Create validates and persists a notification (now including its LibraryID:
// nil = SYSTEM/instance-admin-only, non-nil = scoped to that library's active
// members), then broadcasts it.
//
// HONEST NOTE on the fan-out for this slice — two of the fan-out paths are NOT
// library-filtered, so they DO cross library boundaries:
//
//   - /api/events bus frame: publishToBus emits {id,type,category} only (no
//     title/body), but EventsHandler.Stream does no per-user/library filtering,
//     so ANY authenticated /api/events subscriber learns the notification's
//     existence and its category — and category is itself semantic (e.g.
//     "loan_overdue", "backup_failed"), so this is a real, if narrow, leak of a
//     library-scoped/SYSTEM notification's existence + kind across libraries.
//   - Web Push (internal/notifications/webpush.go) and SNS
//     (internal/notifications/sns.go): these currently fan out the FULL
//     title+body to ALL devices across ALL users, with no per-recipient
//     audience filtering. Per-recipient scoping is deferred to a later slice.
//
// Both are acceptable ONLY because there is no production producer of Create yet
// (no creation site threads a library id through, so this whole path runs only
// in tests). The TestNoUnscopedNotificationProducerUntilFanoutFiltered source
// tripwire (internal/services/notification_producer_guard_contract_test.go)
// fails the build if any production .go file becomes a Create producer before
// these paths are made membership-aware, so the leak cannot be silently
// activated.
//
// The legacy in-process Stream channel, by contrast, IS membership-filtered at
// the delivery boundary (see Stream / notificationVisibleToStreamScope).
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

// GetByIDForPrincipal retrieves a notification by its ID, computing the IsRead
// flag for the principal. Instance admins see every notification; other users
// see only notifications scoped to a library they are an active member of (a
// SYSTEM/other-library notification behaves as ErrNotFound).
func (s *NotificationService) GetByIDForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.Notification, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, userID, unrestricted, id)
}

// ListForPrincipal returns paginated notifications visible to the principal,
// optionally filtered to unread only. The unread flag is computed per user and
// the result set is membership-scoped (instance admins see all notifications).
func (s *NotificationService) ListForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int, unreadOnly bool) ([]models.Notification, int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, userID, unrestricted, limit, offset, unreadOnly)
}

// UnreadCountForPrincipal returns the number of notifications visible to the
// principal that they have not read (instance admins count all notifications).
func (s *NotificationService) UnreadCountForPrincipal(ctx context.Context, principal *AuthPrincipal) (int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return 0, err
	}
	return s.repo.UnreadCount(ctx, userID, unrestricted)
}

// MarkAsReadForPrincipal marks a single visible notification as read for the
// principal. A notification the principal cannot see behaves as ErrNotFound.
func (s *NotificationService) MarkAsReadForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.repo.MarkAsRead(ctx, userID, unrestricted, id); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionUpdated, &id, nil)
	return nil
}

// MarkAllAsReadForPrincipal marks all of the principal's unread visible
// notifications as read (membership-scoped; instance admins mark all).
func (s *NotificationService) MarkAllAsReadForPrincipal(ctx context.Context, principal *AuthPrincipal) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.repo.MarkAllAsRead(ctx, userID, unrestricted); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionUpdated, nil, nil)
	return nil
}

// DeleteForPrincipal hides a visible notification from the principal's
// notification views. A notification the principal cannot see behaves as
// ErrNotFound.
func (s *NotificationService) DeleteForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.repo.HideForUser(ctx, userID, unrestricted, id); err != nil {
		return err
	}
	s.publishNotificationLifecycle(ctx, eventbus.ActionDeleted, &id, nil)
	return nil
}

// StreamVisibilityForPrincipal computes the notification visibility scope for an
// SSE stream connection. Instance admins are unrestricted (set is nil); other
// principals get a set of the library ids they are active members of, matching
// the role/revocation predicate used by bookVisibleToUserCondition (so SSE
// delivery agrees with the List/GetByID membership filter). It is evaluated once
// at connect; mid-connection membership changes are not reflected until the
// client reconnects, which is acceptable because every delivered frame also
// nudges a refetch of the membership-filtered List.
func (s *NotificationService) StreamVisibilityForPrincipal(ctx context.Context, principal *AuthPrincipal) (map[int64]struct{}, bool, error) {
	if principal == nil || principal.User.ID <= 0 {
		return nil, false, ErrUnauthenticated
	}
	if principal.InstanceAdmin {
		return nil, true, nil
	}
	memberships, err := s.membershipRepo.ListByUser(ctx, principal.User.ID)
	if err != nil {
		return nil, false, fmt.Errorf("loading notification stream visibility for user %d: %w", principal.User.ID, err)
	}
	set := make(map[int64]struct{}, len(memberships))
	for _, m := range memberships {
		if membershipGrantsStreamVisibility(m) {
			set[m.LibraryID] = struct{}{}
		}
	}
	return set, false, nil
}

// membershipGrantsStreamVisibility reports whether a single membership puts its
// library into the SSE stream visibility set. It mirrors
// bookVisibleToUserCondition: the membership must NOT be revoked (RevokedAt is
// nil) AND carry a visibility-granting role (library admin, contributor, or
// reader). The two conditions are deliberately ANDed and pinned independently —
// the RevokedAt guard must exclude a revoked membership even if a future schema
// change ever let a revoked row keep a visibility-granting role string (today
// the library_memberships CHECK constraint couples role='revoked' with a
// non-nil revoked_at, so this guard is belt-and-suspenders, but the predicate
// keeps it enforced in code regardless of the storage invariant).
func membershipGrantsStreamVisibility(m models.LibraryMembership) bool {
	if m.RevokedAt != nil {
		return false
	}
	switch m.Role {
	case models.InvitationRoleLibraryAdmin,
		models.InvitationRoleContributor,
		models.InvitationRoleReader:
		return true
	default:
		return false
	}
}

// NotificationVisibleToStreamScope reports whether a notification should be
// delivered to a stream with the given visibility scope (as returned by
// StreamVisibilityForPrincipal). unrestricted (instance admin) sees everything;
// a SYSTEM notification (nil LibraryID) is never visible to a non-admin;
// otherwise the notification's read-normalized library must be in the member
// set. This mirrors bookVisibleToUserCondition: a nil/NULL library never
// matches a non-admin's membership set, while legacy library_id=0 rows map to
// the shared default library.
func (s *NotificationService) NotificationVisibleToStreamScope(n *models.Notification, set map[int64]struct{}, unrestricted bool) bool {
	return notificationVisibleToStreamScope(n, set, unrestricted)
}

// notificationVisibleToStreamScope is the pure predicate behind
// NotificationVisibleToStreamScope, kept package-private for unit testing and
// reuse without a service receiver.
func notificationVisibleToStreamScope(n *models.Notification, set map[int64]struct{}, unrestricted bool) bool {
	if unrestricted {
		return true
	}
	if n == nil || n.LibraryID == nil {
		return false
	}
	libraryID := models.NormalizeLibraryIDForRead(*n.LibraryID)
	_, ok := set[libraryID]
	return ok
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
