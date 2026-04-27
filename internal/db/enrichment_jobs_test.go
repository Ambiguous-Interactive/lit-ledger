package db

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

// seedEnrichmentBooks inserts n books and returns their ids. The ids are
// monotonically increasing in insert order so callers can assume a stable
// shape for filter / pagination tests.
func seedEnrichmentBooks(t *testing.T, ctx context.Context, repo *BookRepository, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		id, err := repo.Create(ctx, &models.Book{
			Title:  "Book " + string(rune('A'+i)),
			Source: "manual",
		})
		if err != nil {
			t.Fatalf("seed book %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestEnrichmentJobsRepository_CreateJobAtomic(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{
		Filter: models.EnrichmentFilter{TitleContains: "go"},
	}
	if err := repo.CreateJob(ctx, job, []int64{1, 2, 3}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if job.ID <= 0 {
		t.Fatalf("expected job id > 0, got %d", job.ID)
	}
	if job.Status != models.EnrichmentJobStatusQueued {
		t.Errorf("status = %q, want queued", job.Status)
	}
	if job.TotalBooks != 3 {
		t.Errorf("total = %d, want 3", job.TotalBooks)
	}

	got, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.TotalBooks != 3 {
		t.Errorf("readback total = %d, want 3", got.TotalBooks)
	}

	books, total, err := repo.ListJobBooks(ctx, job.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks: %v", err)
	}
	if total != 3 || len(books) != 3 {
		t.Errorf("books total=%d len=%d, want 3/3", total, len(books))
	}
	for _, b := range books {
		if b.Status != models.EnrichmentJobBookStatusPending {
			t.Errorf("book %d status = %q, want pending", b.BookID, b.Status)
		}
	}
}

func TestEnrichmentJobsRepository_CreateRejectsEmptyBookIDs(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	job := &models.EnrichmentJob{}
	err := repo.CreateJob(context.Background(), job, nil)
	if err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("expected empty bookIDs rejection, got %v", err)
	}
}

func TestEnrichmentJobsRepository_StatusTransitions(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{1}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	// Re-MarkRunning must fail (running -> running illegal).
	if err := repo.MarkRunning(ctx, job.ID); err == nil {
		t.Fatalf("expected re-MarkRunning to fail")
	}
	if err := repo.MarkJobCompleted(ctx, job.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted: %v", err)
	}
	// completed -> running is illegal.
	if err := repo.MarkRunning(ctx, job.ID); err == nil {
		t.Fatalf("expected completed->running to fail")
	}
	// completed -> cancelled also illegal.
	if err := repo.CancelJob(ctx, job.ID); err == nil {
		t.Fatalf("expected completed->cancelled to fail")
	}
}

func TestEnrichmentJobsRepository_MarkBookProcessedCounters(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{10, 20, 30}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, job.ID, 10, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("mark 10 succeeded: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, job.ID, 20, models.EnrichmentJobBookStatusFailed, "boom"); err != nil {
		t.Fatalf("mark 20 failed: %v", err)
	}
	got, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.ProcessedBooks != 2 || got.SucceededBooks != 1 || got.FailedBooks != 1 {
		t.Fatalf("counters = processed=%d succ=%d fail=%d, want 2/1/1",
			got.ProcessedBooks, got.SucceededBooks, got.FailedBooks)
	}
	// Idempotent re-mark on already-processed row is a no-op.
	if err := repo.MarkBookProcessed(ctx, job.ID, 10, models.EnrichmentJobBookStatusFailed, ""); err != nil {
		t.Fatalf("re-mark: %v", err)
	}
	got2, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob 2: %v", err)
	}
	if got2.ProcessedBooks != 2 {
		t.Errorf("re-mark changed processed counter to %d", got2.ProcessedBooks)
	}
}

func TestEnrichmentJobsRepository_RepairOrphans(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{1}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	n, err := repo.RepairOrphans(ctx)
	if err != nil {
		t.Fatalf("RepairOrphans: %v", err)
	}
	if n != 1 {
		t.Fatalf("repaired = %d, want 1", n)
	}
	got, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != models.EnrichmentJobStatusFailed {
		t.Errorf("status after repair = %q, want failed", got.Status)
	}
	if got.LastError == nil || !strings.Contains(*got.LastError, "interrupted") {
		t.Errorf("last_error = %v, want interrupted message", got.LastError)
	}
}

func TestEnrichmentJobsRepository_GetActiveJob(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	active, err := repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob empty: %v", err)
	}
	if active != nil {
		t.Fatalf("expected nil active job, got %+v", active)
	}

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{1}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	active, err = repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob queued: %v", err)
	}
	if active == nil || active.ID != job.ID {
		t.Fatalf("expected active job %d, got %+v", job.ID, active)
	}

	// Move to terminal.
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	if err := repo.MarkJobCompleted(ctx, job.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted: %v", err)
	}
	active, err = repo.GetActiveJob(ctx)
	if err != nil {
		t.Fatalf("GetActiveJob after complete: %v", err)
	}
	if active != nil {
		t.Fatalf("expected nil after complete, got %+v", active)
	}
}

func TestEnrichmentJobsRepository_PaginatesJobs(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		j := &models.EnrichmentJob{}
		if err := repo.CreateJob(ctx, j, []int64{int64(i + 1)}); err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		// Move out of active so subsequent CreateJob's GetActiveJob check is irrelevant.
		_ = repo.MarkRunning(ctx, j.ID)
		_ = repo.MarkJobCompleted(ctx, j.ID, models.EnrichmentJobStatusCompleted, nil)
	}
	jobs, total, err := repo.ListJobs(ctx, 2, 0)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}
	if total != 5 || len(jobs) != 2 {
		t.Errorf("page1: total=%d len=%d, want 5/2", total, len(jobs))
	}
	jobs2, _, err := repo.ListJobs(ctx, 2, 2)
	if err != nil {
		t.Fatalf("ListJobs page2: %v", err)
	}
	if len(jobs2) != 2 || jobs2[0].ID == jobs[0].ID {
		t.Errorf("page2 unexpected: %+v", jobs2)
	}
}

func TestEnrichmentJobsRepository_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	_, err := repo.GetJob(context.Background(), 999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// TestEnrichmentJobsRepository_ConcurrentCreateRaceLoses pins M1: when N
// goroutines try to CreateJob simultaneously, exactly one must win and
// the rest must observe ErrDuplicate. This is the cross-goroutine
// invariant the partial UNIQUE index exists to enforce — the
// in-process service-layer guard alone cannot close the
// GetActiveJob → CreateJob window because the reads happen on a
// different connection pool than the writes.
func TestEnrichmentJobsRepository_ConcurrentCreateRaceLoses(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	const N = 8
	var (
		wg        sync.WaitGroup
		successes atomic.Int32
		dupes     atomic.Int32
		others    atomic.Int32
	)
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			<-start
			job := &models.EnrichmentJob{}
			err := repo.CreateJob(ctx, job, []int64{int64(seed + 1)})
			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, ErrDuplicate):
				dupes.Add(1)
			default:
				others.Add(1)
				t.Errorf("goroutine %d: unexpected err: %v", seed, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if successes.Load() != 1 {
		t.Fatalf("successes = %d, want exactly 1", successes.Load())
	}
	if dupes.Load() != int32(N-1) {
		t.Fatalf("dupes = %d, want %d", dupes.Load(), N-1)
	}
	if others.Load() != 0 {
		t.Fatalf("got %d non-duplicate errors", others.Load())
	}
}

// TestEnrichmentJobsRepository_PartialUniqueActive locks in migration 024:
// the partial UNIQUE index forbids two concurrently-active jobs (queued OR
// running). A second CreateJob while a queued/running row exists must
// fail with ErrDuplicate.
func TestEnrichmentJobsRepository_PartialUniqueActive(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	first := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, first, []int64{1}); err != nil {
		t.Fatalf("first CreateJob: %v", err)
	}
	// Second insert while first is queued: must hit ErrDuplicate.
	second := &models.EnrichmentJob{}
	err := repo.CreateJob(ctx, second, []int64{2})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate (queued+queued), got %v", err)
	}
	// Promote first to running; another insert must still hit ErrDuplicate.
	if err := repo.MarkRunning(ctx, first.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	third := &models.EnrichmentJob{}
	err = repo.CreateJob(ctx, third, []int64{3})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate (queued+running), got %v", err)
	}
	// Move to terminal — now a fresh insert must succeed.
	if err := repo.MarkJobCompleted(ctx, first.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
		t.Fatalf("MarkJobCompleted: %v", err)
	}
	fourth := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, fourth, []int64{4}); err != nil {
		t.Fatalf("post-terminal CreateJob: %v", err)
	}
}

// TestEnrichmentJobsRepository_MarkRemainingSkipped pins M3: a single
// bulk UPDATE marks every still-pending child row of jobID as 'skipped'
// AND increments the parent's processed_books counter atomically.
// Idempotent on a job with no pending rows.
func TestEnrichmentJobsRepository_MarkRemainingSkipped(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{1, 2, 3, 4}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	// Process two of the four; the other two stay pending.
	if err := repo.MarkBookProcessed(ctx, job.ID, 1, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed 1: %v", err)
	}
	if err := repo.MarkBookProcessed(ctx, job.ID, 2, models.EnrichmentJobBookStatusFailed, "boom"); err != nil {
		t.Fatalf("MarkBookProcessed 2: %v", err)
	}
	n, err := repo.MarkRemainingSkipped(ctx, job.ID)
	if err != nil {
		t.Fatalf("MarkRemainingSkipped: %v", err)
	}
	if n != 2 {
		t.Errorf("skipped count = %d, want 2", n)
	}

	books, _, err := repo.ListJobBooks(ctx, job.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks: %v", err)
	}
	got := map[int64]models.EnrichmentJobBookStatus{}
	for _, b := range books {
		got[b.BookID] = b.Status
	}
	want := map[int64]models.EnrichmentJobBookStatus{
		1: models.EnrichmentJobBookStatusSucceeded,
		2: models.EnrichmentJobBookStatusFailed,
		3: models.EnrichmentJobBookStatusSkipped,
		4: models.EnrichmentJobBookStatusSkipped,
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("book %d: status = %q, want %q", id, got[id], w)
		}
	}
	parent, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if parent.ProcessedBooks != 4 {
		t.Errorf("processed_books = %d, want 4", parent.ProcessedBooks)
	}

	// Idempotent re-run.
	n2, err := repo.MarkRemainingSkipped(ctx, job.ID)
	if err != nil {
		t.Fatalf("re-run MarkRemainingSkipped: %v", err)
	}
	if n2 != 0 {
		t.Errorf("re-run returned %d, want 0", n2)
	}
}

// TestEnrichmentJobsRepository_RepairOrphansMarksChildrenSkipped pins L7:
// when the boot-time orphan repair flips a 'running' job to 'failed',
// any child rows still in 'pending' MUST also transition to 'skipped'
// so the per-book audit view does not show permanently-pending rows.
func TestEnrichmentJobsRepository_RepairOrphansMarksChildrenSkipped(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewEnrichmentJobsRepository(database)
	ctx := context.Background()

	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{10, 11, 12}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := repo.MarkRunning(ctx, job.ID); err != nil {
		t.Fatalf("MarkRunning: %v", err)
	}
	// Pretend one book finished before the crash.
	if err := repo.MarkBookProcessed(ctx, job.ID, 10, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
		t.Fatalf("MarkBookProcessed: %v", err)
	}
	if _, err := repo.RepairOrphans(ctx); err != nil {
		t.Fatalf("RepairOrphans: %v", err)
	}
	books, _, err := repo.ListJobBooks(ctx, job.ID, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks: %v", err)
	}
	for _, b := range books {
		if b.BookID == 10 {
			if b.Status != models.EnrichmentJobBookStatusSucceeded {
				t.Errorf("succeeded book unexpectedly transitioned: %s", b.Status)
			}
			continue
		}
		if b.Status != models.EnrichmentJobBookStatusSkipped {
			t.Errorf("orphaned pending book %d: status = %q, want skipped", b.BookID, b.Status)
		}
	}
}

func TestBookRepository_ListBookIDsForEnrichmentFilter(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	a, err := repo.Create(ctx, &models.Book{Title: "Alpha", Source: "manual", MediaType: models.MediaTypePhysical})
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	b, err := repo.Create(ctx, &models.Book{Title: "Beta", Description: "desc", Source: "manual", MediaType: models.MediaTypeDigital})
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}
	_ = b

	// MediaType filter narrows to physical only.
	ids, err := repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{MediaType: models.MediaTypePhysical})
	if err != nil {
		t.Fatalf("filter media: %v", err)
	}
	if len(ids) != 1 || ids[0] != a {
		t.Fatalf("expected [%d], got %v", a, ids)
	}

	// Missing description matches alpha (no description) but not beta.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{Missing: []string{"description"}})
	if err != nil {
		t.Fatalf("filter missing: %v", err)
	}
	if len(ids) != 1 || ids[0] != a {
		t.Fatalf("expected [%d], got %v", a, ids)
	}

	// Title substring (case-insensitive).
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{TitleContains: "BETA"})
	if err != nil {
		t.Fatalf("filter title: %v", err)
	}
	if len(ids) != 1 || ids[0] != b {
		t.Fatalf("expected [%d], got %v", b, ids)
	}

	// Explicit BookIDs override all other fields, are deduplicated, and
	// include only ids that still exist.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		BookIDs:   []int64{b, a, b, 999999},
		MediaType: models.MediaTypePhysical,
		Source:    "does-not-matter",
	})
	if err != nil {
		t.Fatalf("filter explicit book ids: %v", err)
	}
	if len(ids) != 2 || ids[0] != a || ids[1] != b {
		t.Fatalf("expected explicit ids [%d %d], got %v", a, b, ids)
	}
}

// suppress unused-helper warning when adding more tests later.
var _ = seedEnrichmentBooks
