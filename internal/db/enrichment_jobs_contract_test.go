package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	enrichmentJobsContractSlug = "enrichment_jobs"
	// enrichmentJobsContractMarker is embedded in EnrichmentFilter.TitleContains
	// on every contract row so cleanEnrichmentJobsContractTables can scoop
	// the row up via a `filter_json LIKE '%<marker>%'` filter. The marker
	// is unique enough that no production caller's TitleContains string
	// could collide with it.
	enrichmentJobsContractMarker = "contract_enrichment_jobs_marker"
	// enrichmentJobsContractFilterPattern is the LIKE pattern used by the
	// cleanup query against filter_json (which is always non-NULL since
	// CreateJob marshals an empty filter as `{}` — the contract rows set
	// TitleContains to the marker so the JSON encoding always embeds the
	// marker substring).
	enrichmentJobsContractFilterPattern = "%" + enrichmentJobsContractMarker + "%"
	// enrichmentJobsContractDecoyMarker keeps the decoy completed-job row
	// out of cleanup's LIKE filter (its TitleContains is empty, so its
	// filter_json is `{}` and the LIKE on the marker substring misses it).
	// The decoy is removed by an explicit per-id Cleanup registered
	// IMMEDIATELY after the decoy CreateJob success.
	enrichmentJobsContractDecoyMarker = "seed-decoy-enrichment-jobs"
)

// TestEnrichmentJobsRepositoryContract exercises EnrichmentJobsRepository
// against both SQLite (locally) and the CI-provisioned Postgres service via
// the shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that replaced LastInsertId with
// `RETURNING id` and routed every statement through the dialect placeholder
// rewriter, AND the state machine / counter invariants enforced server-side.
func TestEnrichmentJobsRepositoryContract(t *testing.T) {
	runRepositoryContract(t, enrichmentJobsContractSlug, func(t *testing.T, database *DB) {
		cleanEnrichmentJobsContractTables(t, database)
		t.Cleanup(func() {
			cleanEnrichmentJobsContractTables(t, database)
		})
		runEnrichmentJobsRepositoryContract(t, database)
	})
}

func runEnrichmentJobIncompleteAuditContract(t *testing.T, database *DB) {
	t.Helper()
	repo := NewEnrichmentJobsRepository(database)
	if _, err := repo.MarkJobAuditIncomplete(t.Context(), -1, false, "incomplete book audit"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkJobAuditIncomplete missing job: %v, want ErrNotFound", err)
	}
	for _, tc := range []struct {
		name             string
		requestCancelled bool
		alreadyCancelled bool
		wantStatus       models.EnrichmentJobStatus
	}{
		{name: "running", wantStatus: models.EnrichmentJobStatusFailed},
		{name: "shutdown", requestCancelled: true, wantStatus: models.EnrichmentJobStatusCancelled},
		{name: "cancelled by API", alreadyCancelled: true, wantStatus: models.EnrichmentJobStatusCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			job := &models.EnrichmentJob{Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " incomplete-audit"}}
			if err := repo.CreateJob(ctx, job, []int64{7001, 7002}); err != nil {
				t.Fatal(err)
			}
			if err := repo.MarkRunning(ctx, job.ID); err != nil {
				t.Fatal(err)
			}
			const skipReason = "select an edition manually"
			if err := repo.MarkBookProcessed(ctx, job.ID, 7001, models.EnrichmentJobBookStatusSkipped, skipReason); err != nil {
				t.Fatal(err)
			}
			if tc.alreadyCancelled {
				if err := repo.CancelJob(ctx, job.ID); err != nil {
					t.Fatal(err)
				}
			}
			before, err := repo.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			finishedAt := before.FinishedAt
			const reason = "incomplete book audit"
			cancelledCtx, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := repo.MarkJobAuditIncomplete(cancelledCtx, job.ID, tc.requestCancelled, reason); !errors.Is(err, context.Canceled) {
				t.Fatalf("MarkJobAuditIncomplete cancelled context: %v, want context.Canceled", err)
			}
			for range 2 {
				status, err := repo.MarkJobAuditIncomplete(ctx, job.ID, tc.requestCancelled, reason)
				if err != nil || status != tc.wantStatus {
					t.Fatalf("MarkJobAuditIncomplete = %q, %v, want %q", status, err, tc.wantStatus)
				}
				after, err := repo.GetJob(ctx, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if after.FinishedAt == nil || (finishedAt != nil && *after.FinishedAt != *finishedAt) ||
					after.LastError == nil || *after.LastError != reason || after.ProcessedBooks != 1 {
					t.Fatalf("finalized job = %+v, want original finish time and counters with audit error", after)
				}
				finishedAt = after.FinishedAt
			}
			rows, _, err := repo.ListJobBooks(ctx, job.ID, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 || rows[0].Status != models.EnrichmentJobBookStatusSkipped ||
				rows[0].Error == nil || *rows[0].Error != skipReason || rows[1].Status != models.EnrichmentJobBookStatusPending {
				t.Fatalf("audit rows = %+v, want the original skip and one pending book", rows)
			}
		})
	}
}

// cleanEnrichmentJobsContractTables removes every contract-tagged row this
// slice might have written. enrichment_job_books.job_id is ON DELETE
// CASCADE on the parent FK, so deleting the parent rows by filter_json
// pattern takes the child rows with them. Runs both at slice start
// (defensive) and on t.Cleanup.
func cleanEnrichmentJobsContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, enrichmentJobsContractSlug, "")

	query := database.Dialect().RewritePlaceholders(
		"DELETE FROM enrichment_jobs WHERE filter_json LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract filter-json pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, enrichmentJobsContractFilterPattern); err != nil {
		t.Fatalf("cleaning enrichment_jobs contract rows with %q: %v", query, err)
	}
}

func runEnrichmentJobsRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewEnrichmentJobsRepository(database)

	const missingID int64 = -1

	// --- Empty-DB / missing-ID error contract --------------------------

	// GetJob(missing) → ErrNotFound.
	if got, err := repo.GetJob(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetJob(missing) error = %v, want ErrNotFound (got=%+v)", err, got)
	}
	// GetActiveJob on the empty DB returns (nil, nil).
	if got, err := repo.GetActiveJob(ctx); err != nil {
		t.Fatalf("GetActiveJob(empty) returned error: %v", err)
	} else if got != nil {
		t.Fatalf("GetActiveJob(empty) = %+v, want nil", got)
	}
	// MarkRunning(missing) bubbles up the ErrNotFound from statusOf.
	if err := repo.MarkRunning(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRunning(missing) error = %v, want ErrNotFound", err)
	}
	// MarkJobCompleted(missing, terminal) → ErrNotFound from statusOf.
	if err := repo.MarkJobCompleted(ctx, missingID, models.EnrichmentJobStatusCompleted, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkJobCompleted(missing) error = %v, want ErrNotFound", err)
	}
	// CancelJob(missing) → ErrNotFound from statusOf.
	if err := repo.CancelJob(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CancelJob(missing) error = %v, want ErrNotFound", err)
	}
	// MarkJobCompleted with non-terminal status → transition error (not
	// ErrNotFound — the terminal check fires BEFORE the statusOf lookup,
	// so a missing id with a non-terminal target returns the terminal
	// rejection rather than the missing-id error).
	if err := repo.MarkJobCompleted(ctx, missingID, models.EnrichmentJobStatusQueued, nil); err == nil {
		t.Fatalf("MarkJobCompleted(missing, queued) returned nil; want non-terminal rejection")
	} else if errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkJobCompleted(missing, queued) returned ErrNotFound; want terminal rejection")
	}

	// --- Decoy non-contract job ----------------------------------------

	// A completed decoy job whose filter_json does NOT contain the
	// contract marker. The decoy MUST survive every contract operation
	// (including the LIKE-based cleanup that runs on t.Cleanup) — it is
	// retained via an explicit per-id Cleanup registered IMMEDIATELY
	// after the decoy CreateJob success. It is completed (terminal) so it
	// does not trip the single-active-job partial unique index when the
	// contract rows are inserted.
	decoyJob := &models.EnrichmentJob{
		// TitleContains uses a marker that does NOT match the contract
		// LIKE pattern so the table-wide cleanup cannot scoop it up.
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractDecoyMarker},
	}
	if err := repo.CreateJob(ctx, decoyJob, []int64{1001, 1002}); err != nil {
		t.Fatalf("CreateJob(decoy) returned error: %v", err)
	}
	// Register cleanup IMMEDIATELY after success — before any other
	// assertion that could t.Fatal and leak the row. The decoy's
	// filter_json marker is NOT contract-prefixed so the LIKE-based safety
	// net in cleanEnrichmentJobsContractTables cannot reach it.
	t.Cleanup(func() {
		query := database.Dialect().RewritePlaceholders(
			"DELETE FROM enrichment_jobs WHERE id = ?")
		//#nosec G701 -- decoy cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the decoy id is still bound as a parameter
		if _, err := database.Writer().ExecContext(context.Background(), query, decoyJob.ID); err != nil {
			t.Errorf("cleaning enrichment_jobs contract decoy %d: %v", decoyJob.ID, err)
		}
	})
	if decoyJob.ID <= 0 {
		t.Fatalf("CreateJob(decoy) id = %d, want > 0", decoyJob.ID)
	}
	// Move decoy to completed so it does NOT trip the single-active-job
	// partial unique index when subsequent contract jobs are inserted.
	if err := repo.MarkRunning(ctx, decoyJob.ID); err != nil {
		t.Fatalf("MarkRunning(decoy) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, decoyJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(decoy) returned error: %v", err)
	}

	// Capture baseline counts so subsequent assertions key off the delta,
	// not absolute totals.
	_, baselineJobsTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(baseline) returned error: %v", err)
	}

	// --- CreateJob validation ------------------------------------------

	// nil job is rejected without touching the DB.
	if err := repo.CreateJob(ctx, nil, []int64{1}); err == nil {
		t.Fatalf("CreateJob(nil job) returned nil error; want validation rejection")
	}
	// empty bookIDs rejected.
	if err := repo.CreateJob(ctx, &models.EnrichmentJob{}, nil); err == nil {
		t.Fatalf("CreateJob(nil bookIDs) returned nil error; want validation rejection")
	}
	if err := repo.CreateJob(ctx, &models.EnrichmentJob{}, []int64{}); err == nil {
		t.Fatalf("CreateJob(empty bookIDs) returned nil error; want validation rejection")
	}
	// bookIDs containing 0 / negative rejected before any DB call.
	if err := repo.CreateJob(ctx, &models.EnrichmentJob{}, []int64{1, 0, 2}); err == nil {
		t.Fatalf("CreateJob(zero in bookIDs) returned nil error; want validation rejection")
	}
	if err := repo.CreateJob(ctx, &models.EnrichmentJob{}, []int64{-3}); err == nil {
		t.Fatalf("CreateJob(negative in bookIDs) returned nil error; want validation rejection")
	}
	// Baseline-delta check after every validation rejection: total count
	// must NOT advance — proves the validation aborted BEFORE any DB call.
	_, postValidationTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(post-validation) returned error: %v", err)
	}
	if postValidationTotal != baselineJobsTotal {
		t.Fatalf("ListJobs(post-validation) total = %d, want %d (validation leaked a row)", postValidationTotal, baselineJobsTotal)
	}

	// --- CreateJob happy path: ID, status override, counters, defaults --

	// Caller-supplied CreatedAt is preserved; caller-supplied status
	// 'running' is forced to 'queued'; counters are zeroed; StartedAt,
	// FinishedAt, LastError are forced to nil.
	pinnedCreated := models.FromUnixMilli(1_500_000_000_000)
	floorVal := 0.75
	strategyVal := "blank-wins"
	preservedJob := &models.EnrichmentJob{
		Status:          models.EnrichmentJobStatusRunning, // must be overridden
		Filter:          models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " preserved"},
		CreatedAt:       pinnedCreated,
		ConfidenceFloor: &floorVal,
		MergeStrategy:   &strategyVal,
		// Pre-set timestamps + LastError so the contract that CreateJob
		// nukes them is observable.
		StartedAt:  &pinnedCreated,
		FinishedAt: &pinnedCreated,
		LastError:  strPtr("should be nuked"),
	}
	bookIDs := []int64{101, 102, 103}
	if err := repo.CreateJob(ctx, preservedJob, bookIDs); err != nil {
		t.Fatalf("CreateJob(preserved) returned error: %v", err)
	}
	if preservedJob.ID <= 0 {
		t.Fatalf("CreateJob(preserved) ID = %d, want > 0 (RETURNING id miswired?)", preservedJob.ID)
	}
	if preservedJob.Status != models.EnrichmentJobStatusQueued {
		t.Fatalf("CreateJob(preserved) Status = %q, want queued (caller-supplied 'running' must be overridden)", preservedJob.Status)
	}
	if preservedJob.TotalBooks != len(bookIDs) {
		t.Fatalf("CreateJob(preserved) TotalBooks = %d, want %d", preservedJob.TotalBooks, len(bookIDs))
	}
	if preservedJob.ProcessedBooks != 0 || preservedJob.SucceededBooks != 0 || preservedJob.FailedBooks != 0 {
		t.Fatalf("CreateJob(preserved) counters = processed=%d succ=%d fail=%d, want all 0",
			preservedJob.ProcessedBooks, preservedJob.SucceededBooks, preservedJob.FailedBooks)
	}
	if preservedJob.CreatedAt.Time.UnixMilli() != pinnedCreated.Time.UnixMilli() {
		t.Fatalf("CreateJob(preserved) overwrote CreatedAt: got=%d want=%d",
			preservedJob.CreatedAt.Time.UnixMilli(), pinnedCreated.Time.UnixMilli())
	}
	if preservedJob.StartedAt != nil {
		t.Fatalf("CreateJob(preserved) StartedAt = %+v, want nil", preservedJob.StartedAt)
	}
	if preservedJob.FinishedAt != nil {
		t.Fatalf("CreateJob(preserved) FinishedAt = %+v, want nil", preservedJob.FinishedAt)
	}
	if preservedJob.LastError != nil {
		t.Fatalf("CreateJob(preserved) LastError = %v, want nil", preservedJob.LastError)
	}
	// On-disk probes for the nullable columns. The populated ConfidenceFloor
	// and MergeStrategy branches are pinned NOT NULL; started_at,
	// finished_at, last_error are pinned NULL.
	assertEnrichmentJobColumnIsNull(t, database, preservedJob.ID, "started_at")
	assertEnrichmentJobColumnIsNull(t, database, preservedJob.ID, "finished_at")
	assertEnrichmentJobColumnIsNull(t, database, preservedJob.ID, "last_error")
	assertEnrichmentJobColumnIsNotNull(t, database, preservedJob.ID, "confidence_floor")
	assertEnrichmentJobColumnIsNotNull(t, database, preservedJob.ID, "merge_strategy")
	// preservedJob supplied no LibraryID (zero), so CreateJob defaults it to the
	// shared default library on BOTH the in-memory struct and on disk. The Go
	// read path scans library_id into a plain int64, so only a raw probe catches
	// a 0/wrong-library regression.
	if preservedJob.LibraryID != models.DefaultLibraryID {
		t.Fatalf("CreateJob(preserved) LibraryID = %d, want %d (default-library backfill)", preservedJob.LibraryID, models.DefaultLibraryID)
	}
	assertEnrichmentJobLibraryIDOnDisk(t, database, preservedJob.ID, models.DefaultLibraryID)
	// ListJobs delta: exactly +1.
	_, postCreateTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(post-create preserved) returned error: %v", err)
	}
	if postCreateTotal != baselineJobsTotal+1 {
		t.Fatalf("ListJobs(post-create preserved) total = %d, want %d (RETURNING id should add exactly +1)",
			postCreateTotal, baselineJobsTotal+1)
	}
	// Round-trip Filter + ConfidenceFloor + MergeStrategy.
	gotPreserved, err := repo.GetJob(ctx, preservedJob.ID)
	if err != nil {
		t.Fatalf("GetJob(preserved) returned error: %v", err)
	}
	if gotPreserved.Filter.TitleContains != preservedJob.Filter.TitleContains {
		t.Fatalf("GetJob(preserved).Filter.TitleContains = %q, want %q",
			gotPreserved.Filter.TitleContains, preservedJob.Filter.TitleContains)
	}
	if gotPreserved.ConfidenceFloor == nil || *gotPreserved.ConfidenceFloor != floorVal {
		t.Fatalf("GetJob(preserved).ConfidenceFloor = %v, want %v", gotPreserved.ConfidenceFloor, floorVal)
	}
	if gotPreserved.MergeStrategy == nil || *gotPreserved.MergeStrategy != strategyVal {
		t.Fatalf("GetJob(preserved).MergeStrategy = %v, want %v", gotPreserved.MergeStrategy, strategyVal)
	}
	if gotPreserved.LibraryID != models.DefaultLibraryID {
		t.Fatalf("GetJob(preserved).LibraryID = %d, want %d", gotPreserved.LibraryID, models.DefaultLibraryID)
	}

	// Transition preservedJob to completed so subsequent contract jobs can
	// be inserted without tripping the single-active-job partial unique
	// index. The transition itself is exercised in the matrix below — here
	// we just need the row out of the active state.
	if err := repo.MarkRunning(ctx, preservedJob.ID); err != nil {
		t.Fatalf("MarkRunning(preserved) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, preservedJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(preserved) returned error: %v", err)
	}

	// --- Library scope: explicit library + scoped reads -----------------
	// No job is active here (preservedJob + decoy are completed), so a job in a
	// SECOND library can be created and exercised against the new library-scoped
	// reads before the rest of the matrix resumes.
	secondLibrary := &models.Library{Name: enrichmentJobsContractMarker + " second library"}
	if _, err := NewLibraryRepository(database).Create(ctx, secondLibrary); err != nil {
		t.Fatalf("create second library: %v", err)
	}
	scopedJob := &models.EnrichmentJob{
		LibraryID: secondLibrary.ID,
		Filter:    models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " scoped"},
	}
	if err := repo.CreateJob(ctx, scopedJob, []int64{201, 202}); err != nil {
		t.Fatalf("CreateJob(scoped) returned error: %v", err)
	}
	if scopedJob.LibraryID != secondLibrary.ID {
		t.Fatalf("CreateJob(scoped) LibraryID = %d, want %d (explicit library not preserved)", scopedJob.LibraryID, secondLibrary.ID)
	}
	assertEnrichmentJobLibraryIDOnDisk(t, database, scopedJob.ID, secondLibrary.ID)
	if gotScoped, err := repo.GetJob(ctx, scopedJob.ID); err != nil {
		t.Fatalf("GetJob(scoped) returned error: %v", err)
	} else if gotScoped.LibraryID != secondLibrary.ID {
		t.Fatalf("GetJob(scoped).LibraryID = %d, want %d", gotScoped.LibraryID, secondLibrary.ID)
	}

	// scopedJob is the single active (queued) job now. GetActiveJobForLibraries
	// surfaces it to its own library, hides it from others, and the empty set
	// touches no rows — while the unscoped GetActiveJob (worker path) still sees
	// it server-wide.
	if got, err := repo.GetActiveJobForLibraries(ctx, []int64{secondLibrary.ID}); err != nil {
		t.Fatalf("GetActiveJobForLibraries(second) error: %v", err)
	} else if got == nil || got.ID != scopedJob.ID {
		t.Fatalf("GetActiveJobForLibraries(second) = %+v, want job %d", got, scopedJob.ID)
	}
	if got, err := repo.GetActiveJobForLibraries(ctx, []int64{models.DefaultLibraryID}); err != nil {
		t.Fatalf("GetActiveJobForLibraries(default) error: %v", err)
	} else if got != nil {
		t.Fatalf("GetActiveJobForLibraries(default) = %+v, want nil (active job is in another library)", got)
	}
	if got, err := repo.GetActiveJobForLibraries(ctx, nil); err != nil {
		t.Fatalf("GetActiveJobForLibraries(nil) error: %v", err)
	} else if got != nil {
		t.Fatalf("GetActiveJobForLibraries(nil) = %+v, want nil (empty set touches no rows)", got)
	}
	if got, err := repo.GetActiveJob(ctx); err != nil {
		t.Fatalf("GetActiveJob(global) error: %v", err)
	} else if got == nil || got.ID != scopedJob.ID {
		t.Fatalf("GetActiveJob(global) = %+v, want job %d (worker path stays server-wide)", got, scopedJob.ID)
	}

	// ListJobsByLibraryIDs: the second library sees only scopedJob; the default
	// library sees default-library jobs but NOT scopedJob; the empty set returns
	// nothing without touching the database.
	if secondList, secondTotal, err := repo.ListJobsByLibraryIDs(ctx, []int64{secondLibrary.ID}, 50, 0); err != nil {
		t.Fatalf("ListJobsByLibraryIDs(second) error: %v", err)
	} else if secondTotal != 1 || len(secondList) != 1 || secondList[0].ID != scopedJob.ID {
		t.Fatalf("ListJobsByLibraryIDs(second) = %+v (total %d), want only job %d", secondList, secondTotal, scopedJob.ID)
	}
	defaultList, _, err := repo.ListJobsByLibraryIDs(ctx, []int64{models.DefaultLibraryID}, 50, 0)
	if err != nil {
		t.Fatalf("ListJobsByLibraryIDs(default) error: %v", err)
	}
	for _, j := range defaultList {
		if j.ID == scopedJob.ID {
			t.Fatalf("ListJobsByLibraryIDs(default) leaked second-library job %d", scopedJob.ID)
		}
		if j.LibraryID != models.DefaultLibraryID {
			t.Fatalf("ListJobsByLibraryIDs(default) returned job %d in library %d, want only default library", j.ID, j.LibraryID)
		}
	}
	if emptyList, emptyTotal, err := repo.ListJobsByLibraryIDs(ctx, nil, 50, 0); err != nil {
		t.Fatalf("ListJobsByLibraryIDs(nil) error: %v", err)
	} else if emptyTotal != 0 || len(emptyList) != 0 {
		t.Fatalf("ListJobsByLibraryIDs(nil) = %+v (total %d), want empty (empty set touches no rows)", emptyList, emptyTotal)
	}

	// Free the active slot for the rest of the contract matrix.
	if err := repo.MarkRunning(ctx, scopedJob.ID); err != nil {
		t.Fatalf("MarkRunning(scoped) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, scopedJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(scoped) returned error: %v", err)
	}

	// --- CreateJob default-clock branch + nil pointer branches ----------

	// Default-clock branch: zero CreatedAt is populated within 1s of the
	// wall clock surrounding the call. nil ConfidenceFloor + nil
	// MergeStrategy write SQL NULL on disk (raw probes).
	wallBefore := time.Now()
	defaultJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " default-clock"},
	}
	if err := repo.CreateJob(ctx, defaultJob, []int64{201, 202, 203}); err != nil {
		t.Fatalf("CreateJob(default) returned error: %v", err)
	}
	wallAfter := time.Now()
	if defaultJob.ID <= 0 {
		t.Fatalf("CreateJob(default) ID = %d, want > 0", defaultJob.ID)
	}
	assertEnrichmentJobWithinWindow(t, "CreateJob(default).CreatedAt", defaultJob.CreatedAt.Time, wallBefore, wallAfter)
	// Nil pointer branches → raw probes for SQL NULL on disk.
	assertEnrichmentJobColumnIsNull(t, database, defaultJob.ID, "confidence_floor")
	assertEnrichmentJobColumnIsNull(t, database, defaultJob.ID, "merge_strategy")
	// Empty-string MergeStrategy is also encoded as SQL NULL on disk per
	// the `*MergeStrategy != ""` guard in CreateJob.
	emptyStrategy := ""
	emptyStrategyJob := &models.EnrichmentJob{
		Filter:        models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " empty-strategy"},
		MergeStrategy: &emptyStrategy,
	}
	// First transition defaultJob out of active state.
	if err := repo.MarkRunning(ctx, defaultJob.ID); err != nil {
		t.Fatalf("MarkRunning(default for partial-index gap) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, defaultJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(default for partial-index gap) returned error: %v", err)
	}
	if err := repo.CreateJob(ctx, emptyStrategyJob, []int64{301}); err != nil {
		t.Fatalf("CreateJob(emptyStrategy) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNull(t, database, emptyStrategyJob.ID, "merge_strategy")
	// Round-trip emptyStrategyJob via GetJob and assert MergeStrategy reads
	// back as nil — not as &"". A regression where the scan logic dropped the
	// sql.NullString.Valid check would round-trip nil → &"" silently; the
	// on-disk NULL probe above plus this round-trip together pin both halves
	// of the contract.
	gotEmptyStrategy, err := repo.GetJob(ctx, emptyStrategyJob.ID)
	if err != nil {
		t.Fatalf("GetJob(emptyStrategy) returned error: %v", err)
	}
	if gotEmptyStrategy.MergeStrategy != nil {
		t.Fatalf("GetJob(emptyStrategy).MergeStrategy = %v, want nil (NULL on disk must round-trip as nil pointer, not &\"\")", gotEmptyStrategy.MergeStrategy)
	}
	// Round-trip defaultJob's Filter via GetJob to confirm the in-memory
	// EnrichmentFilter survives the JSON-marshal/round-trip path.
	gotDefault, err := repo.GetJob(ctx, defaultJob.ID)
	if err != nil {
		t.Fatalf("GetJob(default) returned error: %v", err)
	}
	if gotDefault.Filter.TitleContains != defaultJob.Filter.TitleContains {
		t.Fatalf("GetJob(default).Filter.TitleContains = %q, want %q",
			gotDefault.Filter.TitleContains, defaultJob.Filter.TitleContains)
	}
	// Move emptyStrategyJob to terminal for subsequent operations.
	if err := repo.MarkRunning(ctx, emptyStrategyJob.ID); err != nil {
		t.Fatalf("MarkRunning(emptyStrategy) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, emptyStrategyJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(emptyStrategy) returned error: %v", err)
	}

	// ConfidenceFloor=0.0 round-trip: a *float64(0) MUST encode as a non-NULL
	// row (the pointer is non-nil even though the dereferenced value is the
	// zero float). A regression that switched the CreateJob branch from
	// `if job.ConfidenceFloor != nil` to `if *job.ConfidenceFloor > 0` would
	// silently flip 0.0 to NULL and round-trip nil — only this explicit zero
	// case catches it because every other ConfidenceFloor test in the slice
	// uses a non-zero floor.
	zeroFloor := 0.0
	zeroFloorJob := &models.EnrichmentJob{
		Filter:          models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " zero-floor"},
		ConfidenceFloor: &zeroFloor,
	}
	if err := repo.CreateJob(ctx, zeroFloorJob, []int64{350}); err != nil {
		t.Fatalf("CreateJob(zero-floor) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, zeroFloorJob.ID, "confidence_floor")
	gotZeroFloor, err := repo.GetJob(ctx, zeroFloorJob.ID)
	if err != nil {
		t.Fatalf("GetJob(zero-floor) returned error: %v", err)
	}
	if gotZeroFloor.ConfidenceFloor == nil {
		t.Fatalf("GetJob(zero-floor).ConfidenceFloor is nil, want &0.0 (a *float64(0) must round-trip as non-nil)")
	}
	if *gotZeroFloor.ConfidenceFloor != 0.0 {
		t.Fatalf("GetJob(zero-floor).ConfidenceFloor = %v, want 0.0", *gotZeroFloor.ConfidenceFloor)
	}
	// Move zeroFloorJob to terminal for subsequent operations.
	if err := repo.MarkRunning(ctx, zeroFloorJob.ID); err != nil {
		t.Fatalf("MarkRunning(zero-floor) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, zeroFloorJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(zero-floor) returned error: %v", err)
	}

	// --- Child-row count + atomicity ------------------------------------

	// preservedJob was created with 3 distinct positive bookIDs (101, 102, 103).
	// ListJobBooks must return exactly 3 rows each at status='pending' with
	// NULL error and NULL processed_at. The raw probe pins processed_at NULL
	// on disk.
	preservedBooks, preservedBooksTotal, err := repo.ListJobBooks(ctx, preservedJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(preserved) returned error: %v", err)
	}
	if preservedBooksTotal != len(bookIDs) || len(preservedBooks) != len(bookIDs) {
		t.Fatalf("ListJobBooks(preserved) total=%d len=%d, want both %d",
			preservedBooksTotal, len(preservedBooks), len(bookIDs))
	}
	for _, b := range preservedBooks {
		if b.Status != models.EnrichmentJobBookStatusPending {
			t.Fatalf("ListJobBooks(preserved) book %d status = %q, want pending", b.BookID, b.Status)
		}
		if b.Error != nil {
			t.Fatalf("ListJobBooks(preserved) book %d Error = %v, want nil", b.BookID, b.Error)
		}
		if b.ProcessedAt != nil {
			t.Fatalf("ListJobBooks(preserved) book %d ProcessedAt = %v, want nil", b.BookID, b.ProcessedAt)
		}
		assertEnrichmentJobBookColumnIsNull(t, database, preservedJob.ID, b.BookID, "processed_at")
		assertEnrichmentJobBookColumnIsNull(t, database, preservedJob.ID, b.BookID, "error")
	}

	// --- Status transition matrix ---------------------------------------

	// queued → running happy path: started_at within 1s of wall clock.
	transJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " transition"},
	}
	if err := repo.CreateJob(ctx, transJob, []int64{401, 402}); err != nil {
		t.Fatalf("CreateJob(transition) returned error: %v", err)
	}
	wallBeforeRun := time.Now()
	if err := repo.MarkRunning(ctx, transJob.ID); err != nil {
		t.Fatalf("MarkRunning(transition) returned error: %v", err)
	}
	wallAfterRun := time.Now()
	gotTrans, err := repo.GetJob(ctx, transJob.ID)
	if err != nil {
		t.Fatalf("GetJob(transition post-run) returned error: %v", err)
	}
	if gotTrans.Status != models.EnrichmentJobStatusRunning {
		t.Fatalf("GetJob(transition post-run) Status = %q, want running", gotTrans.Status)
	}
	if gotTrans.StartedAt == nil {
		t.Fatalf("GetJob(transition post-run) StartedAt is nil; MarkRunning did not stamp")
	}
	assertEnrichmentJobWithinWindow(t, "MarkRunning(transition).StartedAt",
		gotTrans.StartedAt.Time, wallBeforeRun, wallAfterRun)

	// queued → completed rejected (must go through running first).
	// Use a fresh queued job since transJob is now running.
	mustRunFirstJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " must-run-first"},
	}
	// We need the transition job to be terminal first so the new queued
	// job doesn't trip the partial unique index. Roll transJob to running
	// → completed so the matrix can use it later; then create a fresh job
	// that is queued, then try queued → completed.
	if err := repo.MarkJobCompleted(ctx, transJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(transition → completed) returned error: %v", err)
	}
	if err := repo.CreateJob(ctx, mustRunFirstJob, []int64{501}); err != nil {
		t.Fatalf("CreateJob(must-run-first) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, mustRunFirstJob.ID, models.EnrichmentJobStatusCompleted, nil); err == nil {
		t.Fatalf("MarkJobCompleted(queued → completed) returned nil; want transition rejection")
	}
	// Roll out: queued → running → failed with non-nil lastErr.
	if err := repo.MarkRunning(ctx, mustRunFirstJob.ID); err != nil {
		t.Fatalf("MarkRunning(must-run-first) returned error: %v", err)
	}
	failMsg := "boom"
	if err := repo.MarkJobCompleted(ctx, mustRunFirstJob.ID, models.EnrichmentJobStatusFailed, &failMsg); err != nil {
		t.Fatalf("MarkJobCompleted(running → failed with msg) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, mustRunFirstJob.ID, "finished_at")
	assertEnrichmentJobColumnIsNotNull(t, database, mustRunFirstJob.ID, "last_error")
	// Same-state rejection: re-mark completed already-failed.
	if err := repo.MarkJobCompleted(ctx, mustRunFirstJob.ID, models.EnrichmentJobStatusFailed, nil); err == nil {
		t.Fatalf("MarkJobCompleted(failed → failed same-state) returned nil; want rejection")
	}

	// queued → failed direct transition (legalTransition permits it without
	// passing through running first). Pins the documented queued-to-terminal
	// path; a regression that narrowed legalTransition to require a 'running'
	// preamble would be caught here.
	queuedFailJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " queued-fail-direct"},
	}
	if err := repo.CreateJob(ctx, queuedFailJob, []int64{451}); err != nil {
		t.Fatalf("CreateJob(queued-fail) returned error: %v", err)
	}
	qfMsg := "queued-direct-fail"
	if err := repo.MarkJobCompleted(ctx, queuedFailJob.ID, models.EnrichmentJobStatusFailed, &qfMsg); err != nil {
		t.Fatalf("MarkJobCompleted(queued → failed direct) returned error: %v", err)
	}
	gotQueuedFail, err := repo.GetJob(ctx, queuedFailJob.ID)
	if err != nil {
		t.Fatalf("GetJob(queued-fail post-fail) returned error: %v", err)
	}
	if gotQueuedFail.Status != models.EnrichmentJobStatusFailed {
		t.Fatalf("GetJob(queued-fail post-fail).Status = %q, want failed", gotQueuedFail.Status)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, queuedFailJob.ID, "finished_at")
	assertEnrichmentJobColumnIsNotNull(t, database, queuedFailJob.ID, "last_error")
	if gotQueuedFail.LastError == nil || *gotQueuedFail.LastError != qfMsg {
		t.Fatalf("GetJob(queued-fail post-fail).LastError = %v, want &%q",
			gotQueuedFail.LastError, qfMsg)
	}
	// StartedAt MUST remain nil on a queued → failed direct transition — the
	// row never reached running, and MarkJobCompleted only writes
	// status / finished_at / last_error.
	if gotQueuedFail.StartedAt != nil {
		t.Fatalf("GetJob(queued-fail post-fail).StartedAt = %+v, want nil (queued → failed direct must not stamp started_at)",
			gotQueuedFail.StartedAt)
	}
	assertEnrichmentJobColumnIsNull(t, database, queuedFailJob.ID, "started_at")

	// queued → cancelled direct via CancelJob (legalTransition permits it).
	queuedCancelJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " queued-cancel-direct"},
	}
	if err := repo.CreateJob(ctx, queuedCancelJob, []int64{452}); err != nil {
		t.Fatalf("CreateJob(queued-cancel) returned error: %v", err)
	}
	if err := repo.CancelJob(ctx, queuedCancelJob.ID); err != nil {
		t.Fatalf("CancelJob(queued → cancelled direct) returned error: %v", err)
	}
	gotQueuedCancel, err := repo.GetJob(ctx, queuedCancelJob.ID)
	if err != nil {
		t.Fatalf("GetJob(queued-cancel post-cancel) returned error: %v", err)
	}
	if gotQueuedCancel.Status != models.EnrichmentJobStatusCancelled {
		t.Fatalf("GetJob(queued-cancel).Status = %q, want cancelled", gotQueuedCancel.Status)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, queuedCancelJob.ID, "finished_at")
	assertEnrichmentJobColumnIsNull(t, database, queuedCancelJob.ID, "started_at")

	// running → completed with non-nil lastErr: pins that the 'completed'
	// terminal CAN carry a last_error (the worker writes a wrap-up message
	// even on success in some scenarios). last_error must be NOT NULL on
	// disk after the transition. A regression that NULLed last_error on
	// the 'completed' branch would be caught here.
	completedWithErrJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " completed-with-err"},
	}
	if err := repo.CreateJob(ctx, completedWithErrJob, []int64{461}); err != nil {
		t.Fatalf("CreateJob(completed-with-err) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, completedWithErrJob.ID); err != nil {
		t.Fatalf("MarkRunning(completed-with-err) returned error: %v", err)
	}
	completedMsg := "trailing wrap-up note"
	if err := repo.MarkJobCompleted(ctx, completedWithErrJob.ID, models.EnrichmentJobStatusCompleted, &completedMsg); err != nil {
		t.Fatalf("MarkJobCompleted(running → completed with msg) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, completedWithErrJob.ID, "last_error")
	gotCompletedWithErr, err := repo.GetJob(ctx, completedWithErrJob.ID)
	if err != nil {
		t.Fatalf("GetJob(completed-with-err) returned error: %v", err)
	}
	if gotCompletedWithErr.LastError == nil || *gotCompletedWithErr.LastError != completedMsg {
		t.Fatalf("GetJob(completed-with-err).LastError = %v, want &%q", gotCompletedWithErr.LastError, completedMsg)
	}

	// running → failed happy path with empty-string lastErr (&"" pointer).
	// The errVal.Valid stays false so last_error remains NULL on disk.
	emptyLastErrJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " empty-last-err"},
	}
	if err := repo.CreateJob(ctx, emptyLastErrJob, []int64{601}); err != nil {
		t.Fatalf("CreateJob(empty-last-err) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, emptyLastErrJob.ID); err != nil {
		t.Fatalf("MarkRunning(empty-last-err) returned error: %v", err)
	}
	emptyStr := ""
	if err := repo.MarkJobCompleted(ctx, emptyLastErrJob.ID, models.EnrichmentJobStatusFailed, &emptyStr); err != nil {
		t.Fatalf("MarkJobCompleted(running → failed with empty &lastErr) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNull(t, database, emptyLastErrJob.ID, "last_error")
	assertEnrichmentJobColumnIsNotNull(t, database, emptyLastErrJob.ID, "finished_at")

	// running → failed with nil lastErr: last_error remains NULL on disk.
	nilLastErrJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " nil-last-err"},
	}
	if err := repo.CreateJob(ctx, nilLastErrJob, []int64{701}); err != nil {
		t.Fatalf("CreateJob(nil-last-err) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, nilLastErrJob.ID); err != nil {
		t.Fatalf("MarkRunning(nil-last-err) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, nilLastErrJob.ID, models.EnrichmentJobStatusFailed, nil); err != nil {
		t.Fatalf("MarkJobCompleted(running → failed with nil &lastErr) returned error: %v", err)
	}
	assertEnrichmentJobColumnIsNull(t, database, nilLastErrJob.ID, "last_error")
	assertEnrichmentJobColumnIsNotNull(t, database, nilLastErrJob.ID, "finished_at")

	// running → cancelled via CancelJob: finished_at stamped, status flipped.
	cancelJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " cancel"},
	}
	if err := repo.CreateJob(ctx, cancelJob, []int64{801}); err != nil {
		t.Fatalf("CreateJob(cancel) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, cancelJob.ID); err != nil {
		t.Fatalf("MarkRunning(cancel) returned error: %v", err)
	}
	if err := repo.CancelJob(ctx, cancelJob.ID); err != nil {
		t.Fatalf("CancelJob(running → cancelled) returned error: %v", err)
	}
	gotCancel, err := repo.GetJob(ctx, cancelJob.ID)
	if err != nil {
		t.Fatalf("GetJob(cancel post-cancel) returned error: %v", err)
	}
	if gotCancel.Status != models.EnrichmentJobStatusCancelled {
		t.Fatalf("GetJob(cancel) Status = %q, want cancelled", gotCancel.Status)
	}
	assertEnrichmentJobColumnIsNotNull(t, database, cancelJob.ID, "finished_at")

	// completed → running rejected.
	if err := repo.MarkRunning(ctx, preservedJob.ID); err == nil {
		t.Fatalf("MarkRunning(completed → running) returned nil; want transition rejection")
	}
	// failed → cancelled rejected.
	if err := repo.CancelJob(ctx, mustRunFirstJob.ID); err == nil {
		t.Fatalf("CancelJob(failed → cancelled) returned nil; want transition rejection")
	}
	// terminal → terminal rejected.
	if err := repo.MarkJobCompleted(ctx, preservedJob.ID, models.EnrichmentJobStatusFailed, nil); err == nil {
		t.Fatalf("MarkJobCompleted(completed → failed terminal-to-terminal) returned nil; want rejection")
	}
	// cancelled → cancelled same-state rejected (via CancelJob).
	if err := repo.CancelJob(ctx, cancelJob.ID); err == nil {
		t.Fatalf("CancelJob(cancelled → cancelled) returned nil; want rejection")
	}

	// MarkRunning race-loss: pre-flip a queued job's status to running via
	// raw SQL, then call MarkRunning — statusOf returns running and
	// legalTransition(running, running) is false, so a transition error
	// returns. Pins the documented race-loss surface.
	raceLossJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " race-loss"},
	}
	if err := repo.CreateJob(ctx, raceLossJob, []int64{901}); err != nil {
		t.Fatalf("CreateJob(race-loss) returned error: %v", err)
	}
	forceEnrichmentJobStatus(t, database, raceLossJob.ID, string(models.EnrichmentJobStatusRunning))
	if err := repo.MarkRunning(ctx, raceLossJob.ID); err == nil {
		t.Fatalf("MarkRunning(running pre-flipped → running) returned nil; want transition rejection")
	}
	// Clean up: complete it so it doesn't block future inserts.
	if err := repo.MarkJobCompleted(ctx, raceLossJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(race-loss cleanup) returned error: %v", err)
	}

	t.Run("incomplete audit", func(t *testing.T) {
		runEnrichmentJobIncompleteAuditContract(t, database)
	})

	// --- MarkBookProcessed ----------------------------------------------

	// Validation: invalid status, pending status rejected.
	mbpJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " mark-book"},
	}
	mbpBookIDs := []int64{1101, 1102, 1103, 1104, 1105}
	if err := repo.CreateJob(ctx, mbpJob, mbpBookIDs); err != nil {
		t.Fatalf("CreateJob(mbp) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, mbpJob.ID); err != nil {
		t.Fatalf("MarkRunning(mbp) returned error: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[0], "garbage", ""); err == nil {
		t.Fatalf("MarkBookProcessed(invalid status) returned nil; want validation rejection")
	}
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[0], models.EnrichmentJobBookStatusPending, ""); err == nil {
		t.Fatalf("MarkBookProcessed(pending status) returned nil; want validation rejection")
	}

	// Capture baseline child total + parent counters BEFORE any happy-path
	// mutation so the no-op short-circuit assertions are deltas.
	preProcChildren, preProcChildrenTotal, err := repo.ListJobBooks(ctx, mbpJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(mbp pre-processed) returned error: %v", err)
	}
	if preProcChildrenTotal != len(mbpBookIDs) {
		t.Fatalf("ListJobBooks(mbp pre-processed) total = %d, want %d", preProcChildrenTotal, len(mbpBookIDs))
	}
	preProcParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp pre-processed) returned error: %v", err)
	}
	if preProcParent.ProcessedBooks != 0 || preProcParent.SucceededBooks != 0 || preProcParent.FailedBooks != 0 {
		t.Fatalf("GetJob(mbp pre-processed) counters = processed=%d succ=%d fail=%d, want 0/0/0",
			preProcParent.ProcessedBooks, preProcParent.SucceededBooks, preProcParent.FailedBooks)
	}

	// Succeeded happy path: child row → 'succeeded' with NULL error;
	// parent processed_books += 1, succeeded_books += 1.
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[0], models.EnrichmentJobBookStatusSucceeded, "ignored-msg"); err != nil {
		t.Fatalf("MarkBookProcessed(succeeded) returned error: %v", err)
	}
	assertEnrichmentJobBookColumnIsNull(t, database, mbpJob.ID, mbpBookIDs[0], "error")
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[0], "processed_at")
	gotMbp1, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-succeeded) returned error: %v", err)
	}
	if gotMbp1.ProcessedBooks != 1 || gotMbp1.SucceededBooks != 1 || gotMbp1.FailedBooks != 0 {
		t.Fatalf("GetJob(mbp post-succeeded) counters = processed=%d succ=%d fail=%d, want 1/1/0",
			gotMbp1.ProcessedBooks, gotMbp1.SucceededBooks, gotMbp1.FailedBooks)
	}

	// Failed happy path with non-empty errStr: child error populated;
	// parent processed_books += 1, failed_books += 1.
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[1], models.EnrichmentJobBookStatusFailed, "fail-msg-1"); err != nil {
		t.Fatalf("MarkBookProcessed(failed-with-msg) returned error: %v", err)
	}
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[1], "error")
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[1], "processed_at")
	gotMbp2, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-failed) returned error: %v", err)
	}
	if gotMbp2.ProcessedBooks != 2 || gotMbp2.SucceededBooks != 1 || gotMbp2.FailedBooks != 1 {
		t.Fatalf("GetJob(mbp post-failed) counters = processed=%d succ=%d fail=%d, want 2/1/1",
			gotMbp2.ProcessedBooks, gotMbp2.SucceededBooks, gotMbp2.FailedBooks)
	}

	// Skipped happy path with non-empty errStr: child status='skipped' AND
	// error column populated (pins that skipped rows also use the error
	// column for the reason string). Parent processed_books += 1 BUT
	// succ/fail UNCHANGED.
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[2], models.EnrichmentJobBookStatusSkipped, "skip-reason"); err != nil {
		t.Fatalf("MarkBookProcessed(skipped-with-msg) returned error: %v", err)
	}
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[2], "error")
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[2], "processed_at")
	gotMbp3, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-skipped) returned error: %v", err)
	}
	if gotMbp3.ProcessedBooks != 3 || gotMbp3.SucceededBooks != 1 || gotMbp3.FailedBooks != 1 {
		t.Fatalf("GetJob(mbp post-skipped) counters = processed=%d succ=%d fail=%d, want 3/1/1 (skipped must NOT bump succ/fail)",
			gotMbp3.ProcessedBooks, gotMbp3.SucceededBooks, gotMbp3.FailedBooks)
	}

	// Failed happy path with EMPTY errStr: child error column remains NULL
	// on disk (pins the errVal.Valid = false branch in MarkBookProcessed).
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[3], models.EnrichmentJobBookStatusFailed, ""); err != nil {
		t.Fatalf("MarkBookProcessed(failed-with-empty-msg) returned error: %v", err)
	}
	assertEnrichmentJobBookColumnIsNull(t, database, mbpJob.ID, mbpBookIDs[3], "error")

	// No-op short-circuit on missing bookID: nil error, no parent counter
	// change, no child row inserted. Baseline = post-processing snapshot.
	preNoOpChildrenTotal := len(preProcChildren) // total child rows under mbpJob
	preNoOpParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp pre-no-op) returned error: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, 999_999_999, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed(missing book no-op) returned error: %v", err)
	}
	postNoOpBooks, postNoOpTotal, err := repo.ListJobBooks(ctx, mbpJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(mbp post-no-op) returned error: %v", err)
	}
	if postNoOpTotal != preNoOpChildrenTotal {
		t.Fatalf("ListJobBooks(mbp post-no-op) total = %d, want %d (no row should have been inserted)",
			postNoOpTotal, preNoOpChildrenTotal)
	}
	if len(postNoOpBooks) != preNoOpChildrenTotal {
		t.Fatalf("ListJobBooks(mbp post-no-op) len = %d, want %d", len(postNoOpBooks), preNoOpChildrenTotal)
	}
	postNoOpParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-no-op) returned error: %v", err)
	}
	if postNoOpParent.ProcessedBooks != preNoOpParent.ProcessedBooks ||
		postNoOpParent.SucceededBooks != preNoOpParent.SucceededBooks ||
		postNoOpParent.FailedBooks != preNoOpParent.FailedBooks {
		t.Fatalf("GetJob(mbp post-no-op) counters drifted: pre=%d/%d/%d post=%d/%d/%d",
			preNoOpParent.ProcessedBooks, preNoOpParent.SucceededBooks, preNoOpParent.FailedBooks,
			postNoOpParent.ProcessedBooks, postNoOpParent.SucceededBooks, postNoOpParent.FailedBooks)
	}

	// No-op short-circuit on missing jobID: the child UPDATE WHERE clause
	// filters `job_id=?` so a totally-missing jobID hits 0 rows affected and
	// short-circuits without committing the empty tx. Pins that the path
	// returns nil error AND does not advance any parent counter on the
	// mbpJob (the closest contract row).
	if err := repo.MarkBookProcessed(ctx, 999_999_999, mbpBookIDs[0], models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed(missing jobID no-op) returned error: %v", err)
	}
	postMissingJobParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-missing-jobID) returned error: %v", err)
	}
	if postMissingJobParent.ProcessedBooks != postNoOpParent.ProcessedBooks ||
		postMissingJobParent.SucceededBooks != postNoOpParent.SucceededBooks ||
		postMissingJobParent.FailedBooks != postNoOpParent.FailedBooks {
		t.Fatalf("GetJob(mbp post-missing-jobID) counters drifted: pre=%d/%d/%d post=%d/%d/%d (missing jobID must not advance any counter)",
			postNoOpParent.ProcessedBooks, postNoOpParent.SucceededBooks, postNoOpParent.FailedBooks,
			postMissingJobParent.ProcessedBooks, postMissingJobParent.SucceededBooks, postMissingJobParent.FailedBooks)
	}

	// No-op short-circuit on already-processed: re-mark mbpBookIDs[0]
	// (already succeeded) to failed. UPDATE filters WHERE status='pending'
	// so 0 rows affected, parent counters do NOT advance.
	preReProcParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp pre-reprocess) returned error: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, mbpJob.ID, mbpBookIDs[0], models.EnrichmentJobBookStatusFailed, "second-attempt"); err != nil {
		t.Fatalf("MarkBookProcessed(reprocess already-succeeded) returned error: %v", err)
	}
	postReProcParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mbp post-reprocess) returned error: %v", err)
	}
	if postReProcParent.ProcessedBooks != preReProcParent.ProcessedBooks ||
		postReProcParent.SucceededBooks != preReProcParent.SucceededBooks ||
		postReProcParent.FailedBooks != preReProcParent.FailedBooks {
		t.Fatalf("GetJob(mbp post-reprocess) counters drifted: pre=%d/%d/%d post=%d/%d/%d (already-processed should not advance counters)",
			preReProcParent.ProcessedBooks, preReProcParent.SucceededBooks, preReProcParent.FailedBooks,
			postReProcParent.ProcessedBooks, postReProcParent.SucceededBooks, postReProcParent.FailedBooks)
	}

	// --- MarkRemainingSkipped ------------------------------------------

	// mbpJob has 5 children: 4 already processed (succeeded, failed,
	// skipped, failed-empty-msg). 1 pending (mbpBookIDs[4]).
	// MarkRemainingSkipped should transition that 1 pending row to
	// skipped and bump processed_books by 1.
	preMrsParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mrs pre) returned error: %v", err)
	}
	n, err := repo.MarkRemainingSkipped(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("MarkRemainingSkipped(mbp) returned error: %v", err)
	}
	if n != 1 {
		t.Fatalf("MarkRemainingSkipped(mbp) = %d, want 1 (one pending row remained)", n)
	}
	// The bulk-skipped row's error column was NOT touched by the bulk
	// UPDATE (status, processed_at, but not error) — so error stays NULL.
	assertEnrichmentJobBookColumnIsNull(t, database, mbpJob.ID, mbpBookIDs[4], "error")
	assertEnrichmentJobBookColumnIsNotNull(t, database, mbpJob.ID, mbpBookIDs[4], "processed_at")
	postMrsParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mrs post) returned error: %v", err)
	}
	if postMrsParent.ProcessedBooks != preMrsParent.ProcessedBooks+1 {
		t.Fatalf("MarkRemainingSkipped processed_books = %d, want %d",
			postMrsParent.ProcessedBooks, preMrsParent.ProcessedBooks+1)
	}
	if postMrsParent.SucceededBooks != preMrsParent.SucceededBooks ||
		postMrsParent.FailedBooks != preMrsParent.FailedBooks {
		t.Fatalf("MarkRemainingSkipped drifted succ/fail counters: pre=%d/%d post=%d/%d",
			preMrsParent.SucceededBooks, preMrsParent.FailedBooks,
			postMrsParent.SucceededBooks, postMrsParent.FailedBooks)
	}

	// Idempotent: re-running on a job with no pending rows returns 0.
	n2, err := repo.MarkRemainingSkipped(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("MarkRemainingSkipped(re-run) returned error: %v", err)
	}
	if n2 != 0 {
		t.Fatalf("MarkRemainingSkipped(re-run) = %d, want 0", n2)
	}
	postIdemParent, err := repo.GetJob(ctx, mbpJob.ID)
	if err != nil {
		t.Fatalf("GetJob(mrs idem) returned error: %v", err)
	}
	if postIdemParent.ProcessedBooks != postMrsParent.ProcessedBooks {
		t.Fatalf("MarkRemainingSkipped(re-run) drifted processed_books: pre=%d post=%d",
			postMrsParent.ProcessedBooks, postIdemParent.ProcessedBooks)
	}

	// Bulk happy path: 3 pending rows → all transitioned to 'skipped'.
	bulkJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " bulk-skip"},
	}
	// First flush mbpJob to terminal so the partial unique index lets us
	// insert another active job (only one active job is allowed at a time;
	// mbpJob is still running).
	if err := repo.MarkJobCompleted(ctx, mbpJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(mbpJob → completed) returned error: %v", err)
	}
	bulkBookIDs := []int64{2001, 2002, 2003}
	if err := repo.CreateJob(ctx, bulkJob, bulkBookIDs); err != nil {
		t.Fatalf("CreateJob(bulk) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, bulkJob.ID); err != nil {
		t.Fatalf("MarkRunning(bulk) returned error: %v", err)
	}
	n3, err := repo.MarkRemainingSkipped(ctx, bulkJob.ID)
	if err != nil {
		t.Fatalf("MarkRemainingSkipped(bulk) returned error: %v", err)
	}
	if n3 != len(bulkBookIDs) {
		t.Fatalf("MarkRemainingSkipped(bulk) = %d, want %d", n3, len(bulkBookIDs))
	}
	for _, bid := range bulkBookIDs {
		assertEnrichmentJobBookColumnIsNull(t, database, bulkJob.ID, bid, "error")
		assertEnrichmentJobBookColumnIsNotNull(t, database, bulkJob.ID, bid, "processed_at")
	}
	gotBulkParent, err := repo.GetJob(ctx, bulkJob.ID)
	if err != nil {
		t.Fatalf("GetJob(bulk post-skip) returned error: %v", err)
	}
	if gotBulkParent.ProcessedBooks != len(bulkBookIDs) {
		t.Fatalf("GetJob(bulk post-skip) ProcessedBooks = %d, want %d",
			gotBulkParent.ProcessedBooks, len(bulkBookIDs))
	}
	if gotBulkParent.SucceededBooks != 0 || gotBulkParent.FailedBooks != 0 {
		t.Fatalf("GetJob(bulk post-skip) succ/fail = %d/%d, want 0/0 (bulk skip must not bump succ/fail)",
			gotBulkParent.SucceededBooks, gotBulkParent.FailedBooks)
	}
	// Move bulkJob to terminal so subsequent inserts can use the partial index.
	if err := repo.MarkJobCompleted(ctx, bulkJob.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(bulk → completed) returned error: %v", err)
	}

	// --- RepairOrphans -------------------------------------------------

	// First, verify RepairOrphans on a state with NO running rows: returns 0.
	// At this point every job in the schema is in a terminal state (and the
	// decoy is also terminal). Pin the empty-running branch.
	n4, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans(no running) returned error: %v", err)
	}
	if n4 != 0 {
		t.Fatalf("RepairOrphans(no running) = %d, want 0", n4)
	}

	// Now build the 3-job scenario.
	runningOrphan := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " orphan-running"},
	}
	orphanBookIDs := []int64{3001, 3002}
	if err := repo.CreateJob(ctx, runningOrphan, orphanBookIDs); err != nil {
		t.Fatalf("CreateJob(runningOrphan) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, runningOrphan.ID); err != nil {
		t.Fatalf("MarkRunning(runningOrphan) returned error: %v", err)
	}
	// Repair the running orphan first — its child rows transition with it.
	n5, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans(running orphan) returned error: %v", err)
	}
	if n5 != 1 {
		t.Fatalf("RepairOrphans(running orphan) = %d, want 1", n5)
	}
	gotOrphan, err := repo.GetJob(ctx, runningOrphan.ID)
	if err != nil {
		t.Fatalf("GetJob(runningOrphan post-repair) returned error: %v", err)
	}
	if gotOrphan.Status != models.EnrichmentJobStatusFailed {
		t.Fatalf("GetJob(runningOrphan post-repair).Status = %q, want failed", gotOrphan.Status)
	}
	if gotOrphan.LastError == nil || *gotOrphan.LastError != "interrupted by process restart" {
		t.Fatalf("GetJob(runningOrphan post-repair).LastError = %v, want %q",
			gotOrphan.LastError, "interrupted by process restart")
	}
	assertEnrichmentJobColumnIsNotNull(t, database, runningOrphan.ID, "finished_at")
	orphanChildren, _, err := repo.ListJobBooks(ctx, runningOrphan.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(runningOrphan post-repair) returned error: %v", err)
	}
	for _, b := range orphanChildren {
		if b.Status != models.EnrichmentJobBookStatusSkipped {
			t.Fatalf("runningOrphan child book %d Status = %q, want skipped", b.BookID, b.Status)
		}
		assertEnrichmentJobBookColumnIsNotNull(t, database, runningOrphan.ID, b.BookID, "processed_at")
	}
	// Re-run: returns 0 (running orphan already transitioned).
	n6, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans(re-run) returned error: %v", err)
	}
	if n6 != 0 {
		t.Fatalf("RepairOrphans(re-run) = %d, want 0", n6)
	}

	// Child-sweep scope contract: a pre-existing 'failed' job that has its
	// own pending child rows (e.g. a worker that finished via
	// MarkJobCompleted(running → failed) but left some children pending
	// before the wrap-up) must NOT have its children rewritten when a
	// later RepairOrphans sweep transitions UNRELATED running orphans.
	// The scope filter on the child UPDATE keys on
	// `status='failed' AND finished_at=<sweep_ts>`. A regression that
	// dropped the `finished_at=?` clause would sweep pending children of
	// LEGITIMATE prior-failure jobs into 'skipped' too — this case pins
	// that the scope works.
	preExistingFailedJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " pre-existing-failed"},
	}
	if err := repo.CreateJob(ctx, preExistingFailedJob, []int64{3301, 3302}); err != nil {
		t.Fatalf("CreateJob(preExistingFailedJob) returned error: %v", err)
	}
	// Force status=failed via raw UPDATE so the child rows stay 'pending'.
	// The legitimate finished_at is deliberately a far-past timestamp that
	// the RepairOrphans sweep below cannot match.
	const preExistingFailedFinishedAtMillis int64 = 1_500_000_000_000
	forceEnrichmentJobStatus(t, database, preExistingFailedJob.ID, string(models.EnrichmentJobStatusFailed))
	{
		query := database.Dialect().RewritePlaceholders(
			"UPDATE enrichment_jobs SET finished_at = ? WHERE id = ?")
		//#nosec G701 -- test-owned raw UPDATE pinning a deterministic finished_at for the RepairOrphans-scope contract; values are still bound as parameters
		if _, err := database.Writer().ExecContext(context.Background(), query, preExistingFailedFinishedAtMillis, preExistingFailedJob.ID); err != nil {
			t.Fatalf("forcing preExistingFailedJob.finished_at: %v", err)
		}
	}
	// Sanity-check: both children of preExistingFailedJob start 'pending'.
	preFailedKidsPre, _, err := repo.ListJobBooks(ctx, preExistingFailedJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(preExistingFailedJob pre-sweep) returned error: %v", err)
	}
	for _, b := range preFailedKidsPre {
		if b.Status != models.EnrichmentJobBookStatusPending {
			t.Fatalf("preExistingFailedJob child %d status = %q, want pending pre-sweep", b.BookID, b.Status)
		}
	}
	// Stand up a fresh running orphan whose RepairOrphans transition is what
	// the sweep will write. Its sweep timestamp will be the current
	// wall-clock ms — distinct from preExistingFailedJob.finished_at, which
	// is pinned to 1_500_000_000_000 (year 2017-ish).
	scopeOrphan := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " scope-orphan"},
	}
	if err := repo.CreateJob(ctx, scopeOrphan, []int64{3401}); err != nil {
		t.Fatalf("CreateJob(scopeOrphan) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, scopeOrphan.ID); err != nil {
		t.Fatalf("MarkRunning(scopeOrphan) returned error: %v", err)
	}
	nScope, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans(scope contract) returned error: %v", err)
	}
	if nScope != 1 {
		t.Fatalf("RepairOrphans(scope contract) = %d, want 1 (only scopeOrphan should transition)", nScope)
	}
	// scopeOrphan is now failed; its single child is skipped.
	scopeKids, _, err := repo.ListJobBooks(ctx, scopeOrphan.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(scopeOrphan post-sweep) returned error: %v", err)
	}
	for _, b := range scopeKids {
		if b.Status != models.EnrichmentJobBookStatusSkipped {
			t.Fatalf("scopeOrphan child %d status = %q, want skipped post-sweep", b.BookID, b.Status)
		}
	}
	// THE KEY ASSERTION: preExistingFailedJob's children must STILL be
	// pending — the sweep's scope filter excluded them because their
	// parent's finished_at (1_500_000_000_000) does not match the sweep
	// timestamp (current wall clock ms).
	preFailedKidsPost, _, err := repo.ListJobBooks(ctx, preExistingFailedJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(preExistingFailedJob post-sweep) returned error: %v", err)
	}
	for _, b := range preFailedKidsPost {
		if b.Status != models.EnrichmentJobBookStatusPending {
			t.Fatalf("preExistingFailedJob child %d status = %q post-sweep, want pending (scope filter must exclude pre-existing failed-job children)",
				b.BookID, b.Status)
		}
	}

	// Set up the queued-and-completed companions for the larger scenario:
	// queued must be UNTOUCHED by RepairOrphans. Completed too. Both jobs
	// must coexist with the now-failed runningOrphan without tripping the
	// partial unique index.
	queuedSurvivor := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " orphan-queued"},
	}
	if err := repo.CreateJob(ctx, queuedSurvivor, []int64{3101}); err != nil {
		t.Fatalf("CreateJob(queuedSurvivor) returned error: %v", err)
	}
	// completedSurvivor needs to be set up via running → completed so the
	// "1 succeeded child" scenario is materialized.
	completedSurvivor := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " orphan-completed"},
	}
	// We can't create completedSurvivor while queuedSurvivor is queued —
	// the partial unique index forbids two active jobs at once. Transition
	// queuedSurvivor to running first, then create completedSurvivor (which
	// will fail because running is still active). The cleaner sequence is:
	// finish queuedSurvivor lifecycle first.
	//
	// Instead we transition queuedSurvivor to running → completed for the
	// completed setup, then re-create a fresh queued contract row.
	if err := repo.MarkRunning(ctx, queuedSurvivor.ID); err != nil {
		t.Fatalf("MarkRunning(queuedSurvivor for completed setup) returned error: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, queuedSurvivor.ID, 3101, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed(queuedSurvivor for completed setup) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, queuedSurvivor.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(queuedSurvivor for completed setup) returned error: %v", err)
	}
	// queuedSurvivor is now actually completedSurvivor; rename intent.
	completedSurvivor = queuedSurvivor
	// Now create a fresh queued row.
	queuedSurvivor = &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " orphan-queued-fresh"},
	}
	if err := repo.CreateJob(ctx, queuedSurvivor, []int64{3201}); err != nil {
		t.Fatalf("CreateJob(queuedSurvivor fresh) returned error: %v", err)
	}
	// Snapshot fields BEFORE the next RepairOrphans (no running rows, so
	// neither survivor should be touched).
	preRepairQueued, err := repo.GetJob(ctx, queuedSurvivor.ID)
	if err != nil {
		t.Fatalf("GetJob(queuedSurvivor pre-repair2) returned error: %v", err)
	}
	preRepairCompleted, err := repo.GetJob(ctx, completedSurvivor.ID)
	if err != nil {
		t.Fatalf("GetJob(completedSurvivor pre-repair2) returned error: %v", err)
	}
	n7, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans(survivors only) returned error: %v", err)
	}
	if n7 != 0 {
		t.Fatalf("RepairOrphans(survivors only) = %d, want 0", n7)
	}
	postRepairQueued, err := repo.GetJob(ctx, queuedSurvivor.ID)
	if err != nil {
		t.Fatalf("GetJob(queuedSurvivor post-repair2) returned error: %v", err)
	}
	if postRepairQueued.Status != preRepairQueued.Status {
		t.Fatalf("RepairOrphans touched queued survivor: pre=%q post=%q",
			preRepairQueued.Status, postRepairQueued.Status)
	}
	// Queued survivor's child must still be pending.
	queuedKids, _, err := repo.ListJobBooks(ctx, queuedSurvivor.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(queuedSurvivor post-repair2) returned error: %v", err)
	}
	for _, b := range queuedKids {
		if b.Status != models.EnrichmentJobBookStatusPending {
			t.Fatalf("queuedSurvivor child %d status = %q, want pending", b.BookID, b.Status)
		}
	}
	postRepairCompleted, err := repo.GetJob(ctx, completedSurvivor.ID)
	if err != nil {
		t.Fatalf("GetJob(completedSurvivor post-repair2) returned error: %v", err)
	}
	if postRepairCompleted.Status != preRepairCompleted.Status {
		t.Fatalf("RepairOrphans touched completed survivor: pre=%q post=%q",
			preRepairCompleted.Status, postRepairCompleted.Status)
	}

	// --- GetActiveJob lifecycle ----------------------------------------

	// Only the queuedSurvivor is currently in queued state — every other
	// row is terminal. GetActiveJob must return queuedSurvivor.
	gotActive, err := repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob(queued survivor) returned error: %v", err)
	}
	if gotActive == nil || gotActive.ID != queuedSurvivor.ID {
		t.Fatalf("GetActiveJob(queued survivor) = %+v, want id=%d", gotActive, queuedSurvivor.ID)
	}
	// Move to running: GetActiveJob still returns it.
	if err := repo.MarkRunning(ctx, queuedSurvivor.ID); err != nil {
		t.Fatalf("MarkRunning(queuedSurvivor) returned error: %v", err)
	}
	gotActiveRun, err := repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob(running survivor) returned error: %v", err)
	}
	if gotActiveRun == nil || gotActiveRun.ID != queuedSurvivor.ID {
		t.Fatalf("GetActiveJob(running survivor) = %+v, want id=%d", gotActiveRun, queuedSurvivor.ID)
	}
	// Move to terminal: GetActiveJob returns nil.
	if err := repo.MarkJobCompleted(ctx, queuedSurvivor.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(queuedSurvivor → completed) returned error: %v", err)
	}
	gotActiveNone, err := repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob(all terminal) returned error: %v", err)
	}
	if gotActiveNone != nil {
		t.Fatalf("GetActiveJob(all terminal) = %+v, want nil (every contract row is terminal)", gotActiveNone)
	}

	// --- ListJobs pagination -------------------------------------------

	// Force deterministic created_at on three fresh contract jobs so the
	// ORDER BY created_at DESC, id DESC contract is race-free. Use
	// strictly-ascending pinned timestamps; DESC order is the inverse.
	pageJob1 := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " page1"},
	}
	if err := repo.CreateJob(ctx, pageJob1, []int64{4001}); err != nil {
		t.Fatalf("CreateJob(pageJob1) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, pageJob1.ID); err != nil {
		t.Fatalf("MarkRunning(pageJob1) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, pageJob1.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(pageJob1) returned error: %v", err)
	}
	pageJob2 := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " page2"},
	}
	if err := repo.CreateJob(ctx, pageJob2, []int64{4002}); err != nil {
		t.Fatalf("CreateJob(pageJob2) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, pageJob2.ID); err != nil {
		t.Fatalf("MarkRunning(pageJob2) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, pageJob2.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(pageJob2) returned error: %v", err)
	}
	pageJob3 := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " page3"},
	}
	if err := repo.CreateJob(ctx, pageJob3, []int64{4003}); err != nil {
		t.Fatalf("CreateJob(pageJob3) returned error: %v", err)
	}
	if err := repo.MarkRunning(ctx, pageJob3.ID); err != nil {
		t.Fatalf("MarkRunning(pageJob3) returned error: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, pageJob3.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(pageJob3) returned error: %v", err)
	}
	// Force created_at so the order is deterministic. The pinned timestamps
	// are far future and strictly ascending; DESC order yields 3 > 2 > 1.
	const (
		pageTs1 int64 = 1_900_000_001_000
		pageTs2 int64 = 1_900_000_002_000
		pageTs3 int64 = 1_900_000_003_000
	)
	forceEnrichmentJobCreatedAt(t, database, pageJob1.ID, pageTs1)
	forceEnrichmentJobCreatedAt(t, database, pageJob2.ID, pageTs2)
	forceEnrichmentJobCreatedAt(t, database, pageJob3.ID, pageTs3)

	// Capture the baseline AFTER all setup but BEFORE the pagination
	// assertions. The pagination contract asserts deltas relative to this
	// baseline — every job in the schema right now is counted in baseline,
	// EXCEPT the three pageJobs whose timestamps we just forced to be
	// newer than every other contract row in the table.
	_, fullTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(post-setup total) returned error: %v", err)
	}

	// Page 1 (offset 0, limit 2): pageJob3 (newest) then pageJob2.
	page1, page1Total, err := repo.ListJobs(ctx, 2, 0)
	if err != nil {
		t.Fatalf("ListJobs(page1) returned error: %v", err)
	}
	if page1Total != fullTotal {
		t.Fatalf("ListJobs(page1) total = %d, want %d", page1Total, fullTotal)
	}
	if len(page1) != 2 {
		t.Fatalf("ListJobs(page1) len = %d, want 2", len(page1))
	}
	if page1[0].ID != pageJob3.ID || page1[1].ID != pageJob2.ID {
		t.Fatalf("ListJobs(page1) ids = [%d, %d], want [%d, %d]",
			page1[0].ID, page1[1].ID, pageJob3.ID, pageJob2.ID)
	}
	// Page 2 (offset 2, limit 2): pageJob1 head; the rest is whatever sits
	// below in the DESC list (terminal contract + decoy rows).
	page2, page2Total, err := repo.ListJobs(ctx, 2, 2)
	if err != nil {
		t.Fatalf("ListJobs(page2) returned error: %v", err)
	}
	if page2Total != fullTotal {
		t.Fatalf("ListJobs(page2) total = %d, want %d", page2Total, fullTotal)
	}
	if len(page2) == 0 {
		t.Fatalf("ListJobs(page2) returned empty page")
	}
	if page2[0].ID != pageJob1.ID {
		t.Fatalf("ListJobs(page2)[0].ID = %d, want %d (head of post-page1 DESC)", page2[0].ID, pageJob1.ID)
	}
	// Clamp coverage: negative limit → 20, negative offset → 0.
	clamped, clampedTotal, err := repo.ListJobs(ctx, -1, -1)
	if err != nil {
		t.Fatalf("ListJobs(-1, -1) returned error: %v", err)
	}
	if clampedTotal != fullTotal {
		t.Fatalf("ListJobs(-1, -1) total = %d, want %d", clampedTotal, fullTotal)
	}
	wantClampedLen := clampedTotal
	if wantClampedLen > 20 {
		wantClampedLen = 20
	}
	if len(clamped) != wantClampedLen {
		t.Fatalf("ListJobs(-1, -1) len = %d, want %d (min(20, total))", len(clamped), wantClampedLen)
	}
	// Oversized limit: ListJobs has no explicit upper clamp, but we pin
	// len(returned) <= 1000 anyway in case a future clamp lands. With
	// fullTotal well under 1000 in the test schema, len == fullTotal.
	upper, upperTotal, err := repo.ListJobs(ctx, 5000, 0)
	if err != nil {
		t.Fatalf("ListJobs(5000, 0) returned error: %v", err)
	}
	if upperTotal != fullTotal {
		t.Fatalf("ListJobs(5000, 0) total = %d, want %d", upperTotal, fullTotal)
	}
	if len(upper) > 1000 {
		t.Fatalf("ListJobs(5000, 0) len = %d, want <= 1000 (defensive upper bound)", len(upper))
	}
	if len(upper) != upperTotal {
		t.Fatalf("ListJobs(5000, 0) len = %d, want %d (== total when total <= 1000)", len(upper), upperTotal)
	}

	// --- ListJobBooks ordering, clamp, missing ------------------------

	// Build a fresh job whose bookIDs are inserted in deliberately
	// OUT-OF-SORT order so the ORDER BY book_id ASC contract is
	// meaningfully exercised.
	listBooksJob := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " list-books-order"},
	}
	outOfOrder := []int64{5003, 5001, 5002}
	if err := repo.CreateJob(ctx, listBooksJob, outOfOrder); err != nil {
		t.Fatalf("CreateJob(listBooksJob) returned error: %v", err)
	}
	booksAsc, booksAscTotal, err := repo.ListJobBooks(ctx, listBooksJob.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(listBooksJob) returned error: %v", err)
	}
	if booksAscTotal != len(outOfOrder) || len(booksAsc) != len(outOfOrder) {
		t.Fatalf("ListJobBooks(listBooksJob) total=%d len=%d, want both %d",
			booksAscTotal, len(booksAsc), len(outOfOrder))
	}
	wantAsc := []int64{5001, 5002, 5003}
	for i, w := range wantAsc {
		if booksAsc[i].BookID != w {
			t.Fatalf("ListJobBooks(listBooksJob)[%d].BookID = %d, want %d (ASC order violated)",
				i, booksAsc[i].BookID, w)
		}
	}
	// Pagination: page 1 (limit 2, offset 0) returns ids 5001, 5002.
	booksPage1, booksPage1Total, err := repo.ListJobBooks(ctx, listBooksJob.ID, 2, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(page1) returned error: %v", err)
	}
	if booksPage1Total != len(outOfOrder) || len(booksPage1) != 2 {
		t.Fatalf("ListJobBooks(page1) total=%d len=%d, want %d/2",
			booksPage1Total, len(booksPage1), len(outOfOrder))
	}
	if booksPage1[0].BookID != 5001 || booksPage1[1].BookID != 5002 {
		t.Fatalf("ListJobBooks(page1) ids = [%d, %d], want [5001, 5002]",
			booksPage1[0].BookID, booksPage1[1].BookID)
	}
	// Page 2 (limit 2, offset 2) returns id 5003.
	booksPage2, booksPage2Total, err := repo.ListJobBooks(ctx, listBooksJob.ID, 2, 2)
	if err != nil {
		t.Fatalf("ListJobBooks(page2) returned error: %v", err)
	}
	if booksPage2Total != len(outOfOrder) || len(booksPage2) != 1 {
		t.Fatalf("ListJobBooks(page2) total=%d len=%d, want %d/1",
			booksPage2Total, len(booksPage2), len(outOfOrder))
	}
	if booksPage2[0].BookID != 5003 {
		t.Fatalf("ListJobBooks(page2)[0].BookID = %d, want 5003", booksPage2[0].BookID)
	}
	// Clamp: negative limit → 50, negative offset → 0.
	booksClamp, booksClampTotal, err := repo.ListJobBooks(ctx, listBooksJob.ID, -1, -1)
	if err != nil {
		t.Fatalf("ListJobBooks(-1, -1) returned error: %v", err)
	}
	if booksClampTotal != len(outOfOrder) {
		t.Fatalf("ListJobBooks(-1, -1) total = %d, want %d", booksClampTotal, len(outOfOrder))
	}
	wantBooksClampLen := booksClampTotal
	if wantBooksClampLen > 50 {
		wantBooksClampLen = 50
	}
	if len(booksClamp) != wantBooksClampLen {
		t.Fatalf("ListJobBooks(-1, -1) len = %d, want %d (min(50, total))", len(booksClamp), wantBooksClampLen)
	}
	// Missing jobID returns empty slice + total=0.
	missingBooks, missingTotal, err := repo.ListJobBooks(ctx, 999_999_999, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks(missing) returned error: %v", err)
	}
	if missingTotal != 0 || len(missingBooks) != 0 {
		t.Fatalf("ListJobBooks(missing) = total=%d len=%d, want 0/0", missingTotal, len(missingBooks))
	}

	// --- ListPendingBookIDs ---------------------------------------------

	// listBooksJob has 3 pending children — ListPendingBookIDs must
	// return them in ASC order.
	pending, err := repo.ListPendingBookIDs(ctx, listBooksJob.ID)
	if err != nil {
		t.Fatalf("ListPendingBookIDs(listBooksJob) returned error: %v", err)
	}
	if len(pending) != len(outOfOrder) {
		t.Fatalf("ListPendingBookIDs(listBooksJob) len = %d, want %d", len(pending), len(outOfOrder))
	}
	for i, w := range wantAsc {
		if pending[i] != w {
			t.Fatalf("ListPendingBookIDs(listBooksJob)[%d] = %d, want %d (ASC order violated)",
				i, pending[i], w)
		}
	}
	// Now move listBooksJob through running and process one book — that
	// book leaves pending state and disappears from the next call.
	if err := repo.MarkRunning(ctx, listBooksJob.ID); err != nil {
		t.Fatalf("MarkRunning(listBooksJob) returned error: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, listBooksJob.ID, 5002, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed(listBooksJob 5002) returned error: %v", err)
	}
	pendingAfterProc, err := repo.ListPendingBookIDs(ctx, listBooksJob.ID)
	if err != nil {
		t.Fatalf("ListPendingBookIDs(post-process) returned error: %v", err)
	}
	if len(pendingAfterProc) != 2 || pendingAfterProc[0] != 5001 || pendingAfterProc[1] != 5003 {
		t.Fatalf("ListPendingBookIDs(post-process) = %v, want [5001 5003]", pendingAfterProc)
	}
	// Missing jobID returns empty.
	pendingMissing, err := repo.ListPendingBookIDs(ctx, 999_999_999)
	if err != nil {
		t.Fatalf("ListPendingBookIDs(missing) returned error: %v", err)
	}
	if len(pendingMissing) != 0 {
		t.Fatalf("ListPendingBookIDs(missing) = %v, want empty", pendingMissing)
	}
	// Transition listBooksJob to a terminal state so the single-active-job
	// constraint test below isn't blocked.
	if err := repo.MarkJobCompleted(ctx, listBooksJob.ID, models.EnrichmentJobStatusFailed, nil); err != nil {
		t.Fatalf("MarkJobCompleted(listBooksJob → failed) returned error: %v", err)
	}

	// --- Single-active-job partial unique index constraint -------------

	// A fresh queued contract job + an attempt to insert a second queued
	// contract job must return ErrDuplicate. Then transition the first to
	// running and try again: still ErrDuplicate. Then move to completed —
	// a fresh insert succeeds.
	activeA := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " active-A"},
	}
	if err := repo.CreateJob(ctx, activeA, []int64{6001}); err != nil {
		t.Fatalf("CreateJob(activeA queued) returned error: %v", err)
	}
	// Baseline before the failed insert.
	_, preDuplicateTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(pre-duplicate) returned error: %v", err)
	}
	// Second insert while activeA is queued: must hit ErrDuplicate.
	dupB := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " active-B"},
	}
	if err := repo.CreateJob(ctx, dupB, []int64{6002}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("CreateJob(dupB while activeA queued) error = %v, want ErrDuplicate", err)
	}
	// Confirm the failed insert did NOT leak any parent row.
	_, postDuplicateTotal, err := repo.ListJobs(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListJobs(post-duplicate) returned error: %v", err)
	}
	if postDuplicateTotal != preDuplicateTotal {
		t.Fatalf("ListJobs(post-duplicate) total = %d, want %d (failed insert leaked a parent row)",
			postDuplicateTotal, preDuplicateTotal)
	}
	// Confirm no orphaned child rows under the failed parent — the
	// prepared-stmt child insert sits inside the transaction that rolls
	// back on commit failure, but in this case the parent INSERT itself
	// failed so no child inserts ran. Pin by querying for any child rows
	// whose book_id is 6002 — there must be none.
	assertEnrichmentJobBookCount(t, database, 6002, 0)

	// Promote activeA to running; another insert must still hit ErrDuplicate.
	if err := repo.MarkRunning(ctx, activeA.ID); err != nil {
		t.Fatalf("MarkRunning(activeA) returned error: %v", err)
	}
	dupC := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " active-C"},
	}
	if err := repo.CreateJob(ctx, dupC, []int64{6003}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("CreateJob(dupC while activeA running) error = %v, want ErrDuplicate", err)
	}
	// Now move activeA to a terminal state — a fresh insert must succeed.
	if err := repo.MarkJobCompleted(ctx, activeA.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted(activeA → completed) returned error: %v", err)
	}
	afterTerminal := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: enrichmentJobsContractMarker + " after-terminal"},
	}
	if err := repo.CreateJob(ctx, afterTerminal, []int64{6004}); err != nil {
		t.Fatalf("CreateJob(afterTerminal post-completed) returned error: %v", err)
	}
}

// --- helpers ---------------------------------------------------------------

// strPtr returns a pointer to the given string. Used as a one-liner to
// avoid taking the address of an intermediate variable each time the
// contract assertions need a *string.
func strPtr(s string) *string {
	return &s
}

// assertEnrichmentJobLibraryIDOnDisk pins the raw on-disk library_id for a job.
// The Go read path scans library_id into a plain int64, so a regression that
// wrote 0 / the wrong library would still satisfy a struct comparison if the
// scan position drifted; this raw probe reads the column directly. Mirrors
// assertSyncConfigLibraryIDOnDisk.
func assertEnrichmentJobLibraryIDOnDisk(t *testing.T, database *DB, id, want int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT library_id FROM enrichment_jobs WHERE id = ?")
	var got int64
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("probing enrichment_jobs.library_id for id %d: %v", id, err)
	}
	if got != want {
		t.Fatalf("enrichment_jobs.library_id for id %d = %d, want %d", id, got, want)
	}
}

// assertEnrichmentJobColumnIsNull is the raw on-disk NULL probe for a
// nullable column on enrichment_jobs. The CASE expression returns a
// portable integer that scans cleanly on both SQLite and Postgres,
// sidestepping driver-specific bool-vs-int splits. The Go read path
// normalizes NULL through sql.NullX, so only this raw probe catches a
// regression that wrote 0 / "" instead of NULL.
func assertEnrichmentJobColumnIsNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM enrichment_jobs WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing enrichment_jobs.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 1 {
		t.Fatalf("enrichment_jobs.%s for id %d is not NULL (got %d), want NULL on disk", column, id, isNull)
	}
}

// assertEnrichmentJobColumnIsNotNull is the inverse of
// assertEnrichmentJobColumnIsNull. The Go read path collapses NULL into
// zero values via sql.NullX, so a regression that wrote NULL on a
// populated path would still pass field-equality assertions; only this
// raw probe pins it.
func assertEnrichmentJobColumnIsNotNull(t *testing.T, database *DB, id int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM enrichment_jobs WHERE id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("probing enrichment_jobs.%s NULL state for id %d: %v", column, id, err)
	}
	if isNull != 0 {
		t.Fatalf("enrichment_jobs.%s for id %d is NULL, want non-NULL stored value", column, id)
	}
}

// assertEnrichmentJobBookColumnIsNull probes the per-book child row for
// the given column being NULL on disk. The CASE expression is portable
// (returns 1/0 on both dialects).
func assertEnrichmentJobBookColumnIsNull(t *testing.T, database *DB, jobID, bookID int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM enrichment_job_books WHERE job_id = ? AND book_id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; ids are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, jobID, bookID).Scan(&isNull); err != nil {
		t.Fatalf("probing enrichment_job_books.%s NULL state for job=%d book=%d: %v", column, jobID, bookID, err)
	}
	if isNull != 1 {
		t.Fatalf("enrichment_job_books.%s for job=%d book=%d is not NULL (got %d), want NULL on disk",
			column, jobID, bookID, isNull)
	}
}

// assertEnrichmentJobBookColumnIsNotNull is the inverse of
// assertEnrichmentJobBookColumnIsNull.
func assertEnrichmentJobBookColumnIsNotNull(t *testing.T, database *DB, jobID, bookID int64, column string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM enrichment_job_books WHERE job_id = ? AND book_id = ?")
	var isNull int
	//#nosec G701 -- probe SQL is test-owned and column is a fixed test-controlled identifier; ids are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, jobID, bookID).Scan(&isNull); err != nil {
		t.Fatalf("probing enrichment_job_books.%s NULL state for job=%d book=%d: %v", column, jobID, bookID, err)
	}
	if isNull != 0 {
		t.Fatalf("enrichment_job_books.%s for job=%d book=%d is NULL, want non-NULL stored value",
			column, jobID, bookID)
	}
}

// assertEnrichmentJobBookCount probes the total number of child rows in
// enrichment_job_books with the given book_id (across ALL jobs). Used to
// pin that a failed CreateJob did NOT leave any child rows behind.
func assertEnrichmentJobBookCount(t *testing.T, database *DB, bookID int64, want int) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT COUNT(*) FROM enrichment_job_books WHERE book_id = ?")
	var got int
	//#nosec G701 -- probe SQL is test-owned and contains no caller-controlled text; book id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID).Scan(&got); err != nil {
		t.Fatalf("counting enrichment_job_books for book_id=%d: %v", bookID, err)
	}
	if got != want {
		t.Fatalf("enrichment_job_books count for book_id=%d = %d, want %d (failed CreateJob leaked child rows)",
			bookID, got, want)
	}
}

// forceEnrichmentJobCreatedAt deterministically pins enrichment_jobs.created_at
// so the ORDER BY created_at DESC, id DESC contract in ListJobs is race-free
// even when many CreateJob calls fall in the same wall-clock millisecond.
func forceEnrichmentJobCreatedAt(t *testing.T, database *DB, id, millis int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"UPDATE enrichment_jobs SET created_at = ? WHERE id = ?")
	//#nosec G701 -- forced-timestamp SQL is test-owned and only dialect placeholder rewriting changes it; values are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, millis, id); err != nil {
		t.Fatalf("forcing enrichment_jobs.created_at to %d for id %d: %v", millis, id, err)
	}
}

// forceEnrichmentJobStatus deterministically pins enrichment_jobs.status
// via a raw UPDATE so the MarkRunning race-loss path can be exercised: a
// caller calls MarkRunning on a job whose status was flipped to 'running'
// out-of-band, and legalTransition(running, running) is false → transition
// error. Using a raw UPDATE rather than MarkRunning itself avoids the
// stamping of started_at.
func forceEnrichmentJobStatus(t *testing.T, database *DB, id int64, status string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"UPDATE enrichment_jobs SET status = ? WHERE id = ?")
	//#nosec G701 -- forced-status SQL is test-owned and only dialect placeholder rewriting changes it; values are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, status, id); err != nil {
		t.Fatalf("forcing enrichment_jobs.status to %q for id %d: %v", status, id, err)
	}
}

// assertEnrichmentJobWithinWindow pins that the observed timestamp falls
// in [before-1s, after+1s] — the storage path may add small drift on top
// of the wall-clock window the caller captured, so we widen by 1s on
// each side.
func assertEnrichmentJobWithinWindow(t *testing.T, label string, got, before, after time.Time) {
	t.Helper()

	low := before.Add(-time.Second)
	high := after.Add(time.Second)
	if got.Before(low) || got.After(high) {
		t.Fatalf("%s = %s, want in [%s, %s]", label, got.UTC().Format(time.RFC3339Nano),
			low.UTC().Format(time.RFC3339Nano), high.UTC().Format(time.RFC3339Nano))
	}
}
