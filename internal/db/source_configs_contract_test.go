package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	sourceConfigsContractSlug         = "source_configs"
	sourceConfigsContractSourcePrefix = "contract.source.configs."
	sourceConfigsContractDecoySource  = "seed.decoy.source.configs"
)

// TestSourceConfigRepositoryContract exercises SourceConfigRepository
// against both SQLite (locally) and the CI-provisioned Postgres service
// via the shared repository contract harness. The slice pins the
// documented behaviors of the dual-DB conversion that replaced
// last_insert_id with `RETURNING id`, swapped CURRENT_TIMESTAMP for a
// Go-formatted timestamp parameter, and rewrote the SQLite-only scalar
// clamp
//
//	MAX(COALESCE(last_run, ''), ?)
//
// as a portable `CASE WHEN` self-referencing subquery. The doc-comment
// uses an indented code block above because gofmt's Markdown
// normalization rewrites adjacent ASCII single quotes inside a
// backtick code span into a Unicode right-double-quote — the indented
// form is preformatted and preserves the literal ASCII bytes the SQL
// actually uses.
func TestSourceConfigRepositoryContract(t *testing.T) {
	runRepositoryContract(t, sourceConfigsContractSlug, func(t *testing.T, database *DB) {
		cleanSourceConfigsContractTables(t, database)
		t.Cleanup(func() {
			cleanSourceConfigsContractTables(t, database)
		})
		runSourceConfigsRepositoryContract(t, database)
	})
}

// cleanSourceConfigsContractTables removes every contract-prefixed (and
// decoy) row this slice might have written. Schedule rows are deleted
// first by joining via the contract-prefixed source filter on
// source_configs; the FK declares ON DELETE CASCADE but the harness
// convention is to wipe the dependent table explicitly so a future
// migration that drops the cascade does not turn cleanup into a silent
// leak.
func cleanSourceConfigsContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, sourceConfigsContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM source_config_schedules
				WHERE config_id IN (
					SELECT id FROM source_configs
					 WHERE source_id LIKE ? OR source_id = ?
				)`,
			args: []any{sourceConfigsContractSourcePrefix + "%", sourceConfigsContractDecoySource},
		},
		{
			query: `DELETE FROM source_configs WHERE source_id LIKE ? OR source_id = ?`,
			args:  []any{sourceConfigsContractSourcePrefix + "%", sourceConfigsContractDecoySource},
		},
		{
			query: "DELETE FROM libraries WHERE name LIKE ?",
			args:  []any{"Source Config Contract %"},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning source configs contract table with %q: %v", query, err)
		}
	}
}

func runSourceConfigsRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewSourceConfigRepository(database)
	libraryRepo := NewLibraryRepository(database)

	// --- Missing-row paths up front so they do not depend on any seeded
	// row state. Get(0) and Get(unknown id) both surface ErrNotFound; the
	// schedule lookups and Clear/Delete on absent rows match.
	if got, err := repo.Get(ctx, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(0) error = %v, want ErrNotFound (got cfg=%+v)", err, got)
	}
	if got, err := repo.Get(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(9999999) error = %v, want ErrNotFound (got cfg=%+v)", err, got)
	}
	if got, err := repo.GetSchedule(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSchedule(9999999) error = %v, want ErrNotFound (got sched=%+v)", err, got)
	}
	if err := repo.ClearSchedule(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ClearSchedule(9999999) error = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(9999999) error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, &models.SourceConfig{ID: 9_999_999, SourceID: "x", Label: "y"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing id) error = %v, want ErrNotFound", err)
	}

	// --- Create validation: nil cfg, empty SourceID, empty Label all
	// reject; ID stays zero on every error branch. The nil-cfg case is
	// handled out-of-band because we cannot read an ID off nil.
	if err := repo.Create(ctx, nil); err == nil {
		t.Fatalf("Create(nil) returned nil error, want validation error")
	}
	for _, tc := range []struct {
		name string
		cfg  *models.SourceConfig
	}{
		{name: "empty SourceID", cfg: &models.SourceConfig{SourceID: "", Label: "Primary"}},
		{name: "empty Label", cfg: &models.SourceConfig{SourceID: sourceConfigsContractSourcePrefix + "validate", Label: ""}},
	} {
		if err := repo.Create(ctx, tc.cfg); err == nil {
			t.Fatalf("Create(%s) returned nil error, want validation error (cfg=%+v)", tc.name, tc.cfg)
		}
		if tc.cfg.ID != 0 {
			t.Fatalf("Create(%s) populated ID=%d after error; want 0", tc.name, tc.cfg.ID)
		}
	}

	// --- Non-contract decoy row keeps the List set-membership isolation
	// exercised even when no migration seeds the source_configs table.
	// The decoy uses source_id = sourceConfigsContractDecoySource so it
	// is excluded from every contract-prefixed filter / DELETE.
	decoy := &models.SourceConfig{
		SourceID: sourceConfigsContractDecoySource,
		Label:    "decoy",
		Enabled:  true,
	}
	if err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	if decoy.LibraryID != models.DefaultLibraryID {
		t.Fatalf("Create(decoy) LibraryID = %d, want default library %d", decoy.LibraryID, models.DefaultLibraryID)
	}

	// --- Create happy path: empty Settings round-trips as "{}", non-empty
	// JSON round-trips identically. CreatedAt / UpdatedAt are populated
	// within 1s of the wall clock at the moment of the call.
	contractLibrary := &models.Library{Name: "Source Config Contract Library"}
	if _, err := libraryRepo.Create(ctx, contractLibrary); err != nil {
		t.Fatalf("Create(contract library) returned error: %v", err)
	}
	beforeCreate := time.Now().UTC()
	enabled := &models.SourceConfig{
		LibraryID: contractLibrary.ID,
		SourceID:  sourceConfigsContractSourcePrefix + "librarything",
		Label:     "Primary",
		Settings:  json.RawMessage(`{"username":"alice"}`),
		Enabled:   true,
	}
	if err := repo.Create(ctx, enabled); err != nil {
		t.Fatalf("Create(enabled) returned error: %v", err)
	}
	afterCreate := time.Now().UTC()
	if enabled.ID <= 0 {
		t.Fatalf("Create(enabled) ID = %d, want > 0", enabled.ID)
	}
	if !enabled.Enabled {
		t.Fatalf("Create(enabled) round-trip Enabled = false, want true")
	}
	if enabled.LibraryID != contractLibrary.ID {
		t.Fatalf("Create(enabled) LibraryID = %d, want %d", enabled.LibraryID, contractLibrary.ID)
	}
	if string(enabled.Settings) != `{"username":"alice"}` {
		t.Fatalf("Create(enabled) round-trip Settings = %q, want %q", string(enabled.Settings), `{"username":"alice"}`)
	}
	if enabled.CreatedAt.IsZero() || enabled.UpdatedAt.IsZero() {
		t.Fatalf("Create(enabled) timestamps not populated: created=%v updated=%v", enabled.CreatedAt, enabled.UpdatedAt)
	}
	if !enabled.CreatedAt.Equal(enabled.UpdatedAt) {
		t.Fatalf("Create(enabled) CreatedAt %v != UpdatedAt %v on first write", enabled.CreatedAt, enabled.UpdatedAt)
	}
	if delta := enabled.CreatedAt.Sub(beforeCreate); delta < -time.Second {
		t.Fatalf("Create(enabled) CreatedAt %v is more than 1s before wall clock %v", enabled.CreatedAt, beforeCreate)
	}
	if delta := afterCreate.Sub(enabled.CreatedAt); delta < -time.Second {
		t.Fatalf("Create(enabled) CreatedAt %v is more than 1s after wall clock %v", enabled.CreatedAt, afterCreate)
	}

	// --- Create with empty Settings stores the canonical "{}" sentinel. ---
	emptySettings := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "librarything",
		Label:    "EmptySettings",
		Enabled:  false,
	}
	if err := repo.Create(ctx, emptySettings); err != nil {
		t.Fatalf("Create(emptySettings) returned error: %v", err)
	}
	if string(emptySettings.Settings) != `{}` {
		t.Fatalf("Create(emptySettings) round-trip Settings = %q, want %q", string(emptySettings.Settings), `{}`)
	}
	if emptySettings.Enabled {
		t.Fatalf("Create(emptySettings) round-trip Enabled = true, want false")
	}

	// --- Get(id) after Create returns identical fields. ---
	got, err := repo.Get(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("Get(enabled.ID) returned error: %v", err)
	}
	if got.SourceID != enabled.SourceID || got.Label != enabled.Label || string(got.Settings) != string(enabled.Settings) || got.Enabled != enabled.Enabled || got.LibraryID != enabled.LibraryID {
		t.Fatalf("Get(enabled.ID) mismatch: got=%+v, want=%+v", got, enabled)
	}
	if !got.CreatedAt.Equal(enabled.CreatedAt) {
		t.Fatalf("Get(enabled.ID) CreatedAt = %v, want %v", got.CreatedAt, enabled.CreatedAt)
	}

	// --- UNIQUE(library_id, source_id, label): the same connector label may
	// exist in a different library, but not twice within one library. ---
	crossLibrarySameLabel := &models.SourceConfig{
		SourceID: enabled.SourceID,
		Label:    enabled.Label,
	}
	if err := repo.Create(ctx, crossLibrarySameLabel); err != nil {
		t.Fatalf("Create(crossLibrarySameLabel) returned error: %v", err)
	}
	if crossLibrarySameLabel.LibraryID != models.DefaultLibraryID {
		t.Fatalf("Create(crossLibrarySameLabel) LibraryID = %d, want default library %d", crossLibrarySameLabel.LibraryID, models.DefaultLibraryID)
	}
	collider := &models.SourceConfig{
		LibraryID: enabled.LibraryID,
		SourceID:  enabled.SourceID,
		Label:     enabled.Label,
	}
	if err := repo.Create(ctx, collider); err == nil {
		t.Fatalf("Create(collider same library) returned nil error, want UNIQUE constraint failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- List ordering: insert two more rows under a SECOND source_id so
	// the ORDER BY (source_id ASC, label ASC) is exercised by a real
	// cross-source ordering, not just by-label within one source. The
	// decoy row from above stays in place so List-isolation logic
	// continues to exercise.
	listC := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "manual",
		Label:    "Beta",
	}
	if err := repo.Create(ctx, listC); err != nil {
		t.Fatalf("Create(listC) returned error: %v", err)
	}
	listD := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "manual",
		Label:    "Alpha",
	}
	if err := repo.Create(ctx, listD); err != nil {
		t.Fatalf("Create(listD) returned error: %v", err)
	}
	listE := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "manual",
		Label:    "alpha",
	}
	if err := repo.Create(ctx, listE); err != nil {
		t.Fatalf("Create(listE) returned error: %v", err)
	}
	listF := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "manual",
		Label:    "\u00c9clair",
	}
	if err := repo.Create(ctx, listF); err != nil {
		t.Fatalf("Create(listF) returned error: %v", err)
	}

	all, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	contractList := filterSourceConfigsContractRows(all)
	wantOrder := []struct {
		SourceID  string
		Label     string
		LibraryID int64
	}{
		{SourceID: sourceConfigsContractSourcePrefix + "librarything", Label: "EmptySettings", LibraryID: models.DefaultLibraryID},
		{SourceID: sourceConfigsContractSourcePrefix + "librarything", Label: "Primary", LibraryID: models.DefaultLibraryID},
		{SourceID: sourceConfigsContractSourcePrefix + "librarything", Label: "Primary", LibraryID: contractLibrary.ID},
		{SourceID: sourceConfigsContractSourcePrefix + "manual", Label: "Alpha", LibraryID: models.DefaultLibraryID},
		{SourceID: sourceConfigsContractSourcePrefix + "manual", Label: "Beta", LibraryID: models.DefaultLibraryID},
		{SourceID: sourceConfigsContractSourcePrefix + "manual", Label: "alpha", LibraryID: models.DefaultLibraryID},
		{SourceID: sourceConfigsContractSourcePrefix + "manual", Label: "\u00c9clair", LibraryID: models.DefaultLibraryID},
	}
	if len(contractList) != len(wantOrder) {
		t.Fatalf("List() contract rows len = %d, want %d (rows=%+v)", len(contractList), len(wantOrder), contractList)
	}
	for i, want := range wantOrder {
		if contractList[i].SourceID != want.SourceID || contractList[i].Label != want.Label || contractList[i].LibraryID != want.LibraryID {
			t.Fatalf("List()[%d] = (%q, %q, %d), want (%q, %q, %d) - ORDER BY (source_id ASC, label ASC, library_id ASC, id ASC) violated",
				i, contractList[i].SourceID, contractList[i].Label, contractList[i].LibraryID, want.SourceID, want.Label, want.LibraryID)
		}
	}
	// Decoy must NOT appear in any contract-prefixed subset; sanity-check
	// the unfiltered list contains it so the filter is doing real work.
	if !sourceConfigsListContainsSource(all, sourceConfigsContractDecoySource) {
		t.Fatalf("List() did not include decoy source %q; isolation filter would be a no-op", sourceConfigsContractDecoySource)
	}
	for _, c := range contractList {
		if c.SourceID == sourceConfigsContractDecoySource {
			t.Fatalf("decoy source leaked into contract list: %+v", c)
		}
	}

	// --- ListByLibraryIDs: SQL-level membership filter used when a
	// non-instance-admin library_admin lists configs. Empty id set short-
	// circuits to an empty (non-nil) slice without a query; a single id
	// returns only that library's rows; the full id set matches List's
	// contract rows. The dynamic `IN (?, ?, ...)` placeholders must route
	// through the dialect rewriter, so running this inside the dual-DB
	// contract proves it on Postgres too.
	if empty, err := repo.ListByLibraryIDs(ctx, nil); err != nil {
		t.Fatalf("ListByLibraryIDs(nil) returned error: %v", err)
	} else if empty == nil || len(empty) != 0 {
		t.Fatalf("ListByLibraryIDs(nil) = %+v, want non-nil empty slice", empty)
	}

	onlyContractLib, err := repo.ListByLibraryIDs(ctx, []int64{contractLibrary.ID})
	if err != nil {
		t.Fatalf("ListByLibraryIDs([contractLibrary]) returned error: %v", err)
	}
	contractOnlyLib := filterSourceConfigsContractRows(onlyContractLib)
	if len(contractOnlyLib) != 1 {
		t.Fatalf("ListByLibraryIDs([contractLibrary]) contract rows = %d, want 1 (rows=%+v)", len(contractOnlyLib), contractOnlyLib)
	}
	if contractOnlyLib[0].LibraryID != contractLibrary.ID || contractOnlyLib[0].Label != "Primary" {
		t.Fatalf("ListByLibraryIDs([contractLibrary])[0] = (lib %d, %q), want (lib %d, Primary)", contractOnlyLib[0].LibraryID, contractOnlyLib[0].Label, contractLibrary.ID)
	}
	for _, c := range onlyContractLib {
		if c.LibraryID != contractLibrary.ID {
			t.Fatalf("ListByLibraryIDs([contractLibrary]) leaked a row from library %d: %+v", c.LibraryID, c)
		}
	}

	defaultLibRows, err := repo.ListByLibraryIDs(ctx, []int64{models.DefaultLibraryID})
	if err != nil {
		t.Fatalf("ListByLibraryIDs([default]) returned error: %v", err)
	}
	if got := len(filterSourceConfigsContractRows(defaultLibRows)); got != 6 {
		t.Fatalf("ListByLibraryIDs([default]) contract rows = %d, want 6", got)
	}
	if !sourceConfigsListContainsSource(defaultLibRows, sourceConfigsContractDecoySource) {
		t.Fatalf("ListByLibraryIDs([default]) missing decoy in DefaultLibraryID; filter would be a no-op")
	}

	bothLibs, err := repo.ListByLibraryIDs(ctx, []int64{contractLibrary.ID, models.DefaultLibraryID})
	if err != nil {
		t.Fatalf("ListByLibraryIDs([both]) returned error: %v", err)
	}
	if got := len(filterSourceConfigsContractRows(bothLibs)); got != len(wantOrder) {
		t.Fatalf("ListByLibraryIDs([both]) contract rows = %d, want %d", got, len(wantOrder))
	}

	// --- ListBySource: only the matching source's rows, ordered by label ASC. ---
	manualList, err := repo.ListBySource(ctx, sourceConfigsContractSourcePrefix+"manual")
	if err != nil {
		t.Fatalf("ListBySource(manual) returned error: %v", err)
	}
	if len(manualList) != 4 {
		t.Fatalf("ListBySource(manual) len = %d, want 4 (rows=%+v)", len(manualList), manualList)
	}
	gotLabels := []string{manualList[0].Label, manualList[1].Label, manualList[2].Label, manualList[3].Label}
	if gotLabels[0] != "Alpha" || gotLabels[1] != "Beta" || gotLabels[2] != "alpha" || gotLabels[3] != "\u00c9clair" {
		t.Fatalf("ListBySource(manual) labels = %q, want [Alpha Beta alpha \\u00c9clair]", gotLabels)
	}
	for _, c := range manualList {
		if c.SourceID != sourceConfigsContractSourcePrefix+"manual" {
			t.Fatalf("ListBySource(manual) returned non-matching source: %+v", c)
		}
	}

	// --- Update happy path. Force both created_at and updated_at into a
	// deterministic past via raw SQL, then call Update and assert the new
	// updated_at is strictly greater than the (forced-past) created_at.
	// Without the forced past, formatted seconds-precision timestamps for
	// Create and the subsequent Update can fall in the same second and
	// compare equal — the `.After` check would silently regress.
	const forcedPastTimestamp = "2020-01-01 00:00:00"
	if err := forceSourceConfigTimestamps(ctx, database, enabled.ID, forcedPastTimestamp, forcedPastTimestamp); err != nil {
		t.Fatalf("forceSourceConfigTimestamps returned error: %v", err)
	}
	enabled.Label = "Renamed"
	enabled.Enabled = false
	enabled.Settings = json.RawMessage(`{"username":"bob"}`)
	if err := repo.Update(ctx, enabled); err != nil {
		t.Fatalf("Update(enabled) returned error: %v", err)
	}
	if enabled.Label != "Renamed" || enabled.Enabled {
		t.Fatalf("Update(enabled) round-trip mismatch: %+v", enabled)
	}
	if string(enabled.Settings) != `{"username":"bob"}` {
		t.Fatalf("Update(enabled) round-trip Settings = %q, want %q", string(enabled.Settings), `{"username":"bob"}`)
	}
	if !enabled.UpdatedAt.After(enabled.CreatedAt) {
		t.Fatalf("Update did not advance UpdatedAt: CreatedAt=%v UpdatedAt=%v", enabled.CreatedAt, enabled.UpdatedAt)
	}

	enabled.LibraryID = 0
	if err := repo.Update(ctx, enabled); err != nil {
		t.Fatalf("Update(enabled with unset LibraryID) returned error: %v", err)
	}
	if enabled.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(enabled with unset LibraryID) model LibraryID = %d, want preserved %d", enabled.LibraryID, contractLibrary.ID)
	}
	gotEnabled, err := repo.Get(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("Get(enabled after unset-LibraryID update) returned error: %v", err)
	}
	if gotEnabled.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(enabled with unset LibraryID) persisted LibraryID = %d, want preserved %d", gotEnabled.LibraryID, contractLibrary.ID)
	}

	// --- Update validation: nil cfg, ID==0. ---
	if err := repo.Update(ctx, nil); err == nil {
		t.Fatalf("Update(nil) returned nil error, want validation error")
	}
	if err := repo.Update(ctx, &models.SourceConfig{ID: 0, Label: "x"}); err == nil {
		t.Fatalf("Update(ID=0) returned nil error, want validation error")
	}

	// --- SetSchedule insert path, then GetSchedule returns it. ---
	if err := repo.SetSchedule(ctx, enabled.ID, "0 */6 * * *"); err != nil {
		t.Fatalf("SetSchedule(insert) returned error: %v", err)
	}
	sched, err := repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after insert) returned error: %v", err)
	}
	if sched.Cron != "0 */6 * * *" {
		t.Fatalf("GetSchedule cron = %q, want %q", sched.Cron, "0 */6 * * *")
	}
	if sched.LastRun != nil || sched.NextRun != nil {
		t.Fatalf("GetSchedule(fresh) LastRun=%v NextRun=%v, want both nil", sched.LastRun, sched.NextRun)
	}

	// --- SetSchedule empty cron rejected. ---
	if err := repo.SetSchedule(ctx, enabled.ID, ""); err == nil {
		t.Fatalf("SetSchedule(empty cron) returned nil error, want validation error")
	}

	// --- UpdateScheduleRun happy path: nil nextRun. ---
	tickOne := time.Unix(100, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, enabled.ID, tickOne, nil); err != nil {
		t.Fatalf("UpdateScheduleRun(@100, nil) returned error: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after @100) returned error: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(tickOne) {
		t.Fatalf("LastRun after @100 = %v, want %v", sched.LastRun, tickOne)
	}
	if sched.NextRun != nil {
		t.Fatalf("NextRun after @100 = %v, want nil", sched.NextRun)
	}
	// Raw probe pins the on-disk format so a regression to RFC3339 or to
	// a fractional-second representation would fail loudly.
	assertSourceConfigScheduleLastRunText(t, database, enabled.ID, "1970-01-01 00:01:40")

	// --- SetSchedule upsert preserves last_run across cron changes. ---
	if err := repo.SetSchedule(ctx, enabled.ID, "*/30 * * * *"); err != nil {
		t.Fatalf("SetSchedule(upsert) returned error: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after upsert) returned error: %v", err)
	}
	if sched.Cron != "*/30 * * * *" {
		t.Fatalf("GetSchedule(after upsert) cron = %q, want %q", sched.Cron, "*/30 * * * *")
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(tickOne) {
		t.Fatalf("SetSchedule upsert clobbered last_run: got %v, want %v", sched.LastRun, tickOne)
	}

	// --- UpdateScheduleRun with a populated nextRun: round-trip and
	// raw-format probe.
	tickTwo := time.Unix(150, 0).UTC()
	nextRun := time.Unix(3600, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, enabled.ID, tickTwo, &nextRun); err != nil {
		t.Fatalf("UpdateScheduleRun(@150, +nextRun) returned error: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after @150) returned error: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(tickTwo) {
		t.Fatalf("LastRun after @150 = %v, want %v", sched.LastRun, tickTwo)
	}
	if sched.NextRun == nil || !sched.NextRun.Equal(nextRun) {
		t.Fatalf("NextRun after @150 = %v, want %v", sched.NextRun, nextRun)
	}

	// --- UpdateScheduleRun clock-skew clamp: write t=50 (earlier than
	// the stored t=150). Stored value MUST remain t=150.
	//
	// Sanity-check the pre-clamp state: the prior tickTwo write set
	// next_run to t=3600, so sched.NextRun should equal nextRun before
	// we issue the skewed call. We capture wantNextRunPre to make the
	// pre-condition explicit at the assertion site.
	wantNextRunPre := nextRun
	if sched.NextRun == nil || !sched.NextRun.Equal(wantNextRunPre) {
		t.Fatalf("pre-skew NextRun = %v, want %v (state from tickTwo write)", sched.NextRun, wantNextRunPre)
	}
	skewed := time.Unix(50, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, enabled.ID, skewed, nil); err != nil {
		t.Fatalf("UpdateScheduleRun(@50 skewed) returned error: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after @50 skewed) returned error: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(tickTwo) {
		t.Fatalf("Clock-skew clamp failed: LastRun after @50 = %v, want %v (clamp to existing t=150)", sched.LastRun, tickTwo)
	}
	// Pin the docstring contract that next_run is left unclamped:
	// UpdateScheduleRun unconditionally writes next_run (including
	// NULL), so a regression that wrapped next_run in the same CASE
	// WHEN as last_run — which would preserve the prior t=3600 across
	// the skewed nil — must fail loudly here. See UpdateScheduleRun
	// docstring in source_configs.go.
	if sched.NextRun != nil {
		t.Fatalf("Clock-skew clamp must NOT preserve NextRun: got %v, want nil (UpdateScheduleRun unconditionally writes next_run, including NULL)", sched.NextRun)
	}
	assertSourceConfigScheduleLastRunText(t, database, enabled.ID, "1970-01-01 00:02:30")
	assertSourceConfigScheduleNextRunIsNULL(t, database, enabled.ID)

	// --- UpdateScheduleRun forward progression past the clamp: write
	// t=200 succeeds (strictly greater than t=150).
	tickThree := time.Unix(200, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, enabled.ID, tickThree, nil); err != nil {
		t.Fatalf("UpdateScheduleRun(@200) returned error: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, enabled.ID)
	if err != nil {
		t.Fatalf("GetSchedule(after @200) returned error: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(tickThree) {
		t.Fatalf("LastRun after @200 = %v, want %v", sched.LastRun, tickThree)
	}
	if sched.NextRun != nil {
		t.Fatalf("NextRun after @200 = %v, want nil (next_run is unclamped: nil arg writes NULL unconditionally)", sched.NextRun)
	}
	assertSourceConfigScheduleLastRunText(t, database, enabled.ID, "1970-01-01 00:03:20")
	assertSourceConfigScheduleNextRunIsNULL(t, database, enabled.ID)

	// --- ListWithSchedules: contract rows present, only `enabled` has a
	// schedule. Use set-membership isolation so the assertion does not
	// depend on the decoy.
	pairs, err := repo.ListWithSchedules(ctx)
	if err != nil {
		t.Fatalf("ListWithSchedules returned error: %v", err)
	}
	contractPairs := filterSourceConfigsContractPairs(pairs)
	if len(contractPairs) != 7 {
		t.Fatalf("ListWithSchedules contract pairs len = %d, want 7 (got=%+v)", len(contractPairs), contractPairs)
	}
	var scheduledFor int64
	var withScheduleCount, withoutScheduleCount int
	for _, p := range contractPairs {
		if p.Schedule != nil {
			withScheduleCount++
			scheduledFor = p.Config.ID
		} else {
			withoutScheduleCount++
		}
	}
	if withScheduleCount != 1 || withoutScheduleCount != 6 {
		t.Fatalf("ListWithSchedules schedule counts: scheduled=%d unscheduled=%d, want 1 scheduled and 6 unscheduled", withScheduleCount, withoutScheduleCount)
	}
	if scheduledFor != enabled.ID {
		t.Fatalf("ListWithSchedules scheduled config = %d, want %d", scheduledFor, enabled.ID)
	}

	// --- ClearSchedule happy path; second call → ErrNotFound. ---
	if err := repo.ClearSchedule(ctx, enabled.ID); err != nil {
		t.Fatalf("ClearSchedule returned error: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, enabled.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSchedule after ClearSchedule = %v, want ErrNotFound", err)
	}
	if err := repo.ClearSchedule(ctx, enabled.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ClearSchedule(missing) = %v, want ErrNotFound", err)
	}

	// --- Delete happy path + double-delete returns ErrNotFound. ---
	if err := repo.Delete(ctx, listC.ID); err != nil {
		t.Fatalf("Delete(listC) returned error: %v", err)
	}
	if _, err := repo.Get(ctx, listC.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete(listC) = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, listC.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(listC) second call = %v, want ErrNotFound", err)
	}

	// --- FK cascade: schedule rows die with the parent config. ---
	cascade := &models.SourceConfig{
		SourceID: sourceConfigsContractSourcePrefix + "cascade",
		Label:    "WithSchedule",
	}
	if err := repo.Create(ctx, cascade); err != nil {
		t.Fatalf("Create(cascade) returned error: %v", err)
	}
	if err := repo.SetSchedule(ctx, cascade.ID, "@hourly"); err != nil {
		t.Fatalf("SetSchedule(cascade) returned error: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, cascade.ID); err != nil {
		t.Fatalf("GetSchedule(cascade) returned error: %v", err)
	}
	if err := repo.Delete(ctx, cascade.ID); err != nil {
		t.Fatalf("Delete(cascade) returned error: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, cascade.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSchedule after FK cascade = %v, want ErrNotFound", err)
	}
}

// filterSourceConfigsContractRows narrows a List() result to rows whose
// source_id falls within the contract prefix. Used to keep List
// assertions stable in the face of decoys / migration seeds.
func filterSourceConfigsContractRows(all []models.SourceConfig) []models.SourceConfig {
	var out []models.SourceConfig
	for _, c := range all {
		if strings.HasPrefix(c.SourceID, sourceConfigsContractSourcePrefix) {
			out = append(out, c)
		}
	}
	return out
}

func filterSourceConfigsContractPairs(all []ConfigWithSchedule) []ConfigWithSchedule {
	var out []ConfigWithSchedule
	for _, p := range all {
		if strings.HasPrefix(p.Config.SourceID, sourceConfigsContractSourcePrefix) {
			out = append(out, p)
		}
	}
	return out
}

func sourceConfigsListContainsSource(all []models.SourceConfig, sourceID string) bool {
	for _, c := range all {
		if c.SourceID == sourceID {
			return true
		}
	}
	return false
}

// forceSourceConfigTimestamps rewrites both created_at and updated_at on
// a config row via raw SQL so a subsequent Update can be asserted to
// have advanced updated_at past created_at. The repository's normal
// path uses the Go wall clock with second-precision formatting; if Create
// and Update fall in the same second the round-tripped timestamps would
// compare equal and an `.After` assertion would silently regress. Forcing
// both columns into the deterministic past avoids that race.
func forceSourceConfigTimestamps(ctx context.Context, database *DB, id int64, createdAt, updatedAt string) error {
	query := database.Dialect().RewritePlaceholders(
		`UPDATE source_configs SET created_at = ?, updated_at = ? WHERE id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and id are still bound as parameters
	_, err := database.Writer().ExecContext(ctx, query, createdAt, updatedAt, id)
	return err
}

// assertSourceConfigScheduleLastRunText pins the on-disk format of
// source_config_schedules.last_run so a regression to a different
// representation (RFC3339, fractional seconds, timezone-suffixed) would
// be caught immediately. The Go read path normalizes several formats,
// so only a raw probe makes the actually-stored bytes visible.
//
// The SQLite column is declared DATETIME and the modernc driver
// auto-parses DATETIME values into time.Time before Scan sees them,
// which would convert the on-disk `1970-01-01 00:01:40` into the Go
// RFC3339-ish `1970-01-01T00:01:40Z` before our assertion runs. CAST to
// TEXT strips the column's declared affinity from the result schema so
// the driver hands back the bytes verbatim — the only way to assert the
// actual stored format from Go.
func assertSourceConfigScheduleLastRunText(t *testing.T, database *DB, configID int64, want string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CAST(last_run AS TEXT) FROM source_config_schedules WHERE config_id = ?`)
	var got string
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; config id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, configID).Scan(&got); err != nil {
		t.Fatalf("assertSourceConfigScheduleLastRunText(%d) returned error: %v", configID, err)
	}
	if got != want {
		t.Fatalf("source_config_schedules.last_run for config %d = %q, want %q (YYYY-MM-DD HH:MM:SS UTC format pin)", configID, got, want)
	}
}

// assertSourceConfigScheduleNextRunIsNULL pins the on-disk NULL-ness of
// source_config_schedules.next_run via a raw probe. The Go path
// normalizes NULL to a nil *time.Time, which is enough for callers, but
// only a raw probe can prove the column is actually NULL on disk (vs.
// holding e.g. a zero-time or an empty string that the Go scanner
// silently maps to nil).
//
// The query wraps next_run in a CASE expression so the result schema
// has no column affinity: SQLite's DATETIME affinity would otherwise
// route the value through the modernc auto-parser, and Postgres TEXT
// NULL stays NULL through the CASE — both dialects therefore return
// the literal string "null" for NULL rows and the value's CAST(... AS
// TEXT) otherwise.
func assertSourceConfigScheduleNextRunIsNULL(t *testing.T, database *DB, configID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CASE WHEN next_run IS NULL THEN 'null' ELSE CAST(next_run AS TEXT) END
		   FROM source_config_schedules WHERE config_id = ?`)
	var got string
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; config id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, configID).Scan(&got); err != nil {
		t.Fatalf("assertSourceConfigScheduleNextRunIsNULL(%d) returned error: %v", configID, err)
	}
	if got != "null" {
		t.Fatalf("source_config_schedules.next_run for config %d = %q, want %q (raw NULL probe — UpdateScheduleRun must unconditionally write next_run, including NULL)", configID, got, "null")
	}
}
