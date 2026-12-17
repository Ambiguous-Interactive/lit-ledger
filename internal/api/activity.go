package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// activityKeepAliveInterval is the cadence at which idle SSE connections
// receive a comment frame to defeat reverse-proxy idle timeouts. Mirrors
// the cadence used by /api/events and /api/notifications/stream.
const activityKeepAliveInterval = 30 * time.Second

// ActivityHandler exposes the in-flight job aggregator over HTTP. The
// snapshot endpoint (/api/activity) returns the union of every active
// job; the stream endpoint (/api/activity/stream) bridges the
// underlying eventbus subscription into pre-shaped ActivityEntry frames
// so the frontend does not have to join the raw event stream itself.
type ActivityHandler struct {
	svc *services.ActivityService
}

// NewActivityHandler builds an ActivityHandler. Panics on a nil service
// so the wiring bug surfaces at boot rather than at first request.
func NewActivityHandler(svc *services.ActivityService) *ActivityHandler {
	requireNonNilDependency("NewActivityHandler", "ActivityService", svc)
	return &ActivityHandler{svc: svc}
}

// List handles GET /api/activity. Returns a [ListResponse] of every
// currently-active job. The endpoint does not paginate — the activity
// set is bounded by the number of running jobs (handful at most), so
// callers receive the full slice in one round trip.
func (h *ActivityHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	entries, err := h.svc.List(c.Request().Context(), principal)
	if err != nil {
		return handleError(c, err)
	}
	if entries == nil {
		entries = []services.ActivityEntry{}
	}
	return c.JSON(http.StatusOK, ListResponse[services.ActivityEntry]{
		Data: entries,
		Meta: unpagedListMetadata(len(entries)),
	})
}

// Stream handles GET /api/activity/stream. Mirror of /api/events but
// pre-shaped: every SSE frame is one [services.ActivityEntry] so the
// frontend does not have to merge the raw event stream against the
// snapshot endpoint. Each frame is emitted with `event: activity`.
//
// The handler emits an initial snapshot of every active job so a fresh
// subscriber sees current state without a follow-up GET, then streams
// updates as the underlying bus publishes them. A 30s keepalive comment
// defeats reverse-proxy idle timeouts.
func (h *ActivityHandler) Stream(c *echo.Context) error {
	// Resolve the principal BEFORE any SSE header/body is written so an
	// unauthenticated caller receives a clean JSON 401 rather than a
	// half-opened event stream. The principal also scopes every frame the
	// stream emits to what this caller may see (see ActivityService.Subscribe).
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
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

	ctx := c.Request().Context()
	ch, cancel, err := h.svc.Subscribe(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}
	defer cancel()

	// Initial keepalive flushes the headers + opens the wire.
	if _, werr := c.Response().Write([]byte(": keepalive\n\n")); werr != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("activity stream: initial keepalive write failed: %v", werr))
		return nil
	}
	flusher.Flush()

	// Emit a snapshot frame (event: snapshot) so the consumer can
	// initialize without a follow-up GET. The snapshot is best-effort:
	// a fetch error is logged and the stream proceeds with bus updates
	// only.
	if entries, lerr := h.svc.List(ctx, principal); lerr == nil {
		for _, entry := range entries {
			if werr := writeActivityFrameSafe(c, flusher, "activity", entry); werr != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("activity stream: snapshot write failed: %v", werr))
				return nil
			}
		}
	} else {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("activity stream: snapshot fetch failed: %v", lerr))
	}

	ticker := time.NewTicker(activityKeepAliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case entry, ok := <-ch:
			if !ok {
				return nil
			}
			if werr := writeActivityFrameSafe(c, flusher, "activity", entry); werr != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("activity stream: write failed: %v", werr))
				return nil
			}
		case <-ticker.C:
			if _, werr := c.Response().Write([]byte(": keepalive\n\n")); werr != nil {
				c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("activity stream: keepalive write failed: %v", werr))
				return nil
			}
			flusher.Flush()
		}
	}
}

// writeActivityFrameSafe serializes one [services.ActivityEntry] in SSE
// wire format with panic recovery so a malformed payload cannot crash
// the request goroutine (rule 11).
func writeActivityFrameSafe(c *echo.Context, flusher http.Flusher, event string, entry services.ActivityEntry) (err error) {
	defer func() {
		if r := recover(); r != nil {
			c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("activity stream: panic during SSE write recovered=%v stack=%q", r, string(debug.Stack())))
			err = http.ErrAbortHandler
		}
	}()
	data, mErr := json.Marshal(entry)
	if mErr != nil {
		return mErr
	}
	w := c.Response()
	id := strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err = fmt.Fprintf(w, "event: %s\nid: %s\ndata: %s\n\n", event, id, data); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
