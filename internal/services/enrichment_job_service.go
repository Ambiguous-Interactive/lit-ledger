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
//  2. Restart-safe. The worker waits for RepairOrphans to succeed before
//     polling for jobs. This keeps a fresh process from claiming work
//     that may already have been applied by the previous process.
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
	"sync/atomic"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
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

const enrichmentAuditTimeout = 5 * time.Second

const enrichmentStartupRepairTimeout = 5 * time.Second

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
	MarkJobAuditIncomplete(ctx context.Context, jobID int64, cancelled bool, reason string) (models.EnrichmentJobStatus, error)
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
	leases        *jobLeaseGuard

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

// setJobLeases implements leaseSetter so [WithJobLeases] can make the
// worker's side effects exclusive across processes. A running enrichment
// job has no fixed ceiling — it is a per-book loop over provider calls —
// so the lease is renewed on the same cadence the worker checks for
// cancellation, and a lost lease stops the run exactly like a cancel.
func (s *EnrichmentJobService) setJobLeases(leases *db.JobLeaseRepository) {
	s.leases = newJobLeaseGuard(leases, s.logger)
}

// enrichmentLeaseTTL is the lease lifetime for the worker's exclusive run.
// It only has to outlast a couple of missed renewals: the job loop renews
// on every cancellation check, so a dead holder's lease is stolen after
// roughly three check intervals instead of blocking the queue for hours.
func (s *EnrichmentJobService) enrichmentLeaseTTL() time.Duration {
	return 3 * s.cancelCheck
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

// Start attempts boot-time orphan repair and launches the worker. If the
// initial attempt fails, Start returns the error and the worker retries
// repair before taking any jobs. Calling Start twice is a no-op.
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

	repairCtx, cancelRepair := context.WithCancel(ctx)
	defer cancelRepair()
	stopCancelRepair := context.AfterFunc(s.rootCtx, cancelRepair)
	defer stopCancelRepair()
	err := s.repairOrphans(repairCtx)
	go s.workerLoop(err != nil)
	// Kick the worker so any queued-at-boot jobs are picked up immediately
	// rather than waiting for the first poll tick.
	s.signal()
	return err
}

func (s *EnrichmentJobService) repairOrphans(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, enrichmentStartupRepairTimeout)
	defer cancel()
	repaired, err := s.repo.RepairOrphans(ctx)
	if err != nil {
		return fmt.Errorf("enrichment job service: repair orphans: %w", err)
	}
	if repaired > 0 {
		s.logger.Info("enrichment job service: repaired orphan jobs", "count", repaired)
	}
	return nil
}

// Stop signals the worker to exit once. Each caller waits for it to finish
// or for ctx to expire. Stop is safe to call before Start.
func (s *EnrichmentJobService) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return nil
	}
	var cancel context.CancelFunc
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
		cancel = s.cancelCtx
	}
	doneCh := s.doneCh
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	select {
	case <-doneCh:
		return nil
	default:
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
func (s *EnrichmentJobService) workerLoop(repairPending bool) {
	defer close(s.doneCh)
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("enrichment job service: worker loop panic recovered",
				"panic", r,
				"stack", string(debug.Stack()))
		}
	}()
	for repairPending {
		select {
		case <-s.stopCh:
			return
		case <-time.After(s.pollInterval):
		}
		if s.rootCtx.Err() != nil {
			return
		}
		// Startup repair is a side-effect sweep like any other: lease it so
		// the old and the new container cannot both repair the same
		// orphaned job rows during a deploy overlap. The repair's length is
		// not bounded by a known ceiling, so the lease renews for the whole
		// pass instead of pinning the repair to the poll-sized TTL.
		repaired, err := s.leases.runExclusiveRenewing(s.rootCtx, jobLeaseEnrichmentWorker, s.enrichmentLeaseTTL(), s.repairOrphans)
		if err != nil {
			if s.rootCtx.Err() == nil {
				s.logger.Warn("enrichment job service: startup repair failed, will retry", "error", err)
			}
			continue
		}
		if !repaired {
			// Another process holds the worker lease — it may be mid-job or
			// mid-repair. Startup repair stays an obligation of THIS
			// process: retry after the poll interval rather than entering
			// the normal loop without repair evidence, because a peer that
			// exits later can leave a running row only the repaired view
			// may resume.
			continue
		}
		s.logger.Info("enrichment job service: startup repair recovered")
		if s.bus != nil {
			// A failed attempt may have committed, so clients need to
			// refresh even when the successful retry repairs zero jobs.
			s.bus.Publish(s.rootCtx, eventbus.MustNewEvent(
				eventbus.TopicJobs,
				eventbus.ActionUpdated,
				eventbus.WithInvalidate([]string{"enrichment-jobs"}, []string{"activity"}),
			))
		}
		break
	}
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.notify:
		case <-ticker.C:
		}
		if s.rootCtx.Err() != nil {
			return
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

	// One exclusive lease per run: during a deploy overlap only the holder
	// processes jobs, and a lost lease (acquire fails or renewal is refused
	// later) hands the run to the successor without touching the shared job
	// state. Leaseless wiring keeps the old behavior: an empty session
	// always renews and releases as a no-op.
	lease := s.leases.acquireJobLease(ctx, jobLeaseEnrichmentWorker, s.enrichmentLeaseTTL())
	if lease == nil {
		return nil
	}
	defer lease.release(ctx)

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

	cancelled, leaseLost, auditFailures := s.runJob(ctx, job.ID, pending, policy, lease)
	if leaseLost {
		// Another process owns the job now. Every shared write — skipped
		// rows and terminal status alike — would clobber the successor's
		// view of the job, so the former holder stops without writing
		// anything. Books still pending stay pending for the successor;
		// the job row stays running so the successor picks it up.
		s.logger.Warn("enrichment job service: job lease lost mid-run; leaving the job to the new holder",
			"jobID", job.ID, "auditFailures", auditFailures)
		return nil
	}
	if auditFailures > 0 {
		reason := fmt.Sprintf("Unconfirmed book audit outcomes: %d. Check books with unknown outcomes for applied metadata before retrying.", auditFailures)
		return s.finishIncompleteAudit(ctx, job.ID, cancelled, reason)
	}

	auditCtx, auditCancel := context.WithTimeout(context.WithoutCancel(ctx), enrichmentAuditTimeout)
	defer auditCancel()

	final := models.EnrichmentJobStatusCompleted
	if cancelled {
		final = models.EnrichmentJobStatusCancelled
		// Keep the job eligible for restart repair until its pending rows
		// are swept or the incomplete audit is recorded.
		status, sweepErr := s.skipRemainingOnCancellation(auditCtx, job.ID)
		if sweepErr != nil {
			if status.IsTerminal() {
				s.publishStatus(job.ID, string(status))
			}
			return sweepErr
		}
	}
	// Leave time for readback if the write times out without returning its outcome.
	deadline, _ := auditCtx.Deadline()
	writeCtx, cancelWrite := context.WithDeadline(auditCtx, deadline.Add(-time.Second))
	// The completion write is fenced by lease ownership: a renewal failure
	// here means another process owns the job and must record the outcome.
	if !lease.renew(writeCtx) {
		cancelWrite()
		s.logger.Warn("enrichment job service: job lease lost before completion write; leaving the job to the new holder",
			"jobID", job.ID)
		return nil
	}
	writeErr := s.repo.MarkJobCompleted(writeCtx, job.ID, final, nil)
	cancelWrite()
	if writeErr != nil {
		// The write may have committed, or API cancellation may have won the race.
		current, readErr := s.repo.GetJob(auditCtx, job.ID)
		if readErr != nil || current == nil ||
			(current.Status != final && current.Status != models.EnrichmentJobStatusCancelled) {
			return fmt.Errorf("mark job completed: %w", errors.Join(writeErr, readErr))
		}
		final = current.Status
	}
	defer s.publishStatus(job.ID, string(final))
	if !cancelled && final == models.EnrichmentJobStatusCancelled {
		// The API cancelled the job before the worker could sweep it.
		_, err := s.skipRemainingOnCancellation(auditCtx, job.ID)
		return err
	}
	return nil
}

// skipRemainingOnCancellation returns a terminal status if it recorded a failed sweep.
func (s *EnrichmentJobService) skipRemainingOnCancellation(auditCtx context.Context, jobID int64) (models.EnrichmentJobStatus, error) {
	// Reserve time within the finalization budget to report a failed sweep.
	deadline, _ := auditCtx.Deadline()
	sweepCtx, cancelSweep := context.WithTimeout(auditCtx, time.Until(deadline)/2)
	_, err := s.repo.MarkRemainingSkipped(sweepCtx, jobID)
	cancelSweep()
	if err == nil {
		return "", nil
	}
	const reason = "Could not confirm the skip of some books after cancellation. Check books with unknown outcomes before retrying."
	status, reportErr := s.recordIncompleteAudit(auditCtx, jobID, true, reason)
	if reportErr != nil {
		reportErr = fmt.Errorf("record incomplete audit: %w", reportErr)
	}
	return status, errors.Join(fmt.Errorf("mark remaining skipped: %w", err), reportErr)
}

// finishIncompleteAudit keeps the scheduler on finalization if the database
// is unavailable. Polling for a new job could pick up the same pending books
// and repeat catalog writes. Shutdown still gets one bounded write attempt.
func (s *EnrichmentJobService) finishIncompleteAudit(ctx context.Context, jobID int64, cancelled bool, reason string) error {
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), enrichmentAuditTimeout)
	status, err := s.recordIncompleteAudit(auditCtx, jobID, cancelled, reason)
	cancel()
	for err != nil {
		s.logger.ErrorContext(ctx, "enrichment job service: record incomplete audit", "jobID", jobID, "error", err)
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("record incomplete audit: %w", err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("record incomplete audit: %w", err)
		case <-time.After(s.pollInterval):
		}
		retryCtx, cancel := context.WithTimeout(ctx, enrichmentAuditTimeout)
		status, err = s.recordIncompleteAudit(retryCtx, jobID, cancelled, reason)
		cancel()
	}
	s.publishStatus(jobID, string(status))
	return nil
}

func (s *EnrichmentJobService) recordIncompleteAudit(ctx context.Context, jobID int64, cancelled bool, reason string) (models.EnrichmentJobStatus, error) {
	// Keep time for a readback even when the cancellation sweep used part of the budget.
	deadline, _ := ctx.Deadline()
	writeCtx, cancel := context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/5))
	status, err := s.repo.MarkJobAuditIncomplete(writeCtx, jobID, cancelled, reason)
	cancel()
	if err == nil || errors.Is(err, db.ErrNotFound) {
		return status, err
	}

	// A cancelled status alone may be the earlier API cancellation. Confirm
	// that this diagnostic reached disk before reporting it as recorded.
	current, readErr := s.repo.GetJob(ctx, jobID)
	if readErr == nil && current != nil && current.LastError != nil && *current.LastError == reason &&
		(current.Status == models.EnrichmentJobStatusFailed || current.Status == models.EnrichmentJobStatusCancelled) {
		return current.Status, nil
	}
	return "", errors.Join(err, readErr)
}

// runJob waits for per-book work and reports cancellation and unconfirmed audit writes.
//
// ctx is wrapped via [WithActivity] BEFORE the per-book worker fan-out
// so every log/span emission inside processOne (and downstream
// EnrichAndApplyBook → ApplyMergedToBook) is automatically tagged with
// the canonical `lit_ledger.activity.{kind,id}` attributes. This is
// what powers the Activity drill-down filter
// (`/api/otel/{logs,spans,events}?activityKind=enrichment_job&activityId=<jobID>`).
// runJob dispatches the job's pending books to a bounded worker pool. The
// lease session is renewed on the cancellation-check cadence so a live run
// keeps its exclusive lease no matter how long the job runs.
//
// The leaseLost return value is distinct from cancellation on purpose: a
// lost lease stops dispatch and cancels the admitted books' apply context
// (no book may apply metadata once this process stopped owning the job),
// but the caller must leave the shared job row untouched for the successor
// instead of treating the loss as an API cancellation. Only a real API
// cancellation returns cancelled=true.
func (s *EnrichmentJobService) runJob(ctx context.Context, jobID int64, bookIDs []int64, policy BulkApplyPolicy, lease *jobLeaseSession) (cancelled, leaseLost bool, auditFailures int64) {
	sem := make(chan struct{}, s.workerLimit)
	var wg sync.WaitGroup
	var auditFailureCount atomic.Int64
	var cancelObserved atomic.Bool
	var leaseLostObserved atomic.Bool
	stopping := func() bool {
		select {
		case <-s.stopCh:
			return true
		default:
			return cancelObserved.Load() || leaseLostObserved.Load() || ctx.Err() != nil
		}
	}

	// Admitted books run on their own context so a lost lease stops their
	// apply steps mid-flight: an API-cancelled job deliberately lets
	// admitted books finish and record their outcomes, while a lease loss
	// must not apply metadata the successor may also be applying.
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	checkTicker := time.NewTicker(s.cancelCheck)
	defer checkTicker.Stop()
	checkCtx, stopCheck := context.WithCancel(ctx)
	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		for {
			select {
			case <-checkCtx.Done():
				return
			case <-checkTicker.C:
				// Renew on every tick, including while an API-cancellation
				// drain is still finishing admitted books: the drain can
				// outlive the lease TTL, and this process must stay the
				// holder for as long as its applies can still commit.
				if !lease.renew(checkCtx) {
					// Losing the lease is not a cancellation: stop this
					// holder's dispatch and the admitted books' applies,
					// but leave the job row for the successor. Cancel the
					// work context BEFORE publishing the loss flag so any
					// apply that observes the flag also observes a
					// cancelled context — the recording skip in processOne
					// depends on seeing both.
					cancelWork()
					leaseLostObserved.Store(true)
					return
				}
				if cancelObserved.Load() {
					// API cancellation already observed: keep renewing
					// through the drain, but stop polling the job status.
					continue
				}
				current, err := s.repo.GetJob(checkCtx, jobID)
				if err != nil {
					continue
				}
				if current.Status == models.EnrichmentJobStatusCancelled {
					cancelObserved.Store(true)
				}
			}
		}
	}()

dispatch:
	for _, bookID := range bookIDs {
		if stopping() {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-s.stopCh:
			break dispatch
		}
		// Both the semaphore and stop channel can be ready at once.
		if stopping() {
			<-sem
			break
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					s.logger.ErrorContext(ctx, "enrichment job service: per-book panic recovered",
						"jobID", jobID,
						"bookID", id,
						"panic", r,
						"stack", string(debug.Stack()))
					// A panic after a lost lease must not record an outcome:
					// the successor re-selects the still-pending book, and a
					// stale failed row would hide it from that selection.
					if leaseLostObserved.Load() {
						return
					}
					// Keep the activity tag and give the audit write time
					// to record the panic after worker cancellation.
					auditCtx, auditCancel := context.WithTimeout(context.WithoutCancel(ctx), enrichmentAuditTimeout)
					defer auditCancel()
					if !s.recordBookOutcome(auditCtx, jobID, id,
						models.EnrichmentJobBookStatusFailed,
						fmt.Sprintf("panic: %v", r)) {
						auditFailureCount.Add(1)
					}
				}
			}()
			if !s.processOne(workCtx, jobID, id, policy, leaseLostObserved.Load) {
				auditFailureCount.Add(1)
			}
		}(bookID)
	}
	wg.Wait()
	// Drain the checker BEFORE reading the final verdict: a deferred join
	// would evaluate the return values first and could miss a renewal
	// failure landing while the last admitted book finishes.
	stopCheck()
	<-checkDone
	// A lease loss is deliberately NOT reported as a cancellation: the
	// caller leaves the shared job state to the successor. Service stop
	// and root-context cancellation keep the pre-lease cancellation
	// semantics (the job is abandoned and marked for restart repair).
	cancelled = cancelObserved.Load() || ctx.Err() != nil
	select {
	case <-s.stopCh:
		cancelled = true
	default:
	}
	return cancelled, leaseLostObserved.Load(), auditFailureCount.Load()
}

// processOne runs a single per-book enrichment call and records the
// outcome. The provider call uses the worker `ctx` so cancellation
// short-circuits long fetches. The audit write preserves activity context
// and gets its own timeout so it can finish after worker cancellation.
//
// policy carries the per-job bulk-apply knobs. When the inner
// enricher returns ErrBelowConfidenceFloor, the audit row is recorded
// as Skipped with a reason prefixed by LowConfidenceSkipReasonPrefix
// so operators can filter the per-book table by confidence skips.
// Unverified ISBNs and conflicting editions are skipped for manual review.
//
// The leaseLost probe guards the lease-loss boundary: when this process
// lost the job lease, its apply and its outcome are both stale — the
// successor re-selects the book. This covers an apply cut off by the loss
// (the row stays pending instead of being stranded failed) AND an apply
// whose write completed despite the cancellation: recording a success here
// would race the successor, which is re-selecting the same still-pending
// book, so the outcome is deliberately left unwritten.
//
// After the audit row lands, processOne reads the parent job's running
// counters from the repo and emits a TopicJobs ActionProgress event
// (when a bus is wired) so subscribers can render live progress without
// polling. The progress read happens AFTER MarkBookProcessed so the
// counters reflect this call's outcome.
func (s *EnrichmentJobService) processOne(ctx context.Context, jobID, bookID int64, policy BulkApplyPolicy, leaseLost func() bool) bool {
	_, enrichErr := s.enrichmentSvc.EnrichAndApplyBook(ctx, bookID, policy)
	if leaseLost != nil && leaseLost() && (enrichErr != nil || ctx.Err() != nil) {
		// This process lost the job lease mid-run: leave the pending row
		// untouched so the new holder re-selects the book, whatever the
		// apply's outcome looked like on this side.
		s.logger.WarnContext(ctx, "enrichment job service: book apply stopped by lease loss; leaving it pending",
			"jobID", jobID, "bookID", bookID)
		return true
	}
	auditCtx, auditCancel := context.WithTimeout(context.WithoutCancel(ctx), enrichmentAuditTimeout)
	defer auditCancel()
	// Re-probe the loss at the write: a renewal failure that landed while
	// the apply was finishing must still suppress this outcome, whatever
	// the apply returned (the residual window is a loss detected after the
	// write has started — see the item's recorded fencing follow-up).
	if leaseLost != nil && leaseLost() {
		s.logger.WarnContext(ctx, "enrichment job service: book outcome suppressed by lease loss; leaving it pending",
			"jobID", jobID, "bookID", bookID)
		return true
	}
	status := models.EnrichmentJobBookStatusSucceeded
	var reason string
	switch {
	case errors.Is(enrichErr, ErrUnverifiedISBN), errors.Is(enrichErr, ErrConflictingEdition):
		status, reason = models.EnrichmentJobBookStatusSkipped, enrichErr.Error()
	case errors.Is(enrichErr, ErrBelowConfidenceFloor):
		status = models.EnrichmentJobBookStatusSkipped
		reason = fmt.Sprintf("%s floor %.2f", LowConfidenceSkipReasonPrefix, policy.Floor)
	case enrichErr != nil:
		status, reason = models.EnrichmentJobBookStatusFailed, enrichErr.Error()
	}
	if !s.recordBookOutcome(auditCtx, jobID, bookID, status, reason) {
		return false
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
	return true
}

func (s *EnrichmentJobService) recordBookOutcome(ctx context.Context, jobID, bookID int64, status models.EnrichmentJobBookStatus, reason string) bool {
	var err error
attempts:
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				break attempts
			case <-time.After(50 * time.Millisecond):
			}
		}
		// The pending-only write makes a retry safe even after an ambiguous commit.
		err = s.repo.MarkBookProcessed(ctx, jobID, bookID, status, reason)
		if err == nil {
			return true
		}
	}
	s.logger.ErrorContext(ctx, "enrichment job service: mark book processed",
		"jobID", jobID, "bookID", bookID, "status", status, "error", err)
	return false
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
