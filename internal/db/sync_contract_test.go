package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	syncContractSlug                 = "sync"
	syncContractConfigNamePrefix     = "Contract Sync Config "
	syncContractConfigNamePattern    = syncContractConfigNamePrefix + "%"
	syncContractEventFileNamePrefix  = "contract-sync-event-"
	syncContractEventFileNamePattern = syncContractEventFileNamePrefix + "%"
	syncContractBookTitlePrefix      = "Contract Sync Book "
	syncContractBookTitlePattern     = syncContractBookTitlePrefix + "%"
	syncContractDecoyConfigName      = "seed.decoy.sync.config"
	// The decoy event keeps the contract event file-name prefix so the
	// LIKE-based cleanup in cleanSyncContractTables scoops it up too —
	// the decoy is distinguished by living under the decoy CONFIG (whose
	// name is NOT contract-prefixed), not by an out-of-band file_name.
	syncContractDecoyEventFileName = syncContractEventFileNamePrefix + "decoy"
)

// TestSyncRepositoryContract exercises SyncRepository against both SQLite
// (locally) and the CI-provisioned Postgres service via the shared
// repository contract harness. The slice pins the documented behaviors of
// the dual-DB conversion that replaced LastInsertId with `RETURNING id`
// and routed every statement through the dialect placeholder rewriter.
func TestSyncRepositoryContract(t *testing.T) {
	runRepositoryContract(t, syncContractSlug, func(t *testing.T, database *DB) {
		cleanSyncContractTables(t, database)
		t.Cleanup(func() {
			cleanSyncContractTables(t, database)
		})
		runSyncRepositoryContract(t, database)
	})
}

// cleanSyncContractTables removes every contract-tagged row this slice
// might have written. ebook_sync_events.config_id is ON DELETE SET NULL,
// so events MUST be cleaned BEFORE configs to deterministically catch
// manual (NULL config_id) events too — the children would otherwise be
// orphaned but not visible to the LIKE filter on the configs table.
// Books are wiped via title prefix; ebook_sync_events.book_id is ON
// DELETE SET NULL so the events table is already drained by the time the
// books DELETE runs.
func cleanSyncContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, syncContractSlug, "")

	eventsQuery := database.Dialect().RewritePlaceholders("DELETE FROM ebook_sync_events WHERE file_name LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract event file-name pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), eventsQuery, syncContractEventFileNamePattern); err != nil {
		t.Fatalf("cleaning sync event contract rows with %q: %v", eventsQuery, err)
	}

	configsQuery := database.Dialect().RewritePlaceholders("DELETE FROM ebook_sync_configs WHERE name LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract config-name pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), configsQuery, syncContractConfigNamePattern); err != nil {
		t.Fatalf("cleaning sync config contract rows with %q: %v", configsQuery, err)
	}

	booksQuery := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE title LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract book-title pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), booksQuery, syncContractBookTitlePattern); err != nil {
		t.Fatalf("cleaning sync contract books with %q: %v", booksQuery, err)
	}
}

func runSyncRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewSyncRepository(database)

	const missingID int64 = -1

	// --- Config lifecycle ------------------------------------------------

	// GetConfig(missing) → ErrNotFound.
	if got, err := repo.GetConfig(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetConfig(missing) error = %v, want ErrNotFound (got=%+v)", err, got)
	}

	// Insert a non-contract decoy that MUST survive every contract
	// operation. Its name is intentionally NOT prefixed so the cleanup
	// LIKE filter cannot reach it; it exercises List-isolation against
	// rows the slice did not write.
	decoyCfg := &models.EbookSyncConfig{
		Name:         syncContractDecoyConfigName,
		Method:       "folder_watch",
		FolderPath:   "/decoy",
		FilePatterns: "*.epub",
		IsActive:     true,
	}
	decoyCfgID, err := repo.CreateConfig(ctx, decoyCfg)
	if err != nil {
		t.Fatalf("CreateConfig(decoy) returned error: %v", err)
	}
	// Register cleanup IMMEDIATELY after success — before any other
	// assertion that could t.Fatal and leak the row. The decoy config
	// name is not contract-prefixed so the LIKE-based safety net in
	// cleanSyncContractTables cannot scoop it up.
	t.Cleanup(func() {
		query := database.Dialect().RewritePlaceholders("DELETE FROM ebook_sync_configs WHERE id = ?")
		//#nosec G701 -- decoy cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the decoy id is still bound as a parameter
		if _, err := database.Writer().ExecContext(context.Background(), query, decoyCfgID); err != nil {
			t.Errorf("cleaning sync contract decoy config %d: %v", decoyCfgID, err)
		}
	})
	if decoyCfgID <= 0 {
		t.Fatalf("CreateConfig(decoy) id = %d, want > 0", decoyCfgID)
	}

	// Decoy event under the decoy config: an additional non-contract row
	// that exercises List(configID > 0) isolation later. Status =
	// "pending" with nil CompletedAt is the coherent "seed baseline" pair
	// (a "completed" status with nil CompletedAt would mis-read as a
	// completed sync that never finished).
	decoyEvt := &models.EbookSyncEvent{
		ConfigID: &decoyCfgID,
		Source:   "folder_watch",
		FileName: syncContractDecoyEventFileName,
		Format:   "epub",
		Status:   "pending",
	}
	if _, err := repo.CreateEvent(ctx, decoyEvt); err != nil {
		t.Fatalf("CreateEvent(decoy under decoy cfg) returned error: %v", err)
	}
	// Register cleanup IMMEDIATELY after success — even though the new
	// decoy file_name now matches the contract LIKE prefix and the
	// table-wide cleanup would scoop it up, an explicit per-id cleanup
	// keeps the safety net tight if the prefix is ever retuned.
	t.Cleanup(func() {
		query := database.Dialect().RewritePlaceholders("DELETE FROM ebook_sync_events WHERE id = ?")
		//#nosec G701 -- decoy cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the decoy event id is still bound as a parameter
		if _, err := database.Writer().ExecContext(context.Background(), query, decoyEvt.ID); err != nil {
			t.Errorf("cleaning sync contract decoy event %d: %v", decoyEvt.ID, err)
		}
	})

	// Capture seed-relative baseline counts for set-membership /
	// pagination assertions later. The contract is to assert deltas, not
	// absolute totals, so future migrations that seed configs or events
	// can't break the slice.
	baselineConfigs, err := repo.ListConfigs(ctx)
	if err != nil {
		t.Fatalf("ListConfigs(baseline) returned error: %v", err)
	}
	baselineConfigCount := len(baselineConfigs)
	_, baselineEventTotal, err := repo.ListEvents(ctx, 0, 1, 0)
	if err != nil {
		t.Fatalf("ListEvents(baseline) returned error: %v", err)
	}

	// CreateConfig happy path: all fields populated, default timestamps.
	wallBefore := time.Now()
	full := &models.EbookSyncConfig{
		Name:          syncContractConfigNamePrefix + "Alpha",
		Method:        "folder_watch",
		FolderPath:    "/srv/inbox/alpha",
		FilePatterns:  "*.epub,*.pdf",
		WebhookSecret: "alpha-secret",
		IsActive:      true,
	}
	fullID, err := repo.CreateConfig(ctx, full)
	wallAfter := time.Now()
	if err != nil {
		t.Fatalf("CreateConfig(full) returned error: %v", err)
	}
	if fullID <= 0 {
		t.Fatalf("CreateConfig(full) id = %d, want > 0", fullID)
	}
	if full.ID != fullID {
		t.Fatalf("CreateConfig(full) cfg.ID = %d, want %d", full.ID, fullID)
	}
	// Default-clock branch: zero CreatedAt/UpdatedAt must be populated
	// within 1s of the wall clock surrounding the call.
	assertWithinWindow(t, "CreateConfig(full).CreatedAt", full.CreatedAt.Time, wallBefore, wallAfter)
	assertWithinWindow(t, "CreateConfig(full).UpdatedAt", full.UpdatedAt.Time, wallBefore, wallAfter)
	// Raw on-disk probes pin the populated branches of nullString for
	// folder_path and webhook_secret. The Go read path normalizes NULL
	// into "" via sql.NullString, so only the raw probe catches a
	// regression that wrote NULL on a populated path.
	assertSyncConfigColumnIsNotNull(t, database, fullID, "folder_path")
	assertSyncConfigColumnIsNotNull(t, database, fullID, "webhook_secret")
	// Raw is_active probe: pin the BIGINT(1) encoding for IsActive=true.
	assertSyncConfigIsActiveOnDisk(t, database, fullID, 1)

	// CreateConfig preserves non-zero caller timestamps. A regression
	// that always overwrites CreatedAt/UpdatedAt with models.Now() would
	// silently break the documented contract; the far-past timestamp
	// makes the regression observable.
	pinnedCreated := models.FromUnixMilli(1_500_000_000_000)
	pinnedUpdated := models.FromUnixMilli(1_500_000_001_000)
	preserved := &models.EbookSyncConfig{
		Name:         syncContractConfigNamePrefix + "Preserved",
		Method:       "webhook",
		FilePatterns: "*.epub",
		IsActive:     false,
		CreatedAt:    pinnedCreated,
		UpdatedAt:    pinnedUpdated,
	}
	if _, err := repo.CreateConfig(ctx, preserved); err != nil {
		t.Fatalf("CreateConfig(preserved) returned error: %v", err)
	}
	if preserved.CreatedAt.Time.UnixMilli() != pinnedCreated.Time.UnixMilli() {
		t.Fatalf("CreateConfig(preserved) overwrote CreatedAt: got=%d want=%d",
			preserved.CreatedAt.Time.UnixMilli(), pinnedCreated.Time.UnixMilli())
	}
	if preserved.UpdatedAt.Time.UnixMilli() != pinnedUpdated.Time.UnixMilli() {
		t.Fatalf("CreateConfig(preserved) overwrote UpdatedAt: got=%d want=%d",
			preserved.UpdatedAt.Time.UnixMilli(), pinnedUpdated.Time.UnixMilli())
	}
	gotPreserved, err := repo.GetConfig(ctx, preserved.ID)
	if err != nil {
		t.Fatalf("GetConfig(preserved) returned error: %v", err)
	}
	if gotPreserved.CreatedAt.Time.UnixMilli() != pinnedCreated.Time.UnixMilli() {
		t.Fatalf("GetConfig(preserved).CreatedAt = %d, want %d",
			gotPreserved.CreatedAt.Time.UnixMilli(), pinnedCreated.Time.UnixMilli())
	}
	// Pin UpdatedAt preservation on the read-back path too. The in-memory
	// preserved.UpdatedAt assertion above catches Go-side mutation; this
	// catches a regression that overwrites UpdatedAt only on the DB write
	// path while the in-memory struct stays correct.
	if gotPreserved.UpdatedAt.Time.UnixMilli() != pinnedUpdated.Time.UnixMilli() {
		t.Fatalf("GetConfig(preserved).UpdatedAt = %d, want %d",
			gotPreserved.UpdatedAt.Time.UnixMilli(), pinnedUpdated.Time.UnixMilli())
	}
	// Raw is_active probe: pin the BIGINT(0) encoding for IsActive=false.
	assertSyncConfigIsActiveOnDisk(t, database, preserved.ID, 0)

	// CreateConfig with EMPTY FolderPath AND empty WebhookSecret writes
	// SQL NULL on disk per nullString(""). Raw probes pin both branches.
	emptyNulls := &models.EbookSyncConfig{
		Name:         syncContractConfigNamePrefix + "EmptyNulls",
		Method:       "folder_watch",
		FilePatterns: "*.epub",
		IsActive:     true,
	}
	if _, err := repo.CreateConfig(ctx, emptyNulls); err != nil {
		t.Fatalf("CreateConfig(emptyNulls) returned error: %v", err)
	}
	assertSyncConfigColumnIsNull(t, database, emptyNulls.ID, "folder_path")
	assertSyncConfigColumnIsNull(t, database, emptyNulls.ID, "webhook_secret")

	// GetConfig round-trip via the field comparison helper.
	gotFull, err := repo.GetConfig(ctx, fullID)
	if err != nil {
		t.Fatalf("GetConfig(full) returned error: %v", err)
	}
	assertSyncConfigFields(t, gotFull, full)

	// ListConfigs delta + ORDER BY id (insertion order). The decoy
	// stays in the slice; only the contract rows are deltas.
	listed, err := repo.ListConfigs(ctx)
	if err != nil {
		t.Fatalf("ListConfigs() returned error: %v", err)
	}
	if len(listed) != baselineConfigCount+3 {
		t.Fatalf("ListConfigs() len = %d, want %d (decoy + 3 contract)", len(listed), baselineConfigCount+3)
	}
	// ORDER BY id ASC: scan strictly ascending.
	for i := 1; i < len(listed); i++ {
		if listed[i-1].ID >= listed[i].ID {
			t.Fatalf("ListConfigs() ids not strictly ascending at index %d: %d >= %d",
				i, listed[i-1].ID, listed[i].ID)
		}
	}
	// Decoy must be present.
	if !syncConfigsContain(listed, decoyCfgID) {
		t.Fatalf("ListConfigs() missing decoy config id %d; cleanup misfired", decoyCfgID)
	}
	// Contract rows must be present.
	for _, id := range []int64{fullID, preserved.ID, emptyNulls.ID} {
		if !syncConfigsContain(listed, id) {
			t.Fatalf("ListConfigs() missing contract config id %d", id)
		}
	}

	// UpdateConfig happy path: flip IsActive true→false AND clear
	// FolderPath/WebhookSecret to NULL on disk. Inject a deterministic
	// past updated_at so the post-update wall-clock assertion can't
	// silently pass when the test runs faster than the storage clock
	// resolution.
	const forcedPastMillis int64 = 1_400_000_000_000
	forceSyncConfigUpdatedAt(t, database, fullID, forcedPastMillis)
	preUpdate, err := repo.GetConfig(ctx, fullID)
	if err != nil {
		t.Fatalf("GetConfig(full pre-update) returned error: %v", err)
	}
	if preUpdate.UpdatedAt.Time.UnixMilli() != forcedPastMillis {
		t.Fatalf("forceSyncConfigUpdatedAt did not stick: got=%d want=%d",
			preUpdate.UpdatedAt.Time.UnixMilli(), forcedPastMillis)
	}
	full.IsActive = false
	full.FolderPath = ""
	full.WebhookSecret = ""
	full.FilePatterns = "*.epub"
	if err := repo.UpdateConfig(ctx, full); err != nil {
		t.Fatalf("UpdateConfig(full clear) returned error: %v", err)
	}
	gotFullCleared, err := repo.GetConfig(ctx, fullID)
	if err != nil {
		t.Fatalf("GetConfig(full post-clear) returned error: %v", err)
	}
	if gotFullCleared.IsActive {
		t.Fatalf("UpdateConfig did not flip IsActive to false: got cfg=%+v", gotFullCleared)
	}
	assertSyncConfigColumnIsNull(t, database, fullID, "folder_path")
	assertSyncConfigColumnIsNull(t, database, fullID, "webhook_secret")
	assertSyncConfigIsActiveOnDisk(t, database, fullID, 0)
	if !gotFullCleared.UpdatedAt.Time.After(preUpdate.UpdatedAt.Time) {
		t.Fatalf("UpdateConfig did not advance UpdatedAt: pre=%d post=%d",
			preUpdate.UpdatedAt.Time.UnixMilli(), gotFullCleared.UpdatedAt.Time.UnixMilli())
	}
	// Pin that UpdateConfig does NOT overwrite CreatedAt. The current
	// source omits created_at from the UPDATE SET list; a regression that
	// added `created_at = ?` would overwrite the original timestamp and
	// the assertions above would not catch it.
	if gotFullCleared.CreatedAt.Time.UnixMilli() != preUpdate.CreatedAt.Time.UnixMilli() {
		t.Fatalf("UpdateConfig overwrote CreatedAt: pre=%d post=%d",
			preUpdate.CreatedAt.Time.UnixMilli(), gotFullCleared.CreatedAt.Time.UnixMilli())
	}

	// UpdateConfig toggle BACK to populated values. Pins the populated
	// branches of nullString for the same columns after a prior clear.
	full.IsActive = true
	full.FolderPath = "/srv/inbox/alpha2"
	full.WebhookSecret = "alpha-secret-2"
	if err := repo.UpdateConfig(ctx, full); err != nil {
		t.Fatalf("UpdateConfig(full repopulate) returned error: %v", err)
	}
	assertSyncConfigColumnIsNotNull(t, database, fullID, "folder_path")
	assertSyncConfigColumnIsNotNull(t, database, fullID, "webhook_secret")
	assertSyncConfigIsActiveOnDisk(t, database, fullID, 1)

	// UpdateConfig(missing) → ErrNotFound.
	missing := *full
	missing.ID = missingID
	if err := repo.UpdateConfig(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateConfig(missing) error = %v, want ErrNotFound", err)
	}

	// DeleteConfig happy path + GetConfig(deleted) → ErrNotFound.
	if err := repo.DeleteConfig(ctx, emptyNulls.ID); err != nil {
		t.Fatalf("DeleteConfig(emptyNulls) returned error: %v", err)
	}
	if got, err := repo.GetConfig(ctx, emptyNulls.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetConfig(deleted) error = %v, want ErrNotFound (got=%+v)", err, got)
	}
	// Double-delete → ErrNotFound.
	if err := repo.DeleteConfig(ctx, emptyNulls.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteConfig(deleted again) error = %v, want ErrNotFound", err)
	}
	// DeleteConfig(missing) → ErrNotFound.
	if err := repo.DeleteConfig(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteConfig(missing) error = %v, want ErrNotFound", err)
	}

	// --- Event lifecycle -------------------------------------------------

	// GetEvent(missing) → ErrNotFound.
	if got, err := repo.GetEvent(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEvent(missing) error = %v, want ErrNotFound (got=%+v)", err, got)
	}

	// CreateEvent happy path with explicit CreatedAt: the timestamp must
	// be preserved (CreatedAt zero-branch is exercised separately below).
	pinnedEventCreated := models.FromUnixMilli(1_700_000_000_000)
	evtFull := &models.EbookSyncEvent{
		ConfigID:  &fullID,
		Source:    "folder_watch",
		FilePath:  "/srv/inbox/alpha2/a.epub",
		FileName:  syncContractEventFileNamePrefix + "alpha-1",
		Format:    "epub",
		Status:    "pending",
		CreatedAt: pinnedEventCreated,
	}
	evtFullID, err := repo.CreateEvent(ctx, evtFull)
	if err != nil {
		t.Fatalf("CreateEvent(evtFull) returned error: %v", err)
	}
	if evtFullID <= 0 {
		t.Fatalf("CreateEvent(evtFull) id = %d, want > 0", evtFullID)
	}
	if evtFull.ID != evtFullID {
		t.Fatalf("CreateEvent(evtFull) evt.ID = %d, want %d", evtFull.ID, evtFullID)
	}
	if evtFull.CreatedAt.Time.UnixMilli() != pinnedEventCreated.Time.UnixMilli() {
		t.Fatalf("CreateEvent overwrote explicit CreatedAt: got=%d want=%d",
			evtFull.CreatedAt.Time.UnixMilli(), pinnedEventCreated.Time.UnixMilli())
	}

	// CreateEvent default-clock branch: zero CreatedAt is populated
	// within 1s of the wall clock.
	wallBeforeEvt := time.Now()
	evtDefault := &models.EbookSyncEvent{
		ConfigID: &fullID,
		Source:   "folder_watch",
		FileName: syncContractEventFileNamePrefix + "default-clock",
		Format:   "epub",
		Status:   "pending",
	}
	if _, err := repo.CreateEvent(ctx, evtDefault); err != nil {
		t.Fatalf("CreateEvent(evtDefault) returned error: %v", err)
	}
	wallAfterEvt := time.Now()
	assertWithinWindow(t, "CreateEvent(evtDefault).CreatedAt", evtDefault.CreatedAt.Time, wallBeforeEvt, wallAfterEvt)

	// CreateEvent with NIL ConfigID (manual event) and nil BookID and
	// empty FilePath/ErrorMessage AND nil CompletedAt — pin each column
	// writes SQL NULL on disk via paired raw probes. This is the manual
	// (NULL config_id) case that the cleanup catches via file_name LIKE.
	manualEvt := &models.EbookSyncEvent{
		ConfigID: nil,
		Source:   "manual",
		FileName: syncContractEventFileNamePrefix + "manual",
		Format:   "pdf",
		Status:   "pending",
	}
	if _, err := repo.CreateEvent(ctx, manualEvt); err != nil {
		t.Fatalf("CreateEvent(manual) returned error: %v", err)
	}
	assertSyncEventColumnIsNull(t, database, manualEvt.ID, "config_id")
	assertSyncEventColumnIsNull(t, database, manualEvt.ID, "book_id")
	assertSyncEventColumnIsNull(t, database, manualEvt.ID, "file_path")
	assertSyncEventColumnIsNull(t, database, manualEvt.ID, "error_message")
	assertSyncEventColumnIsNull(t, database, manualEvt.ID, "completed_at")

	// CreateEvent with EMPTY Status: the schema declares
	// `status TEXT NOT NULL DEFAULT 'pending'`, but the repository binds
	// evt.Status directly, which means an empty caller value bypasses the
	// schema default and stores the empty string on disk. Pin the
	// observed behavior via a raw probe so a future schema-default
	// reliance regression is caught.
	emptyStatusEvt := &models.EbookSyncEvent{
		ConfigID: &fullID,
		Source:   "manual",
		FileName: syncContractEventFileNamePrefix + "empty-status",
		Format:   "epub",
		Status:   "",
	}
	if _, err := repo.CreateEvent(ctx, emptyStatusEvt); err != nil {
		t.Fatalf("CreateEvent(emptyStatus) returned error: %v", err)
	}
	assertSyncEventStatusOnDisk(t, database, emptyStatusEvt.ID, "")

	// CreateEvent with non-nil ConfigID AND BookID — exercise the
	// populated branches of nullInt64Ptr/nullString.
	bookA := createSyncContractBook(t, database, "Alpha")
	completedTs := models.FromUnixMilli(1_700_000_010_000)
	populatedEvt := &models.EbookSyncEvent{
		ConfigID:     &fullID,
		Source:       "folder_watch",
		FilePath:     "/srv/inbox/alpha2/b.epub",
		FileName:     syncContractEventFileNamePrefix + "populated",
		Format:       "epub",
		Status:       "completed",
		BookID:       &bookA,
		ErrorMessage: "warn: cover missing",
		CreatedAt:    models.FromUnixMilli(1_700_000_009_000),
		CompletedAt:  &completedTs,
	}
	if _, err := repo.CreateEvent(ctx, populatedEvt); err != nil {
		t.Fatalf("CreateEvent(populated) returned error: %v", err)
	}
	assertSyncEventColumnIsNotNull(t, database, populatedEvt.ID, "config_id")
	assertSyncEventColumnIsNotNull(t, database, populatedEvt.ID, "book_id")
	assertSyncEventColumnIsNotNull(t, database, populatedEvt.ID, "file_path")
	assertSyncEventColumnIsNotNull(t, database, populatedEvt.ID, "error_message")
	assertSyncEventColumnIsNotNull(t, database, populatedEvt.ID, "completed_at")

	// Verify ON DELETE SET NULL for book_id: delete the book and re-fetch
	// the event. The event must survive with BookID == nil. A regression
	// that switched the FK to ON DELETE CASCADE (or wired the event read
	// path to drop NULL book_id rows) would be caught here.
	deleteBookQuery := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?")
	//#nosec G701 -- cascade test SQL is test-owned and only dialect placeholder rewriting changes it; book id is still bound as a parameter
	if _, err := database.Writer().ExecContext(ctx, deleteBookQuery, bookA); err != nil {
		t.Fatalf("DELETE FROM books WHERE id = %d returned error: %v", bookA, err)
	}
	gotEvtAfterBookDelete, err := repo.GetEvent(ctx, populatedEvt.ID)
	if err != nil {
		t.Fatalf("GetEvent(populated after book delete) returned error: %v", err)
	}
	if gotEvtAfterBookDelete.BookID != nil {
		t.Fatalf("ON DELETE SET NULL failed for book_id: got=%v, want nil", *gotEvtAfterBookDelete.BookID)
	}
	assertSyncEventColumnIsNull(t, database, populatedEvt.ID, "book_id")

	// Verify ON DELETE SET NULL for config_id: delete the config and
	// re-fetch the event. The event must survive with ConfigID == nil.
	// Use a fresh config + event so we don't disturb the already-deleted
	// book scenario above. The fresh config is contract-prefixed so
	// cleanup catches it.
	cfgForSetNull := &models.EbookSyncConfig{
		Name:         syncContractConfigNamePrefix + "SetNull",
		Method:       "folder_watch",
		FilePatterns: "*.epub",
		IsActive:     true,
	}
	if _, err := repo.CreateConfig(ctx, cfgForSetNull); err != nil {
		t.Fatalf("CreateConfig(cfgForSetNull) returned error: %v", err)
	}
	evtForSetNull := &models.EbookSyncEvent{
		ConfigID:  &cfgForSetNull.ID,
		Source:    "folder_watch",
		FileName:  syncContractEventFileNamePrefix + "setnull",
		Format:    "epub",
		Status:    "completed",
		CreatedAt: models.FromUnixMilli(1_700_000_011_000),
	}
	if _, err := repo.CreateEvent(ctx, evtForSetNull); err != nil {
		t.Fatalf("CreateEvent(evtForSetNull) returned error: %v", err)
	}
	if err := repo.DeleteConfig(ctx, cfgForSetNull.ID); err != nil {
		t.Fatalf("DeleteConfig(cfgForSetNull) returned error: %v", err)
	}
	gotEvtAfterCfgDelete, err := repo.GetEvent(ctx, evtForSetNull.ID)
	if err != nil {
		t.Fatalf("GetEvent(evtForSetNull after cfg delete) returned error: %v", err)
	}
	if gotEvtAfterCfgDelete.ConfigID != nil {
		t.Fatalf("ON DELETE SET NULL failed for config_id: got=%v, want nil", *gotEvtAfterCfgDelete.ConfigID)
	}
	assertSyncEventColumnIsNull(t, database, evtForSetNull.ID, "config_id")

	// UpdateEvent happy path: status + populate BookID + ErrorMessage +
	// CompletedAt. Use a fresh book whose id we then keep alive for the
	// duration of the update verification (the second update below
	// clears it back to NULL deterministically).
	bookB := createSyncContractBook(t, database, "Beta")
	completed2 := models.FromUnixMilli(1_700_000_020_000)
	evtDefault.Status = "completed"
	evtDefault.BookID = &bookB
	evtDefault.ErrorMessage = "ok"
	evtDefault.CompletedAt = &completed2
	if err := repo.UpdateEvent(ctx, evtDefault); err != nil {
		t.Fatalf("UpdateEvent(evtDefault populate) returned error: %v", err)
	}
	gotEvtDefault, err := repo.GetEvent(ctx, evtDefault.ID)
	if err != nil {
		t.Fatalf("GetEvent(evtDefault populated) returned error: %v", err)
	}
	if gotEvtDefault.Status != "completed" {
		t.Fatalf("UpdateEvent did not flip Status: got=%q, want completed", gotEvtDefault.Status)
	}
	if gotEvtDefault.BookID == nil || *gotEvtDefault.BookID != bookB {
		t.Fatalf("UpdateEvent did not populate BookID: got=%v, want %d", gotEvtDefault.BookID, bookB)
	}
	if gotEvtDefault.ErrorMessage != "ok" {
		t.Fatalf("UpdateEvent did not populate ErrorMessage: got=%q, want ok", gotEvtDefault.ErrorMessage)
	}
	if gotEvtDefault.CompletedAt == nil || gotEvtDefault.CompletedAt.Time.UnixMilli() != completed2.Time.UnixMilli() {
		t.Fatalf("UpdateEvent did not populate CompletedAt: got=%v, want %d",
			gotEvtDefault.CompletedAt, completed2.Time.UnixMilli())
	}
	assertSyncEventColumnIsNotNull(t, database, evtDefault.ID, "book_id")
	assertSyncEventColumnIsNotNull(t, database, evtDefault.ID, "error_message")
	assertSyncEventColumnIsNotNull(t, database, evtDefault.ID, "completed_at")

	// UpdateEvent CLEAR: nullable columns back to NULL.
	evtDefault.BookID = nil
	evtDefault.ErrorMessage = ""
	evtDefault.CompletedAt = nil
	if err := repo.UpdateEvent(ctx, evtDefault); err != nil {
		t.Fatalf("UpdateEvent(evtDefault clear) returned error: %v", err)
	}
	assertSyncEventColumnIsNull(t, database, evtDefault.ID, "book_id")
	assertSyncEventColumnIsNull(t, database, evtDefault.ID, "error_message")
	assertSyncEventColumnIsNull(t, database, evtDefault.ID, "completed_at")

	// UpdateEvent(missing) → ErrNotFound.
	missingEvt := *evtDefault
	missingEvt.ID = missingID
	if err := repo.UpdateEvent(ctx, &missingEvt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateEvent(missing) error = %v, want ErrNotFound", err)
	}

	// --- ListEvents pagination + filter contract -----------------------
	//
	// Force deterministic created_at on every contract event so the
	// ORDER BY created_at DESC assertion is race-free. evtForSetNull and
	// manualEvt and evtFull and evtDefault and populatedEvt all share
	// this table; assign strictly ascending pinned timestamps so the
	// DESC order is the inverse of the assignment.
	const (
		// tsDecoyUnder is intentionally OLDER than every contract row so
		// the decoy reads naturally as the tail of any DESC page that
		// includes it. The pinned constants below are strictly ascending
		// — DESC order is the inverse.
		tsDecoyUnder  int64 = 1_500_000_000_000
		tsFull        int64 = 1_700_000_100_000
		tsDefault     int64 = 1_700_000_100_050
		tsEmptyStatus int64 = 1_700_000_100_100
		tsManual      int64 = 1_700_000_100_200
		tsPopulated   int64 = 1_700_000_100_300
		tsSetNull     int64 = 1_700_000_100_400
	)
	forceSyncEventCreatedAt(t, database, evtFull.ID, tsFull)
	forceSyncEventCreatedAt(t, database, evtDefault.ID, tsDefault)
	forceSyncEventCreatedAt(t, database, emptyStatusEvt.ID, tsEmptyStatus)
	forceSyncEventCreatedAt(t, database, manualEvt.ID, tsManual)
	forceSyncEventCreatedAt(t, database, populatedEvt.ID, tsPopulated)
	forceSyncEventCreatedAt(t, database, evtForSetNull.ID, tsSetNull)
	forceSyncEventCreatedAt(t, database, decoyEvt.ID, tsDecoyUnder)

	// ListEvents(configID=0) baseline-delta + ORDER BY created_at DESC.
	// The decoy event was created BEFORE baselineEventTotal was
	// captured, so it lives inside the baseline. Total adds the six
	// new contract events created since: evtFull, evtDefault,
	// manualEvt, emptyStatusEvt, populatedEvt, evtForSetNull.
	allEvents, allTotal, err := repo.ListEvents(ctx, 0, 1000, 0)
	if err != nil {
		t.Fatalf("ListEvents(all) returned error: %v", err)
	}
	if allTotal != baselineEventTotal+6 {
		t.Fatalf("ListEvents(all) total = %d, want %d", allTotal, baselineEventTotal+6)
	}
	if len(allEvents) != allTotal {
		t.Fatalf("ListEvents(all) len = %d, want %d", len(allEvents), allTotal)
	}
	// Pin DESC order against the contract subset (filter out baseline
	// rows we cannot identify). The contract event ids must appear in
	// reverse-pinned-ts order somewhere in the page.
	wantDescOrder := []int64{
		evtForSetNull.ID,  // ts 1_700_000_100_400 (largest)
		populatedEvt.ID,   // ts 1_700_000_100_300
		manualEvt.ID,      // ts 1_700_000_100_200
		emptyStatusEvt.ID, // ts 1_700_000_100_100
		evtDefault.ID,     // ts 1_700_000_100_050
		evtFull.ID,        // ts 1_700_000_100_000
		decoyEvt.ID,       // ts 1_500_000_000_000 (smallest, tail)
	}
	if got := syncEventOrderedSubset(allEvents, wantDescOrder); !got {
		t.Fatalf("ListEvents(all) does not contain contract subset in DESC order; got ids=%v want subset order=%v",
			syncEventIDs(allEvents), wantDescOrder)
	}

	// ListEvents(configID = fullID): only events under fullID surface.
	// evtFull, evtDefault, emptyStatusEvt, populatedEvt all live under
	// fullID. manualEvt (NULL config), evtForSetNull (now-NULL config
	// after delete), and decoyEvt (under decoy cfg) must NOT surface.
	fullEvents, fullEventsTotal, err := repo.ListEvents(ctx, fullID, 1000, 0)
	if err != nil {
		t.Fatalf("ListEvents(fullID) returned error: %v", err)
	}
	wantFullCfgIDs := map[int64]bool{
		evtFull.ID:        true,
		evtDefault.ID:     true,
		emptyStatusEvt.ID: true,
		populatedEvt.ID:   true,
	}
	mustNotSurface := []int64{manualEvt.ID, evtForSetNull.ID, decoyEvt.ID}
	if fullEventsTotal != len(wantFullCfgIDs) {
		t.Fatalf("ListEvents(fullID) total = %d, want %d", fullEventsTotal, len(wantFullCfgIDs))
	}
	if len(fullEvents) != fullEventsTotal {
		t.Fatalf("ListEvents(fullID) len = %d, want %d", len(fullEvents), fullEventsTotal)
	}
	for _, evt := range fullEvents {
		if !wantFullCfgIDs[evt.ID] {
			t.Fatalf("ListEvents(fullID) returned unexpected event id %d (configID=%v)", evt.ID, evt.ConfigID)
		}
		if evt.ConfigID == nil || *evt.ConfigID != fullID {
			t.Fatalf("ListEvents(fullID) returned event id %d with ConfigID=%v, want %d", evt.ID, evt.ConfigID, fullID)
		}
	}
	for _, leak := range mustNotSurface {
		for _, evt := range fullEvents {
			if evt.ID == leak {
				t.Fatalf("ListEvents(fullID) leaked event id %d that should not match the filter", leak)
			}
		}
	}

	// Cross-config isolation: a second contract config + event must be
	// the only thing surfaced for THAT configID, and must not surface in
	// fullID's filter.
	cfgIso := &models.EbookSyncConfig{
		Name:         syncContractConfigNamePrefix + "Iso",
		Method:       "webhook",
		FilePatterns: "*.epub",
		IsActive:     true,
	}
	if _, err := repo.CreateConfig(ctx, cfgIso); err != nil {
		t.Fatalf("CreateConfig(cfgIso) returned error: %v", err)
	}
	evtIso := &models.EbookSyncEvent{
		ConfigID:  &cfgIso.ID,
		Source:    "webhook",
		FileName:  syncContractEventFileNamePrefix + "iso",
		Format:    "epub",
		Status:    "completed",
		CreatedAt: models.FromUnixMilli(1_700_000_200_000),
	}
	if _, err := repo.CreateEvent(ctx, evtIso); err != nil {
		t.Fatalf("CreateEvent(evtIso) returned error: %v", err)
	}
	isoEvents, isoTotal, err := repo.ListEvents(ctx, cfgIso.ID, 1000, 0)
	if err != nil {
		t.Fatalf("ListEvents(cfgIso) returned error: %v", err)
	}
	if isoTotal != 1 || len(isoEvents) != 1 || isoEvents[0].ID != evtIso.ID {
		t.Fatalf("ListEvents(cfgIso) = total=%d page=%+v, want total=1 single id=%d",
			isoTotal, isoEvents, evtIso.ID)
	}
	// fullID filter must NOT include evtIso.
	fullEvents2, _, err := repo.ListEvents(ctx, fullID, 1000, 0)
	if err != nil {
		t.Fatalf("ListEvents(fullID after iso) returned error: %v", err)
	}
	for _, evt := range fullEvents2 {
		if evt.ID == evtIso.ID {
			t.Fatalf("ListEvents(fullID) leaked evtIso id %d across config boundary", evtIso.ID)
		}
	}

	// ListEvents(configID of missing config) → empty + total=0.
	emptyEvents, emptyTotal, err := repo.ListEvents(ctx, 999_999_999, 1000, 0)
	if err != nil {
		t.Fatalf("ListEvents(missing cfg) returned error: %v", err)
	}
	if emptyTotal != 0 || len(emptyEvents) != 0 {
		t.Fatalf("ListEvents(missing cfg) = total=%d page=%+v, want empty", emptyTotal, emptyEvents)
	}

	// Clamp coverage: negative limit → 20, negative offset → 0,
	// limit > 1000 → 1000.
	clamped, clampedTotal, err := repo.ListEvents(ctx, 0, -1, -1)
	if err != nil {
		t.Fatalf("ListEvents(-1, -1) returned error: %v", err)
	}
	if clampedTotal != baselineEventTotal+7 {
		// baseline + 6 contract events from earlier (decoyEvt lives in
		// baseline) + evtIso = baseline + 7.
		t.Fatalf("ListEvents(-1, -1) total = %d, want %d", clampedTotal, baselineEventTotal+7)
	}
	// limit clamped to 20; with total = baselineEventTotal+7, page len
	// is min(20, total). We can't assume baselineEventTotal but we can
	// pin len(clamped) == min(20, total).
	wantClampedLen := clampedTotal
	if wantClampedLen > 20 {
		wantClampedLen = 20
	}
	if len(clamped) != wantClampedLen {
		t.Fatalf("ListEvents(-1, -1) len = %d, want %d (min(20, total))", len(clamped), wantClampedLen)
	}

	// Upper clamp: limit > 1000 → 1000. Pin len <= 1000 AND len == total
	// (since total + baseline is well under 1000 in test schemas).
	upperPage, upperTotal, err := repo.ListEvents(ctx, 0, 5000, 0)
	if err != nil {
		t.Fatalf("ListEvents(5000, 0) returned error: %v", err)
	}
	if upperTotal != baselineEventTotal+7 {
		t.Fatalf("ListEvents(5000, 0) total = %d, want %d", upperTotal, baselineEventTotal+7)
	}
	if len(upperPage) > 1000 {
		t.Fatalf("ListEvents(5000, 0) len = %d, want <= 1000 (clamp ceiling)", len(upperPage))
	}
	if len(upperPage) != upperTotal {
		t.Fatalf("ListEvents(5000, 0) len = %d, want %d (== total when total <= 1000)", len(upperPage), upperTotal)
	}

	// Pagination offset coverage: the repository binds
	// `LIMIT ? OFFSET ?` in that argument order. A regression that
	// swapped the LIMIT/OFFSET binding order would silently pass every
	// `offset=0` assertion above. Page through the configID=0 (all
	// events) list with limit=2, modelled on the backup contract's
	// two-page traversal — but inverted: in this slice the contract
	// rows are at the HEAD of the DESC page (their forced timestamps
	// are NEWER than the decoy that sits in baseline). With the decoy
	// pushed to the tail by tsDecoyUnder, baseline rows in this slice
	// are entirely older than every contract row, so offset = total -
	// baselineEventTotal - 1 lands on the first POST-contract baseline
	// row. We instead pin the head positions explicitly using known
	// contract IDs (positions 1..4 of the DESC page; position 0 is
	// evtIso). offset=1 (page1 head) is the position immediately after
	// evtIso; the LIMIT/OFFSET swap would either return 0 rows
	// (LIMIT=1) or return rows from position 2/page-len behavior.
	//
	// Anchor positions in the configID=0 DESC page:
	//   pos 0: evtIso         (ts 1_700_000_200_000, newest)
	//   pos 1: evtForSetNull  (ts 1_700_000_100_400)
	//   pos 2: populatedEvt   (ts 1_700_000_100_300)
	//   pos 3: manualEvt      (ts 1_700_000_100_200)
	//   pos 4: emptyStatusEvt (ts 1_700_000_100_100)
	//   pos 5: evtDefault     (ts 1_700_000_100_050)
	//   pos 6: evtFull        (ts 1_700_000_100_000)
	//   ... any pre-existing baseline rows (between contract head and decoy tail)
	//   pos total-1: decoyEvt (ts 1_500_000_000_000, oldest)
	page1, page1Total, err := repo.ListEvents(ctx, 0, 2, 1)
	if err != nil {
		t.Fatalf("ListEvents(page1) returned error: %v", err)
	}
	if page1Total != baselineEventTotal+7 {
		t.Fatalf("ListEvents(page1) total = %d, want %d", page1Total, baselineEventTotal+7)
	}
	if len(page1) != 2 {
		t.Fatalf("ListEvents(page1) len = %d, want 2", len(page1))
	}
	if page1[0].ID != evtForSetNull.ID || page1[1].ID != populatedEvt.ID {
		t.Fatalf("ListEvents(page1) ids = [%d, %d], want [%d, %d]",
			page1[0].ID, page1[1].ID, evtForSetNull.ID, populatedEvt.ID)
	}

	page2, page2Total, err := repo.ListEvents(ctx, 0, 2, 3)
	if err != nil {
		t.Fatalf("ListEvents(page2) returned error: %v", err)
	}
	if page2Total != baselineEventTotal+7 {
		t.Fatalf("ListEvents(page2) total = %d, want %d", page2Total, baselineEventTotal+7)
	}
	if len(page2) != 2 {
		t.Fatalf("ListEvents(page2) len = %d, want 2", len(page2))
	}
	if page2[0].ID != manualEvt.ID || page2[1].ID != emptyStatusEvt.ID {
		t.Fatalf("ListEvents(page2) ids = [%d, %d], want [%d, %d]",
			page2[0].ID, page2[1].ID, manualEvt.ID, emptyStatusEvt.ID)
	}
}

// assertSyncConfigFields pins every round-tripped field on an
// EbookSyncConfig read back from the database. ID is ignored (caller
// holds it via the create path) but the rest must match.
func assertSyncConfigFields(t *testing.T, got, want *models.EbookSyncConfig) {
	t.Helper()

	if got == nil {
		t.Fatal("sync config = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("sync config.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Name != want.Name {
		t.Fatalf("sync config.Name = %q, want %q", got.Name, want.Name)
	}
	if got.Method != want.Method {
		t.Fatalf("sync config.Method = %q, want %q", got.Method, want.Method)
	}
	if got.FolderPath != want.FolderPath {
		t.Fatalf("sync config.FolderPath = %q, want %q", got.FolderPath, want.FolderPath)
	}
	if got.FilePatterns != want.FilePatterns {
		t.Fatalf("sync config.FilePatterns = %q, want %q", got.FilePatterns, want.FilePatterns)
	}
	if got.WebhookSecret != want.WebhookSecret {
		t.Fatalf("sync config.WebhookSecret = %q, want %q", got.WebhookSecret, want.WebhookSecret)
	}
	if got.IsActive != want.IsActive {
		t.Fatalf("sync config.IsActive = %v, want %v", got.IsActive, want.IsActive)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("sync config.CreatedAt = %d, want %d",
			got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
	if got.UpdatedAt.Time.UnixMilli() != want.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("sync config.UpdatedAt = %d, want %d",
			got.UpdatedAt.Time.UnixMilli(), want.UpdatedAt.Time.UnixMilli())
	}
}

// assertSyncConfigColumnIsNull is the raw on-disk NULL probe for a
// nullable TEXT column on ebook_sync_configs. The CASE expression
// returns a portable integer that scans cleanly on both SQLite and
// Postgres, sidestepping driver-specific bool-vs-int splits.
func assertSyncConfigColumnIsNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM ebook_sync_configs WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing ebook_sync_configs.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 1 {
		t.Fatalf("ebook_sync_configs.%s for id %d is not NULL (got %d), want NULL on disk", column, id, isNull)
	}
}

// assertSyncConfigColumnIsNotNull is the inverse of
// assertSyncConfigColumnIsNull. The Go read path collapses NULL into ""
// via sql.NullString, so a regression that wrote NULL on a populated
// Update path would still pass field-equality assertions; only this raw
// probe pins it.
func assertSyncConfigColumnIsNotNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM ebook_sync_configs WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing ebook_sync_configs.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 0 {
		t.Fatalf("ebook_sync_configs.%s for id %d is NULL, want non-NULL stored value", column, id)
	}
}

// assertSyncConfigIsActiveOnDisk pins the raw BIGINT encoding (0 or 1)
// of ebook_sync_configs.is_active. The Go read path normalizes the
// integer into bool via `isActive != 0`, so a regression that wrote any
// non-zero value (e.g. -1) would still round-trip to true at the Go
// level but break the documented 0/1 wire contract on disk.
func assertSyncConfigIsActiveOnDisk(t *testing.T, database *DB, id, want int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT is_active FROM ebook_sync_configs WHERE id = ?")
	var got int64
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("probing ebook_sync_configs.is_active for id %d: %v", id, err)
	}
	if got != want {
		t.Fatalf("ebook_sync_configs.is_active for id %d = %d, want %d", id, got, want)
	}
}

// assertSyncEventColumnIsNull is the raw NULL probe for nullable columns
// on ebook_sync_events.
func assertSyncEventColumnIsNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM ebook_sync_events WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing ebook_sync_events.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 1 {
		t.Fatalf("ebook_sync_events.%s for id %d is not NULL (got %d), want NULL on disk", column, id, isNull)
	}
}

// assertSyncEventColumnIsNotNull is the inverse of
// assertSyncEventColumnIsNull. sql.NullString/sql.NullInt64 collapse
// NULL into the zero value on the Go path, so only this raw probe
// distinguishes a true non-NULL store from a Go-side default.
func assertSyncEventColumnIsNotNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM ebook_sync_events WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing ebook_sync_events.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 0 {
		t.Fatalf("ebook_sync_events.%s for id %d is NULL, want non-NULL stored value", column, id)
	}
}

// assertSyncEventStatusOnDisk pins the raw status string stored on disk
// for an ebook_sync_events row. The Go read path passes status through
// unchanged, so an empty caller-supplied Status round-trips as "" — this
// probe pins that the schema's NOT NULL DEFAULT 'pending' does NOT kick
// in (CreateEvent binds evt.Status directly rather than letting the
// default fire). A future regression that relied on the schema default
// would be caught here.
func assertSyncEventStatusOnDisk(t *testing.T, database *DB, id int64, want string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT status FROM ebook_sync_events WHERE id = ?")
	var got string
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("probing ebook_sync_events.status for id %d: %v", id, err)
	}
	if got != want {
		t.Fatalf("ebook_sync_events.status for id %d = %q, want %q", id, got, want)
	}
}

// forceSyncConfigUpdatedAt deterministically pins ebook_sync_configs.updated_at
// to a known past millisecond timestamp. The post-Update wall-clock
// assertion would otherwise race the storage clock when Create and
// Update fall in the same millisecond on fast machines.
func forceSyncConfigUpdatedAt(t *testing.T, database *DB, id, millis int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"UPDATE ebook_sync_configs SET updated_at = ? WHERE id = ?")
	//#nosec G701 -- forced-timestamp SQL is test-owned and only dialect placeholder rewriting changes it; values are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, millis, id); err != nil {
		t.Fatalf("forcing ebook_sync_configs.updated_at to %d for id %d: %v", millis, id, err)
	}
}

// forceSyncEventCreatedAt deterministically pins
// ebook_sync_events.created_at so the ORDER BY created_at DESC
// assertions in ListEvents are race-free even when many events land in
// the same wall-clock millisecond.
func forceSyncEventCreatedAt(t *testing.T, database *DB, id, millis int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"UPDATE ebook_sync_events SET created_at = ? WHERE id = ?")
	//#nosec G701 -- forced-timestamp SQL is test-owned and only dialect placeholder rewriting changes it; values are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, millis, id); err != nil {
		t.Fatalf("forcing ebook_sync_events.created_at to %d for id %d: %v", millis, id, err)
	}
}

// createSyncContractBook inserts a book whose title is tagged with the
// sync contract prefix so cleanSyncContractTables can scoop it up via
// the title-LIKE filter. Books are written via a dialect-routed
// `INSERT ... RETURNING id` so the contract works on both SQLite and
// Postgres without depending on LastInsertId (which lib/pq does not
// implement).
func createSyncContractBook(t *testing.T, database *DB, suffix string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		syncContractBookTitlePrefix+suffix,
		"manual",
		models.MediaTypeUnknown,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating sync contract book %q: %v", suffix, err)
	}
	return id
}

// assertWithinWindow pins that the observed timestamp falls in
// [before-1s, after+1s] — the storage path may add small drift on top
// of the wall-clock window the caller captured, so we widen by 1s on
// each side.
func assertWithinWindow(t *testing.T, label string, got, before, after time.Time) {
	t.Helper()

	low := before.Add(-time.Second)
	high := after.Add(time.Second)
	if got.Before(low) || got.After(high) {
		t.Fatalf("%s = %s, want in [%s, %s]", label, got.UTC().Format(time.RFC3339Nano),
			low.UTC().Format(time.RFC3339Nano), high.UTC().Format(time.RFC3339Nano))
	}
}

// syncConfigsContain reports whether the slice contains a config with
// the given id. Used for set-membership isolation assertions against a
// non-contract decoy row.
func syncConfigsContain(configs []models.EbookSyncConfig, id int64) bool {
	for _, cfg := range configs {
		if cfg.ID == id {
			return true
		}
	}
	return false
}

// syncEventIDs returns the ids of every event in the slice, in order.
// Used as a debugging aid when an order-pinning assertion fails.
func syncEventIDs(events []models.EbookSyncEvent) []int64 {
	out := make([]int64, len(events))
	for i, e := range events {
		out[i] = e.ID
	}
	return out
}

// syncEventOrderedSubset reports whether `want` appears in `events` in
// the same order (skipping non-`want` entries). Pins the ORDER BY
// created_at DESC contract against a contract-tagged subset of an
// otherwise mixed list.
func syncEventOrderedSubset(events []models.EbookSyncEvent, want []int64) bool {
	if len(want) == 0 {
		return true
	}
	idx := 0
	for _, evt := range events {
		if evt.ID == want[idx] {
			idx++
			if idx == len(want) {
				return true
			}
		}
	}
	return false
}
