package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
)

// defaultRateLimitBackoff is the minimum cooldown the scheduler applies to a
// config whose Sync returned ErrRateLimited without an explicit
// SyncReport.RetryAfter hint. Keeping this a package-level constant rather
// than a field on SchedulerConfig avoids bikeshedding per-wiring knobs for
// a knob that has exactly one sensible value today.
const defaultRateLimitBackoff = 5 * time.Minute

// SourceSchedulerService fires scheduled Sync calls for configured
// source_configs. It lives alongside the Calibre-specific SchedulerService
// (scheduler_service.go) rather than merging into it because the two
// scheduler domains have meaningfully different row shapes, validation
// rules, and writeback semantics; merging the pipelines would force both
// sides to compromise.
//
// Reload() re-diffs the in-memory job set against source_config_schedules.
// Handlers (sources_handler.go) call Reload after mutating a schedule so
// the live runner picks it up without process restart.
//
// Per-job panic recovery mirrors the Calibre scheduler: one misbehaving
// connector cannot crash the process.
type SourceSchedulerService struct {
	repo      *db.SourceConfigRepository
	registry  *connector.Registry
	scheduler gocron.Scheduler
	logger    *slog.Logger
	cfg       SchedulerConfig

	mu   sync.Mutex
	jobs map[int64]sourceScheduledJob
	// pausedUntil records the earliest moment a rate-limited config is
	// permitted to re-run. runTick consults this map before dispatching a
	// Sync so the configured cron cadence does not hammer an upstream that
	// is actively returning 429/503. Entries expire naturally: a later tick
	// that finds the deadline in the past clears it before Sync runs.
	pausedUntil map[int64]time.Time
	started     bool
	stopped     bool
	reloadMu    sync.Mutex
	rootCtx     context.Context
	// nowFn is indirection for time.Now so rate-limit cooldown behaviour is
	// testable without sleeping. Nil defaults to time.Now at first use.
	nowFn func() time.Time

	// leases makes each config's sync tick exclusive across processes so a
	// rolling deploy's old and new containers cannot both run the same
	// source sync. Nil (service built without [WithJobLeases]) keeps the
	// leaseless behavior.
	leases *jobLeaseGuard
}

type sourceScheduledJob struct {
	job      gocron.Job
	configID int64
	cron     string
}

// NewSourceSchedulerService constructs a source-config scheduler. A nil
// logger defaults to a no-op slog.Logger so the scheduler can run inside
// tests without leaking output to stderr.
func NewSourceSchedulerService(
	repo *db.SourceConfigRepository,
	registry *connector.Registry,
	logger *slog.Logger,
	opts ...Option,
) (*SourceSchedulerService, error) {
	if repo == nil {
		return nil, errors.New("source scheduler: repo must not be nil")
	}
	if registry == nil {
		return nil, errors.New("source scheduler: registry must not be nil")
	}
	if logger == nil {
		logger = discardLogger()
	}
	cfg := SchedulerConfig{}.withDefaults()
	sched, err := gocron.NewScheduler(
		gocron.WithStopTimeout(cfg.StopTimeout),
		gocron.WithLocation(cfg.Location),
	)
	if err != nil {
		return nil, fmt.Errorf("source scheduler: creating gocron: %w", err)
	}
	svc := &SourceSchedulerService{
		repo:        repo,
		registry:    registry,
		scheduler:   sched,
		logger:      logger,
		cfg:         cfg,
		jobs:        map[int64]sourceScheduledJob{},
		pausedUntil: map[int64]time.Time{},
	}
	applyOptions(svc, opts)
	return svc, nil
}

// setJobLeases implements leaseSetter so [WithJobLeases] can make each
// config's sync tick exclusive across processes: during a deploy overlap
// the old and the new container both fire the same cron schedule, and the
// per-config DB lease is what stops the same connector sync from running
// twice.
func (s *SourceSchedulerService) setJobLeases(leases *db.JobLeaseRepository) {
	s.leases = newJobLeaseGuard(leases, s.logger)
}

// now returns the scheduler's clock, defaulting to time.Now if nowFn has
// not been overridden. Tests use SetNowForTest to pin the clock.
func (s *SourceSchedulerService) now() time.Time {
	s.mu.Lock()
	fn := s.nowFn
	s.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

// SetNowForTest installs a deterministic clock. Tests exercising the rate-
// limit cooldown use this to avoid real sleeps. Passing nil restores the
// wall clock. Exported because the contract is test-only; there is no
// production caller.
func (s *SourceSchedulerService) SetNowForTest(fn func() time.Time) {
	s.mu.Lock()
	s.nowFn = fn
	s.mu.Unlock()
}

// PausedUntilForTest exposes the in-memory cooldown deadline for a config
// (zero time if no cooldown is active). Test-only; used to assert the
// scheduler honors SyncReport.RetryAfter on ErrRateLimited.
func (s *SourceSchedulerService) PausedUntilForTest(configID int64) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pausedUntil[configID]
}

// Start loads all existing schedules and starts firing.
func (s *SourceSchedulerService) Start(ctx context.Context) error {
	s.mu.Lock()
	s.rootCtx = ctx
	s.mu.Unlock()

	s.reloadMu.Lock()
	if err := s.reloadLocked(ctx); err != nil {
		s.reloadMu.Unlock()
		return fmt.Errorf("source scheduler: initial load: %w", err)
	}
	s.reloadMu.Unlock()

	s.scheduler.Start()
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	s.logger.Info("source scheduler started", "jobs", s.JobCount())
	return nil
}

// Stop blocks for graceful shutdown.
func (s *SourceSchedulerService) Stop() error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	s.mu.Unlock()
	err := s.scheduler.Shutdown()
	if err != nil {
		s.logger.Warn("source scheduler shutdown returned error", "err", err)
	}
	return err
}

// Reload re-diffs schedules from the DB against the live job set.
func (s *SourceSchedulerService) Reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	return s.reloadLocked(ctx)
}

func (s *SourceSchedulerService) reloadLocked(ctx context.Context) error {
	pairs, err := s.repo.ListWithSchedules(ctx)
	if err != nil {
		return fmt.Errorf("source scheduler: list with schedules: %w", err)
	}
	seen := map[int64]struct{}{}
	for _, pair := range pairs {
		if pair.Schedule == nil || !pair.Config.Enabled {
			continue
		}
		seen[pair.Config.ID] = struct{}{}

		s.mu.Lock()
		existing, ok := s.jobs[pair.Config.ID]
		s.mu.Unlock()
		if ok && existing.cron == pair.Schedule.Cron {
			continue
		}
		if ok {
			_ = s.scheduler.RemoveJob(existing.job.ID())
			s.mu.Lock()
			delete(s.jobs, pair.Config.ID)
			s.mu.Unlock()
		}
		if err := s.addJob(pair.Config, pair.Schedule.Cron); err != nil {
			s.logger.Error("source scheduler: add job failed",
				"configID", pair.Config.ID,
				"sourceID", pair.Config.SourceID,
				"err", err)
			continue
		}
	}
	// Remove unseen.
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
		delete(s.pausedUntil, id)
	}
	s.mu.Unlock()
	for _, j := range removedJobs {
		_ = s.scheduler.RemoveJob(j.ID())
	}
	return nil
}

// JobCount returns the number of registered jobs. Useful for tests and metrics.
func (s *SourceSchedulerService) JobCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.jobs)
}

// RunJobNowForTest fires the job for a configID synchronously.
func (s *SourceSchedulerService) RunJobNowForTest(configID int64) error {
	s.mu.Lock()
	job, ok := s.jobs[configID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("source scheduler: no job for config %d", configID)
	}
	return job.job.RunNow()
}

func (s *SourceSchedulerService) addJob(cfg models.SourceConfig, cron string) error {
	configID := cfg.ID
	task := gocron.NewTask(func() { s.runTick(configID) })
	job, err := s.scheduler.NewJob(
		gocron.CronJob(cron, false),
		task,
		gocron.WithIdentifier(uuid.New()),
		gocron.WithName(fmt.Sprintf("source-%s-%d", cfg.SourceID, configID)),
		gocron.WithSingletonMode(gocron.LimitModeReschedule),
	)
	if err != nil {
		return fmt.Errorf("new job for config %d: %w", configID, err)
	}
	s.mu.Lock()
	s.jobs[configID] = sourceScheduledJob{job: job, configID: configID, cron: cron}
	s.mu.Unlock()
	return nil
}

func (s *SourceSchedulerService) runTick(configID int64) {
	s.mu.Lock()
	jobTimeout := s.cfg.JobTimeout
	writebackTimeout := s.cfg.WritebackTimeout
	rootCtx := s.rootCtx
	s.mu.Unlock()

	tickStart := s.now().UTC()

	// Rate-limit cooldown: if a previous tick returned ErrRateLimited, the
	// scheduler recorded a pausedUntil deadline. Skip this tick entirely if
	// we are still inside that window. This is intentionally checked BEFORE
	// any repo I/O so a mis-configured connector cannot burn DB calls at
	// cron cadence.
	s.mu.Lock()
	if deadline, ok := s.pausedUntil[configID]; ok {
		if tickStart.Before(deadline) {
			s.mu.Unlock()
			s.logger.Info("source scheduler: tick skipped (rate-limit cooldown)",
				"configID", configID, "until", deadline)
			return
		}
		delete(s.pausedUntil, configID)
	}
	s.mu.Unlock()

	// Runner ctx: derived from rootCtx via detachedWorkerContext so it
	// propagates any observability values carried on rootCtx but stays immune
	// to SIGTERM-driven cancellation of rootCtx. gocron.Scheduler.Shutdown()
	// (WithStopTimeout) is the authoritative terminator for a live tick.
	ctx, cancel := context.WithTimeout(detachedWorkerContext(rootCtx), jobTimeout)
	defer cancel()

	// Per-config exclusive lease: the old and the new container both fire
	// this cron schedule during a deploy overlap, and only the holder may
	// sync. The TTL covers the tick's job timeout plus its writeback with
	// a margin, so a live holder never loses the lease mid-run.
	lease := s.leases.acquireJobLease(
		ctx,
		fmt.Sprintf("%s:%d", jobLeaseSourceSync, configID),
		jobTimeout+writebackTimeout+jobLeaseTickMargin,
	)
	if lease == nil {
		return
	}
	defer lease.release(ctx)

	var tickErr error
	var tickReport *connector.SyncReport
	func() {
		defer func() {
			if r := recover(); r != nil {
				tickErr = fmt.Errorf("panic in source scheduler tick: %v\n%s", r, debug.Stack())
				s.logger.Error("source scheduler: panic recovered",
					"configID", configID, "panic", r)
			}
		}()

		cfg, err := s.repo.Get(ctx, configID)
		if err != nil {
			tickErr = fmt.Errorf("loading config %d: %w", configID, err)
			return
		}
		conn, ok := s.registry.Get(cfg.SourceID)
		if !ok {
			tickErr = fmt.Errorf("no connector for source %q", cfg.SourceID)
			return
		}
		if !connector.HasCapability(conn, connector.CapContinuousSync) {
			tickErr = fmt.Errorf("connector %q does not support continuous_sync", cfg.SourceID)
			return
		}
		tickReport, tickErr = conn.Sync(ctx, connector.Config{
			ID:        cfg.ID,
			LibraryID: cfg.LibraryID,
			SourceID:  cfg.SourceID,
			Label:     cfg.Label,
			Settings:  cfg.Settings,
			Enabled:   cfg.Enabled,
			CreatedAt: cfg.CreatedAt,
			UpdatedAt: cfg.UpdatedAt,
		})
	}()

	// Honor ErrRateLimited: record a cooldown deadline so future cron
	// fires inside the window no-op instead of hammering the upstream.
	// RetryAfter on the report is preferred (connector-specific hint);
	// falling back to a conservative default when absent.
	if tickErr != nil && errors.Is(tickErr, ltapi.ErrRateLimited) {
		wait := defaultRateLimitBackoff
		if tickReport != nil && tickReport.RetryAfter != nil && *tickReport.RetryAfter > 0 {
			wait = *tickReport.RetryAfter
		}
		// Sample the clock BEFORE acquiring s.mu: s.now() also locks s.mu
		// internally, so inlining it here would self-deadlock.
		deadline := s.now().Add(wait)
		s.mu.Lock()
		s.pausedUntil[configID] = deadline
		s.mu.Unlock()
		s.logger.Warn("source scheduler: rate limited, cooling down",
			"configID", configID, "cooldown", wait)
	}

	// Writeback ctx: also detached from rootCtx so the tick result row lands
	// (carrying any observability values on rootCtx) even if rootCtx was
	// cancelled during the Sync call.
	writeCtx, writeCancel := context.WithTimeout(detachedWorkerContext(rootCtx), writebackTimeout)
	defer writeCancel()
	var nextRun *time.Time
	s.mu.Lock()
	entry, ok := s.jobs[configID]
	s.mu.Unlock()
	if ok {
		if n, err := entry.job.NextRun(); err == nil && !n.IsZero() {
			n := n.UTC()
			nextRun = &n
		}
	}
	if err := s.repo.UpdateScheduleRun(writeCtx, configID, tickStart, nextRun); err != nil {
		s.logger.Error("source scheduler: writeback failed",
			"configID", configID, "err", err)
	}
	if tickErr != nil {
		s.logger.Warn("source scheduler: tick failed",
			"configID", configID, "err", tickErr)
	}
}
