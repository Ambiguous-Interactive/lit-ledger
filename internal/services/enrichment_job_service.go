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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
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
//
// policy is the resolved BulkApplyPolicy the worker reads ONCE per job
// and threads through every per-book call so an operator editing the
// underlying setting mid-run cannot mid-job change the floor / strategy.
//
// BulkApplyPolicy is read once via the resolvedPolicy method below.
type enrichmentBookEnricher interface {
	EnrichAndApplyBook(ctx context.Context, bookID int64, policy BulkApplyPolicy) (any, error)
	// ResolveBulkApplyPolicy returns the per-process default policy
	// (settings + package defaults) at the time of call. Cached by the
	// worker at job start so per-book calls reuse the same value.
	ResolveBulkApplyPolicy(ctx context.Context) BulkApplyPolicy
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
	GetActiveJobForLibraries(ctx context.Context, libraryIDs []int64) (*models.EnrichmentJob, error)
	GetJob(ctx context.Context, jobID int64) (*models.EnrichmentJob, error)
	ListJobs(ctx context.Context, limit, offset int) ([]models.EnrichmentJob, int, error)
	ListJobsByLibraryIDs(ctx context.Context, libraryIDs []int64, limit, offset int) ([]models.EnrichmentJob, int, error)
	ListJobBooks(ctx context.Context, jobID int64, limit, offset int) ([]models.EnrichmentJobBook, int, error)
	ListPendingBookIDs(ctx context.Context, jobID int64) ([]int64, error)
	CancelJob(ctx context.Context, jobID int64) error
	RepairOrphans(ctx context.Context) (int, error)
}

// enrichmentBookFilterRepo is the subset of *db.BookRepository the service
// uses to resolve filters into book-id lists. The libraryID argument scopes
// resolution to a single library so a bulk job cannot reach books the caller
// is not authorized to mutate.
type enrichmentBookFilterRepo interface {
	ResolveEnrichmentFilter(ctx context.Context, filter models.EnrichmentFilter, libraryID int64) ([]int64, error)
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

	// bus is optional; when non-nil, the service emits jobs-topic events
	// on enqueue, per-book completion, and terminal transitions so the
	// universal /api/events stream and the activity panel can render
	// progress without polling. Every publish is `s.bus != nil` guarded
	// so tests with a nil bus do not panic.
	bus *eventbus.Bus

	mu        sync.Mutex
	started   bool
	stopped   bool
	notify    chan struct{}
	stopCh    chan struct{}
	doneCh    chan struct{}
	rootCtx   context.Context
	cancelCtx context.CancelFunc
}

// setBus implements busSetter so [WithBus] can attach an eventbus.Bus
// after construction.
func (s *EnrichmentJobService) setBus(bus *eventbus.Bus) { s.bus = bus }

// EnrichmentJobConfig tunes the service. Zero-valued fields fall back to
// package defaults; tests use this to compress the cancellation check loop
// to sub-second granularity.
type EnrichmentJobConfig struct {
	WorkerLimit               int
	PollInterval              time.Duration
	CancellationCheckInterval time.Duration
}

// NewEnrichmentJobService constructs a service with default tuning.
// Optional Options (e.g. [WithBus]) attach observability collaborators.
func NewEnrichmentJobService(
	repo *db.EnrichmentJobsRepository,
	enrichmentSvc *EnrichmentService,
	booksRepo *db.BookRepository,
	logger *slog.Logger,
	opts ...Option,
) *EnrichmentJobService {
	svc := newEnrichmentJobServiceInternal(
		repo,
		&enrichmentBookEnricherAdapter{svc: enrichmentSvc},
		&enrichmentBookFilterRepoAdapter{repo: booksRepo},
		logger,
		EnrichmentJobConfig{},
	)
	applyOptions(svc, opts)
	return svc
}

// NewEnrichmentJobServiceWithConfig is the test-friendly constructor that
// lets callers override the default tuning knobs.
func NewEnrichmentJobServiceWithConfig(
	repo *db.EnrichmentJobsRepository,
	enrichmentSvc *EnrichmentService,
	booksRepo *db.BookRepository,
	logger *slog.Logger,
	cfg EnrichmentJobConfig,
	opts ...Option,
) *EnrichmentJobService {
	svc := newEnrichmentJobServiceInternal(
		repo,
		&enrichmentBookEnricherAdapter{svc: enrichmentSvc},
		&enrichmentBookFilterRepoAdapter{repo: booksRepo},
		logger,
		cfg,
	)
	applyOptions(svc, opts)
	return svc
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
		logger = discardLogger()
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
	// The worker root propagates any observability values carried on ctx
	// (e.g. OTel baggage) but is cancelled only by Stop(): a detached copy of
	// ctx stays immune to SIGTERM-driven cancellation of the lifecycle ctx.
	s.rootCtx, s.cancelCtx = context.WithCancel(detachedWorkerContext(ctx))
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

// EnqueueRequest bundles the operator-supplied values for a new bulk
// enrichment job. ConfidenceFloor / MergeStrategy are optional per-job
// overrides; when nil the worker uses the process-wide settings (and
// ultimately the package defaults). API callers validate the values
// before populating the request.
type EnqueueRequest struct {
	Filter models.EnrichmentFilter
	// LibraryID is the library the job is scoped to. The API handler resolves
	// and authorizes this target (defaulting to the shared default library when
	// omitted) before calling; a zero value here defaults to the default
	// library so direct callers and tests keep working. Filter resolution and
	// the persisted job row are both constrained to it.
	LibraryID       int64
	ConfidenceFloor *float64
	MergeStrategy   *string
}

// Enqueue is the public entrypoint for submitting a new bulk enrichment
// job. The single-active-job guard is THE FIRST step after request
// validation — see the file-level docstring for the contract.
//
// Filter resolution happens here (not in the worker) so a book added
// AFTER enqueue cannot be surprise-included. Per-job overrides for the
// bulk apply policy live on req.ConfidenceFloor / req.MergeStrategy
// and are persisted verbatim onto the enrichment_jobs row; the worker
// resolves the effective policy at job start.
//
// Returns the new job's id, the RESOLVED bulk-apply policy that the
// worker will use (per-process settings + per-job overrides folded in),
// and any error. The handler echoes the resolved policy on the 202
// response so the UI shows the effective values without a follow-up
// GetJob — this is why the resolution lives here rather than only in
// the worker. The same resolution rule the worker applies in
// `runOnePending` is mirrored at the bottom of this method so the two
// paths cannot drift.
func (s *EnrichmentJobService) Enqueue(ctx context.Context, req EnqueueRequest) (int64, BulkApplyPolicy, error) {
	resolved := s.enrichmentSvc.ResolveBulkApplyPolicy(ctx)
	applyEnqueueOverrides(&resolved, req)

	filter := req.Filter
	if err := s.validateFilter(&filter); err != nil {
		return 0, resolved, err
	}
	// Resolve the target library. This is a PURE computation (no I/O), so it
	// does not violate the single-active-job contract that GetActiveJob be the
	// first repository call after filter validation.
	libraryID := req.LibraryID
	if libraryID == 0 {
		libraryID = models.DefaultLibraryID
	}
	// Single-active-job guard. MUST be the first repository call after filter
	// validation — locked in by enrichment_job_single_active_contract_test.go.
	active, err := s.repo.GetActiveJob(ctx)
	if err != nil {
		return 0, resolved, fmt.Errorf("enrichment job service: check active job: %w", err)
	}
	if active != nil {
		return active.ID, resolved, ErrJobInProgress
	}

	bookIDs, err := s.resolveFilter(ctx, filter, libraryID)
	if err != nil {
		return 0, resolved, err
	}
	if len(bookIDs) == 0 {
		return 0, resolved, &ValidationError{
			Field:   "filter",
			Message: "matches no books",
		}
	}

	job := &models.EnrichmentJob{
		LibraryID:       libraryID,
		Status:          models.EnrichmentJobStatusQueued,
		Filter:          filter,
		CreatedAt:       models.Now(),
		ConfidenceFloor: req.ConfidenceFloor,
		MergeStrategy:   req.MergeStrategy,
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
				return active.ID, resolved, ErrJobInProgress
			}
			// Fall through to the wrapped error if the re-read
			// failed; surfacing the duplicate as a generic create
			// failure is preferable to silently dropping it.
		}
		return 0, resolved, fmt.Errorf("enrichment job service: create job: %w", err)
	}
	s.publishCreated(ctx, job, len(bookIDs))
	s.signal()
	return job.ID, resolved, nil
}

// applyEnqueueOverrides folds the optional per-job overrides on req
// into the already-resolved process-wide policy. This is the SAME
// rule applied by runOnePending so the resolved policy returned by
// Enqueue cannot drift from the policy the worker actually uses. The
// validator at the API layer rejects out-of-range / unknown values
// before this is reached, so the bounds checks here are defensive
// (mirror the worker so a bad row left over from a pre-validator
// version cannot silently flip a policy floor).
func applyEnqueueOverrides(policy *BulkApplyPolicy, req EnqueueRequest) {
	if req.ConfidenceFloor != nil && *req.ConfidenceFloor >= 0.0 && *req.ConfidenceFloor <= 1.0 {
		policy.Floor = *req.ConfidenceFloor
	}
	if req.MergeStrategy != nil {
		switch *req.MergeStrategy {
		case MergeStrategyBlankWins, MergeStrategyConfidentOverwrite:
			policy.Strategy = *req.MergeStrategy
		}
	}
}

// enrichmentSubResource is the [eventbus.Resource.Type] value used by the
// enrichment job service so the activity aggregator can disambiguate
// progress streams when multiple long-running jobs share TopicJobs.
const enrichmentSubResource = "enrichment_job"

// enrichmentInvalidate is the canonical TanStack Query key set the
// frontend (web/src/pages/EnrichmentJobs.tsx) re-fetches whenever a job
// state transition lands.
func enrichmentInvalidate(jobID int64) [][]string {
	idStr := strconv.FormatInt(jobID, 10)
	return [][]string{
		{"jobs", "active"},
		{"jobs", idStr},
		{"enrichment-jobs", "active"},
		{"enrichment-jobs", "list"},
		{"enrichment-jobs", "detail", idStr},
	}
}

// enrichmentTerminalInvalidate returns the cache-key superset published on
// a terminal job status frame (completed / failed / cancelled). Beyond
// the per-job keys returned by enrichmentInvalidate, it forces a global
// `["books"]` refetch so the Library grid re-renders the rows whose
// metadata the worker just rewrote — the per-row TopicBooks updated
// frames the worker emits during the run can be shed under bulk
// backpressure (per-subscriber bus channels are bounded), so the
// terminal frame doubles as the catch-up signal. Also includes
// `["enrichment-jobs", "active"]` so the active-job query short-circuits
// to null without waiting for its 2 s poll. Enforced by
// `internal/services/enrichment_job_terminal_invalidate_contract_test.go`
// per CLAUDE.md rule 26.
func enrichmentTerminalInvalidate(jobID int64) [][]string {
	keys := enrichmentInvalidate(jobID)
	keys = append(keys,
		[]string{"books"},
		[]string{"enrichment-jobs", "active"},
	)
	return keys
}

// publishCreated emits a TopicJobs ActionCreated event for a newly
// enqueued enrichment job. Guarded by `s.bus != nil`.
func (s *EnrichmentJobService) publishCreated(ctx context.Context, job *models.EnrichmentJob, totalBooks int) {
	if s == nil || s.bus == nil || job == nil {
		return
	}
	payload, err := json.Marshal(struct {
		JobID      int64  `json:"jobId"`
		Status     string `json:"status"`
		TotalBooks int    `json:"totalBooks"`
	}{job.ID, string(job.Status), totalBooks})
	if err != nil {
		s.logger.Warn("enrichment job service: marshal created bus payload",
			"jobID", job.ID, "error", err)
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionCreated,
		eventbus.WithResource(enrichmentSubResource, strconv.FormatInt(job.ID, 10)),
		eventbus.WithInvalidate(enrichmentInvalidate(job.ID)...),
		eventbus.WithPayload(json.RawMessage(payload)),
	)
	s.bus.Publish(ctx, evt)
}

// publishProgress emits a TopicJobs ActionProgress event after a per-book
// outcome lands.
func (s *EnrichmentJobService) publishProgress(jobID, bookID int64, succeeded, failed, processed, total int) {
	if s == nil || s.bus == nil {
		return
	}
	payload, err := json.Marshal(struct {
		JobID     int64 `json:"jobId"`
		BookID    int64 `json:"bookId"`
		Succeeded int   `json:"succeeded"`
		Failed    int   `json:"failed"`
		Processed int   `json:"processed"`
		Total     int   `json:"total"`
	}{jobID, bookID, succeeded, failed, processed, total})
	if err != nil {
		s.logger.Warn("enrichment job service: marshal progress bus payload",
			"jobID", jobID, "bookID", bookID, "error", err)
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
		eventbus.WithResource(enrichmentSubResource, strconv.FormatInt(jobID, 10)),
		eventbus.WithInvalidate(enrichmentInvalidate(jobID)...),
		eventbus.WithPayload(json.RawMessage(payload)),
	)
	s.bus.Publish(context.Background(), evt)
}

// publishStatus emits a TopicJobs ActionStatus event on a job status
// transition. When status is a terminal value (completed / failed /
// cancelled) the event carries the superset cache-key list returned by
// enrichmentTerminalInvalidate — including `["books"]` so the Library
// grid catches up after bulk apply runs whose per-row TopicBooks frames
// were shed under backpressure. Non-terminal transitions (queued,
// running) keep the per-job key set so the Library never re-fetches
// while a job is still mid-flight.
func (s *EnrichmentJobService) publishStatus(jobID int64, status string) {
	if s == nil || s.bus == nil {
		return
	}
	payload, err := json.Marshal(struct {
		JobID  int64  `json:"jobId"`
		Status string `json:"status"`
	}{jobID, status})
	if err != nil {
		s.logger.Warn("enrichment job service: marshal status bus payload",
			"jobID", jobID, "error", err)
		return
	}
	invalidate := enrichmentInvalidate(jobID)
	if models.EnrichmentJobStatus(status).IsTerminal() {
		invalidate = enrichmentTerminalInvalidate(jobID)
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionStatus,
		eventbus.WithResource(enrichmentSubResource, strconv.FormatInt(jobID, 10)),
		eventbus.WithInvalidate(invalidate...),
		eventbus.WithPayload(json.RawMessage(payload)),
	)
	s.bus.Publish(context.Background(), evt)
}

// Cancel transitions the given job to 'cancelled'. The worker observes the
// cancellation between books (typically within one book's enrichment time).
//
// Cancel emits a TopicJobs ActionStatus("cancelled") frame as soon as the
// repo flips the row so subscribers see the transition without waiting
// for the worker to finish draining; the worker emits a second status
// frame on its own terminal write — duplicate frames are a tolerated
// idempotency cost given the desired UI responsiveness.
func (s *EnrichmentJobService) Cancel(ctx context.Context, jobID int64) error {
	if err := s.repo.CancelJob(ctx, jobID); err != nil {
		return fmt.Errorf("enrichment job service: cancel job %d: %w", jobID, err)
	}
	s.publishStatus(jobID, string(models.EnrichmentJobStatusCancelled))
	return nil
}

// Preview resolves a filter to a count without enqueuing a job, scoped to
// libraryID (the caller's authorized target, defaulting to the shared default
// library when zero). Used by the filter dialog's live "Will enrich N books"
// counter.
func (s *EnrichmentJobService) Preview(ctx context.Context, filter models.EnrichmentFilter, libraryID int64) (int, error) {
	if err := s.validateFilter(&filter); err != nil {
		return 0, err
	}
	if libraryID == 0 {
		libraryID = models.DefaultLibraryID
	}
	bookIDs, err := s.resolveFilter(ctx, filter, libraryID)
	if err != nil {
		return 0, err
	}
	return len(bookIDs), nil
}

// GetActiveJob returns the currently-active job (queued or running), or nil
// when none exists. Exposed on the service so the API layer doesn't need
// direct repo access. This is the UNSCOPED read used for the instance-admin
// view; library admins use GetActiveJobForLibraries.
func (s *EnrichmentJobService) GetActiveJob(ctx context.Context) (*models.EnrichmentJob, error) {
	return s.repo.GetActiveJob(ctx)
}

// GetActiveJobForLibraries returns the active job only when it belongs to one
// of the supplied libraries, else nil. Used by the API GetActive handler for a
// non-instance-admin library_admin so an active job in another library is
// hidden (nil, indistinguishable from "no active job").
func (s *EnrichmentJobService) GetActiveJobForLibraries(ctx context.Context, libraryIDs []int64) (*models.EnrichmentJob, error) {
	return s.repo.GetActiveJobForLibraries(ctx, libraryIDs)
}

// GetJob returns the job with the given id.
func (s *EnrichmentJobService) GetJob(ctx context.Context, jobID int64) (*models.EnrichmentJob, error) {
	return s.repo.GetJob(ctx, jobID)
}

// ListJobs returns a page of jobs and the total count. This is the UNSCOPED
// read used for the instance-admin view; library admins use
// ListJobsByLibraryIDs.
func (s *EnrichmentJobService) ListJobs(ctx context.Context, limit, offset int) ([]models.EnrichmentJob, int, error) {
	return s.repo.ListJobs(ctx, limit, offset)
}

// ListJobsByLibraryIDs returns a page of jobs in the supplied libraries and the
// total for that filtered set. Used by the API List handler for a
// non-instance-admin library_admin so jobs in other libraries never surface.
func (s *EnrichmentJobService) ListJobsByLibraryIDs(ctx context.Context, libraryIDs []int64, limit, offset int) ([]models.EnrichmentJob, int, error) {
	return s.repo.ListJobsByLibraryIDs(ctx, libraryIDs, limit, offset)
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

// resolveFilter returns the deduplicated, sorted set of existing book ids
// matched by filter, scoped to libraryID. Explicit BookIDs still flow through
// the repository so large caller-provided sets use the same batched SQL path as
// other filters (and are intersected with the library, dropping ids the caller
// is not authorized to mutate).
func (s *EnrichmentJobService) resolveFilter(ctx context.Context, filter models.EnrichmentFilter, libraryID int64) ([]int64, error) {
	return s.booksRepo.ResolveEnrichmentFilter(ctx, filter, libraryID)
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

	// Wrap ctx with the activity ref as soon as job.ID is known so
	// every ctx-aware downstream call inside this function — most
	// importantly MarkRunning, ResolveBulkApplyPolicy, ListPendingBookIDs
	// — emits log/span frames tagged with `lit_ledger.activity.{kind,id}`
	// just like the per-book frames runJob emits later. Without this the
	// very first "job is now running" frames (the MarkRunning UPDATE,
	// the policy resolve, and the pending-list query) would be untagged
	// and the Activity drill-down would miss the leading edge of the
	// timeline. publishStatus uses an internal Background ctx, so it is
	// untagged regardless — that is intentional (the bus event already
	// carries the (resourceType, resourceID) tuple needed to correlate
	// to the activity).
	ctx = WithActivity(ctx, enrichmentSubResource, strconv.FormatInt(job.ID, 10))

	if job.Status == models.EnrichmentJobStatusQueued {
		if err := s.repo.MarkRunning(ctx, job.ID); err != nil {
			return fmt.Errorf("mark running: %w", err)
		}
		s.publishStatus(job.ID, string(models.EnrichmentJobStatusRunning))
	}

	// Resolve the bulk-apply policy ONCE per job (per the contract on
	// enrichmentBookEnricher.ResolveBulkApplyPolicy). The per-job row
	// columns override the per-process settings; an unparseable column
	// or out-of-range value falls through to the resolved defaults so
	// a pre-migration row never poisons a long-running job. Folding
	// the override through [applyEnqueueOverrides] keeps the rule
	// byte-identical with the resolution Enqueue echoes back to the
	// caller.
	policy := s.enrichmentSvc.ResolveBulkApplyPolicy(ctx)
	applyEnqueueOverrides(&policy, EnqueueRequest{
		ConfidenceFloor: job.ConfidenceFloor,
		MergeStrategy:   job.MergeStrategy,
	})

	pending, err := s.repo.ListPendingBookIDs(ctx, job.ID)
	if err != nil {
		return fmt.Errorf("list pending: %w", err)
	}

	cancelled := s.runJob(ctx, job.ID, pending, policy)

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
	if cancelled {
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
	s.publishStatus(job.ID, string(final))
	return nil
}

// runJob fans out per-book enrichment with bounded concurrency. Returns
// true when the job was cancelled mid-flight. The caller (runOnePending)
// is responsible for the post-loop bulk MarkRemainingSkipped sweep —
// this function only feeds books to workers and waits for them to
// finish. policy is the resolved BulkApplyPolicy for this job (read
// once by runOnePending) and threaded through every per-book call.
//
// ctx is wrapped via [WithActivity] BEFORE the per-book worker fan-out
// so every log/span emission inside processOne (and downstream
// EnrichAndApplyBook → ApplyMergedToBook) is automatically tagged with
// the canonical `lit_ledger.activity.{kind,id}` attributes. This is
// what powers the Activity drill-down filter
// (`/api/otel/{logs,spans,events}?activityKind=enrichment_job&activityId=<jobID>`).
func (s *EnrichmentJobService) runJob(ctx context.Context, jobID int64, bookIDs []int64, policy BulkApplyPolicy) bool {
	ctx = WithActivity(ctx, enrichmentSubResource, strconv.FormatInt(jobID, 10))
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
			return true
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
			s.processOne(ctx, jobID, id, policy)
		}(bookID)
	}
	wg.Wait()
	return isCancelled() || ctx.Err() != nil
}

// processOne runs a single per-book enrichment call and records the
// outcome. The provider call uses the worker `ctx` so cancellation
// short-circuits long fetches; the audit-write uses a Background-derived
// ctx so the row outcome lands even when Stop has cancelled the worker
// mid-call (without this guard, a graceful shutdown would leave the
// per-book audit row stuck at `pending`).
//
// policy carries the per-job bulk-apply knobs. When the inner
// enricher returns ErrBelowConfidenceFloor, the audit row is recorded
// as Skipped with a reason prefixed by LowConfidenceSkipReasonPrefix
// so operators can filter the per-book table by confidence skips.
// An unverified ISBN lookup is also skipped for manual review.
//
// After the audit row lands, processOne reads the parent job's running
// counters from the repo and emits a TopicJobs ActionProgress event
// (when a bus is wired) so subscribers can render live progress without
// polling. The progress read happens AFTER MarkBookProcessed so the
// counters reflect this call's outcome.
func (s *EnrichmentJobService) processOne(ctx context.Context, jobID, bookID int64, policy BulkApplyPolicy) {
	_, enrichErr := s.enrichmentSvc.EnrichAndApplyBook(ctx, bookID, policy)
	auditCtx, auditCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer auditCancel()
	switch {
	case errors.Is(enrichErr, ErrUnverifiedISBN):
		_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
			models.EnrichmentJobBookStatusSkipped, ErrUnverifiedISBN.Error())
	case errors.Is(enrichErr, ErrBelowConfidenceFloor):
		// Below-floor is intentional, not an error: record Skipped with
		// a structured reason so the per-book audit table tells
		// operators "the worker reached this book and chose not to
		// apply" — distinct from "the worker crashed" or "the provider
		// 500'd".
		reason := fmt.Sprintf("%s floor %.2f", LowConfidenceSkipReasonPrefix, policy.Floor)
		_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
			models.EnrichmentJobBookStatusSkipped, reason)
	case enrichErr != nil:
		_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
			models.EnrichmentJobBookStatusFailed,
			enrichErr.Error())
	default:
		_ = s.repo.MarkBookProcessed(auditCtx, jobID, bookID,
			models.EnrichmentJobBookStatusSucceeded, "")
	}

	// Best-effort progress publish. The audit context is timeout-bounded
	// and the GetJob read is cheap enough to share it.
	if s.bus != nil {
		if jr, gerr := s.repo.GetJob(auditCtx, jobID); gerr == nil && jr != nil {
			s.publishProgress(jobID, bookID,
				jr.SucceededBooks, jr.FailedBooks,
				jr.ProcessedBooks, jr.TotalBooks)
		}
	}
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
func (a *enrichmentBookEnricherAdapter) EnrichAndApplyBook(ctx context.Context, bookID int64, policy BulkApplyPolicy) (any, error) {
	if a == nil || a.svc == nil {
		return nil, errors.New("enrichment job service: enrichment service unset")
	}
	result, _, err := a.svc.EnrichBookAndApply(ctx, bookID, policy)
	return result, err
}

// ResolveBulkApplyPolicy delegates to the underlying service's
// BulkApplyPolicy reader. Returns the package defaults when the
// adapter or service is nil so the worker always sees a usable
// policy at job start.
func (a *enrichmentBookEnricherAdapter) ResolveBulkApplyPolicy(ctx context.Context) BulkApplyPolicy {
	if a == nil || a.svc == nil {
		return BulkApplyPolicy{
			Floor:    metadata.DefaultBulkConfidenceFloor,
			Strategy: MergeStrategyBlankWins,
		}
	}
	return a.svc.BulkApplyPolicy(ctx)
}

// enrichmentBookFilterRepoAdapter bridges *db.BookRepository to the
// enrichmentBookFilterRepo interface, plumbing the EnrichmentFilter
// through to a SQL query.
type enrichmentBookFilterRepoAdapter struct {
	repo *db.BookRepository
}

// ResolveEnrichmentFilter executes the SQL filter against the books table,
// scoped to libraryID, and returns the matched id list.
func (a *enrichmentBookFilterRepoAdapter) ResolveEnrichmentFilter(ctx context.Context, filter models.EnrichmentFilter, libraryID int64) ([]int64, error) {
	if a == nil || a.repo == nil {
		return nil, errors.New("enrichment job service: book repo unset")
	}
	return a.repo.ListBookIDsForEnrichmentFilter(ctx, filter, libraryID)
}
