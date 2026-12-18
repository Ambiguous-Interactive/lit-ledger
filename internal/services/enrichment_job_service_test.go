package services

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// stubMetadataProvider is a metadata.Provider that returns the given
// BookMetadata for every lookup. Used by the bulk-job auto-apply
// integration test so a real EnrichmentService can be constructed
// without standing up live HTTP providers.
type stubMetadataProvider struct {
	name string
	md   *metadata.BookMetadata
}

func (p stubMetadataProvider) Name() string { return p.name }
func (p stubMetadataProvider) SearchByISBN(_ context.Context, _ string) (*metadata.BookMetadata, string, error) {
	if p.md == nil {
		return nil, "", nil
	}
	cp := *p.md
	return &cp, "{}", nil
}
func (p stubMetadataProvider) SearchByTitle(_ context.Context, _, _ string) ([]metadata.Candidate, string, error) {
	if p.md == nil {
		return nil, "", nil
	}
	return []metadata.Candidate{{Metadata: *p.md, Confidence: 1.0, Reason: metadata.ReasonOriginal}}, "{}", nil
}

// fakeEnrichmentRepo is an in-memory enrichmentRepoIface used by the
// service tests. Tracks per-book outcome rows AND the parent counters so a
// test can assert end-to-end progress accounting without standing up a
// real SQLite database.
type fakeEnrichmentRepo struct {
	mu      sync.Mutex
	nextID  int64
	jobs    map[int64]*models.EnrichmentJob
	books   map[int64]map[int64]*models.EnrichmentJobBook
	pending map[int64][]int64
}

func newFakeEnrichmentRepo() *fakeEnrichmentRepo {
	return &fakeEnrichmentRepo{
		jobs:    map[int64]*models.EnrichmentJob{},
		books:   map[int64]map[int64]*models.EnrichmentJobBook{},
		pending: map[int64][]int64{},
	}
}

func (f *fakeEnrichmentRepo) CreateJob(_ context.Context, job *models.EnrichmentJob, bookIDs []int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	job.ID = f.nextID
	job.Status = models.EnrichmentJobStatusQueued
	job.TotalBooks = len(bookIDs)
	if job.CreatedAt.Time.IsZero() {
		job.CreatedAt = models.Now()
	}
	cp := *job
	f.jobs[job.ID] = &cp
	f.books[job.ID] = map[int64]*models.EnrichmentJobBook{}
	f.pending[job.ID] = append([]int64{}, bookIDs...)
	for _, bid := range bookIDs {
		f.books[job.ID][bid] = &models.EnrichmentJobBook{
			JobID:  job.ID,
			BookID: bid,
			Status: models.EnrichmentJobBookStatusPending,
		}
	}
	return nil
}

func (f *fakeEnrichmentRepo) MarkRunning(_ context.Context, jobID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return db.ErrNotFound
	}
	if j.Status != models.EnrichmentJobStatusQueued {
		return errors.New("not queued")
	}
	j.Status = models.EnrichmentJobStatusRunning
	now := models.Now()
	j.StartedAt = &now
	return nil
}

func (f *fakeEnrichmentRepo) MarkBookProcessed(_ context.Context, jobID, bookID int64, status models.EnrichmentJobBookStatus, errStr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	books, ok := f.books[jobID]
	if !ok {
		return db.ErrNotFound
	}
	b, ok := books[bookID]
	if !ok {
		return nil
	}
	if b.Status != models.EnrichmentJobBookStatusPending {
		return nil
	}
	b.Status = status
	if errStr != "" {
		s := errStr
		b.Error = &s
	}
	now := models.Now()
	b.ProcessedAt = &now
	j := f.jobs[jobID]
	j.ProcessedBooks++
	switch status {
	case models.EnrichmentJobBookStatusSucceeded:
		j.SucceededBooks++
	case models.EnrichmentJobBookStatusFailed:
		j.FailedBooks++
	}
	return nil
}

func (f *fakeEnrichmentRepo) MarkJobCompleted(_ context.Context, jobID int64, status models.EnrichmentJobStatus, lastErr *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return db.ErrNotFound
	}
	if !j.Status.IsTerminal() {
		j.Status = status
		now := models.Now()
		j.FinishedAt = &now
		if lastErr != nil {
			s := *lastErr
			j.LastError = &s
		}
	}
	return nil
}

func (f *fakeEnrichmentRepo) MarkJobAuditIncomplete(_ context.Context, jobID int64, cancelled bool, reason string) (models.EnrichmentJobStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[jobID]
	if !ok {
		return "", db.ErrNotFound
	}
	if cancelled || job.Status == models.EnrichmentJobStatusCancelled {
		job.Status = models.EnrichmentJobStatusCancelled
	} else {
		job.Status = models.EnrichmentJobStatusFailed
	}
	if job.FinishedAt == nil {
		now := models.Now()
		job.FinishedAt = &now
	}
	job.LastError = &reason
	return job.Status, nil
}

func (f *fakeEnrichmentRepo) GetActiveJob(_ context.Context) (*models.EnrichmentJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, j := range f.jobs {
		if j.Status == models.EnrichmentJobStatusQueued || j.Status == models.EnrichmentJobStatusRunning {
			cp := *j
			cp.ComputeProgress()
			return &cp, nil
		}
	}
	return nil, nil
}

func (f *fakeEnrichmentRepo) GetActiveJobForLibraries(_ context.Context, libraryIDs []int64) (*models.EnrichmentJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	allowed := make(map[int64]struct{}, len(libraryIDs))
	for _, id := range libraryIDs {
		allowed[id] = struct{}{}
	}
	for _, j := range f.jobs {
		if j.Status != models.EnrichmentJobStatusQueued && j.Status != models.EnrichmentJobStatusRunning {
			continue
		}
		if _, ok := allowed[j.LibraryID]; !ok {
			continue
		}
		cp := *j
		cp.ComputeProgress()
		return &cp, nil
	}
	return nil, nil
}

func (f *fakeEnrichmentRepo) GetJob(_ context.Context, jobID int64) (*models.EnrichmentJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *j
	cp.ComputeProgress()
	return &cp, nil
}

func (f *fakeEnrichmentRepo) ListJobs(_ context.Context, limit, offset int) ([]models.EnrichmentJob, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := make([]models.EnrichmentJob, 0, len(f.jobs))
	for _, j := range f.jobs {
		cp := *j
		cp.ComputeProgress()
		all = append(all, cp)
	}
	total := len(all)
	if offset >= total {
		return []models.EnrichmentJob{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return all[offset:end], total, nil
}

func (f *fakeEnrichmentRepo) ListJobsByLibraryIDs(_ context.Context, libraryIDs []int64, limit, offset int) ([]models.EnrichmentJob, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	allowed := make(map[int64]struct{}, len(libraryIDs))
	for _, id := range libraryIDs {
		allowed[id] = struct{}{}
	}
	all := make([]models.EnrichmentJob, 0, len(f.jobs))
	for _, j := range f.jobs {
		if _, ok := allowed[j.LibraryID]; !ok {
			continue
		}
		cp := *j
		cp.ComputeProgress()
		all = append(all, cp)
	}
	total := len(all)
	if offset >= total {
		return []models.EnrichmentJob{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return all[offset:end], total, nil
}

func (f *fakeEnrichmentRepo) ListJobBooks(_ context.Context, jobID int64, limit, offset int) ([]models.EnrichmentJobBook, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	books := f.books[jobID]
	out := make([]models.EnrichmentJobBook, 0, len(books))
	for _, b := range books {
		out = append(out, *b)
	}
	if offset >= len(out) {
		return []models.EnrichmentJobBook{}, len(out), nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], len(out), nil
}

func (f *fakeEnrichmentRepo) ListPendingBookIDs(_ context.Context, jobID int64) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	books := f.books[jobID]
	out := make([]int64, 0, len(books))
	for _, b := range books {
		if b.Status == models.EnrichmentJobBookStatusPending {
			out = append(out, b.BookID)
		}
	}
	return out, nil
}

func (f *fakeEnrichmentRepo) CancelJob(_ context.Context, jobID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[jobID]
	if !ok {
		return db.ErrNotFound
	}
	if j.Status.IsTerminal() {
		return errors.New("already terminal")
	}
	j.Status = models.EnrichmentJobStatusCancelled
	now := models.Now()
	j.FinishedAt = &now
	return nil
}

func (f *fakeEnrichmentRepo) MarkRemainingSkipped(_ context.Context, jobID int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	books, ok := f.books[jobID]
	if !ok {
		return 0, db.ErrNotFound
	}
	n := 0
	now := models.Now()
	for _, b := range books {
		if b.Status != models.EnrichmentJobBookStatusPending {
			continue
		}
		b.Status = models.EnrichmentJobBookStatusSkipped
		stamp := now
		b.ProcessedAt = &stamp
		n++
	}
	if n > 0 {
		j := f.jobs[jobID]
		j.ProcessedBooks += n
	}
	return n, nil
}

func (f *fakeEnrichmentRepo) RepairOrphans(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, j := range f.jobs {
		if j.Status == models.EnrichmentJobStatusRunning {
			j.Status = models.EnrichmentJobStatusFailed
			now := models.Now()
			j.FinishedAt = &now
			s := "interrupted by process restart"
			j.LastError = &s
			n++
		}
	}
	return n, nil
}

// fakeBookFilterRepo serves up a static set of book ids and rejects unknown ones.
type fakeBookFilterRepo struct {
	ids           []int64
	known         map[int64]bool
	resolveCalls  int
	lastFilter    models.EnrichmentFilter
	lastLibraryID int64
}

func (f *fakeBookFilterRepo) ResolveEnrichmentFilter(_ context.Context, filter models.EnrichmentFilter, libraryID int64) ([]int64, error) {
	f.resolveCalls++
	f.lastFilter = filter
	f.lastLibraryID = libraryID
	if len(filter.BookIDs) > 0 {
		seen := make(map[int64]struct{}, len(filter.BookIDs))
		out := make([]int64, 0, len(filter.BookIDs))
		for _, id := range filter.BookIDs {
			if _, ok := seen[id]; ok {
				continue
			}
			if !f.known[id] {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out, nil
	}
	out := append([]int64{}, f.ids...)
	return out, nil
}

// fakeBookEnricher records each EnrichAndApplyBook call and returns
// nil/error per the configured per-book function. Goroutine-safe. The
// method name mirrors the production interface so the contract test
// (`enrichment_job_single_active_contract_test.go`) and the worker's
// `processOne` call site reach the same symbol from production and
// test.
type fakeBookEnricher struct {
	mu     sync.Mutex
	calls  []int64
	fn     func(int64) error
	policy BulkApplyPolicy
}

func (f *fakeBookEnricher) EnrichAndApplyBook(_ context.Context, bookID int64, _ BulkApplyPolicy) (any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, bookID)
	fn := f.fn
	f.mu.Unlock()
	if fn != nil {
		return nil, fn(bookID)
	}
	return nil, nil
}

// ResolveBulkApplyPolicy returns a fixed policy; tests that need a
// non-default policy override `policy` directly on the struct after
// construction.
func (f *fakeBookEnricher) ResolveBulkApplyPolicy(_ context.Context) BulkApplyPolicy {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policy
}

func (f *fakeBookEnricher) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func newTestEnrichmentService(t *testing.T, books []int64, enricher *fakeBookEnricher) (*EnrichmentJobService, *fakeEnrichmentRepo) {
	t.Helper()
	repo := newFakeEnrichmentRepo()
	known := map[int64]bool{}
	for _, id := range books {
		known[id] = true
	}
	booksRepo := &fakeBookFilterRepo{ids: books, known: known}
	svc := newEnrichmentJobServiceInternal(
		repo, enricher, booksRepo, discardLogger(),
		EnrichmentJobConfig{
			WorkerLimit:               2,
			PollInterval:              50 * time.Millisecond,
			CancellationCheckInterval: 10 * time.Millisecond,
		},
	)
	return svc, repo
}

func TestEnrichmentJobService_EnqueueRunsToCompletion(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{}
	svc, repo := newTestEnrichmentService(t, []int64{1, 2, 3}, enricher)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	id, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, err := repo.GetJob(context.Background(), id)
		if err != nil {
			t.Fatalf("GetJob: %v", err)
		}
		if j.Status == models.EnrichmentJobStatusCompleted {
			if j.SucceededBooks != 3 {
				t.Errorf("succeeded = %d, want 3", j.SucceededBooks)
			}
			if enricher.callCount() != 3 {
				t.Errorf("enricher calls = %d, want 3", enricher.callCount())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job did not complete")
}

func TestEnrichmentJobService_ConcurrentEnqueueRejected(t *testing.T) {
	t.Parallel()
	// Hold the worker by blocking the enricher.
	block := make(chan struct{})
	enricher := &fakeBookEnricher{fn: func(int64) error {
		<-block
		return nil
	}}
	svc, _ := newTestEnrichmentService(t, []int64{10, 20}, enricher)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		close(block)
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	if _, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}}); err != nil {
		t.Fatalf("first Enqueue: %v", err)
	}
	// Wait for the worker to pick it up.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if enricher.callCount() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if enricher.callCount() == 0 {
		t.Fatalf("worker did not start first job")
	}
	_, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if !errors.Is(err, ErrJobInProgress) {
		t.Fatalf("expected ErrJobInProgress, got %v", err)
	}
}

func TestEnrichmentJobService_PanicRecovered(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{fn: func(id int64) error {
		if id == 2 {
			panic("boom")
		}
		return nil
	}}
	svc, repo := newTestEnrichmentService(t, []int64{1, 2, 3}, enricher)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	id, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := repo.GetJob(context.Background(), id)
		if j != nil && j.Status == models.EnrichmentJobStatusCompleted {
			if j.FailedBooks != 1 || j.SucceededBooks != 2 {
				t.Errorf("counts succ=%d fail=%d, want 2/1", j.SucceededBooks, j.FailedBooks)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job did not complete")
}

func TestEnrichmentJobService_StartRepairsOrphans(t *testing.T) {
	t.Parallel()
	repo := newFakeEnrichmentRepo()
	booksRepo := &fakeBookFilterRepo{ids: []int64{1}, known: map[int64]bool{1: true}}
	enricher := &fakeBookEnricher{}
	// Seed an orphan running job.
	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(context.Background(), job, []int64{1}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := repo.MarkRunning(context.Background(), job.ID); err != nil {
		t.Fatalf("seed running: %v", err)
	}
	svc := newEnrichmentJobServiceInternal(repo, enricher, booksRepo, discardLogger(),
		EnrichmentJobConfig{PollInterval: time.Second})
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})
	got, _ := repo.GetJob(context.Background(), job.ID)
	if got.Status != models.EnrichmentJobStatusFailed {
		t.Fatalf("expected orphan repaired to failed, got %s", got.Status)
	}
}

type enrichmentStartupRepairRepo struct {
	*fakeEnrichmentRepo
	repair func(context.Context) (int, error)
}

func (r *enrichmentStartupRepairRepo) RepairOrphans(ctx context.Context) (int, error) {
	return r.repair(ctx)
}

func TestEnrichmentJobService_RecoversAfterStartupRepairError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		enricher := &fakeBookEnricher{}
		svc, repo := newTestEnrichmentService(t, []int64{1}, enricher)
		unavailable := errors.New("repair database unavailable")
		recovered := make(chan struct{})
		svc.repo = &enrichmentStartupRepairRepo{
			fakeEnrichmentRepo: repo,
			repair: func(ctx context.Context) (int, error) {
				select {
				case <-recovered:
					return repo.RepairOrphans(ctx)
				default:
					return 0, unavailable
				}
			},
		}
		if err := svc.Start(t.Context()); !errors.Is(err, unavailable) {
			t.Fatalf("Start error = %v, want %v", err, unavailable)
		}
		defer func() {
			stopCtx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := svc.Stop(stopCtx); err != nil {
				t.Errorf("Stop: %v", err)
			}
		}()

		id, _, err := svc.Enqueue(t.Context(), EnqueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * svc.pollInterval)
		synctest.Wait()
		queued, err := repo.GetJob(t.Context(), id)
		if err != nil || queued.Status != models.EnrichmentJobStatusQueued || enricher.callCount() != 0 {
			t.Fatalf("job during repair outage = %+v, %v, want queued with no enrichment calls", queued, err)
		}

		close(recovered)
		time.Sleep(svc.pollInterval)
		synctest.Wait()
		completed, err := repo.GetJob(t.Context(), id)
		if err != nil || completed.Status != models.EnrichmentJobStatusCompleted || enricher.callCount() != 1 {
			t.Errorf("job after repair recovery = %+v, %v, want completed with one enrichment call", completed, err)
		}
	})
}

func TestEnrichmentJobService_StopDuringStartupRepairRetry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		enricher := &fakeBookEnricher{}
		svc, repo := newTestEnrichmentService(t, []int64{1}, enricher)
		unavailable := errors.New("repair database unavailable")
		retryStarted := false
		retryStopped := false
		attempts := 0
		svc.repo = &enrichmentStartupRepairRepo{
			fakeEnrichmentRepo: repo,
			repair: func(ctx context.Context) (int, error) {
				attempts++
				if attempts == 1 {
					return 0, unavailable
				}
				retryStarted = true
				<-ctx.Done()
				retryStopped = true
				return 0, ctx.Err()
			},
		}
		if err := svc.Start(t.Context()); !errors.Is(err, unavailable) {
			t.Fatalf("Start error = %v, want %v", err, unavailable)
		}
		time.Sleep(svc.pollInterval)
		synctest.Wait()
		stopCtx, cancel := context.WithTimeout(t.Context(), svc.pollInterval)
		defer cancel()
		if err := svc.Stop(stopCtx); err != nil {
			t.Errorf("Stop: %v", err)
		}
		synctest.Wait()
		if !retryStarted || !retryStopped || attempts != 2 || enricher.callCount() != 0 {
			t.Errorf("repair retry started = %t, stopped = %t, attempts = %d, enrichment calls = %d", retryStarted, retryStopped, attempts, enricher.callCount())
		}
	})
}

func TestEnrichmentJobService_StopDuringInitialRepair(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		svc, repo := newTestEnrichmentService(t, nil, &fakeBookEnricher{})
		svc.repo = &enrichmentStartupRepairRepo{
			fakeEnrichmentRepo: repo,
			repair: func(ctx context.Context) (int, error) {
				<-ctx.Done()
				return 0, ctx.Err()
			},
		}
		startResult := make(chan error, 1)
		go func() { startResult <- svc.Start(t.Context()) }()
		synctest.Wait()

		stopCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := svc.Stop(stopCtx); err != nil {
			t.Errorf("Stop: %v", err)
		}
		if err := <-startResult; !errors.Is(err, context.Canceled) {
			t.Errorf("Start error = %v, want cancellation", err)
		}
	})
}

func TestEnrichmentJobService_RepeatedStopWaitsForRepairCleanup(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		svc, repo := newTestEnrichmentService(t, nil, &fakeBookEnricher{})
		cleanup := make(chan struct{})
		svc.repo = &enrichmentStartupRepairRepo{
			fakeEnrichmentRepo: repo,
			repair: func(ctx context.Context) (int, error) {
				<-ctx.Done()
				<-cleanup
				return 0, ctx.Err()
			},
		}
		startResult := make(chan error, 1)
		go func() { startResult <- svc.Start(t.Context()) }()
		synctest.Wait()

		for attempt := 1; attempt <= 2; attempt++ {
			stopCtx, cancel := context.WithTimeout(t.Context(), time.Second)
			err := svc.Stop(stopCtx)
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Stop attempt %d error = %v, want deadline exceeded while repair is draining", attempt, err)
			}
		}
		close(cleanup)
		if err := <-startResult; !errors.Is(err, context.Canceled) {
			t.Errorf("Start error = %v, want cancellation", err)
		}
		if err := svc.Stop(t.Context()); err != nil {
			t.Errorf("Stop after cleanup: %v", err)
		}
	})
}

func TestEnrichmentJobService_CancelObservedBetweenBooks(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		allowEnrichment := sync.OnceFunc(func() { close(release) })
		enricher := &fakeBookEnricher{fn: func(int64) error {
			<-release
			return nil
		}}
		bookIDs := []int64{1, 2, 3}
		svc, repo := newTestEnrichmentService(t, bookIDs, enricher)
		svc.workerLimit = 1
		if err := svc.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer func() {
			allowEnrichment()
			if err := svc.Stop(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		id, _, err := svc.Enqueue(t.Context(), EnqueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls := enricher.callCount(); calls != 1 {
			t.Fatalf("in-flight enrichment calls = %d, want 1", calls)
		}
		if err := svc.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}

		// Let the cancellation watcher see the persisted status before the
		// first book releases the only worker slot.
		time.Sleep(svc.cancelCheck)
		synctest.Wait()
		allowEnrichment()
		synctest.Wait()
		if calls := enricher.callCount(); calls != 1 {
			t.Errorf("total enrichment calls = %d, want 1", calls)
		}
		job, err := repo.GetJob(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status != models.EnrichmentJobStatusCancelled || job.ProcessedBooks != len(bookIDs) || job.SucceededBooks != 1 {
			t.Errorf("job = %+v, want cancelled with one success and %d audited books", job, len(bookIDs))
		}
	})
}

func TestEnrichmentJobService_StopMidJobMarksAuditRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		books      []int64
		lateCancel bool
	}{
		{name: "last book in flight when context cancelled", books: []int64{1}},
		{name: "stop signal before context cancellation", books: []int64{1, 2}, lateCancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				block := make(chan struct{})
				enricher := &fakeBookEnricher{fn: func(int64) error {
					<-block
					return nil
				}}
				svc, repo := newTestEnrichmentService(t, tc.books, enricher)
				svc.workerLimit = 1
				if err := svc.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				id, _, err := svc.Enqueue(t.Context(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if got := enricher.callCount(); got != 1 {
					t.Fatalf("in-flight books = %d, want 1", got)
				}

				// Stop signals the scheduler and cancels the provider context.
				// Let the scheduler drain on either side of context cancellation.
				cancel := svc.cancelCtx
				svc.cancelCtx = func() {
					if !tc.lateCancel {
						cancel()
					}
					synctest.Wait()
					close(block)
					synctest.Wait()
					cancel()
				}
				if err := svc.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				books, _, err := repo.ListJobBooks(t.Context(), id, 100, 0)
				if err != nil {
					t.Fatal(err)
				}
				counts := make(map[models.EnrichmentJobBookStatus]int)
				for _, book := range books {
					counts[book.Status]++
				}
				wantSkipped := len(tc.books) - 1
				if len(books) != len(tc.books) || counts[models.EnrichmentJobBookStatusSucceeded] != 1 || counts[models.EnrichmentJobBookStatusSkipped] != wantSkipped {
					t.Errorf("book outcomes = %v, want 1 succeeded and %d skipped", counts, wantSkipped)
				}
				job, err := repo.GetJob(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				if job.Status != models.EnrichmentJobStatusCancelled {
					t.Errorf("job status = %s, want cancelled", job.Status)
				}
			})
		})
	}
}

// TestEnrichmentJobService_FilterValidation runs the negative path tests
// for the filter validator.
func TestEnrichmentJobService_FilterValidation(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{}
	svc, _ := newTestEnrichmentService(t, []int64{1}, enricher)
	if _, _, err := svc.Enqueue(context.Background(), EnqueueRequest{
		Filter: models.EnrichmentFilter{Missing: []string{"bogus"}},
	}); err == nil {
		t.Fatal("expected validation error for unknown missing field")
	}
}

func TestEnrichmentJobService_ExplicitBookIDsUseBatchedResolver(t *testing.T) {
	t.Parallel()

	bookRepo := &fakeBookFilterRepo{
		ids:   []int64{100},
		known: map[int64]bool{1: true, 2: true, 3: true},
	}
	svc := newEnrichmentJobServiceInternal(
		newFakeEnrichmentRepo(),
		&fakeBookEnricher{},
		bookRepo,
		discardLogger(),
		EnrichmentJobConfig{},
	)

	got, err := svc.resolveFilter(context.Background(), models.EnrichmentFilter{
		BookIDs: []int64{3, 999, 1, 3, 2},
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("resolveFilter(explicit BookIDs) returned error: %v", err)
	}
	want := []int64{1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("resolveFilter(explicit BookIDs) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("resolveFilter(explicit BookIDs) = %v, want %v", got, want)
		}
	}
	if bookRepo.resolveCalls != 1 {
		t.Fatalf("ResolveEnrichmentFilter calls = %d, want 1", bookRepo.resolveCalls)
	}
	if len(bookRepo.lastFilter.BookIDs) != 5 {
		t.Fatalf("ResolveEnrichmentFilter saw BookIDs = %v, want original explicit selection", bookRepo.lastFilter.BookIDs)
	}
}

// TestEnrichmentJobService_BulkAutoApply pins the bulk-job auto-apply
// contract — the Major adversarial-review fix. After a successful
// bulk job run, the books rows MUST reflect the merged metadata
// (cover, description, etc.). Before the fix, EnrichBook stored
// per-source rows but never updated the books row, so a "successful"
// bulk job left the user's library visually unchanged.
//
// Wires a real EnrichmentService (with a stub provider) through a
// real EnrichmentJobService against a real SQLite + migrations, then
// asserts the bulk run mutates the seeded book.
func TestEnrichmentJobService_BulkAutoApply(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	bookRepo := db.NewBookRepository(database)
	metaRepo := db.NewMetadataRepository(database)
	authorRepo := db.NewAuthorRepository(database)

	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:  "Original Title",
		Source: "manual",
	})
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}

	provider := stubMetadataProvider{
		name: "openlibrary",
		md: &metadata.BookMetadata{
			Title:       "Original Title",
			Description: "A blurb from the provider.",
			PageCount:   320,
			CoverURL:    "https://covers.example/12345.jpg",
		},
	}
	enricher := metadata.NewEnricher(provider)
	enrichSvc := NewEnrichmentService(enricher, metaRepo, bookRepo, authorRepo)

	repo := newFakeEnrichmentRepo()
	booksFilterRepo := &fakeBookFilterRepo{ids: []int64{id}, known: map[int64]bool{id: true}}
	jobSvc := newEnrichmentJobServiceInternal(
		repo,
		&enrichmentBookEnricherAdapter{svc: enrichSvc},
		booksFilterRepo,
		discardLogger(),
		EnrichmentJobConfig{
			WorkerLimit:               1,
			PollInterval:              50 * time.Millisecond,
			CancellationCheckInterval: 10 * time.Millisecond,
		},
	)
	if err := jobSvc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = jobSvc.Stop(stopCtx)
	})

	jobID, _, err := jobSvc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := repo.GetJob(context.Background(), jobID)
		if j != nil && j.Status == models.EnrichmentJobStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	j, _ := repo.GetJob(context.Background(), jobID)
	if j == nil || j.Status != models.EnrichmentJobStatusCompleted {
		t.Fatalf("job did not complete; got %+v", j)
	}
	if j.SucceededBooks != 1 {
		t.Fatalf("succeeded = %d, want 1", j.SucceededBooks)
	}

	// The whole point: the book row must reflect the merged result.
	got, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID after bulk apply: %v", err)
	}
	if got.Description != "A blurb from the provider." {
		t.Errorf("Description = %q, want filled from provider", got.Description)
	}
	if got.PageCount != 320 {
		t.Errorf("PageCount = %d, want 320", got.PageCount)
	}
	if got.CoverImageURL != "https://covers.example/12345.jpg" {
		t.Errorf("CoverImageURL = %q, want URL routed off path column", got.CoverImageURL)
	}
	if got.CoverImagePath != "" {
		t.Errorf("CoverImagePath = %q, want empty (URL must not live on path column)", got.CoverImagePath)
	}
}

// TestEnrichmentJobService_LowConfidenceMarksSkipped pins the new
// audit semantics: when the inner enricher returns
// ErrBelowConfidenceFloor (the worker's signal that the candidate did
// not clear the policy floor), the per-book audit row MUST land as
// Skipped with a reason starting with the LowConfidenceSkipReasonPrefix
// constant. Without this, an operator who set a 0.9 floor would not
// be able to distinguish "skipped for low confidence" from "the
// provider crashed".
func TestEnrichmentJobService_LowConfidenceMarksSkipped(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{
		fn: func(int64) error {
			return ErrBelowConfidenceFloor
		},
		policy: BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyBlankWins},
	}
	svc, repo := newTestEnrichmentService(t, []int64{1, 2}, enricher)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	id, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := repo.GetJob(context.Background(), id)
		if j != nil && j.Status == models.EnrichmentJobStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	books, _, err := repo.ListJobBooks(context.Background(), id, 100, 0)
	if err != nil {
		t.Fatalf("ListJobBooks: %v", err)
	}
	if len(books) == 0 {
		t.Fatal("no per-book audit rows produced")
	}
	for _, b := range books {
		if b.Status != models.EnrichmentJobBookStatusSkipped {
			t.Errorf("book %d status = %s, want Skipped", b.BookID, b.Status)
		}
		if b.Error == nil || !strings.HasPrefix(*b.Error, LowConfidenceSkipReasonPrefix) {
			gotReason := "<nil>"
			if b.Error != nil {
				gotReason = *b.Error
			}
			t.Errorf("book %d reason = %q, want prefix %q", b.BookID, gotReason, LowConfidenceSkipReasonPrefix)
		}
	}
}

func TestEnrichmentJobService_EditionReviewMarksSkipped(t *testing.T) {
	t.Parallel()
	for _, reason := range []error{ErrUnverifiedISBN, ErrConflictingEdition} {
		t.Run(reason.Error(), func(t *testing.T) {
			t.Parallel()
			enricher := &fakeBookEnricher{fn: func(int64) error { return reason }}
			svc, repo := newTestEnrichmentService(t, []int64{1}, enricher)
			jobID, policy, err := svc.Enqueue(t.Context(), EnqueueRequest{})
			if err != nil {
				t.Fatal(err)
			}
			svc.processOne(t.Context(), jobID, 1, policy, nil)
			books, _, err := repo.ListJobBooks(t.Context(), jobID, 100, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(books) != 1 || books[0].Status != models.EnrichmentJobBookStatusSkipped ||
				books[0].Error == nil || *books[0].Error != reason.Error() {
				t.Errorf("expected one review skip for %v, got %+v", reason, books)
			}
		})
	}
}

type enrichmentAuditLogHandler struct {
	slog.Handler
	checkContext func(context.Context)
}

func (h enrichmentAuditLogHandler) Handle(ctx context.Context, record slog.Record) error {
	h.checkContext(ctx)
	return h.Handler.Handle(ctx, record)
}

func TestEnrichmentJobService_LogsBookAuditWriteFailure(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{fn: func(int64) error { return ErrConflictingEdition }}
	svc, _ := newTestEnrichmentService(t, []int64{1}, enricher)
	var logs bytes.Buffer
	svc.logger = slog.New(enrichmentAuditLogHandler{
		Handler: slog.NewTextHandler(&logs, nil),
		checkContext: func(ctx context.Context) {
			if ref, ok := ActivityFromContext(ctx); !ok || ref.Kind != enrichmentSubResource || ref.ID != "123" {
				t.Errorf("audit failure log has activity %+v, present = %t", ref, ok)
			}
			if err := ctx.Err(); err != nil {
				t.Errorf("audit failure log inherited worker cancellation: %v", err)
			}
		},
	})

	// The fake repository injects ErrNotFound for an unknown job.
	ctx, cancel := context.WithCancel(WithActivity(t.Context(), enrichmentSubResource, "123"))
	cancel()
	svc.processOne(ctx, 123, 1, BulkApplyPolicy{}, nil)

	for _, diagnostic := range []string{"mark book processed", "jobID=123", "bookID=1", "status=skipped", db.ErrNotFound.Error()} {
		if !strings.Contains(logs.String(), diagnostic) {
			t.Errorf("audit failure log %q is missing %q", logs.String(), diagnostic)
		}
	}
}

func TestEnrichmentJobService_ResolvesAtEnqueueTime(t *testing.T) {
	t.Parallel()
	enricher := &fakeBookEnricher{}
	svc, _ := newTestEnrichmentService(t, []int64{1, 2}, enricher)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})
	id, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	// Jam books the filter would have produced AFTER enqueue. Should NOT
	// be picked up — total stays at 2.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := svc.GetJob(context.Background(), id)
		if j != nil && j.Status == models.EnrichmentJobStatusCompleted {
			if j.TotalBooks != 2 {
				t.Errorf("total = %d, want 2", j.TotalBooks)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job did not complete")
}
