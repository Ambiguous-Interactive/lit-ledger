// Package observability — activity_slog_handler.go wraps an inner
// slog.Handler so every log record emitted under an activity-tagged
// context automatically carries the canonical activity correlation
// attributes ([ActivityAttrKind] + [ActivityAttrID]).
//
// The shim is wired between [Init]'s otelslog bridge handler and the
// outer level-gate handler. Activity context is read via
// [ActivityFromContext], which lives in this same package — there is
// no injection point or registry. The producer-side helper
// `services.WithActivity` is a thin re-export of
// [observability.WithActivity] preserved so producer call sites can
// keep their historical `services.WithActivity(...)` shape without
// importing observability directly. Either entry point produces the
// same ctx key, and Handle reads that key here without any cross-
// package wiring. Records emitted without an activity ref pass
// through unchanged — the shim is a no-op overlay.
package observability

import (
	"context"
	"log/slog"
)

// activityAttrHandler is a transparent slog.Handler decorator that
// stamps the canonical activity-correlation attribute pair onto every
// record whose ctx carries an activity ref. All other slog.Handler
// methods delegate to inner verbatim.
type activityAttrHandler struct {
	inner slog.Handler
}

// newActivityAttrHandler wraps inner so records emitted under an
// activity-tagged ctx pick up the [ActivityAttrKind] +
// [ActivityAttrID] attributes automatically. inner MUST be non-nil —
// the call site in [Init] holds the otelslog bridge.
func newActivityAttrHandler(inner slog.Handler) *activityAttrHandler {
	return &activityAttrHandler{inner: inner}
}

// Enabled delegates to the inner handler. The activity overlay never
// changes which records are admitted — only what attributes the
// admitted record carries.
func (h *activityAttrHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

// Handle stamps the canonical activity attributes onto record when ctx
// carries an activity ref, then forwards to the inner handler. When no
// activity is in ctx the record is passed through verbatim.
func (h *activityAttrHandler) Handle(ctx context.Context, record slog.Record) error {
	if ref, ok := ActivityFromContext(ctx); ok {
		record.AddAttrs(
			slog.String(ActivityAttrKind, ref.Kind),
			slog.String(ActivityAttrID, ref.ID),
		)
	}
	return h.inner.Handle(ctx, record)
}

// WithAttrs returns a new handler whose inner is the inner-with-attrs.
// The activity overlay is preserved on the returned handler so any
// subsequent record emitted via the derived logger still picks up the
// activity correlation attributes.
func (h *activityAttrHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &activityAttrHandler{inner: h.inner.WithAttrs(attrs)}
}

// WithGroup returns a new handler whose inner is the inner-with-group.
// Same overlay-preservation rationale as [activityAttrHandler.WithAttrs].
func (h *activityAttrHandler) WithGroup(name string) slog.Handler {
	return &activityAttrHandler{inner: h.inner.WithGroup(name)}
}
