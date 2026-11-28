// Package services provides business-logic wrappers over the repositories.
//
// scheduler_service.go wires the in-process gocron/v2 scheduler to the
// calibre_schedules table. At Start() the service loads every enabled
// schedule from the DB, registers a gocron job per row, and records each
// tick's outcome via UpdateScheduleTick. Panics inside a runner are
// recovered so one misbehaving library cannot crash the process (see
// .llm/context.md rule 11). Clock-skew tolerance (R2-4) is enforced in the
// repository's UpdateScheduleTick by clamping last_run_at to
// max(lastRunAt, created_at).
package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/google/uuid"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// scheduleRepo captures the subset of *db.CalibreRepository the scheduler
// needs. Defining it here (instead of at call sites) lets tests inject a
// fake without dragging the full repo surface in.
type scheduleRepo interface {
	ListEnabledSchedules(ctx context.Context) ([]models.CalibreSchedule, error)
	GetSchedule(ctx context.Context, id int64) (*models.CalibreSchedule, error)
	CreateSchedule(ctx context.Context, s *models.CalibreSchedule) error
	UpsertSchedule(ctx context.Context, s *models.CalibreSchedule) error
	DeleteSchedule(ctx context.Context, id int64) error
	DeleteScheduleForLibrary(ctx context.Context, libraryID, id int64) error
	UpdateScheduleTick(
		ctx context.Context,
		id int64,
		lastRunAt models.UnixTime,
		nextRunAt *models.UnixTime,
		status string,
		lastError *string,
	) error
}

// defaultJobTimeout is the ceiling placed on a single scheduler tick's
// runner context. Long Calibre syncs on 10k-book libraries routinely take
// 10-20 minutes; the ceiling is generous so a legitimate slow sync
// completes, but still finite so a wedged runner cannot starve the
// scheduler.
const defaultJobTimeout = time.Hour

// defaultStopTimeout is how long gocron.Scheduler.Shutdown will wait for
// in-flight jobs to drain before aborting them. Operators with very large
// libraries (where a tick can exceed this) should configure a larger
// StopTimeout via SchedulerConfig.
const defaultStopTimeout = 30 * time.Second

// defaultWritebackTimeout bounds the context used to persist a tick's
// result row. Short by design: once the runner has finished we just need
// to stamp the row before the scheduler exits. Separate from the runner
// context, and rooted at a cancellation-immune copy of rootCtx, so graceful
// shutdown can still record outcomes even if rootCtx was cancelled by SIGTERM.
const defaultWritebackTimeout = 15 * time.Second

// Runner abstracts a job handler so tests can inject fakes. The libraryID
// argument is the CalibreSchedule.LibraryID; BackupRunner implementations
// that operate on all libraries at once may ignore it.
type Runner interface {
	Run(ctx context.Context, libraryID int64) error
}

// BackupTriggerer is the minimal surface of MegaBackupService that the
// BackupRunner adapter needs. Extracted as an interface so tests can supply
// a fake without constructing a real backup service.
type BackupTriggerer interface {
	RunBackup(ctx context.Context, trigger string) (*models.MegaBackupRecord, error)
}

// SyncRunner adapts CalibreSyncService.Sync to the Runner contract.
type SyncRunner struct {
	sync *CalibreSyncService
}

// NewSyncRunner returns a Runner that calls svc.Sync(ctx, libraryID) on tick.
func NewSyncRunner(svc *CalibreSyncService) *SyncRunner {
	return &SyncRunner{sync: svc}
}

// Run performs one sync for the given library.
func (r *SyncRunner) Run(ctx context.Context, libraryID int64) error {
	if r == nil || r.sync == nil {
		return errors.New("scheduler: sync runner is not configured")
	}
	_, err := r.sync.Sync(ctx, libraryID)
	return err
}

// BackupRunner adapts a BackupTriggerer (typically *MegaBackupService) to
// the Runner contract. MegaBackupService today is a GLOBAL backup -- it
// backs up the mega-library folder that aggregates every Calibre library,
// not per-library paths. The adapter therefore ignores libraryID and fires
// one global RunBackup("scheduled") call per tick regardless of which
// schedule row triggered it. If/when per-library backup paths land, this
// is the seam that grows a dispatch table.
type BackupRunner struct {
	trigger BackupTriggerer
}

// NewBackupRunner wraps a BackupTriggerer for scheduler use.
func NewBackupRunner(t BackupTriggerer) *BackupRunner {
	return &BackupRunner{trigger: t}
}

// Run kicks off a mega-library backup. libraryID is ignored (see type
// docstring). The "scheduled" trigger marks the resulting history record so
// operators can tell scheduled runs from manual ones in the UI.
func (r *BackupRunner) Run(ctx context.Context, libraryID int64) error {
	if r == nil || r.trigger == nil {
		return errors.New("scheduler: backup runner is not configured")
	}
	_, err := r.trigger.RunBackup(ctx, "scheduled")
	return err
}

// SchedulerConfig tunes the SchedulerService lifecycle and per-tick
// timeouts. Operators with very large libraries (where a single sync can
// legitimately exceed the defaults) should raise JobTimeout and StopTimeout
// in lockstep so graceful shutdown can drain in-flight work. Location is
// the timezone that cron expressions are interpreted in; leaving it nil
// falls back to time.Local so users see cron entries fire at the wall-clock
// time they expect.
type SchedulerConfig struct {
	// JobTimeout bounds the runner context for a single tick. Defaults to
	// defaultJobTimeout (1h).
	JobTimeout time.Duration
	// StopTimeout caps how long gocron.Scheduler.Shutdown will wait for
	// in-flight ticks to drain. Defaults to defaultStopTimeout (30s).
	StopTimeout time.Duration
	// WritebackTimeout bounds the context used to persist a tick's result
	// row. Defaults to defaultWritebackTimeout (15s).
	WritebackTimeout time.Duration
	// Location is the timezone cron expressions are interpreted in. Nil
	// means time.Local.
	Location *time.Location
}

// withDefaults returns a copy of cfg with zero-valued fields replaced by
// package-level defaults.
func (cfg SchedulerConfig) withDefaults() SchedulerConfig {
	if cfg.JobTimeout <= 0 {
		cfg.JobTimeout = defaultJobTimeout
	}
	if cfg.StopTimeout <= 0 {
		cfg.StopTimeout = defaultStopTimeout
	}
	if cfg.WritebackTimeout <= 0 {
		cfg.WritebackTimeout = defaultWritebackTimeout
	}
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	return cfg
}

// SchedulerService owns the in-process gocron scheduler that fires sync and
// backup jobs for Calibre libraries. Start() loads enabled schedules from
// the DB and Reload() re-diffs on demand; callers (handlers) invoke
// UpsertSchedule / DeleteSchedule to mutate schedules and have the live
// scheduler picked up automatically.
type SchedulerService struct {
	repo      scheduleRepo
	scheduler gocron.Scheduler
	runners   map[models.ScheduleKind]Runner
	logger    *slog.Logger
	cfg       SchedulerConfig

	// bus is optional; when non-nil, schedule mutations and tick state
	// changes publish [eventbus.TopicSchedules] frames so consumers can
	// observe activity without polling. Every publish is `s.bus != nil`
	// guarded so a nil-bus test does not panic.
	bus *eventbus.Bus

	// mu guards the fields below that are touched from gocron task
	// goroutines as well as handler goroutines.
	mu      sync.Mutex
	jobs    map[int64]scheduledJob
	started bool
	stopped bool

	// reloadMu serializes reload() so concurrent UpsertSchedule /
	// DeleteSchedule / Reload calls cannot race on the jobs map or on
	// gocron.Scheduler.NewJob / RemoveJob.
	reloadMu sync.Mutex

	// tickClock is injectable for tests so they can simulate an NTP backward
	// step without touching the real wall clock.
	tickClock func() time.Time
	// rootCtx is captured at Start() and used as the parent of the initial
	// DB-load context AND, via detachedWorkerContext, of each tick's
	// runner/writeback contexts. Tick handlers derive from a cancellation-
	// immune copy of rootCtx (context.WithoutCancel) so SIGTERM-driven
	// cancellation of rootCtx does not kill in-flight ticks, while any
	// observability values carried on rootCtx still propagate.
	// gocron.Scheduler.Shutdown()
	// (invoked via Stop() with StopTimeout) is the real termination signal
	// for a live tick.
	rootCtx context.Context
}

// scheduledJob records what we've registered so Reload can diff.
type scheduledJob struct {
	job        gocron.Job
	scheduleID int64
	cron       string
	interval   int64
	kind       models.ScheduleKind
	enabled    bool
	libraryID  int64
}

// sameDefinition reports whether two schedule rows produce an identical
// gocron job definition. Used by Reload to decide "update vs preserve".
//
// The `enabled` flag is intentionally NOT compared here: schedules arrive
// via ListEnabledSchedules, so anything we're diffing against is already
// enabled. A row that flipped enabled->disabled will not appear in the
// desired set at all, and the unseen-removal loop in reload() will drop
// its job. Re-adding the flag here would be dead code, worse, a flipped
// flag with identical cron/interval would force a pointless job rebuild.
// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *SchedulerService) setBus(bus *eventbus.Bus) { s.bus = bus }

// scheduleSubResource is the [eventbus.Resource.Type] value used for
// schedule events.
const scheduleSubResource = "schedule"

// scheduleInvalidate names the canonical TanStack Query keys consumers
// should re-fetch on a schedule mutation.
func scheduleInvalidate(libraryID, scheduleID int64) [][]string {
	return [][]string{
		{"calibre", "schedules"},
		{"calibre", "libraries", strconv.FormatInt(libraryID, 10), "schedules"},
		{"calibre", "schedules", strconv.FormatInt(scheduleID, 10)},
	}
}

// publishScheduleEvent emits a [eventbus.TopicSchedules] frame.
func (s *SchedulerService) publishScheduleEvent(ctx context.Context, action string, libraryID, scheduleID int64, payload any) {
	if s == nil || s.bus == nil {
		return
	}
	var raw json.RawMessage
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			s.logger.Warn("scheduler: marshal bus payload",
				"scheduleID", scheduleID, "error", err)
			return
		}
		raw = data
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicSchedules,
		action,
		eventbus.WithResource(scheduleSubResource, strconv.FormatInt(scheduleID, 10)),
		eventbus.WithInvalidate(scheduleInvalidate(libraryID, scheduleID)...),
		eventbus.WithPayload(raw),
	)
	s.bus.Publish(ctx, evt)
}

func sameDefinition(a scheduledJob, b models.CalibreSchedule) bool {
	if a.kind != b.Kind || a.libraryID != b.LibraryID {
		return false
	}
	aCron := a.cron
	bCron := ""
	if b.Cron != nil {
		bCron = *b.Cron
	}
	var bInterval int64
	if b.IntervalSeconds != nil {
		bInterval = *b.IntervalSeconds
	}
	return aCron == bCron && a.interval == bInterval
}

// NewSchedulerService builds a SchedulerService with sync and backup
// runners wired up using default SchedulerConfig values. The gocron
// scheduler is created here so callers see any construction error at
// wiring time rather than on Start().
func NewSchedulerService(
	repo *db.CalibreRepository,
	syncRunner Runner,
	backupRunner Runner,
	logger *slog.Logger,
) (*SchedulerService, error) {
	return NewSchedulerServiceWithConfig(repo, syncRunner, backupRunner, logger, SchedulerConfig{})
}

// NewSchedulerServiceWithConfig is the full-fidelity constructor that lets
// callers override timeouts and the timezone. Zero-valued fields in cfg
// fall back to package-level defaults.
func NewSchedulerServiceWithConfig(
	repo *db.CalibreRepository,
	syncRunner Runner,
	backupRunner Runner,
	logger *slog.Logger,
	cfg SchedulerConfig,
) (*SchedulerService, error) {
	return newSchedulerServiceInternal(repo, syncRunner, backupRunner, logger, cfg)
}

// newSchedulerServiceInternal is the shared constructor used by both the
// production NewSchedulerService and test code that supplies a scheduleRepo
// fake. Keeping the production signature as *db.CalibreRepository preserves
// the API surface expected by cmd/server/main.go while still letting tests
// drive the service via the narrow scheduleRepo interface.
func newSchedulerServiceInternal(
	repo scheduleRepo,
	syncRunner Runner,
	backupRunner Runner,
	logger *slog.Logger,
	cfg SchedulerConfig,
) (*SchedulerService, error) {
	if repo == nil {
		return nil, errors.New("scheduler: repo must not be nil")
	}
	if logger == nil {
		logger = discardLogger()
	}
	cfg = cfg.withDefaults()

	sched, err := gocron.NewScheduler(
		gocron.WithStopTimeout(cfg.StopTimeout),
		gocron.WithLocation(cfg.Location),
	)
	if err != nil {
		return nil, fmt.Errorf("scheduler: creating gocron scheduler: %w", err)
	}

	runners := map[models.ScheduleKind]Runner{}
	if syncRunner != nil {
		runners[models.ScheduleKindSync] = syncRunner
	}
	if backupRunner != nil {
		runners[models.ScheduleKindBackup] = backupRunner
	}

	return &SchedulerService{
		repo:      repo,
		scheduler: sched,
		runners:   runners,
		logger:    logger,
		cfg:       cfg,
		jobs:      map[int64]scheduledJob{},
		tickClock: func() time.Time { return time.Now().UTC() },
	}, nil
}

// Start loads enabled schedules from the DB, registers a gocron job per
// row, and starts the scheduler. Start is idempotent only insofar as
// gocron.Scheduler.Start() is: re-entering Start on an already-running
// scheduler re-runs the DB load (like a Reload).
func (s *SchedulerService) Start(ctx context.Context) error {
	s.mu.Lock()
	s.rootCtx = ctx
	s.mu.Unlock()

	// reload() takes reloadMu itself; take it here so the initial load and
	// the gocron Start flip under a single serialized region.
	s.reloadMu.Lock()
	if err := s.reloadLocked(ctx); err != nil {
		s.reloadMu.Unlock()
		return fmt.Errorf("scheduler: initial load: %w", err)
	}
	s.reloadMu.Unlock()

	s.scheduler.Start()
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()

	s.logger.Info("calibre scheduler started", "jobs", s.JobCount())
	return nil
}

// Stop blocks until the scheduler has shut down or the configured stop
// timeout elapses. Stop is idempotent: a second call after a successful
// first shutdown is a no-op. Stop is also safe to call on a SchedulerService
// that was never Start()ed -- gocron.Scheduler.Shutdown tolerates this and
// we short-circuit with the stopped flag.
func (s *SchedulerService) Stop() error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	s.mu.Unlock()

	err := s.scheduler.Shutdown()
	if err != nil {
		s.logger.Warn("calibre scheduler shutdown returned error", "err", err)
	} else {
		s.logger.Info("calibre scheduler stopped")
	}
	return err
}

// Reload re-queries the DB and diffs the result against the live job table:
// new schedules get a fresh job, deleted schedules get their job removed,
// and schedules whose definition changed are replaced in-place. Used after
// handler-side UpsertSchedule / DeleteSchedule calls.
func (s *SchedulerService) Reload(ctx context.Context) error {
	return s.reload(ctx)
}

// reload is the serialized entrypoint: it acquires reloadMu before
// delegating to reloadLocked. Callers that already hold reloadMu (Start)
// should invoke reloadLocked directly.
func (s *SchedulerService) reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.reloadLocked(ctx)
}

// reloadLocked performs the actual diff. Caller MUST hold reloadMu.
// Separating the locked body from the lock acquisition lets Start() run
// the initial load under the same mutex without re-locking.
func (s *SchedulerService) reloadLocked(ctx context.Context) error {
	desired, err := s.repo.ListEnabledSchedules(ctx)
	if err != nil {
		return fmt.Errorf("scheduler: list enabled schedules: %w", err)
	}

	seen := map[int64]struct{}{}
	for i := range desired {
		sched := desired[i]
		seen[sched.ID] = struct{}{}

		s.mu.Lock()
		existing, ok := s.jobs[sched.ID]
		s.mu.Unlock()

		if ok && sameDefinition(existing, sched) {
			continue
		}
		if ok {
			// Definition changed: remove then re-add.
			_ = s.scheduler.RemoveJob(existing.job.ID())
			s.mu.Lock()
			delete(s.jobs, sched.ID)
			s.mu.Unlock()
		}
		if err := s.addJob(sched); err != nil {
			s.logger.Error("scheduler: add job failed",
				"scheduleID", sched.ID,
				"libraryID", sched.LibraryID,
				"kind", sched.Kind,
				"err", err)
			continue
		}
	}

	// Remove jobs whose schedule disappeared (or was disabled).
	s.mu.Lock()
	toRemove := []int64{}
	removedJobs := []gocron.Job{}
	for id, job := range s.jobs {
		if _, keep := seen[id]; !keep {
			toRemove = append(toRemove, id)
			removedJobs = append(removedJobs, job.job)
		}
	}
	for _, id := range toRemove {
		delete(s.jobs, id)
	}
	s.mu.Unlock()

	for _, j := range removedJobs {
		_ = s.scheduler.RemoveJob(j.ID())
	}
	return nil
}

// CreateSchedule inserts a new (library_id, kind) row and reloads the
// scheduler so the job takes effect immediately. Returns a wrapped
// db.ErrDuplicate when the UNIQUE (library_id, kind) index rejects the
// insert so the handler can map it to HTTP 409 without a separate lookup.
// Reload-after-insert failures are surfaced with their own error string so
// callers can distinguish "persisted but not live" from "insert rejected".
func (s *SchedulerService) CreateSchedule(ctx context.Context, schedule *models.CalibreSchedule) error {
	if err := s.repo.CreateSchedule(ctx, schedule); err != nil {
		return fmt.Errorf("scheduler: create schedule: %w", err)
	}
	if err := s.reload(ctx); err != nil {
		return fmt.Errorf("scheduler: reload after create: %w", err)
	}
	s.publishScheduleEvent(ctx, eventbus.ActionCreated, schedule.LibraryID, schedule.ID, map[string]any{
		"scheduleId": schedule.ID,
		"libraryId":  schedule.LibraryID,
		"kind":       string(schedule.Kind),
		"enabled":    schedule.Enabled,
	})
	return nil
}

// UpsertSchedule validates, persists, and reloads the scheduler so the new
// row takes effect immediately.
//
// NB: if the DB upsert succeeds but the in-memory reload fails (for
// example, a transient DB error during ListEnabledSchedules), the row is
// persisted but the live scheduler is not updated. The next reload -- via
// another UpsertSchedule, DeleteSchedule, or an explicit Reload call --
// will reconcile. Callers that care about strong consistency may retry.
func (s *SchedulerService) UpsertSchedule(ctx context.Context, schedule *models.CalibreSchedule) error {
	if err := s.repo.UpsertSchedule(ctx, schedule); err != nil {
		return fmt.Errorf("scheduler: upsert schedule: %w", err)
	}
	if err := s.reload(ctx); err != nil {
		return fmt.Errorf("scheduler: reload after upsert: %w", err)
	}
	s.publishScheduleEvent(ctx, eventbus.ActionUpdated, schedule.LibraryID, schedule.ID, map[string]any{
		"scheduleId": schedule.ID,
		"libraryId":  schedule.LibraryID,
		"kind":       string(schedule.Kind),
		"enabled":    schedule.Enabled,
	})
	return nil
}

// DeleteSchedule removes a row and reloads the scheduler so the job stops
// firing immediately.
func (s *SchedulerService) DeleteSchedule(ctx context.Context, id int64) error {
	if err := s.repo.DeleteSchedule(ctx, id); err != nil {
		return fmt.Errorf("scheduler: delete schedule: %w", err)
	}
	if err := s.reload(ctx); err != nil {
		return fmt.Errorf("scheduler: reload after delete: %w", err)
	}
	s.publishScheduleEvent(ctx, eventbus.ActionDeleted, 0, id, map[string]any{
		"scheduleId": id,
	})
	return nil
}

// DeleteScheduleForLibrary removes a row only if its (id, libraryID) pair
// matches the owning library, then reloads the scheduler. Used by the
// handler layer so DELETE /libraries/{A}/schedules/{id} cannot accidentally
// remove a schedule that belongs to library B. Returns a wrapped
// db.ErrNotFound when the pair does not match.
func (s *SchedulerService) DeleteScheduleForLibrary(ctx context.Context, libraryID, id int64) error {
	if err := s.repo.DeleteScheduleForLibrary(ctx, libraryID, id); err != nil {
		return fmt.Errorf("scheduler: delete schedule %d for library %d: %w", id, libraryID, err)
	}
	if err := s.reload(ctx); err != nil {
		return fmt.Errorf("scheduler: reload after delete: %w", err)
	}
	s.publishScheduleEvent(ctx, eventbus.ActionDeleted, libraryID, id, map[string]any{
		"scheduleId": id,
		"libraryId":  libraryID,
	})
	return nil
}

// JobCount returns the number of jobs currently registered. Primarily
// exists for tests; production callers can inspect this for metrics.
func (s *SchedulerService) JobCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.jobs)
}

// RunJobNowForTest fires the gocron job for the given schedule ID
// synchronously. The name makes the test-only nature compiler-enforced: a
// production caller reaching for this method should instead rely on
// gocron's own timer (or on UpsertSchedule with a short interval). Kept on
// the main service struct rather than a _test.go file because tests in
// other packages legitimately drive the scheduler end-to-end.
func (s *SchedulerService) RunJobNowForTest(scheduleID int64) error {
	s.mu.Lock()
	job, ok := s.jobs[scheduleID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("scheduler: no job registered for schedule %d", scheduleID)
	}
	return job.job.RunNow()
}

// SetTickClockForTest overrides the clock used to stamp last_run_at. Tests
// use this to simulate NTP backward steps; production code must not call it.
func (s *SchedulerService) SetTickClockForTest(clock func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tickClock = clock
}

// SetTickTimeoutForTest overrides the per-tick runner context timeout so
// tests can exercise cancellation paths without a one-hour wait.
func (s *SchedulerService) SetTickTimeoutForTest(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.JobTimeout = d
}

// addJob materializes one schedule row into a gocron job. The handler
// closure captures scheduleID / libraryID / kind so every tick has the
// metadata it needs to write the tick result row.
func (s *SchedulerService) addJob(schedule models.CalibreSchedule) error {
	def, err := buildJobDefinition(schedule)
	if err != nil {
		return err
	}

	scheduleID := schedule.ID
	libraryID := schedule.LibraryID
	kind := schedule.Kind

	task := gocron.NewTask(func() {
		s.runTick(scheduleID, libraryID, kind)
	})

	job, err := s.scheduler.NewJob(
		def,
		task,
		gocron.WithIdentifier(uuid.New()),
		gocron.WithName(fmt.Sprintf("calibre-%s-%d", kind, scheduleID)),
		gocron.WithTags(fmt.Sprintf("library:%d", libraryID), fmt.Sprintf("kind:%s", kind)),
		// SingletonMode ensures a long-running tick does not overlap itself.
		gocron.WithSingletonMode(gocron.LimitModeReschedule),
	)
	if err != nil {
		return fmt.Errorf("new job for schedule %d: %w", scheduleID, err)
	}

	s.mu.Lock()
	s.jobs[scheduleID] = scheduledJob{
		job:        job,
		scheduleID: scheduleID,
		cron:       stringOrEmpty(schedule.Cron),
		interval:   int64OrZero(schedule.IntervalSeconds),
		kind:       kind,
		enabled:    schedule.Enabled,
		libraryID:  libraryID,
	}
	s.mu.Unlock()
	return nil
}

func stringOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func int64OrZero(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func buildJobDefinition(schedule models.CalibreSchedule) (gocron.JobDefinition, error) {
	if schedule.Cron != nil && *schedule.Cron != "" {
		return gocron.CronJob(*schedule.Cron, false), nil
	}
	if schedule.IntervalSeconds != nil && *schedule.IntervalSeconds > 0 {
		return gocron.DurationJob(time.Duration(*schedule.IntervalSeconds) * time.Second), nil
	}
	return nil, fmt.Errorf("schedule %d: neither cron nor interval is set", schedule.ID)
}

// runTick is the single ingress point for every fired job. It acquires a
// bounded context, recovers panics, invokes the runner, and records the
// result. A panic is recorded as a failure with the stack trace in
// last_error so on-call engineers have a diagnostic starting point.
//
// Context design: tick handlers run on contexts derived from rootCtx via
// detachedWorkerContext (context.WithoutCancel), so they propagate any
// observability values carried on rootCtx while staying immune to its
// cancellation/deadline. The
// rationale: when SIGTERM fires, main.go cancels the rootCtx that was passed
// to Start(), but we want in-flight ticks to keep running (and to record their
// results) until gocron.Scheduler.Shutdown() actively aborts them. Shutdown()
// -- wired via WithStopTimeout in the constructor -- is the authoritative
// termination signal; rootCtx is captured under s.mu and used both for the
// initial DB load at Start() and as the value-bearing parent of each tick's
// runner/writeback contexts.
func (s *SchedulerService) runTick(scheduleID, libraryID int64, kind models.ScheduleKind) {
	s.mu.Lock()
	clock := s.tickClock
	jobTimeout := s.cfg.JobTimeout
	writebackTimeout := s.cfg.WritebackTimeout
	runner := s.runners[kind]
	rootCtx := s.rootCtx
	s.mu.Unlock()

	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	if jobTimeout <= 0 {
		jobTimeout = defaultJobTimeout
	}
	if writebackTimeout <= 0 {
		writebackTimeout = defaultWritebackTimeout
	}

	tickStart := models.UnixTime{Time: clock().UTC()}

	// Runner ctx: derived from rootCtx via detachedWorkerContext, so it
	// propagates any observability values carried on rootCtx but SIGTERM-driven
	// cancellation of rootCtx does not cancel in-flight ticks mid-run.
	// gocron.Scheduler.Shutdown() is the authoritative termination signal
	// via WithStopTimeout.
	ctx, cancel := context.WithTimeout(detachedWorkerContext(rootCtx), jobTimeout)
	defer cancel()

	status := string(models.ScheduleStatusSuccess)
	var tickErr error

	func() {
		defer func() {
			if r := recover(); r != nil {
				tickErr = fmt.Errorf("panic in scheduler tick: %v\n%s", r, debug.Stack())
				s.logger.Error("scheduler: panic recovered in tick",
					"scheduleID", scheduleID,
					"libraryID", libraryID,
					"kind", kind,
					"panic", r)
			}
		}()
		if runner == nil {
			tickErr = fmt.Errorf("scheduler: no runner registered for kind %q", kind)
			s.logger.Error(tickErr.Error(),
				"scheduleID", scheduleID,
				"libraryID", libraryID)
			return
		}
		tickErr = runner.Run(ctx, libraryID)
	}()

	// A deleted registration can release both its library and schedule IDs
	// while an earlier sync is unwinding. Its result belongs to the old job.
	if kind == models.ScheduleKindSync && errors.Is(tickErr, errCalibreRegistrationRemoved) {
		return
	}

	var nextRun *models.UnixTime
	s.mu.Lock()
	entry, ok := s.jobs[scheduleID]
	s.mu.Unlock()
	if ok {
		if n, err := entry.job.NextRun(); err == nil && !n.IsZero() {
			ut := models.UnixTime{Time: n.UTC()}
			nextRun = &ut
		}
	}

	var lastErrStr *string
	switch {
	case kind == models.ScheduleKindSync && errors.Is(tickErr, ErrSyncAlreadyRunning):
		status = string(models.ScheduleStatusSkipped)
	case tickErr != nil:
		status = string(models.ScheduleStatusFailure)
		msg := tickErr.Error()
		lastErrStr = &msg
	}

	// Writeback ctx: also derived from rootCtx via detachedWorkerContext so
	// the tick result row is persisted (carrying any observability values on
	// rootCtx) even if rootCtx was cancelled during the runner call.
	writeCtx, writeCancel := context.WithTimeout(detachedWorkerContext(rootCtx), writebackTimeout)
	defer writeCancel()
	if err := s.repo.UpdateScheduleTick(
		writeCtx, scheduleID, tickStart, nextRun, status, lastErrStr,
	); err != nil {
		s.logger.Error("scheduler: updating tick failed",
			"scheduleID", scheduleID,
			"libraryID", libraryID,
			"kind", kind,
			"status", status,
			"err", err)
		return
	}

	// Tick state change → emit a TopicSchedules ActionStatus frame so
	// subscribers refresh the schedule card without polling.
	tickErrStr := ""
	if lastErrStr != nil {
		tickErrStr = *lastErrStr
	}
	s.publishScheduleEvent(writeCtx, eventbus.ActionStatus, libraryID, scheduleID, map[string]any{
		"scheduleId": scheduleID,
		"libraryId":  libraryID,
		"kind":       string(kind),
		"status":     status,
		"error":      tickErrStr,
	})

	if lastErrStr != nil {
		s.logger.Warn("scheduler: tick completed with failure",
			"scheduleID", scheduleID,
			"libraryID", libraryID,
			"kind", kind,
			"err", tickErr)
	} else {
		s.logger.Debug("scheduler: tick completed",
			"scheduleID", scheduleID,
			"libraryID", libraryID,
			"kind", kind,
			"status", status)
	}
}
