// Package services calibre_sync_activity_attrs_test.go pins the
// activity-correlation invariant for the calibre sync runner: the ctx
// constructed at runSync's entrypoint MUST carry the canonical
// activity ref so downstream log/span emissions inside doSync (and the
// per-book import loop) land on `/activity/calibre_sync/<syncLogID>`.
//
// We can't trivially exercise runSync end-to-end here because it needs
// a real reader + repository; the unit-style assertion below verifies
// the wrapping helper behaves identically to runSync's call site (the
// constant is referenced from both spots so a change to one without
// the other surfaces as a literal-string diff in this test).
package services

import (
	"context"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// TestCalibreSync_RunSyncCtxWrappingShape pins the kind/id pair the
// runSync entrypoint stamps on its background ctx. The shape is what
// the API filter (`?activityKind=calibre_sync&activityId=<syncLogID>`)
// joins on. Mirrors the wrapping in
// `internal/services/calibre_sync_service.go::runSync`.
func TestCalibreSync_RunSyncCtxWrappingShape(t *testing.T) {
	t.Parallel()

	const syncLogID int64 = 4242
	ctx := WithActivity(context.Background(), calibreSyncSubResource, strconv.FormatInt(syncLogID, 10))

	ref, ok := observability.ActivityFromContext(ctx)
	if !ok {
		t.Fatalf("WithActivity failed to attach ref to ctx")
	}
	if ref.Kind != "calibre_sync" {
		t.Fatalf("ref.Kind = %q, want calibre_sync", ref.Kind)
	}
	if ref.ID != "4242" {
		t.Fatalf("ref.ID = %q, want %q", ref.ID, "4242")
	}
	// Constant-string assertion: the API filter, the frontend Activity
	// drill-down route, and runSync's kind argument must all agree.
	if calibreSyncSubResource != "calibre_sync" {
		t.Fatalf("calibreSyncSubResource = %q, want calibre_sync (Activity drill-down route literal)",
			calibreSyncSubResource)
	}
}
