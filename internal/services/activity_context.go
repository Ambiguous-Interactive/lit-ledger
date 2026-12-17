// Package services activity_context.go re-exports the
// activity-correlation primitives that live in
// `internal/observability/activity_attrs.go`, plus a tracer-aware
// helper [StartActivitySpan] for span-side tagging.
//
// Why re-export instead of declare here? observability owns the canonical
// types so the slog handler shim AND the API filter
// (`internal/api/otel.go`) can read the ref out of ctx without forming
// an import cycle through services. The thin alias below preserves the
// historical call site shape (`services.WithActivity(...)`) so producer
// edits in this package read naturally without `observability.`
// prefixes everywhere. The deps reconciler bypasses this alias and
// calls `observability.WithActivity` directly to avoid the
// services-imports-deps / deps-cant-import-services cycle.
package services

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// ActivityRef aliases [observability.ActivityRef] for ergonomic
// in-package use. See the canonical declaration for field semantics.
type ActivityRef = observability.ActivityRef

// WithActivity wraps ctx so subsequent log/span/event emissions can be
// tagged with the activity's correlation key. Thin alias over
// [observability.WithActivity]; see the canonical doc for empty-input
// behavior.
func WithActivity(ctx context.Context, kind, id string) context.Context {
	return observability.WithActivity(ctx, kind, id)
}

// ActivityFromContext returns the activity ref attached to ctx, if
// any. Thin alias over [observability.ActivityFromContext].
func ActivityFromContext(ctx context.Context) (ActivityRef, bool) {
	return observability.ActivityFromContext(ctx)
}

// StartActivitySpan starts a span using tracer and immediately tags it
// with the activity correlation attributes if ctx carries one.
//
// Callers in long-running activity loops (enrichment per-book, calibre
// per-file, backup per-snapshot) should prefer this helper over
// `tracer.Start` so the span lands on the activity drill-down without
// per-site boilerplate. When ctx has no activity, the helper degrades
// to a plain `tracer.Start`.
func StartActivitySpan(ctx context.Context, tracer trace.Tracer, name string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	ctx, span := tracer.Start(ctx, name, opts...)
	if ref, ok := ActivityFromContext(ctx); ok {
		span.SetAttributes(
			attribute.String(observability.ActivityAttrKind, ref.Kind),
			attribute.String(observability.ActivityAttrID, ref.ID),
		)
	}
	return ctx, span
}
