// Package observability — activity_attrs.go declares the canonical OTel
// attribute keys AND the context-correlation primitives used to tag
// logs/spans/events with the long-running activity that produced them.
//
// Why everything lives here (not in services):
//
//   - The slog handler shim (`activity_slog_handler.go`) and the
//     `internal/api/otel.go` filter both need to read the ref out of
//     ctx WITHOUT importing services. observability is a leaf package
//     in the dependency graph (nothing in observability imports
//     services or deps), so producers in services + deps can freely
//     call into observability without cycling.
//   - Producers (`services` for enrichment / calibre / backup;
//     `internal/deps` for the reconciler) wrap their long-running
//     contexts via [WithActivity] at the entrypoint; downstream
//     emissions inherit the tag automatically.
//
// The producer-side ergonomic alias `services.WithActivity` is just a
// thin re-export — see `internal/services/activity_context.go`.
package observability

import "context"

// Canonical OTel attribute keys for activity correlation. Both keys are
// required to form a complete drill-down link — kind disambiguates the
// activity type ("enrichment_job", "calibre_sync", "mega_backup",
// "dep"), id pins the specific instance.
const (
	// ActivityAttrKind is the OTel attribute key carrying the activity's
	// kind discriminator. Mirrors the Go-side constants in
	// `internal/services/activity_service.go` (enrichmentSubResource,
	// calibreSyncSubResource, megaBackupSubResource,
	// depActivitySubResource).
	ActivityAttrKind = "lit_ledger.activity.kind"
	// ActivityAttrID is the OTel attribute key carrying the activity's
	// instance ID. Format is the activity-typed identifier rendered as a
	// string (job ID via strconv.FormatInt, sync log ID, dep ID, ...).
	ActivityAttrID = "lit_ledger.activity.id"
)

// ActivityRef identifies a long-running activity for observability
// correlation. Kind is one of the activity sub-resource constants
// declared in the producing packages (services package's
// enrichmentSubResource etc.; deps package's "dep" constant); ID is the
// activity-typed identifier (job ID, sync log ID, backup record ID,
// dep ID) rendered as a string.
type ActivityRef struct {
	Kind, ID string
}

// activityCtxKey is the context.WithValue key under which an
// [ActivityRef] is stored. Using a private struct type prevents
// accidental key collisions with other ctx-keyed values.
type activityCtxKey struct{}

// WithActivity wraps ctx so subsequent log/span/event emissions can be
// tagged with the activity's correlation key. The slog handler shim
// (`activity_slog_handler.go`) and span helpers in
// `internal/services/activity_context.go::StartActivitySpan` consult
// [ActivityFromContext] to recover the ref.
//
// Empty kind or id is a no-op: returning the original ctx avoids
// stamping a half-formed correlation key that would silently miss
// drill-down filters on the API side.
func WithActivity(ctx context.Context, kind, id string) context.Context {
	if kind == "" || id == "" {
		return ctx
	}
	return context.WithValue(ctx, activityCtxKey{}, ActivityRef{Kind: kind, ID: id})
}

// ActivityFromContext returns the activity ref attached to ctx, if any.
// Returns (zero, false) for a nil ctx, an unwrapped ctx, or a ctx whose
// stored ref has an empty kind/id (defensive: should never happen since
// [WithActivity] rejects partial refs).
func ActivityFromContext(ctx context.Context) (ActivityRef, bool) {
	if ctx == nil {
		return ActivityRef{}, false
	}
	ref, ok := ctx.Value(activityCtxKey{}).(ActivityRef)
	if !ok || ref.Kind == "" || ref.ID == "" {
		return ActivityRef{}, false
	}
	return ref, true
}
