// Package observability activity_slog_handler_test.go pins the
// activity-attribute slog handler shim's overlay contract: when ctx
// carries an activity ref, the canonical
// `lit_ledger.activity.{kind,id}` attribute pair lands on every emitted
// record; when no ref is in ctx, the inner handler sees the record
// verbatim.
package observability

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// activityCaptureHandler is a minimal slog.Handler that records every Handle
// call's record so tests can assert attribute composition.
type activityCaptureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *activityCaptureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *activityCaptureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}

func (h *activityCaptureHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *activityCaptureHandler) WithGroup(_ string) slog.Handler      { return h }

func (h *activityCaptureHandler) snapshot() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]slog.Record, len(h.records))
	copy(out, h.records)
	return out
}

// findAttr returns the value of the first attribute matching key on the
// record, or "" if absent. Tests assert the canonical activity
// attribute pair is present after the shim runs.
func findAttr(r slog.Record, key string) string {
	var got string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			got = a.Value.String()
			return false
		}
		return true
	})
	return got
}

// TestActivityAttrHandler_AddsAttrsWhenCtxHasActivity asserts the shim
// stamps both attribute keys when ctx carries an activity ref.
func TestActivityAttrHandler_AddsAttrsWhenCtxHasActivity(t *testing.T) {
	t.Parallel()

	inner := &activityCaptureHandler{}
	shim := newActivityAttrHandler(inner)

	ctx := WithActivity(context.Background(), "enrichment_job", "42")
	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "tagged log", 0)
	if err := shim.Handle(ctx, rec); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	captured := inner.snapshot()
	if len(captured) != 1 {
		t.Fatalf("captured len = %d, want 1", len(captured))
	}
	if got := findAttr(captured[0], ActivityAttrKind); got != "enrichment_job" {
		t.Fatalf("kind attr = %q, want %q", got, "enrichment_job")
	}
	if got := findAttr(captured[0], ActivityAttrID); got != "42" {
		t.Fatalf("id attr = %q, want %q", got, "42")
	}
}

// TestActivityAttrHandler_PassThroughWhenCtxHasNoActivity asserts the
// shim is a no-op overlay when ctx carries no activity ref.
func TestActivityAttrHandler_PassThroughWhenCtxHasNoActivity(t *testing.T) {
	t.Parallel()

	inner := &activityCaptureHandler{}
	shim := newActivityAttrHandler(inner)

	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "untagged log", 0)
	if err := shim.Handle(context.Background(), rec); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	captured := inner.snapshot()
	if len(captured) != 1 {
		t.Fatalf("captured len = %d, want 1", len(captured))
	}
	if got := findAttr(captured[0], ActivityAttrKind); got != "" {
		t.Fatalf("untagged record carries kind attr = %q, want empty", got)
	}
	if got := findAttr(captured[0], ActivityAttrID); got != "" {
		t.Fatalf("untagged record carries id attr = %q, want empty", got)
	}
}

// TestActivityAttrHandler_PartialRefIsNoOp asserts a half-formed
// activity ref (kind set, id empty — should be unreachable through
// [WithActivity] but defended against here) does not stamp partial
// attributes.
func TestActivityAttrHandler_PartialRefIsNoOp(t *testing.T) {
	t.Parallel()

	inner := &activityCaptureHandler{}
	shim := newActivityAttrHandler(inner)

	// WithActivity returns ctx unchanged when either field is empty,
	// so the shim Handle path never sees the partial ref.
	ctx := WithActivity(context.Background(), "enrichment_job", "")
	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "partial", 0)
	if err := shim.Handle(ctx, rec); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	captured := inner.snapshot()
	if got := findAttr(captured[0], ActivityAttrKind); got != "" {
		t.Fatalf("partial-ref record carries kind attr = %q, want empty", got)
	}
}

// TestActivityAttrHandler_WithAttrsPreservesOverlay asserts that a
// WithAttrs-derived handler still applies the activity overlay so a
// scoped logger (e.g. one used by a per-job worker) keeps the
// correlation tag on every emission.
func TestActivityAttrHandler_WithAttrsPreservesOverlay(t *testing.T) {
	t.Parallel()

	inner := &activityCaptureHandler{}
	shim := newActivityAttrHandler(inner)
	derived := shim.WithAttrs([]slog.Attr{slog.String("scope", "test")})

	ctx := WithActivity(context.Background(), "calibre_sync", "7")
	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "derived emission", 0)
	if err := derived.Handle(ctx, rec); err != nil {
		t.Fatalf("derived Handle: %v", err)
	}
	captured := inner.snapshot()
	if got := findAttr(captured[0], ActivityAttrKind); got != "calibre_sync" {
		t.Fatalf("derived handler dropped kind attr; got = %q", got)
	}
	if got := findAttr(captured[0], ActivityAttrID); got != "7" {
		t.Fatalf("derived handler dropped id attr; got = %q", got)
	}
}

// TestWithActivity_RoundTrip is a smoke test that the canonical context
// helper produces a ref recoverable via [ActivityFromContext].
func TestWithActivity_RoundTrip(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		kind    string
		id      string
		wantOK  bool
		wantRef ActivityRef
	}{
		{name: "happy", kind: "dep", id: "calibre", wantOK: true, wantRef: ActivityRef{Kind: "dep", ID: "calibre"}},
		{name: "empty kind", kind: "", id: "1", wantOK: false},
		{name: "empty id", kind: "enrichment_job", id: "", wantOK: false},
		{name: "both empty", kind: "", id: "", wantOK: false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := WithActivity(context.Background(), tc.kind, tc.id)
			ref, ok := ActivityFromContext(ctx)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if ok && ref != tc.wantRef {
				t.Fatalf("ref = %+v, want %+v", ref, tc.wantRef)
			}
		})
	}
}

// TestActivityFromContext_DefensiveInputs asserts the helper degrades
// gracefully for nil and malformed contexts.
func TestActivityFromContext_DefensiveInputs(t *testing.T) {
	t.Parallel()

	var nilCtx context.Context
	cases := []struct {
		name string
		ctx  context.Context
	}{
		{name: "nil context", ctx: nilCtx},
		{name: "untagged context", ctx: context.Background()},
		{name: "wrong value type", ctx: context.WithValue(context.Background(), activityCtxKey{}, "not-a-ref")},
		{name: "partial value", ctx: context.WithValue(context.Background(), activityCtxKey{}, ActivityRef{Kind: "dep", ID: ""})},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if ref, ok := ActivityFromContext(tc.ctx); ok || ref != (ActivityRef{}) {
				t.Fatalf("%s: ref=%+v ok=%v, want zero+false", tc.name, ref, ok)
			}
		})
	}
}
