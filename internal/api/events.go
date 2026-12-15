package api

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// eventsKeepAliveInterval is the cadence at which idle SSE connections
// receive a comment frame to defeat reverse-proxy idle timeouts. Matches
// the cadence used by the legacy notifications stream.
const eventsKeepAliveInterval = 30 * time.Second

// eventsSubscriberBuffer is the per-subscriber channel capacity used when
// opening an [eventbus.Bus] subscription. Drops past the buffer are
// counted in [eventbus.Bus.Stats] so the operator can correlate slow
// browsers with missing UI updates.
const eventsSubscriberBuffer = 64

// EventsHandler streams generic [eventbus.Event] frames over Server-Sent
// Events. Subscribers may filter by topic via the `topics` query parameter
// (comma-separated, validated against [eventbus.KnownTopics]); an empty
// or absent value subscribes to every topic.
type EventsHandler struct {
	identity      *services.IdentityService
	bus           *eventbus.Bus
	notifications *services.NotificationService
}

// NewEventsHandler builds an [EventsHandler] backed by bus. Panics if bus
// is nil so the wiring bug surfaces at boot rather than at first request.
func NewEventsHandler(bus *eventbus.Bus, notificationSvc ...*services.NotificationService) *EventsHandler {
	requireNonNilDependency("NewEventsHandler", "eventbus.Bus", bus)
	var notifications *services.NotificationService
	if len(notificationSvc) > 0 {
		notifications = notificationSvc[0]
	}
	return &EventsHandler{bus: bus, notifications: notifications}
}

// Stream serves the SSE connection for /api/events. The handler:
//
//  1. Parses and validates `?topics=` against [eventbus.KnownTopics];
//     unknown topics produce a 400 with the offending value.
//  2. Opens an [eventbus.Bus] subscription with a 64-element buffer and
//     guarantees teardown via defer cancel().
//  3. Emits SSE frames using [eventbus.WriteSSE] and a periodic
//     [eventbus.KeepAliveLine] every 30 seconds.
//  4. Exits cleanly when the request context is cancelled (client
//     disconnect or server shutdown).
//
// The response writer is flushed after every frame; if the underlying
// writer does not implement [http.Flusher] the handler returns 500 so
// the misconfiguration is loud rather than silent.
func (h *EventsHandler) Stream(c *echo.Context) error {
	topics, err := parseEventsTopics(c.QueryParam("topics"))
	if err != nil {
		return handleError(c, err)
	}

	var verifier string
	if h.identity != nil {
		verifier, err = models.HashSessionToken(bearerToken(c))
		if err != nil {
			return handleError(c, services.ErrUnauthenticated)
		}
	}

	flusher, ok := streamFlusher(c)
	if !ok {
		return echo.NewHTTPError(http.StatusInternalServerError, "streaming not supported")
	}

	headers := c.Response().Header()
	headers.Set("Content-Type", "text/event-stream")
	headers.Set("Cache-Control", "no-cache")
	headers.Set("Connection", "keep-alive")
	headers.Set("X-Accel-Buffering", "no")

	_, ch, cancel := h.bus.Subscribe(topics, eventsSubscriberBuffer)
	defer cancel()

	// Initial keepalive flushes the headers and opens the SSE wire so
	// browsers begin receiving frames before the first published event.
	if err := eventbus.WriteKeepAlive(c.Response(), flusher); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("events stream: initial keepalive write failed: %v", err))
		return nil
	}

	ticker := time.NewTicker(eventsKeepAliveInterval)
	defer ticker.Stop()

	ctx := c.Request().Context()
	for {
		select {
		case <-ctx.Done():
			return nil
		case evt, ok := <-ch:
			if !ok || !h.revalidateStreamSession(c, verifier) {
				return nil
			}
			if !h.eventVisibleToPrincipal(c, evt) {
				continue
			}
			if principal, ok := AuthenticatedPrincipal(c); ok && !principal.InstanceAdmin &&
				(evt.Topic != eventbus.TopicNotifications || evt.Resource == nil) {
				evt = invalidationOnlyEvent(evt)
			}
			if err := writeEventSSESafe(c, flusher, evt); err != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("events stream: write failed for topic %q seq=%d: %v", evt.Topic, evt.Sequence, err))
				return nil
			}
		case <-ticker.C:
			if !h.revalidateStreamSession(c, verifier) {
				return nil
			}
			if err := eventbus.WriteKeepAlive(c.Response(), flusher); err != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("events stream: keepalive write failed: %v", err))
				return nil
			}
		}
	}
}

func (h *EventsHandler) revalidateStreamSession(c *echo.Context, verifier string) bool {
	if h.identity == nil {
		return true
	}
	previous, ok := AuthenticatedPrincipal(c)
	if !ok {
		return false
	}
	ctx := c.Request().Context()
	current, err := h.identity.RevalidateSession(ctx, previous, verifier)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, services.ErrUnauthenticated) {
			c.Logger().WarnContext(ctx, fmt.Sprintf("events stream authorization check failed: %v", err))
		}
		return false
	}
	return current.User.ID == previous.User.ID &&
		current.InstanceAdmin == previous.InstanceAdmin &&
		maps.Equal(current.LibraryRoles, previous.LibraryRoles)
}

func invalidationOnlyEvent(evt eventbus.Event) eventbus.Event {
	evt.Resource = nil
	evt.Payload = nil
	// Only the root query keys are needed for permission-checked refetches.
	// Copy the slice so the event shared by other subscribers stays intact.
	roots := make([][]string, 0, len(evt.Invalidate))
	seen := make(map[string]struct{}, len(evt.Invalidate))
	for _, key := range evt.Invalidate {
		if len(key) == 0 {
			continue
		}
		if _, duplicate := seen[key[0]]; !duplicate {
			seen[key[0]] = struct{}{}
			roots = append(roots, key[:1:1])
		}
	}
	evt.Invalidate = roots
	return evt
}

func (h *EventsHandler) eventVisibleToPrincipal(c *echo.Context, evt eventbus.Event) bool {
	if evt.Topic != eventbus.TopicNotifications {
		return true
	}
	if evt.Resource == nil {
		return true
	}
	if h.notifications == nil {
		return false
	}
	principal, ok := AuthenticatedPrincipal(c)
	if !ok || principal.User.ID <= 0 {
		return false
	}
	id, ok := notificationEventResourceID(evt)
	if !ok {
		return false
	}
	visible, err := h.notifications.EventVisibleToUser(c.Request().Context(), principal.User.ID, id)
	if err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"events stream: notification visibility check failed notification_id=%d user_id=%d topic=%q action=%q seq=%d err=%v",
			id,
			principal.User.ID,
			evt.Topic,
			evt.Action,
			evt.Sequence,
			err,
		))
		return false
	}
	return visible
}

func notificationEventResourceID(evt eventbus.Event) (int64, bool) {
	if evt.Resource == nil || evt.Resource.Type != "notification" {
		return 0, false
	}
	id, err := strconv.ParseInt(evt.Resource.ID, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// writeEventSSESafe wraps [eventbus.WriteSSE] in panic recovery so a
// malformed [eventbus.Event] payload (e.g. a producer that smuggled an
// un-serializable value via a custom Option) cannot crash the handler.
// Project rule 11 requires panic recovery in any code path spawned from a
// handler; the WriteSSE call sits on the request goroutine's hot path and
// is treated as such.
func writeEventSSESafe(c *echo.Context, flusher http.Flusher, evt eventbus.Event) (err error) {
	defer func() {
		if r := recover(); r != nil {
			c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("events stream: panic during SSE write topic=%q seq=%d recovered=%v stack=%q",
				evt.Topic, evt.Sequence, r, string(debug.Stack())))
			err = http.ErrAbortHandler
		}
	}()
	return eventbus.WriteSSE(c.Response(), flusher, evt)
}

// parseEventsTopics validates the comma-separated `topics` query value
// against [eventbus.KnownTopics]. An empty input returns nil so the bus
// subscription receives every topic. Unknown topics yield a structured
// [services.ValidationError] surfaced by [handleError] as 400.
func parseEventsTopics(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		topic := strings.TrimSpace(p)
		if topic == "" {
			continue
		}
		if !eventbus.IsKnownTopic(topic) {
			return nil, &services.ValidationError{
				Field:   "topics",
				Message: "contains an unknown topic",
				// Detail names the offending topic for operator-side logs
				// without echoing every entry the caller submitted.
				Detail: "unknown topic " + quote(topic),
			}
		}
		if _, dup := seen[topic]; dup {
			continue
		}
		seen[topic] = struct{}{}
		out = append(out, topic)
	}
	return out, nil
}

// quote wraps s in double-quotes for inclusion in a ValidationError.Detail
// without depending on fmt. Keeps the operator-facing message terse and
// match-friendly for log parsers.
func quote(s string) string {
	return "\"" + s + "\""
}
