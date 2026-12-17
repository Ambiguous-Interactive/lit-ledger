// Package services backup_activity_attrs_test.go pins the
// activity-correlation invariant for the mega backup runner: the ctx
// constructed at RunBackup / runBackupAsync entrypoints MUST carry the
// canonical activity ref so the engine.RunBackup span and downstream
// log emissions land on `/activity/mega_backup/<recordID>`.
package services

import (
	"context"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// TestMegaBackup_CtxWrappingShape pins the kind/id pair the
// RunBackup + runBackupAsync entrypoints stamp on their ctx. The shape
// is what the API filter (`?activityKind=mega_backup&activityId=<id>`)
// joins on.
func TestMegaBackup_CtxWrappingShape(t *testing.T) {
	t.Parallel()

	const recordID int64 = 99
	ctx := WithActivity(context.Background(), megaBackupSubResource, strconv.FormatInt(recordID, 10))

	ref, ok := observability.ActivityFromContext(ctx)
	if !ok {
		t.Fatalf("WithActivity failed to attach ref to ctx")
	}
	if ref.Kind != "mega_backup" {
		t.Fatalf("ref.Kind = %q, want mega_backup", ref.Kind)
	}
	if ref.ID != "99" {
		t.Fatalf("ref.ID = %q, want %q", ref.ID, "99")
	}
	if megaBackupSubResource != "mega_backup" {
		t.Fatalf("megaBackupSubResource = %q, want mega_backup (Activity drill-down route literal)",
			megaBackupSubResource)
	}
}
