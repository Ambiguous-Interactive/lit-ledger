package db

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	megaBackupContractSlug                = "mega_backup"
	megaBackupContractSourcePathPrefix    = "/contract/mega/source/"
	megaBackupContractSourcePathPattern   = megaBackupContractSourcePathPrefix + "%"
	megaBackupContractRelativePathPrefix  = "contract-mega-manifest-"
	megaBackupContractDestinationPath     = "/contract/mega/dest"
	megaBackupContractFilePathPrefix      = "/contract/mega/source/file-"
	megaBackupContractMissingBackupID     = int64(-999)
	megaBackupContractMissingHistoryIDNeg = int64(-1)
)

// TestMegaBackupRepositoryContract exercises MegaBackupRepository against
// both SQLite (locally) and the CI-provisioned Postgres service via the
// shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that replaced LastInsertId with
// `RETURNING id` and routed every statement through the dialect
// placeholder rewriter.
func TestMegaBackupRepositoryContract(t *testing.T) {
	runRepositoryContract(t, megaBackupContractSlug, func(t *testing.T, database *DB) {
		cleanMegaBackupContractTables(t, database)
		t.Cleanup(func() {
			cleanMegaBackupContractTables(t, database)
		})
		runMegaBackupRepositoryContract(t, database)
	})
	t.Run("retention", func(t *testing.T) {
		runRepositoryContract(t, "mega_backup_retention", runMegaBackupRetentionContract)
	})
}

// cleanMegaBackupContractTables removes every contract-tagged row this
// slice might have written. mega_backup_manifest.backup_id is ON DELETE
// CASCADE, so deleting the parent mega_backup_history rows by the
// contract source-path prefix takes the manifest children out with them.
func cleanMegaBackupContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, megaBackupContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM mega_backup_history WHERE source_path LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract source-path pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, megaBackupContractSourcePathPattern); err != nil {
		t.Fatalf("cleaning mega backup history contract rows with %q: %v", query, err)
	}
}

func runMegaBackupRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewMegaBackupRepository(database)

	// --- Initial-state assertions ---------------------------------------
	//
	// These must run BEFORE any completed mega_backup_history row exists
	// in the contract slice's schema so the GetLatestManifest(nil, nil)
	// contract is exercised cleanly. The runRepositoryContract harness
	// provisions a fresh per-test schema, but the same callback function
	// runs the full lifecycle below, so we pin the empty-DB branch up
	// front and the lifecycle never writes a status="completed" row until
	// the final GetLatestManifest phase.

	// GetHistory(-1) → ErrNotFound.
	if got, err := repo.GetHistory(ctx, megaBackupContractMissingHistoryIDNeg); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetHistory(-1) error = %v, want ErrNotFound (got=%+v)", err, got)
	}

	// GetLatestManifest on the empty DB returns (nil, nil) — the source
	// explicitly maps sql.ErrNoRows to the nil/nil tuple.
	if got, err := repo.GetLatestManifest(ctx); err != nil {
		t.Fatalf("GetLatestManifest(empty) returned error: %v", err)
	} else if got != nil {
		t.Fatalf("GetLatestManifest(empty) = %+v, want nil", got)
	}

	// --- History lifecycle ---------------------------------------------

	// CreateHistory happy path with MetadataDBBackedUp=true. Pins:
	//   - id > 0 and record.ID is mutated in-place to match.
	//   - Empty Status is NOT auto-corrected (the Postgres column default
	//     'pending' would never fire because the Go path binds the empty
	//     string explicitly). Probe the raw status string on disk to pin
	//     the documented behavior — a future regression that started
	//     auto-correcting like BackupRepository does would be caught.
	//   - metadata_db_backed_up encoded as BIGINT 1 on disk.
	completedTrue := models.FromUnixMilli(1_700_000_000_500)
	full := &models.MegaBackupRecord{
		SourcePath:          megaBackupContractSourcePathPrefix + "full",
		DestinationPath:     megaBackupContractDestinationPath,
		BackupType:          "manual",
		Status:              "running",
		TotalFiles:          10,
		TotalSize:           1024,
		FilesCopied:         8,
		BytesCopied:         512,
		FilesSkipped:        2,
		MetadataDBBackedUp:  true,
		VerificationStatus:  "passed",
		VerificationDetails: "all checks ok",
		ErrorMessage:        "warn: cover missing",
		StartedAt:           models.FromUnixMilli(1_700_000_000_000),
		CompletedAt:         &completedTrue,
		DurationMs:          500,
	}
	fullID, err := repo.CreateHistory(ctx, full)
	if err != nil {
		t.Fatalf("CreateHistory(full) returned error: %v", err)
	}
	if fullID <= 0 {
		t.Fatalf("CreateHistory(full) id = %d, want > 0", fullID)
	}
	if full.ID != fullID {
		t.Fatalf("CreateHistory(full) record.ID = %d, want %d", full.ID, fullID)
	}
	assertMegaBackupMetadataDBBackedUpOnDisk(t, database, fullID, 1)
	assertMegaBackupCompletedAtIsNotNull(t, database, fullID)

	// CreateHistory with MetadataDBBackedUp=false AND nil CompletedAt.
	// The bool→int64 0 encoding and nullUnixTimePtr(nil) = nil paths are
	// pinned together so a regression in either is caught.
	emptyStatusEmpty := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "noflag",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "auto",
		// Empty status: pin that schema DEFAULT 'pending' does NOT fire
		// because the Go path binds the empty string explicitly.
		Status:    "",
		StartedAt: models.FromUnixMilli(1_700_000_000_100),
	}
	emptyStatusID, err := repo.CreateHistory(ctx, emptyStatusEmpty)
	if err != nil {
		t.Fatalf("CreateHistory(noflag) returned error: %v", err)
	}
	if emptyStatusID <= 0 {
		t.Fatalf("CreateHistory(noflag) id = %d, want > 0", emptyStatusID)
	}
	if emptyStatusEmpty.ID != emptyStatusID {
		t.Fatalf("CreateHistory(noflag) record.ID = %d, want %d", emptyStatusEmpty.ID, emptyStatusID)
	}
	assertMegaBackupMetadataDBBackedUpOnDisk(t, database, emptyStatusID, 0)
	assertMegaBackupCompletedAtIsNull(t, database, emptyStatusID)
	assertMegaBackupStatusOnDisk(t, database, emptyStatusID, "")

	// GetHistory round-trip via field-for-field assertion.
	gotFull, err := repo.GetHistory(ctx, fullID)
	if err != nil {
		t.Fatalf("GetHistory(full) returned error: %v", err)
	}
	assertMegaBackupHistoryFields(t, gotFull, full)

	gotEmpty, err := repo.GetHistory(ctx, emptyStatusID)
	if err != nil {
		t.Fatalf("GetHistory(noflag) returned error: %v", err)
	}
	assertMegaBackupHistoryFields(t, gotEmpty, emptyStatusEmpty)

	// --- List pagination + ordering -------------------------------------

	// Baseline-relative deltas so the contract is seed-resilient. Two
	// rows already exist (full + emptyStatusEmpty); capture that count
	// before inserting the three pagination rows. The pagination assertions
	// then key off baselineTotal so any future migration seeding doesn't
	// break the slice.
	_, baselineTotal, err := repo.ListHistory(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListHistory(baseline) returned error: %v", err)
	}

	// Three pagination rows sort STRICTLY OLDER than every pre-existing
	// row in the table by deriving their started_at from
	// min(started_at) - {1, 2, 3}. DESC order yields third > second >
	// first, and offset = baselineTotal lands on the first pagination row
	// (since they sit at the tail of the DESC page). Status is "failed"
	// so they never accidentally win the GetLatestManifest "latest
	// completed" lookup later.
	minStarted := minMegaBackupStartedAtMillis(t, database)
	thirdStartedAt := minStarted - 1
	secondStartedAt := minStarted - 2
	firstStartedAt := minStarted - 3

	first := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "alpha",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "failed",
		StartedAt:       models.FromUnixMilli(firstStartedAt),
	}
	second := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "beta",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "failed",
		StartedAt:       models.FromUnixMilli(secondStartedAt),
	}
	third := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "gamma",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "failed",
		StartedAt:       models.FromUnixMilli(thirdStartedAt),
	}
	for _, record := range []*models.MegaBackupRecord{first, second, third} {
		if _, err := repo.CreateHistory(ctx, record); err != nil {
			t.Fatalf("CreateHistory(%q) returned error: %v", record.SourcePath, err)
		}
	}

	page, total, err := repo.ListHistory(ctx, 2, baselineTotal)
	if err != nil {
		t.Fatalf("ListHistory(page 1) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("ListHistory(page 1) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 2 {
		t.Fatalf("ListHistory(page 1) len = %d, want 2", len(page))
	}
	if page[0].ID != third.ID || page[1].ID != second.ID {
		t.Fatalf("ListHistory(page 1) ids = [%d, %d], want [%d, %d]",
			page[0].ID, page[1].ID, third.ID, second.ID)
	}

	page, total, err = repo.ListHistory(ctx, 2, baselineTotal+2)
	if err != nil {
		t.Fatalf("ListHistory(page 2) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("ListHistory(page 2) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("ListHistory(page 2) = %+v, want only record id %d", page, first.ID)
	}

	// Clamp: negative limit → 20, negative offset → 0. Total reflects
	// every row; page len is min(20, total).
	clamped, clampedTotal, err := repo.ListHistory(ctx, -1, -1)
	if err != nil {
		t.Fatalf("ListHistory(-1, -1) returned error: %v", err)
	}
	if clampedTotal != baselineTotal+3 {
		t.Fatalf("ListHistory(-1, -1) total = %d, want %d", clampedTotal, baselineTotal+3)
	}
	wantClampedLen := clampedTotal
	if wantClampedLen > 20 {
		wantClampedLen = 20
	}
	if len(clamped) != wantClampedLen {
		t.Fatalf("ListHistory(-1, -1) len = %d, want %d (min(20, total))", len(clamped), wantClampedLen)
	}

	// Upper clamp: limit > 1000 → 1000. baselineTotal+3 fits comfortably
	// under the cap so we pin len <= 1000 AND len == total.
	upperPage, upperTotal, err := repo.ListHistory(ctx, 5000, 0)
	if err != nil {
		t.Fatalf("ListHistory(5000, 0) returned error: %v", err)
	}
	if upperTotal != baselineTotal+3 {
		t.Fatalf("ListHistory(5000, 0) total = %d, want %d", upperTotal, baselineTotal+3)
	}
	if len(upperPage) > 1000 {
		t.Fatalf("ListHistory(5000, 0) len = %d, want <= 1000 (clamp ceiling)", len(upperPage))
	}
	if len(upperPage) != upperTotal {
		t.Fatalf("ListHistory(5000, 0) len = %d, want %d (== total when total <= 1000)", len(upperPage), upperTotal)
	}

	// UpdateHistory happy path: flip MetadataDBBackedUp true→false, set
	// CompletedAt non-nil, populate ErrorMessage, and bump every other
	// field. Status stays out of "completed" so this row does not pollute
	// the GetLatestManifest "latest completed" lookup tested later.
	completed := models.FromUnixMilli(1_700_000_010_000)
	full.SourcePath = megaBackupContractSourcePathPrefix + "full.updated"
	full.DestinationPath = megaBackupContractDestinationPath
	full.BackupType = "auto"
	full.Status = "failed"
	full.TotalFiles = 99
	full.TotalSize = 9999
	full.FilesCopied = 50
	full.BytesCopied = 5000
	full.FilesSkipped = 49
	full.MetadataDBBackedUp = false
	full.VerificationStatus = "failed"
	full.VerificationDetails = "checksum mismatch"
	full.ErrorMessage = "disk full"
	full.StartedAt = models.FromUnixMilli(1_700_000_020_000)
	full.CompletedAt = &completed
	full.DurationMs = 9876
	if err := repo.UpdateHistory(ctx, full); err != nil {
		t.Fatalf("UpdateHistory(full) returned error: %v", err)
	}
	gotFullUpdated, err := repo.GetHistory(ctx, fullID)
	if err != nil {
		t.Fatalf("GetHistory(full post-update) returned error: %v", err)
	}
	assertMegaBackupHistoryFields(t, gotFullUpdated, full)
	// MetadataDBBackedUp flipped true→false: raw probe pins the 0 encoding
	// on disk after the Update path.
	assertMegaBackupMetadataDBBackedUpOnDisk(t, database, fullID, 0)
	// CompletedAt populated post-update: raw probe pins non-NULL on disk.
	assertMegaBackupCompletedAtIsNotNull(t, database, fullID)

	// Second UpdateHistory: clear CompletedAt back to nil. Raw probe pins
	// the NULL re-store on disk, which the Go path collapses to a nil
	// *UnixTime and would otherwise be indistinguishable from "the read
	// path silently dropped the value". After the re-read we field-for-field
	// round-trip the entire record (assertMegaBackupHistoryFields already
	// asserts the nil CompletedAt branch) so a regression in the Update
	// column-binding order that scrambled values across columns on the
	// SECOND Update is caught here, not just on the first Update.
	full.CompletedAt = nil
	if err := repo.UpdateHistory(ctx, full); err != nil {
		t.Fatalf("UpdateHistory(full clear CompletedAt) returned error: %v", err)
	}
	assertMegaBackupCompletedAtIsNull(t, database, fullID)
	gotFullCleared, err := repo.GetHistory(ctx, fullID)
	if err != nil {
		t.Fatalf("GetHistory(full post-clear) returned error: %v", err)
	}
	assertMegaBackupHistoryFields(t, gotFullCleared, full)

	// Third UpdateHistory: flip MetadataDBBackedUp back false→true to pin
	// the bool→int64 0→1 encoding on the Update path. The Create+true,
	// Create+false, and Update true→false branches are already covered above;
	// without this third Update a regression that broke ONLY the Update
	// path's 0→1 flip (e.g. an off-by-one in the metadataDB int64 binding
	// reachable only via the second Update) would silently pass. Re-read
	// and round-trip the rest of the record so the column-binding order is
	// pinned on this Update too.
	full.MetadataDBBackedUp = true
	if err := repo.UpdateHistory(ctx, full); err != nil {
		t.Fatalf("UpdateHistory(full set MetadataDBBackedUp true) returned error: %v", err)
	}
	assertMegaBackupMetadataDBBackedUpOnDisk(t, database, fullID, 1)
	gotFullFlippedBack, err := repo.GetHistory(ctx, fullID)
	if err != nil {
		t.Fatalf("GetHistory(full post-flip-true) returned error: %v", err)
	}
	assertMegaBackupHistoryFields(t, gotFullFlippedBack, full)

	// UpdateHistory(missing-ID) → ErrNotFound (wrapped).
	missing := *full
	missing.ID = megaBackupContractMissingHistoryIDNeg
	if err := repo.UpdateHistory(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateHistory(missing) error = %v, want ErrNotFound", err)
	}

	// DeleteHistory happy path + double-delete → ErrNotFound.
	if err := repo.DeleteHistory(ctx, emptyStatusID); err != nil {
		t.Fatalf("DeleteHistory(emptyStatus) returned error: %v", err)
	}
	if got, err := repo.GetHistory(ctx, emptyStatusID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetHistory(deleted) error = %v, want ErrNotFound (got=%+v)", err, got)
	}
	if err := repo.DeleteHistory(ctx, emptyStatusID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteHistory(deleted again) error = %v, want ErrNotFound", err)
	}

	// GetLatestManifest with no completed rows in the slice's schema
	// still returns (nil, nil) even though several "failed" rows exist.
	// Pins that the WHERE status='completed' filter is what actually
	// drives the result, not just "any row in the table".
	if got, err := repo.GetLatestManifest(ctx); err != nil {
		t.Fatalf("GetLatestManifest(non-completed rows only) returned error: %v", err)
	} else if got != nil {
		t.Fatalf("GetLatestManifest(non-completed rows only) = %+v, want nil", got)
	}

	// --- Manifest lifecycle --------------------------------------------

	// Parent history row for the manifest entry tests. Status="running"
	// so it does not surface in the GetLatestManifest "latest completed"
	// lookup at the end of the slice.
	manifestParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "manifest-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_030_000),
	}
	manifestParentID, err := repo.CreateHistory(ctx, manifestParent)
	if err != nil {
		t.Fatalf("CreateHistory(manifestParent) returned error: %v", err)
	}

	// CreateManifestEntry happy path: id > 0, entry.ID populated.
	entry := &models.MegaBackupManifestEntry{
		BackupID:     manifestParentID,
		FilePath:     megaBackupContractFilePathPrefix + "single.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "single.epub",
		FileSize:     1234,
		ModTime:      models.FromUnixMilli(1_700_000_030_500),
		SHA256Hash:   "deadbeef",
	}
	entryID, err := repo.CreateManifestEntry(ctx, entry)
	if err != nil {
		t.Fatalf("CreateManifestEntry(single) returned error: %v", err)
	}
	if entryID <= 0 {
		t.Fatalf("CreateManifestEntry(single) id = %d, want > 0", entryID)
	}
	if entry.ID != entryID {
		t.Fatalf("CreateManifestEntry(single) entry.ID = %d, want %d", entry.ID, entryID)
	}

	// CreateManifestEntries empty slice → nil error, nothing inserted.
	// Use a fresh parent so the row count assertion is unambiguous.
	emptyParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "empty-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_031_000),
	}
	emptyParentID, err := repo.CreateHistory(ctx, emptyParent)
	if err != nil {
		t.Fatalf("CreateHistory(emptyParent) returned error: %v", err)
	}
	if err := repo.CreateManifestEntries(ctx, emptyParentID, []models.MegaBackupManifestEntry{}); err != nil {
		t.Fatalf("CreateManifestEntries(empty slice) returned error: %v", err)
	}
	if err := repo.CreateManifestEntries(ctx, emptyParentID, nil); err != nil {
		t.Fatalf("CreateManifestEntries(nil) returned error: %v", err)
	}
	emptyEntries, err := repo.GetManifestEntries(ctx, emptyParentID)
	if err != nil {
		t.Fatalf("GetManifestEntries(emptyParent) returned error: %v", err)
	}
	if len(emptyEntries) != 0 {
		t.Fatalf("GetManifestEntries(emptyParent) = %+v, want empty", emptyEntries)
	}

	// CreateManifestEntries happy path with 3 entries. RelativePaths are
	// chosen so the natural ASCII ordering exercises ORDER BY relative_path.
	batchParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "batch-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_032_000),
	}
	batchParentID, err := repo.CreateHistory(ctx, batchParent)
	if err != nil {
		t.Fatalf("CreateHistory(batchParent) returned error: %v", err)
	}
	batch := []models.MegaBackupManifestEntry{
		// Insert deliberately OUT-OF-SORT so the ORDER BY relative_path
		// contract is meaningfully exercised: ASC ordering must produce
		// a/b/c regardless of insert order.
		{
			FilePath:     megaBackupContractFilePathPrefix + "c.epub",
			RelativePath: megaBackupContractRelativePathPrefix + "c.epub",
			FileSize:     300,
			ModTime:      models.FromUnixMilli(1_700_000_033_000),
			SHA256Hash:   "ccc",
		},
		{
			FilePath:     megaBackupContractFilePathPrefix + "a.epub",
			RelativePath: megaBackupContractRelativePathPrefix + "a.epub",
			FileSize:     100,
			ModTime:      models.FromUnixMilli(1_700_000_033_100),
			SHA256Hash:   "aaa",
		},
		{
			FilePath:     megaBackupContractFilePathPrefix + "b.pdf",
			RelativePath: megaBackupContractRelativePathPrefix + "b.pdf",
			FileSize:     200,
			ModTime:      models.FromUnixMilli(1_700_000_033_200),
			SHA256Hash:   "bbb",
		},
	}
	if err := repo.CreateManifestEntries(ctx, batchParentID, batch); err != nil {
		t.Fatalf("CreateManifestEntries(batch) returned error: %v", err)
	}
	batchGot, err := repo.GetManifestEntries(ctx, batchParentID)
	if err != nil {
		t.Fatalf("GetManifestEntries(batchParent) returned error: %v", err)
	}
	if len(batchGot) != 3 {
		t.Fatalf("GetManifestEntries(batchParent) len = %d, want 3", len(batchGot))
	}
	wantOrder := []string{
		megaBackupContractRelativePathPrefix + "a.epub",
		megaBackupContractRelativePathPrefix + "b.pdf",
		megaBackupContractRelativePathPrefix + "c.epub",
	}
	for i, want := range wantOrder {
		if batchGot[i].RelativePath != want {
			t.Fatalf("GetManifestEntries(batchParent)[%d].RelativePath = %q, want %q (ORDER BY relative_path violated)",
				i, batchGot[i].RelativePath, want)
		}
		if batchGot[i].BackupID != batchParentID {
			t.Fatalf("GetManifestEntries(batchParent)[%d].BackupID = %d, want %d",
				i, batchGot[i].BackupID, batchParentID)
		}
	}

	// CreateManifestEntries transaction rollback contract: pre-seed one
	// manifest entry under a fresh parent. Then call
	// CreateManifestEntries with a 2-element slice but with backupID =
	// -999 (FK violation: no such parent history row). Expect non-nil
	// error. Re-read the parent's manifest and assert ONLY the pre-seeded
	// row is there — proves the prepared insert loop's outer transaction
	// rolled back atomically. backupID is a function parameter shared by
	// all entries, so a non-existent backupID makes the very first INSERT
	// in the loop trip the foreign-key constraint and roll the whole
	// transaction back.
	rollbackParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "rollback-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_034_000),
	}
	rollbackParentID, err := repo.CreateHistory(ctx, rollbackParent)
	if err != nil {
		t.Fatalf("CreateHistory(rollbackParent) returned error: %v", err)
	}
	preSeed := &models.MegaBackupManifestEntry{
		BackupID:     rollbackParentID,
		FilePath:     megaBackupContractFilePathPrefix + "preseed.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "preseed.epub",
		FileSize:     999,
		ModTime:      models.FromUnixMilli(1_700_000_034_500),
		SHA256Hash:   "preseed-hash",
	}
	if _, err := repo.CreateManifestEntry(ctx, preSeed); err != nil {
		t.Fatalf("CreateManifestEntry(preSeed) returned error: %v", err)
	}
	rollbackBatch := []models.MegaBackupManifestEntry{
		{
			FilePath:     megaBackupContractFilePathPrefix + "rollback-1.epub",
			RelativePath: megaBackupContractRelativePathPrefix + "rollback-1.epub",
			FileSize:     1,
			ModTime:      models.FromUnixMilli(1_700_000_034_600),
			SHA256Hash:   "rb1",
		},
		{
			FilePath:     megaBackupContractFilePathPrefix + "rollback-2.epub",
			RelativePath: megaBackupContractRelativePathPrefix + "rollback-2.epub",
			FileSize:     2,
			ModTime:      models.FromUnixMilli(1_700_000_034_700),
			SHA256Hash:   "rb2",
		},
	}
	if err := repo.CreateManifestEntries(ctx, megaBackupContractMissingBackupID, rollbackBatch); err == nil {
		t.Fatalf("CreateManifestEntries(rollback, missing parent) returned nil error; want FK violation")
	}
	rollbackGot, err := repo.GetManifestEntries(ctx, rollbackParentID)
	if err != nil {
		t.Fatalf("GetManifestEntries(rollbackParent after failed batch) returned error: %v", err)
	}
	if len(rollbackGot) != 1 {
		t.Fatalf("GetManifestEntries(rollbackParent after failed batch) len = %d, want 1 (preSeed); rollback failed (rows=%+v)",
			len(rollbackGot), rollbackGot)
	}
	if rollbackGot[0].ID != preSeed.ID || rollbackGot[0].SHA256Hash != "preseed-hash" {
		t.Fatalf("preSeed clobbered by failed CreateManifestEntries: got=%+v want id=%d hash=preseed-hash",
			rollbackGot[0], preSeed.ID)
	}
	// And the fake-FK rows must not have leaked under the missing
	// backupID either — querying for it returns empty.
	leaked, err := repo.GetManifestEntries(ctx, megaBackupContractMissingBackupID)
	if err != nil {
		t.Fatalf("GetManifestEntries(missing FK after rollback) returned error: %v", err)
	}
	if len(leaked) != 0 {
		t.Fatalf("GetManifestEntries(missing FK after rollback) = %+v, want empty", leaked)
	}

	// GetManifestEntries on a freshly-allocated, real parent history row
	// with ZERO manifest children returns empty + nil. The "valid but empty"
	// contract is distinct from the "id that never existed" post-rollback
	// re-query above (both used backupID = -999, which exercises the same
	// "no such id" code path twice). This phase creates a brand-new parent
	// id, never inserts any manifest rows under it, and pins that an
	// honest-to-goodness empty result set surfaces as ([]nil, nil) rather
	// than as an error.
	freshEmptyParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "fresh-empty-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_036_000),
	}
	freshEmptyParentID, err := repo.CreateHistory(ctx, freshEmptyParent)
	if err != nil {
		t.Fatalf("CreateHistory(freshEmptyParent) returned error: %v", err)
	}
	if got, err := repo.GetManifestEntries(ctx, freshEmptyParentID); err != nil {
		t.Fatalf("GetManifestEntries(freshEmptyParent) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("GetManifestEntries(freshEmptyParent) = %+v, want empty", got)
	}

	// Cross-backup isolation: GetManifestEntries(otherParentID) returns
	// only entries under that parent, never bleeding across parents.
	if got, err := repo.GetManifestEntries(ctx, emptyParentID); err != nil {
		t.Fatalf("GetManifestEntries(emptyParent isolation) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("GetManifestEntries(emptyParent isolation) = %+v, want empty (cross-backup leak?)", got)
	}
	if got, err := repo.GetManifestEntries(ctx, manifestParentID); err != nil {
		t.Fatalf("GetManifestEntries(manifestParent isolation) returned error: %v", err)
	} else if len(got) != 1 || got[0].ID != entry.ID {
		t.Fatalf("GetManifestEntries(manifestParent isolation) = %+v, want only id=%d", got, entry.ID)
	}

	// ON DELETE CASCADE sub-test: create a fresh parent + manifest entry,
	// sanity-check the manifest row exists, DeleteHistory(parent), then
	// re-fetch and assert the manifest child is gone. Pins that CASCADE
	// actually fires on both SQLite and Postgres.
	cascadeParent := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "cascade-parent",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_035_000),
	}
	cascadeParentID, err := repo.CreateHistory(ctx, cascadeParent)
	if err != nil {
		t.Fatalf("CreateHistory(cascadeParent) returned error: %v", err)
	}
	cascadeEntry := &models.MegaBackupManifestEntry{
		BackupID:     cascadeParentID,
		FilePath:     megaBackupContractFilePathPrefix + "cascade.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "cascade.epub",
		FileSize:     42,
		ModTime:      models.FromUnixMilli(1_700_000_035_100),
		SHA256Hash:   "cascade-hash",
	}
	if _, err := repo.CreateManifestEntry(ctx, cascadeEntry); err != nil {
		t.Fatalf("CreateManifestEntry(cascadeEntry) returned error: %v", err)
	}
	if got, err := repo.GetManifestEntries(ctx, cascadeParentID); err != nil {
		t.Fatalf("GetManifestEntries(cascadeParent pre-delete) returned error: %v", err)
	} else if len(got) != 1 {
		t.Fatalf("GetManifestEntries(cascadeParent pre-delete) len = %d, want 1", len(got))
	}
	if err := repo.DeleteHistory(ctx, cascadeParentID); err != nil {
		t.Fatalf("DeleteHistory(cascadeParent) returned error: %v", err)
	}
	if got, err := repo.GetManifestEntries(ctx, cascadeParentID); err != nil {
		t.Fatalf("GetManifestEntries(cascadeParent post-delete) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("ON DELETE CASCADE did not wipe mega_backup_manifest: got %+v, want empty", got)
	}

	// --- GetLatestManifest "latest completed" contract -----------------
	//
	// Create three status="completed" rows with strictly-ascending
	// started_at, populate each with a marker manifest entry, then create
	// one status="running" row with a NEWER started_at and a marker
	// manifest entry. GetLatestManifest must return the manifest of the
	// NEWEST status="completed" row — the running row must not win even
	// though its started_at is greater.
	completedOne := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "completed-1",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "completed",
		StartedAt:       models.FromUnixMilli(1_700_000_040_000),
	}
	completedTwo := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "completed-2",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "completed",
		StartedAt:       models.FromUnixMilli(1_700_000_041_000),
	}
	completedThree := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "completed-3",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "completed",
		StartedAt:       models.FromUnixMilli(1_700_000_042_000),
	}
	for _, record := range []*models.MegaBackupRecord{completedOne, completedTwo, completedThree} {
		if _, err := repo.CreateHistory(ctx, record); err != nil {
			t.Fatalf("CreateHistory(%q) returned error: %v", record.SourcePath, err)
		}
	}
	// Marker manifest entry for the NEWEST completed row — this is what
	// GetLatestManifest must return.
	completedThreeEntry := &models.MegaBackupManifestEntry{
		BackupID:     completedThree.ID,
		FilePath:     megaBackupContractFilePathPrefix + "completed-three.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "completed-three.epub",
		FileSize:     333,
		ModTime:      models.FromUnixMilli(1_700_000_042_500),
		SHA256Hash:   "completed-three-hash",
	}
	if _, err := repo.CreateManifestEntry(ctx, completedThreeEntry); err != nil {
		t.Fatalf("CreateManifestEntry(completedThreeEntry) returned error: %v", err)
	}
	// Decoy manifest entries for the OLDER completed rows. If a regression
	// dropped the ORDER BY started_at DESC clause or LIMIT 1, the returned
	// manifest could include these or be one of these instead. Pin via the
	// SHA256Hash assertion below that the returned row is from completed-3
	// specifically.
	for _, parent := range []*models.MegaBackupRecord{completedOne, completedTwo} {
		decoy := &models.MegaBackupManifestEntry{
			BackupID:     parent.ID,
			FilePath:     megaBackupContractFilePathPrefix + "decoy-" + parent.SourcePath,
			RelativePath: megaBackupContractRelativePathPrefix + "decoy-" + parent.SourcePath,
			FileSize:     1,
			ModTime:      models.FromUnixMilli(1_700_000_042_600),
			SHA256Hash:   "decoy-" + parent.SourcePath,
		}
		if _, err := repo.CreateManifestEntry(ctx, decoy); err != nil {
			t.Fatalf("CreateManifestEntry(decoy %q) returned error: %v", parent.SourcePath, err)
		}
	}
	// Adversarial: a status="running" row with a NEWER started_at than
	// every completed row. It must NOT win — the WHERE status='completed'
	// filter is what drives the result, not "newest started_at across all
	// rows".
	runningNewer := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "running-newer",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "running",
		StartedAt:       models.FromUnixMilli(1_700_000_050_000),
	}
	if _, err := repo.CreateHistory(ctx, runningNewer); err != nil {
		t.Fatalf("CreateHistory(runningNewer) returned error: %v", err)
	}
	runningNewerEntry := &models.MegaBackupManifestEntry{
		BackupID:     runningNewer.ID,
		FilePath:     megaBackupContractFilePathPrefix + "running-newer.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "running-newer.epub",
		FileSize:     500,
		ModTime:      models.FromUnixMilli(1_700_000_050_500),
		SHA256Hash:   "running-newer-hash",
	}
	if _, err := repo.CreateManifestEntry(ctx, runningNewerEntry); err != nil {
		t.Fatalf("CreateManifestEntry(runningNewerEntry) returned error: %v", err)
	}
	// Second adversarial row: a status="pending" parent with an EVEN NEWER
	// started_at than runningNewer. Without this row the test only proves
	// that "running" is excluded; a regression that loosened the WHERE
	// filter from `status='completed'` to `status != 'failed'` (or any
	// other negative match that still excludes the "failed" pagination rows
	// but happens to admit "pending") would silently pass. With both
	// "running" and "pending" present as decoys at strictly-newer
	// started_at, the test pins that the filter is strict equality to
	// 'completed' rather than any form of negative or set-based match.
	pendingNewest := &models.MegaBackupRecord{
		SourcePath:      megaBackupContractSourcePathPrefix + "pending-newest",
		DestinationPath: megaBackupContractDestinationPath,
		BackupType:      "manual",
		Status:          "pending",
		StartedAt:       models.FromUnixMilli(1_700_000_060_000),
	}
	if _, err := repo.CreateHistory(ctx, pendingNewest); err != nil {
		t.Fatalf("CreateHistory(pendingNewest) returned error: %v", err)
	}
	pendingNewestEntry := &models.MegaBackupManifestEntry{
		BackupID:     pendingNewest.ID,
		FilePath:     megaBackupContractFilePathPrefix + "pending-newest.epub",
		RelativePath: megaBackupContractRelativePathPrefix + "pending-newest.epub",
		FileSize:     600,
		ModTime:      models.FromUnixMilli(1_700_000_060_500),
		SHA256Hash:   "pending-newest-hash",
	}
	if _, err := repo.CreateManifestEntry(ctx, pendingNewestEntry); err != nil {
		t.Fatalf("CreateManifestEntry(pendingNewestEntry) returned error: %v", err)
	}

	latestManifest, err := repo.GetLatestManifest(ctx)
	if err != nil {
		t.Fatalf("GetLatestManifest(completed) returned error: %v", err)
	}
	if len(latestManifest) != 1 {
		t.Fatalf("GetLatestManifest(completed) len = %d, want 1 (only completed-3 has 1 marker)", len(latestManifest))
	}
	if latestManifest[0].BackupID != completedThree.ID {
		t.Fatalf("GetLatestManifest(completed)[0].BackupID = %d, want %d (status=running or status=pending with newer started_at must not win)",
			latestManifest[0].BackupID, completedThree.ID)
	}
	if latestManifest[0].SHA256Hash != "completed-three-hash" {
		t.Fatalf("GetLatestManifest(completed)[0].SHA256Hash = %q, want %q (ORDER BY started_at DESC LIMIT 1 violated)",
			latestManifest[0].SHA256Hash, "completed-three-hash")
	}
}

// minMegaBackupStartedAtMillis returns the minimum started_at value in
// mega_backup_history so the pagination rows can be derived from it and
// sort STRICTLY OLDER than every pre-existing row. The helper fails
// loudly when the table is empty (MIN over an empty table returns SQL
// NULL on both SQLite and Postgres) so a caller-ordering regression that
// invoked this before any row exists surfaces a clear error rather than
// an opaque Scan-into-int64 conversion failure.
func minMegaBackupStartedAtMillis(t *testing.T, database *DB) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT MIN(started_at) FROM mega_backup_history")
	var minStartedAt sql.NullInt64
	//#nosec G701 -- query is test-owned and contains no caller-controlled text; dialect placeholder rewriting is a no-op for this query shape
	if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&minStartedAt); err != nil {
		t.Fatalf("reading minimum mega_backup_history started_at with %q: %v", query, err)
	}
	if !minStartedAt.Valid {
		t.Fatalf("minimum mega_backup_history started_at is NULL (mega_backup_history is empty); cannot derive deterministic contract timestamps")
	}
	return minStartedAt.Int64
}

// assertMegaBackupCompletedAtIsNull is the raw on-disk NULL probe for
// mega_backup_history.completed_at. The CASE expression returns a
// portable integer that scans cleanly on both SQLite and Postgres,
// sidestepping driver-specific bool-vs-int splits. The Go read path
// collapses sql.NullInt64{Valid:false} into a nil *UnixTime, so only
// this raw probe distinguishes a true on-disk NULL store from a regression
// that silently dropped a non-zero value during the read.
func assertMegaBackupCompletedAtIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM mega_backup_history WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing mega_backup_history.completed_at NULL state for id %d: %v", id, err)
	}
	if isNull != 1 {
		t.Fatalf("mega_backup_history.completed_at for id %d is not NULL (got %d), want NULL on disk", id, isNull)
	}
}

// assertMegaBackupCompletedAtIsNotNull is the inverse of
// assertMegaBackupCompletedAtIsNull. The Go read path produces a non-nil
// *UnixTime for any non-NULL stored value but cannot distinguish "stored
// as 0 ms" from "stored as NULL but the read path coerced it" — only
// this raw probe pins the populated branch of nullUnixTimePtr.
func assertMegaBackupCompletedAtIsNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM mega_backup_history WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing mega_backup_history.completed_at NULL state for id %d: %v", id, err)
	}
	if isNull != 0 {
		t.Fatalf("mega_backup_history.completed_at for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertMegaBackupMetadataDBBackedUpOnDisk pins the raw BIGINT encoding
// (0 or 1) of mega_backup_history.metadata_db_backed_up. The Go read
// path normalizes the integer into bool via `metadataDB != 0`, so any
// non-zero value (e.g. -1, 42) would still round-trip to true at the Go
// level but break the documented 0/1 wire contract on disk. The schema's
// column type is BIGINT on both dialects so a plain int64 scan is portable.
func assertMegaBackupMetadataDBBackedUpOnDisk(t *testing.T, database *DB, id, want int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT metadata_db_backed_up FROM mega_backup_history WHERE id = ?")
	var got int64
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("probing mega_backup_history.metadata_db_backed_up for id %d: %v", id, err)
	}
	if got != want {
		t.Fatalf("mega_backup_history.metadata_db_backed_up for id %d = %d, want %d", id, got, want)
	}
}

// assertMegaBackupStatusOnDisk pins the raw status string stored on disk
// for a mega_backup_history row. The Go read path passes status through
// unchanged, so an empty caller-supplied Status round-trips as "" — this
// probe pins that the schema's NOT NULL DEFAULT 'pending' does NOT kick
// in (CreateHistory binds record.Status directly rather than letting the
// default fire). A future regression that started reading the schema
// default — or auto-correcting empty status like BackupRepository does
// for BackupStatusRunning — would be caught here.
func assertMegaBackupStatusOnDisk(t *testing.T, database *DB, id int64, want string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT status FROM mega_backup_history WHERE id = ?")
	var got string
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("probing mega_backup_history.status for id %d: %v", id, err)
	}
	if got != want {
		t.Fatalf("mega_backup_history.status for id %d = %q, want %q", id, got, want)
	}
}

// assertMegaBackupHistoryFields pins every round-tripped field on a
// MegaBackupRecord read back from the database. ID is checked too (the
// caller asserts id > 0 from the Create path; this nails down the read
// path returning the same id). Pointer-nilness on CompletedAt is split
// into the same three cases used by the backup contract test.
func assertMegaBackupHistoryFields(t *testing.T, got, want *models.MegaBackupRecord) {
	t.Helper()

	if got == nil {
		t.Fatal("mega backup record = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("mega backup.ID = %d, want %d", got.ID, want.ID)
	}
	if got.SourcePath != want.SourcePath {
		t.Fatalf("mega backup.SourcePath = %q, want %q", got.SourcePath, want.SourcePath)
	}
	if got.DestinationPath != want.DestinationPath {
		t.Fatalf("mega backup.DestinationPath = %q, want %q", got.DestinationPath, want.DestinationPath)
	}
	if got.BackupType != want.BackupType {
		t.Fatalf("mega backup.BackupType = %q, want %q", got.BackupType, want.BackupType)
	}
	if got.Status != want.Status {
		t.Fatalf("mega backup.Status = %q, want %q", got.Status, want.Status)
	}
	if got.TotalFiles != want.TotalFiles {
		t.Fatalf("mega backup.TotalFiles = %d, want %d", got.TotalFiles, want.TotalFiles)
	}
	if got.TotalSize != want.TotalSize {
		t.Fatalf("mega backup.TotalSize = %d, want %d", got.TotalSize, want.TotalSize)
	}
	if got.FilesCopied != want.FilesCopied {
		t.Fatalf("mega backup.FilesCopied = %d, want %d", got.FilesCopied, want.FilesCopied)
	}
	if got.BytesCopied != want.BytesCopied {
		t.Fatalf("mega backup.BytesCopied = %d, want %d", got.BytesCopied, want.BytesCopied)
	}
	if got.FilesSkipped != want.FilesSkipped {
		t.Fatalf("mega backup.FilesSkipped = %d, want %d", got.FilesSkipped, want.FilesSkipped)
	}
	if got.MetadataDBBackedUp != want.MetadataDBBackedUp {
		t.Fatalf("mega backup.MetadataDBBackedUp = %v, want %v", got.MetadataDBBackedUp, want.MetadataDBBackedUp)
	}
	if got.VerificationStatus != want.VerificationStatus {
		t.Fatalf("mega backup.VerificationStatus = %q, want %q", got.VerificationStatus, want.VerificationStatus)
	}
	if got.VerificationDetails != want.VerificationDetails {
		t.Fatalf("mega backup.VerificationDetails = %q, want %q", got.VerificationDetails, want.VerificationDetails)
	}
	if got.ErrorMessage != want.ErrorMessage {
		t.Fatalf("mega backup.ErrorMessage = %q, want %q", got.ErrorMessage, want.ErrorMessage)
	}
	if got.StartedAt.Time.UnixMilli() != want.StartedAt.Time.UnixMilli() {
		t.Fatalf("mega backup.StartedAt = %d, want %d",
			got.StartedAt.Time.UnixMilli(), want.StartedAt.Time.UnixMilli())
	}
	switch {
	case got.CompletedAt == nil && want.CompletedAt == nil:
		// ok
	case got.CompletedAt == nil || want.CompletedAt == nil:
		t.Fatalf("mega backup.CompletedAt nil mismatch: got = %v, want = %v", got.CompletedAt, want.CompletedAt)
	default:
		if got.CompletedAt.Time.UnixMilli() != want.CompletedAt.Time.UnixMilli() {
			t.Fatalf("mega backup.CompletedAt = %d, want %d",
				got.CompletedAt.Time.UnixMilli(), want.CompletedAt.Time.UnixMilli())
		}
	}
	if got.DurationMs != want.DurationMs {
		t.Fatalf("mega backup.DurationMs = %d, want %d", got.DurationMs, want.DurationMs)
	}
}

func runMegaBackupRetentionContract(t *testing.T, database *DB) {
	t.Helper()
	ctx := t.Context()
	repo := NewMegaBackupRepository(database)
	records := []struct {
		name, status, verification string
		total                      int64
		paths                      []string
		metadata                   bool
	}{
		{name: "old files-only", status: "completed", total: 1, paths: []string{"old.epub"}},
		{name: "old with metadata", status: "completed", total: 1, paths: []string{"old.epub"}, metadata: true},
		{name: "new metadata-only", status: "completed", verification: "passed", metadata: true},
		{name: "new files-only", status: "completed", total: 1, paths: []string{"new.epub"}},
		{name: "incomplete", status: "completed", verification: "passed", total: 2, paths: []string{"one.epub"}, metadata: true},
		{name: "duplicate", status: "completed", total: 2, paths: []string{"one.epub", "one.epub"}, metadata: true},
		{name: "failed verification", status: "completed", verification: "failed", metadata: true},
		{name: "verification error", status: "completed", verification: "error", metadata: true},
		{name: "running", status: "running", metadata: true},
		{name: "failed", status: "failed", metadata: true},
		{name: "empty without metadata", status: "completed"},
	}

	var recoverable []MegaBackupSnapshot
	for i, item := range records {
		record := &models.MegaBackupRecord{
			SourcePath: megaBackupContractSourcePathPrefix + item.name, DestinationPath: item.name,
			BackupType: "manual", Status: item.status, VerificationStatus: item.verification, TotalFiles: item.total,
			MetadataDBBackedUp: item.metadata, StartedAt: models.FromUnixMilli(1_700_000_000_000 + int64(i)),
		}
		id, err := repo.CreateHistory(ctx, record)
		if err != nil {
			t.Fatal(err)
		}
		if i < 4 {
			candidate := MegaBackupSnapshot{
				ID: id, DestinationPath: record.DestinationPath, MetadataDBBackedUp: item.metadata, TotalFiles: item.total,
			}
			if len(item.paths) > 0 {
				candidate.FirstRelativePath = item.paths[0]
			}
			recoverable = append(recoverable, candidate)
		}
		var manifest []models.MegaBackupManifestEntry
		for _, path := range item.paths {
			manifest = append(manifest, models.MegaBackupManifestEntry{RelativePath: path, FilePath: path, ModTime: models.Now()})
		}
		if err := repo.CreateManifestEntries(ctx, id, manifest); err != nil {
			t.Fatal(err)
		}
	}

	slices.Reverse(recoverable)
	got, err := repo.ListRetentionCandidates(ctx)
	if err != nil || !slices.Equal(got, recoverable) {
		t.Fatalf("retention candidates = %+v, %v, want %+v", got, err, recoverable)
	}
}
