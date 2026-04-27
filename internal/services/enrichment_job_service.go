// Package services hosts business logic above the repository layer.
//
// enrichment_job_service.go owns the persistent bulk metadata enrichment
// pipeline. Two design rules drive the file:
//
//  1. Single active job invariant. EnrichmentJobService.Enqueue rejects
//     with ErrJobInProgress when GetActiveJob returns a non-nil row. The
//     check is THE FIRST statement after request validation; the
//     `internal/services/enrichment_job_single_active_contract_test.go`
//     contract test enforces this AST shape so a future refactor cannot
//     accidentally drop the guard.
//
//  2. Restart-safe. Start() calls RepairOrphans before launching the
//     worker so any 'running' job that lost its process to a crash or
//     graceful shutdown is rewritten to 'failed' BEFORE the worker
//     begins polling. Without this guarantee a fresh process boot would
//     find an active job, refuse to enqueue new work, and the operator
//     would have no UI affordance to clear it.
//
// The worker uses a buffered notify channel (`notify`) plus a periodic
// poll fallback. Enqueue writes the job row, then non-blockingly sends
// on the channel; the worker drains the channel + does a fresh
// GetActiveJob to find the next job. Periodic polling is a backstop for
// boot-time queued rows whose Enqueue happened before the process restart.
package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/sources"
)

// ErrJobInProgress is returned by Enqueue when an active enrichment job
// already exists. The handler maps this to HTTP 409 Conflict.
var ErrJobInProgress = errors.New("enrichment job already in progress")

// defaultEnrichmentWorkerLimit caps the number of concurrent per-book
// enrichment calls within a single job. The metadata providers (OpenLibrary,
// Google Books, LOC) each apply their own rate limits; 4 is a conservative
// fan-out that keeps total throughput high without risking 429s.
const defaultEnrichmentWorkerLimit = 4

// defaultEnrichmentPollInterval is how often the worker re-checks the DB
// for queued jobs even in the absence of a notify-channel signal. Used as
// the backstop for boot-time pickup of jobs enqueued just before a restart.
const defaultEnrichmentPollInterval = 30 * time.Second

// defaultCancellationCheckInterval is how often the worker re-reads the
// job's status during a long run. The check happens between books, NOT
// inside per-book enrichment, so a slow provider call cannot delay
// cancellation indefinitely. The value is conservative — most enrichment
// calls finish in <2s, so the practical observation latency is one book.
const defaultCancellationCheckInterval = 1 * time.Second

// enrichmentBookEnricher is the minimal surface EnrichmentJobService needs
// from EnrichmentService. Defining it here lets tests inject a fake without
// constructing the full enricher + provider stack.
//
// EnrichAndApplyBook MUST do both halves of the bulk-enrichment contract:
// (1) fetch external metadata + persist the per-source rows, AND
// (2) auto-apply the merged result onto the books row. Without the apply
// step, a "successful" bulk job leaves the user's library unchanged in
// the Library — they'd still need to open every book and click Apply
// manually. The signature returns `any` instead of *metadata.EnrichmentResult
// to keep the metadata package out of this contract; the bulk worker
// drops the value.
type enrichmentBookEnricher interface {
	EnrichAndApplyBook(ctx context.Context, bookID int64) (any, error)
}

// enrichmentRepoIface is the subset of *db.EnrichmentJobsRepository the
// service needs. Captured locally so tests can stub the repository without
// wiring a real SQLite database.
type enrichmentRepoIface interface {
	CreateJob(ctx context.Context, job *models.EnrichmentJob, bookIDs []int64) error
	MarkRunning(ctx context.Context, jobID int64) error
	MarkBookProcessed(ctx context.Context, jobID, bookID int64, status models.EnrichmentJobBookStatus, errStr string) error
	MarkJobCompleted(ctx context.Context, jobID int64, status models.EnrichmentJobStatus, lastErr *string) error
	MarkRemainingSkipped(ctx context.Context, jobID int64) (int, error)
	GetActiveJob(ctx context.Context) (*models.EnrichmentJob, error)
	GetJob(ctx context.Context, jobID int64) (*models.EnrichmentJob, error)
	ListJobs(ctx context.Context, limit, offset int) ([]models.EnrichmentJob, int, error)
	ListJobBooks(ctx context.Context, jobID int64, limit, offset int) ([]models.EnrichmentJobBook, int, error)
	ListPendingBookIDs(ctx context.Context, jobID int64) ([]int64, error)
	CancelJob(ctx context.Context, jobID int64) error
	RepairOrphans(ctx context.Context) (int, error)
}

// enrichmentBookFilterRepo is the subset of *db.BookRepository the service
// uses to resolve filters into book-id lists.
type enrichmentBookFilterRepo interface {
	ResolveEnrichmentFilter(ctx context.Context, filter models.EnrichmentFilter) ([]int64, error)
	GetByID(ctx context.Context, id int64) (*models.Book, error)
}

// EnrichmentJobService owns the persistent bulk enrichment pipeline.
type EnrichmentJobService struct {
	repo          enrichmentRepoIface
	enrichmentSvc enrichmentBookEnricher
	booksRepo     enrichmentBookFilterRepo
	logger        *slog.Logger
	workerLimit   int
	pollInterval  time.Duration
	cancelCheck   time.Duration

	mu        sync.Mutex
	started   bool
	stopped   bool
	notify    chan struct{}
	stopCh    chan struct{}
	doneCh    chan struct{}
	rootCtx   context.Context
	cancelCtx context.CancelFunc
}

// EnrichmentJobConfig tunes the service. Zero-valued fields fall back to
// package defaults; tests use this to compress the cancellation check loop
// to sub-second granularity.
type EnrichmentJobConfig struct {
	WorkerLimit               int
	PollInterval              time.Duration
	CancellationCheckInterval time.Duration
}

// NewEnrichmentJobService constructs a service with default tuning.
func NewEnrichmentJobService(
	repo *db.EnrichmentJobsRepository,
	enrichmentSvc *EnrichmentService,
	booksRepo *db.BookRepository,
	logger *slog.Logger,
) *EnrichmentJobService {
	return newEnrichmentJobServiceInternal(
		repo,
		&enrichmentBookEnricherAdapter{svc: enrichmentSvc},
		&enrichmentBookFilterRepoAdapter{repo: booksRepo},
		logger,
		EnrichmentJobConfig{},
	)
}

// NewEnrichmentJobServiceWithConfig is the test-friendly constructor that
// lets callers override the default tuning knobs.
func NewEnrichmentJobServiceWithConfig(
	repo *db.EnrichmentJobsRepository,
	enrichmentSvc *EnrichmentService,
	booksRepo *db.BookRepository,
	logger *slog.Logger,
	cfg EnrichmentJobConfig,
) *EnrichmentJobService {
	return newEnrichmentJobServiceInternal(
		repo,
		&enrichmentBookEnricherAdapter{svc: enrichmentSvc},
		&enrichmentBookFilterRepoAdapter{repo: booksRepo},
		logger,
		cfg,
	)
}

// newEnrichmentJobServiceInternal is the shared constructor. The interface
// parameters let test code inject fakes without surfacing a separate
// constructor in production.
func newEnrichmentJobServiceInternal(
	repo enrichmentRepoIface,
	enricher enrichmentBookEnricher,
	booksRepo enrichmentBookFilterRepo,
	logger *slog.Logger,
	cfg EnrichmentJobConfig,
) *EnrichmentJobService {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.WorkerLimit <= 0 {
		cfg.WorkerLimit = defaultEnrichmentWorkerLimit
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultEnrichmentPollInterval
	}
	if cfg.CancellationCheckInterval <= 0 {
		cfg.CancellationCheckInterval = defaultCancellationCheckInterval
	}
	return &EnrichmentJobService{
		repo:          repo,
		enrichmentSvc: enricher,
		booksRepo:     booksRepo,
		logger:        logger,
		workerLimit:   cfg.WorkerLimit,
		pollInterval:  cfg.PollInterval,
		cancelCheck:   cfg.CancellationCheckInterval,
		notify:        make(chan struct{}, 1),
	}
}

// Start performs the boot-time orphan repair and launches the worker
// goroutine. Calling Start twice is a no-op.
func (s *EnrichmentJobService) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return nil
	}
	s.started = true
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
	s.rootCtx, s.cancelCtx = context.WithCancel(context.Background())
	s.mu.Unlock()

	repaired, err := s.repo.RepairOrphans(ctx)
	if err != nil {
		return fmt.Errorf("enrichment job service: repair orphans: %w", err)
	}
	if repaired > 0 {
		s.logger.Info("enrichment job service: repaired orphan jobs",
			"count", repaired)
	}

	go s.workerLoop()
	// Kick the worker so any queued-at-boot jobs are picked up immediately
	// rather than waiting for the first poll tick.
	s.signal()
	return nil
}

// Stop signals the worker to exit and blocks (up to ctx) for it to finish.
// Stop is idempotent and safe to call on a service that was never Start()ed.
func (s *EnrichmentJobService) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.started || s.stopped {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	stopCh := s.stopCh
	doneCh := s.doneCh
	cancel := s.cancelCtx
	s.mu.Unlock()

	close(stopCh)
	if cancel != nil {
		cancel()
	}
	if doneCh == nil {
		return nil
	}
	select {
	case <-doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Enqueue is the public entrypoint for submitting a new bulk enrichment
// job. The single-active-job guard is THE FIRST step after request
// validation — see the file-level docstring for the contract.
//
// Filter resolution happens here (not in the worker) so a book added
// AFTER enqueue cannot be surprise-included.
func (s *EnrichmentJobService) Enqueue(ctx context.Context, filter models.EnrichmentFilter) (int64, error) {
	if err := s.validateFilter(&filter); err != nil {
		return 0, err
	}
	// Single-active-job guard. MUST be the first statement after filter
	// validation — locked in by enrichment_job_single_active_contract_test.go.
	active, err := s.repo.GetActiveJob(ctx)
	if err != nil {
		return 0, fmt.Errorf("enrichment job service: check active job: %w", err)
	}
	if active != nil {
		return active.ID, ErrJobInProgress
	}

	bookIDs, err := s.resolveFilter(ctx, filter)
	if err != nil {
		return 0, err
	}
	if len(bookIDs) == 0 {
		return 0, &ValidationError{
			Field:   "filter",
			Message: "matches no books",
		}
	}

	job := &models.EnrichmentJob{
		Status:    models.EnrichmentJobStatusQueued,
		Filter:    filter,
		CreatedAt: models.Now(),
	}
	if err := s.repo.CreateJob(ctx, job, bookIDs); err != nil {
		// db.ErrDuplicate is the partial-unique-index race: another
		// goroutine slipped a new active job in between our
		// GetActiveJob check above and the CreateJob INSERT. Re-read
		// the active job and surface ErrJobInProgress with that id so
		// the API layer maps to 409 just like the in-process path.
		if errors.Is(err, db.ErrDuplicate) {
			active, getErr := s.repo.GetActiveJob(ctx)
			if getErr == nil && active != nil {
				return active.ID, ErrJobInProgress
			}
			// Fall through to the wrapped error if the re-read
			// failed; surfacing the duplicate as a generic create
			// failure is preferable to silently dropping it.
		}
		return 0, fmt.Errorf("enrichment job service: create job: %w", err)
	}
	s.signal()
	return job.ID, nil
}

// Cancel transitions the given job to 'cancelled'. The worker observes the
// cancellation between books (typically within one book's enrichment time).
func (s *EnrichmentJobService) Cancel(ctx context.Context, jobID int64) error {
	if err := s.repo.CancelJob(ctx, jobID); err != nil {
		return fmt.Errorf("enrichment job service: cancel job %d: %w", jobID, err)
	}
	return nil
}

// Preview resolves a filter to a count without enqueuing a job. Used by the
// filter dialog's live "Will enrich N books" counter.
func (s *EnrichmentJobService) Preview(ctx context.Context, filter models.EnrichmentFilter) (int, error) {
	if err := s.validateFilter(&filter); err != nil {
		return 0, err
	}
	bookIDs, err := s.resolveFilter(ctx, filter)
	if err != nil {
		return 0, err
	}
	return len(bookIDs), nil
}

// GetActiveJob returns the currently-active job (queued or running), or nil
// when none exists. Exposed on the service so the API layer doesn't need
// direct repo access.
func (s *EnrichmentJobService) GetActiveJob(ctx context.Context) (*models.EnrichmentJob, error) {
	return s.repo.GetActiveJob(ctx)
}

// GetJob returns the job with the given id.
func (s *EnrichmentJobService) GetJob(ctx context.Context, jobID int64) (*models.EnrichmentJob, error) {
	return s.repo.GetJob(ctx, jobID)
}

// ListJobs returns a page of jobs and the total count.
func (s *EnrichmentJobService) ListJobs(ctx context.Context, limit, offset int) ([]models.EnrichmentJob, int, error) {
	return s.repo.ListJobs(ctx, limit, offset)
}

// ListJobBooks returns a page of per-book outcome rows for the job.
func (s *EnrichmentJobService) ListJobBooks(ctx context.Context, jobID int64, limit, offset int) ([]models.EnrichmentJobBook, int, error) {
	return s.repo.ListJobBooks(ctx, jobID, limit, offset)
}

// validateFilter normalizes and validates the filter. MediaType/Source are
// checked against their respective registries here (not in models) so the
// model layer stays free of registry imports.
//
// Message strings are literal per CLAUDE.md rule 15; the underlying
// model-level error string (which may embed the rejected field name)
// flows into Detail and is logged but never serialized to the client.
// validateFilterShape is the per-field arm of validateFilter; it returns
// the right ValidationError with a string-literal Message based on the
// underlying Validate() error string.
func (s *EnrichmentJobService) validateFilter(filter *models.EnrichmentFilter) error {
	if err := filter.Validate(); err != nil {
		return shapeValidationError(err)
	}
	filter.MediaType = strings.TrimSpace(filter.MediaType)
	filter.Source = strings.TrimSpace(filter.Source)
	filter.AuthorContains = strings.TrimSpace(filter.AuthorContains)
	filter.TitleContains = strings.TrimSpace(filter.TitleContains)
	if filter.MediaType != "" {
		switch filter.MediaType {
		case models.MediaTypeUnknown, models.MediaTypeDigital,
			models.MediaTypePhysical, models.MediaTypeBoth:
		default:
			return &ValidationError{
				Field:   "filter.mediaType",
				Message: "is not a recognized media type",
			}
		}
	}
	if filter.Source != "" && !sources.Valid(filter.Source) {
		return &ValidationError{
			Field:   "filter.source",
			Message: "is not a registered source",
		}
	}
	return nil
}

// shapeValidationError wraps a model-level Validate() failure in a service
// ValidationError whose Message is a string literal (per CLAUDE.md rule
// 15). Dynamic content from the upstream error flows into Detail, which
// the API layer logs but never serializes to the client.
func shapeValidationError(err error) *ValidationError {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "bookIds"):
		return &ValidationError{
			Field:   "filter.bookIds",
			Message: "must contain only positive integers",
			Detail:  msg,
		}
	case strings.Contains(msg, "missing"):
		return &ValidationError{
			Field:   "filter.missing",
			Message: "contains an unrecognized field name",
			Detail:  msg,
		}
	default:
		return &ValidationError{
			Field:   "filter",
			Message: "is invalid",
			Detail:  msg,
		}
	}
}

// resolveFilter returns the deduplicated, sorted set of book ids matched by
// filter. When filter.BookIDs is non-empty it short-circuits to those ids
// (filtered to those that actually exist).
func (s *EnrichmentJobService) resolveFilter(ctx context.Context, filter models.EnrichmentFilter) ([]int64, error) {
	if len(filter.BookIDs) > 0 {
		seen := make(map[int64]struct{}, len(filter.BookIDs))
		out := make([]int64, 0, len(filter.BookIDs))
		for _, id := range filter.BookIDs {
			if _, dup := seen[id]; dup {
				continue
			}
			// Verify existence so a stale UI list doesn't enqueue ghost ids.
			if _, err := s.booksRepo.GetByID(ctx, id); err != nil {
				if errors.Is(err, db.ErrNotFound) {
					continue
				}
				return nil, fmt.Errorf("enrichment job service: resolve book %d: %w", id, err)
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
		return out, nil
	}
	return s.booksRepo.ResolveEnrichmentFilter(ctx, filter)
}

// signal wakes the worker without blocking. Buffered channel of size 1.
func (s *EnrichmentJobService) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// workerLoop is the long-running worker goroutine. It runs at most one job
// at a time, observing notify signals AND periodic ticks so a queued-at-boot
// job is picked up even if the notify channel was lost across a restart.
func (s *EnrichmentJobService) workerLoop() {
	defer close(s.doneCh)
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("enrichment job service: worker loop panic recovered",
				"panic", r,
				"stack", string(debug.Stack()))
		}
	}()
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.notify:
		case <-ticker.C:
		}

		// Drain any extra signals queued during the previous run so we
		// don't burn a no-op iteration immediately.
		select {
		case <-s.notify:
		default:
		}

		if err := s.runOnePending(); err != nil {
			s.logger.Error("enrichment job service: run pending failed",
				"error", err)
		}
	}
}

// runOnePending picks the oldest active job (queued or already-running
// from a partial restart) and runs it to completion. Returns nil when no
// active job is found.
func (s *EnrichmentJobService) runOnePending() error {
	ctx, cancel := context.WithCancel(s.rootCtx)
	defer cancel()

	job, err := s.repo.GetActiveJob(ctx)
	if err != nil {
		return fmt.Errorf("get active job: %w", err)
	}
	if job == nil {
		return nil
	}
	if job.Status == models.EnrichmentJobStatusQueued {
		if err := s.repo.MarkRunning(ctx, job.ID); err != nil {
			return fmt.Errorf("mark running: %w", err)
		}
	}

	pending, err := s.repo.ListPendingBookIDs(ctx, job.ID)
	if err != nil {
		return fmt.Errorf("list pending: %w", err)
	}

	cancelled := s.runJob(ctx, job.ID, pending)

	// Audit-write context: derive from Background, not from the worker
	// ctx that may have been cancelled by Stop. Without this, any
	// in-flight MarkBookProcessed / MarkJobCompleted calls would fail
	// with the cancellation error and leave the per-book audit rows
	// permanently `pending` — exactly the inconsistency the operator
	// view of cancellations is meant to surface. A 5s deadline keeps
	// shutdown bounded.
	auditCtx, auditCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer auditCancel()

	// Bulk-mark-skipped runs after wg.Wait() returns: at this point no
	// per-book goroutine is racing the per-row state, so the bulk
	// UPDATE is unambiguous (vs the prior per-id loop that could race
	// with workers still completing).
	if cancelled || ctx.Err() != nil {
		if _, err := s.repo.MarkRemainingSkipped(auditCtx, job.ID); err != nil {
			s.logger.Info("enrichment job service: mark remaining skipped",
				"jobID", job.ID,
				"error", err)
		}
	}

	final := models.EnrichmentJobStatusCompleted
	if cancelled {
		final = models.EnrichmentJobStatusCancelled
	}
	if err := s.repo.MarkJobCompleted(auditCtx, job.ID, final, nil); err != nil {
		// Cancellation may have already been recorded by the API path;
		// in that case MarkJobCompleted returns a transition error which
		// we log but don't surface.
		s.logger.Info("enrichment job service: mark completed",
			"jobID", job.ID,
			"finalStatus", final,
			"error", err)
	}
	return nil
}

// runJob fans out per-book enrichment with bounded concurrency. Returns
// true when the job was cancelled mid-flight. The caller (runOnePending)
// is responsible for the post-loop bulk MarkRemainingSkipped sweep —
// this function only feeds books to workers and waits for them to
// finish.
func (s *EnrichmentJobService) runJob(ctx context.Context, jobID int64, bookIDs []int64) bool {
	sem := make(chan struct{}, s.workerLimit)
	var wg sync.WaitGroup
	cancelObserved := false
	var cancelMu sync.Mutex
	setCancel := func() {
		cancelMu.Lock()
		cancelObserved = true
		cancelMu.Unlock()
	}
	isCancelled := func() bool {
		cancelMu.Lock()
		defer cancelMu.Unlock()
		return cancelObserved
	}

	checkTicker := time.NewTicker(s.cancelCheck)
	defer checkTicker.Stop()
	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		for {
			select {
			case <-checkDone:
				return
			case <-ctx.Done():
				return
			case <-checkTicker.C:
				current, err := s.repo.GetJob(ctx, jobID)
				if err != nil {
					continue
				}
				if current.Status == models.EnrichmentJobStatusCancelled {
					setCancel()
					return
				}
			}
		}
	}()
	defer func() {
		select {
		case <-checkDone:
		default:
			// best-effort signal; the goroutine also exits on ctx.Done()
		}
	}()

	for _, bookID := range bookIDs {
		if isCancelled() || ctx.Err() != nil {
			// Stop feeding new books. wg.Wait() below drains the
			// already-launched goroutines; the post-loop bulk
			// MarkRemainingSkipped (in runOnePending) covers every
			// child row still in 'pending' once those workers exit.
			break
		}
		select {
		case sem <- struct{}{}:
		case <-s.stopCh:
			// Same as the cancel branch above: stop feeding, let
			// in-flight workers drain, and the bulk-skipped sweep
			// in runOnePending handles the audit cleanup with a
			// non-cancelled context.
			wg.Wait()
			return isCancelled()
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					s.logger.Error("enrichment job service: per-book panic recovered",
						"jobID", jobID,
						"bookID", id,
						"panic", r,
						"stack", string(debug.Stack()))
					// Use Background for the audit write — the
					// worker ctx may have been cancelled by Stop,
					// but the panic record MUST land so operators
					// see "what failed" rather than a permanently
					// pending row.
					auditCtx, auditCancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer auditCancel()
					_ = s.repo.MarkBookProcessed(auditCtx, jobID, id,
						models.EnrichmentJobBookStatusFailed,
						fmt.Sprintf("panic: %v", r))
				}
			}()
			s.processOne(ctx, jobID, id)
		}(bookID)
	}
	wg.Wait()
	return isCancelled()
}

// processOne runs a single per-book enrichment call and records the
// outcome. The provider call uses the worker `ctx` so cancellation
// short-circuits long fetches; the audit-write uses a Background-derived
// ctx so the row outcome lands even when Stop has cancelled the worker
// mid-call (without this guard, a graceful shutdown would leave the
// per-book audit row stuck at `pending`).
func (s *EnrichmentJobService) processOne(ctx context.Context, jobID, bookID int64) {
	_, enrichErr := s.enrichmentSvc.EnrichAndApplyBook(ctx, bookID)
	auditCtx, auditCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer auditCancel()
	if enrichErr != nil {
		_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
			models.EnrichmentJobBookStatusFailed,
			enrichErr.Error())
		return
	}
	_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
		models.EnrichmentJobBookStatusSucceeded, "")
}

// enrichmentBookEnricherAdapter bridges *EnrichmentService (which returns
// *metadata.EnrichmentResult) to the enrichmentBookEnricher interface
// (which returns `any` to keep the metadata package out of the contract).
type enrichmentBookEnricherAdapter struct {
	svc *EnrichmentService
}

// EnrichAndApplyBook delegates to the underlying service's combined
// fetch+apply path. Both halves of the contract land in one call so
// the bulk job's per-book row reflects "did this book actually get
// updated" rather than "did the fetch succeed but the user still has
// to click Apply per book". Apply-step failure surfaces as the call
// error so the audit row records `failed` with the apply error
// message — distinct from a fetch failure on the same row.
func (a *enrichmentBookEnricherAdapter) EnrichAndApplyBook(ctx context.Context, bookID int64) (any, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("enrichment job service: enrichment service unset")
	}
	result, _, err := a.svc.EnrichBookAndApply(ctx, bookID)
	return result, err
}

// enrichmentBookFilterRepoAdapter bridges *db.BookRepository to the
// enrichmentBookFilterRepo interface, plumbing the EnrichmentFilter
// through to a SQL query.
type enrichmentBookFilterRepoAdapter struct {
	repo *db.BookRepository
}

// ResolveEnrichmentFilter executes the SQL filter against the books table
// and returns the matched id list.
func (a *enrichmentBookFilterRepoAdapter) ResolveEnrichmentFilter(ctx context.Context, filter models.EnrichmentFilter) ([]int64, error) {
	if a == nil || a.repo == nil {
		return nil, errors.New("enrichment job service: book repo unset")
	}
	return a.repo.ListBookIDsForEnrichmentFilter(ctx, filter)
}

// GetByID delegates to the underlying repo.
func (a *enrichmentBookFilterRepoAdapter) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	if a == nil || a.repo == nil {
		return nil, errors.New("enrichment job service: book repo unset")
	}
	return a.repo.GetByID(ctx, id)
}
