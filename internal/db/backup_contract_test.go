package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	backupContractSlug            = "backup"
	backupContractFilenamePrefix  = "contract.backup."
	backupContractFilenamePattern = backupContractFilenamePrefix + "%"
)

func TestBackupRepositoryContract(t *testing.T) {
	runRepositoryContract(t, backupContractSlug, func(t *testing.T, database *DB) {
		cleanBackupContractTables(t, database)
		t.Cleanup(func() {
			cleanBackupContractTables(t, database)
		})
		runBackupRepositoryContract(t, database)
	})
}

func cleanBackupContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, backupContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM backup_history WHERE filename LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract filename pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, backupContractFilenamePattern); err != nil {
		t.Fatalf("cleaning backup history contract table with %q: %v", query, err)
	}
}

func runBackupRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewBackupRepository(database)

	assertBackupNotFound(t, repo, -1)

	// Create() must reject nil records before touching the database.
	if id, err := repo.Create(ctx, nil); err == nil || id != 0 {
		t.Fatalf("Create(nil) = (%d, %v), want (0, non-nil error)", id, err)
	}

	// Create() must reject records with a disallowed Status (the validation
	// switch only permits "" and BackupStatusRunning at insertion time).
	rejected := &models.BackupRecord{
		Filename:  backupContractFilenamePrefix + "rejected",
		Type:      "manual",
		Status:    "weird",
		StartedAt: models.FromUnixMilli(1_700_000_000_500),
	}
	if id, err := repo.Create(ctx, rejected); err == nil || id != 0 {
		t.Fatalf("Create(weird status) = (%d, %v), want (0, non-nil error)", id, err)
	}
	if rejected.ID != 0 {
		t.Fatalf("Create(weird status) left record.ID = %d, want 0", rejected.ID)
	}
	// Belt-and-braces: confirm the rejected status didn't leak a row into the
	// table even though Create returned an error. A regression that ran the
	// INSERT before validating Status would still satisfy the error-return
	// assertion above but fail this probe.
	assertBackupRowCount(t, database, rejected.Filename, 0)

	// Non-contract decoy row keeps the List-isolation logic exercised even when
	// no migration seeds this table. Use a deterministic timestamp; the
	// contract rows below sort strictly older so they end up at the tail of
	// the ORDER BY started_at DESC page and pagination uses offset =
	// baselineTotal to land on them.
	decoy := &models.BackupRecord{
		Filename:  "seed.decoy.backup",
		Type:      "manual",
		Status:    models.BackupStatusRunning,
		StartedAt: models.FromUnixMilli(1_700_000_000_000),
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	// Capture the seed-relative total so the pagination assertions stay stable
	// regardless of any pre-existing rows in this table.
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}

	// Contract rows sort STRICTLY OLDER than every pre-existing row (decoy
	// + anything a future migration seeds) so the offset = baselineTotal
	// pagination assertion below remains seed-resilient. Within the contract
	// rows we want first.startedAt < second.startedAt < third.startedAt, so
	// DESC order yields third, second, first.
	// Spacing leaves room for the Update happy path to bump second's
	// started_at without overtaking third's, so the post-update pagination
	// order remains third -> second -> first.
	// third  = minStartedAt - 1
	// second = minStartedAt - 10
	// first  = minStartedAt - 20
	minStartedAt := minBackupStartedAtMillis(t, database)
	thirdStartedAt := minStartedAt - 1
	secondStartedAt := minStartedAt - 10
	firstStartedAt := minStartedAt - 20

	first := &models.BackupRecord{
		Filename:  backupContractFilenamePrefix + "alpha",
		SizeBytes: 0,
		Type:      "manual",
		// Empty status must be auto-corrected to BackupStatusRunning by the
		// Create-time validation switch; round-tripping confirms it.
		Status:    "",
		StartedAt: models.FromUnixMilli(firstStartedAt),
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) record.ID = %d, want %d", first.ID, firstID)
	}
	if first.Status != models.BackupStatusRunning {
		t.Fatalf("Create(first) record.Status = %q, want %q after empty-status auto-correction", first.Status, models.BackupStatusRunning)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertBackupFields(t, got, first)

	// Raw probes confirm that empty ErrorMessage/Notes and a nil CompletedAt
	// actually persist as SQL NULL on disk. CASE WHEN ... IS NULL THEN 1 ELSE 0
	// END normalizes SQLite (integer) and Postgres (boolean) results into a
	// portable integer that scans cleanly on both dialects.
	assertBackupColumnIsNull(t, database, firstID, "completed_at")
	assertBackupColumnIsNull(t, database, firstID, "error_message")
	assertBackupColumnIsNull(t, database, firstID, "notes")

	second := &models.BackupRecord{
		Filename:     backupContractFilenamePrefix + "beta",
		SizeBytes:    1024,
		Type:         "manual",
		Status:       models.BackupStatusRunning,
		StartedAt:    models.FromUnixMilli(secondStartedAt),
		CompletedAt:  nil,
		ErrorMessage: "boom",
		Notes:        "explicit",
	}
	third := &models.BackupRecord{
		Filename:  backupContractFilenamePrefix + "gamma",
		SizeBytes: 2048,
		Type:      "manual",
		Status:    models.BackupStatusRunning,
		StartedAt: models.FromUnixMilli(thirdStartedAt),
	}
	for _, record := range []*models.BackupRecord{second, third} {
		if _, err := repo.Create(ctx, record); err != nil {
			t.Fatalf("Create(%q) returned error: %v", record.Filename, err)
		}
	}

	gotThird, err := repo.GetByID(ctx, third.ID)
	if err != nil {
		t.Fatalf("GetByID(third) returned error: %v", err)
	}
	assertBackupFields(t, gotThird, third)

	// Update happy path: change every field including setting CompletedAt to
	// a non-nil pointer and populating ErrorMessage and Notes.
	completed := models.FromUnixMilli(1_700_000_001_000)
	second.Filename = backupContractFilenamePrefix + "beta.updated"
	second.SizeBytes = 4096
	second.Type = "auto"
	second.Status = models.BackupStatusCompleted
	// Bumped between first and third so the post-update DESC pagination
	// order remains third -> second -> first.
	second.StartedAt = models.FromUnixMilli(secondStartedAt + 1)
	second.CompletedAt = &completed
	second.ErrorMessage = "boom-updated"
	second.Notes = "explicit-updated"
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second) returned error: %v", err)
	}
	gotSecond, err := repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(updated second) returned error: %v", err)
	}
	assertBackupFields(t, gotSecond, second)
	// Raw probes pin the populated-write branch. assertBackupFields round-trips
	// through sql.NullString, which collapses NULL and "" to "" on read, so a
	// regression that wrote NULL on a populated path would still pass the
	// field-equality check above without these companion probes.
	assertBackupColumnIsNotNull(t, database, second.ID, "completed_at")
	assertBackupColumnIsNotNull(t, database, second.ID, "error_message")
	assertBackupColumnIsNotNull(t, database, second.ID, "notes")

	// Update on a missing ID must surface ErrNotFound (wrapped).
	missing := *second
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// Update clearing nullables: clearing CompletedAt to nil and string fields
	// to empty must write NULL on disk (verified via raw probes).
	second.CompletedAt = nil
	second.ErrorMessage = ""
	second.Notes = ""
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second clearing nullables) returned error: %v", err)
	}
	gotSecond, err = repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(cleared second) returned error: %v", err)
	}
	assertBackupFields(t, gotSecond, second)
	assertBackupColumnIsNull(t, database, second.ID, "completed_at")
	assertBackupColumnIsNull(t, database, second.ID, "error_message")
	assertBackupColumnIsNull(t, database, second.ID, "notes")

	// Pagination: started_at DESC puts third > second > first; the decoy and
	// any pre-existing rows sit before the contract rows in baselineTotal.
	page, total, err := repo.List(ctx, 2, baselineTotal)
	if err != nil {
		t.Fatalf("List(first page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(first page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 2 {
		t.Fatalf("List(first page) len = %d, want 2", len(page))
	}
	if page[0].ID != third.ID || page[1].ID != second.ID {
		t.Fatalf("List(first page) ids = [%d, %d], want [%d, %d]", page[0].ID, page[1].ID, third.ID, second.ID)
	}

	page, total, err = repo.List(ctx, 2, baselineTotal+2)
	if err != nil {
		t.Fatalf("List(second page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(second page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("List(second page) = %+v, want only record id %d", page, first.ID)
	}

	// Clamp coverage: negative limit/offset clamps to (20, 0). The total must
	// reflect every row, and since baselineTotal+3 fits comfortably under the
	// 20-row clamp we can pin the exact returned length — pinning equality
	// also confirms the negative-offset clamp didn't accidentally skip rows.
	clamped, clampedTotal, err := repo.List(ctx, -1, -1)
	if err != nil {
		t.Fatalf("List(-1, -1) returned error: %v", err)
	}
	if clampedTotal != baselineTotal+3 {
		t.Fatalf("List(-1, -1) total = %d, want %d", clampedTotal, baselineTotal+3)
	}
	if len(clamped) != baselineTotal+3 {
		t.Fatalf("List(-1, -1) len = %d, want %d", len(clamped), baselineTotal+3)
	}

	// Upper clamp: 5000 must clamp to 1000. baselineTotal+3 fits well under
	// the cap so we pin the exact returned length while still asserting
	// len <= 1000 to document the clamp intent if the table ever grows.
	upperPage, upperTotal, err := repo.List(ctx, 5000, 0)
	if err != nil {
		t.Fatalf("List(5000, 0) returned error: %v", err)
	}
	if upperTotal != baselineTotal+3 {
		t.Fatalf("List(5000, 0) total = %d, want %d", upperTotal, baselineTotal+3)
	}
	if len(upperPage) != baselineTotal+3 {
		t.Fatalf("List(5000, 0) len = %d, want %d", len(upperPage), baselineTotal+3)
	}
	if len(upperPage) > 1000 {
		t.Fatalf("List(5000, 0) len = %d, want <= 1000 (clamp ceiling)", len(upperPage))
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertBackupNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func minBackupStartedAtMillis(t *testing.T, database *DB) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT MIN(started_at) FROM backup_history")
	var minStartedAt sql.NullInt64
	//#nosec G701 -- query is test-owned and contains no caller-controlled text; dialect placeholder rewriting is a no-op for this query shape
	if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&minStartedAt); err != nil {
		t.Fatalf("reading minimum backup started_at with %q: %v", query, err)
	}
	// MIN over an empty table returns SQL NULL on both SQLite and Postgres.
	// Surface that explicitly so a caller-ordering regression that calls this
	// before any row exists fails with a clear message instead of an opaque
	// Scan error on a nil-into-int64 conversion.
	if !minStartedAt.Valid {
		t.Fatalf("minimum backup started_at is NULL (backup_history is empty); cannot derive deterministic contract timestamps")
	}
	return minStartedAt.Int64
}

func assertBackupColumnIsNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	// CASE WHEN <col> IS NULL THEN 1 ELSE 0 END returns an integer on SQLite
	// and Postgres alike, sidestepping the bool-vs-int driver split for the
	// raw IS NULL probe. The loans contract test uses the simpler `SELECT col
	// IS NULL` scanned into bool because its dialects' drivers happen to
	// agree on the bool decode for that expression; we keep the explicit
	// CASE-WHEN shape here so the probe stays portable without relying on
	// that driver-specific coincidence.
	query := database.Dialect().RewritePlaceholders("SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM backup_history WHERE id = ?")
	var isNull int
	//#nosec G701 -- query is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing backup_history.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 1 {
		t.Fatalf("backup_history.%s for id %d is not NULL (got %d), want NULL on disk", column, id, isNull)
	}
}

// assertBackupColumnIsNotNull is the companion to assertBackupColumnIsNull.
// assertBackupFields collapses NULL and "" into "" via sql.NullString on the
// read path, so a regression that wrote NULL on a populated Update path would
// still pass field-equality assertions; only this raw probe pins it. Uses the
// same CASE WHEN ... THEN 1 ELSE 0 END shape so the driver-portability
// rationale above applies identically here.
func assertBackupColumnIsNotNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM backup_history WHERE id = ?")
	var isNull int
	//#nosec G701 -- query is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing backup_history.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 0 {
		t.Fatalf("backup_history.%s for id %d is NULL, want non-NULL stored value", column, id)
	}
}

// assertBackupRowCount probes the number of rows in backup_history with the
// given filename. Used to confirm rejected-status Create calls do not leak
// rows into the table.
func assertBackupRowCount(t *testing.T, database *DB, filename string, want int) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM backup_history WHERE filename = ?")
	var got int
	//#nosec G701 -- query is test-owned and contains no caller-controlled text; filename is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, filename).Scan(&got); err != nil {
		t.Fatalf("counting backup_history rows for filename %q: %v", filename, err)
	}
	if got != want {
		t.Fatalf("backup_history row count for filename %q = %d, want %d", filename, got, want)
	}
}

func assertBackupFields(t *testing.T, got, want *models.BackupRecord) {
	t.Helper()

	if got == nil {
		t.Fatal("backup record = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("backup.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Filename != want.Filename {
		t.Fatalf("backup.Filename = %q, want %q", got.Filename, want.Filename)
	}
	if got.SizeBytes != want.SizeBytes {
		t.Fatalf("backup.SizeBytes = %d, want %d", got.SizeBytes, want.SizeBytes)
	}
	if got.Type != want.Type {
		t.Fatalf("backup.Type = %q, want %q", got.Type, want.Type)
	}
	if got.Status != want.Status {
		t.Fatalf("backup.Status = %q, want %q", got.Status, want.Status)
	}
	if got.StartedAt.Time.UnixMilli() != want.StartedAt.Time.UnixMilli() {
		t.Fatalf("backup.StartedAt = %d, want %d", got.StartedAt.Time.UnixMilli(), want.StartedAt.Time.UnixMilli())
	}
	switch {
	case got.CompletedAt == nil && want.CompletedAt == nil:
		// ok
	case got.CompletedAt == nil || want.CompletedAt == nil:
		t.Fatalf("backup.CompletedAt nil mismatch: got = %v, want = %v", got.CompletedAt, want.CompletedAt)
	default:
		if got.CompletedAt.Time.UnixMilli() != want.CompletedAt.Time.UnixMilli() {
			t.Fatalf("backup.CompletedAt = %d, want %d", got.CompletedAt.Time.UnixMilli(), want.CompletedAt.Time.UnixMilli())
		}
	}
	if got.ErrorMessage != want.ErrorMessage {
		t.Fatalf("backup.ErrorMessage = %q, want %q", got.ErrorMessage, want.ErrorMessage)
	}
	if got.Notes != want.Notes {
		t.Fatalf("backup.Notes = %q, want %q", got.Notes, want.Notes)
	}
}

func assertBackupNotFound(t *testing.T, repo *BackupRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) record = %+v, want nil", id, got)
	}
}
