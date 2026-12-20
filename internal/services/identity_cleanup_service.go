package services

import (
	"context"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// defaultIdentityCleanupInterval is how often the sweeper purges ephemeral
// identity rows. One hour keeps the tables bounded without adding meaningful
// load.
const defaultIdentityCleanupInterval = time.Hour

// A periodic retry covers interrupted transfers and work queued by another server.
const uploadRetryInterval = time.Minute

// defaultSessionRetention is how long terminal (revoked or expired) sessions
// are kept for audit before the sweeper deletes them.
const defaultSessionRetention = 30 * 24 * time.Hour

// defaultInvitationRetention is how long terminal (redeemed, revoked, or
// expired) invitations are kept for audit before the sweeper deletes them.
const defaultInvitationRetention = 30 * 24 * time.Hour

// identityCleanupActivity is the activity kind/id used to tag the sweeper's
// log/span emissions for the Activity drill-down (rule 27).
const identityCleanupActivity = "identity_cleanup"

// oidcAuthStatePurger is the subset of *db.OIDCAuthStateRepository the
// sweeper needs. Defined locally so tests can inject fakes.
type oidcAuthStatePurger interface {
	DeleteExpired(ctx context.Context, before models.UnixTime) (int64, error)
}

// sessionPurger is the subset of *db.SessionRepository the sweeper needs.
type sessionPurger interface {
	DeleteTerminalBefore(ctx context.Context, cutoff models.UnixTime) (int64, error)
}

// invitationPurger is the subset of *db.InvitationRepository the sweeper needs.
type invitationPurger interface {
	DeleteTerminalBefore(ctx context.Context, cutoff models.UnixTime) (int64, error)
}

type koReaderReceiptPurger interface {
	PruneKOReaderReceipts(context.Context, models.UnixTime) (int64, error)
}

// IdentityCleanupConfig tunes the identity cleanup sweeper. Zero-valued or
// non-positive fields fall back to package defaults.
type IdentityCleanupConfig struct {
	Interval            time.Duration
	SessionRetention    time.Duration
	InvitationRetention time.Duration
}

// IdentityCleanupService periodically purges ephemeral identity rows: expired
// OIDC auth states, and terminal sessions/invitations past their retention
// window. Separate workers validate and scan uploads and index legacy EPUBs and covers.
type IdentityCleanupService struct {
	oidc                oidcAuthStatePurger
	sessions            sessionPurger
	invitations         invitationPurger
	uploadStaging       *UploadService
	koReaderProgress    koReaderReceiptPurger
	interval            time.Duration
	sessionRetention    time.Duration
	invitationRetention time.Duration
	now                 func() models.UnixTime
	logger              *slog.Logger
	leases              *jobLeaseGuard

	mu        sync.Mutex
	started   bool
	stopped   bool
	doneCh    chan struct{}
	cancelCtx context.CancelFunc
}

// setLogger implements loggerSetter so the shared [WithLogger] option can wire
// a [*slog.Logger] into the service at construction time.
func (s *IdentityCleanupService) setLogger(logger *slog.Logger) {
	s.logger = logger
}

// setJobLeases implements leaseSetter so the shared [WithJobLeases] option
// can make the sweeper and the upload workers exclusive across processes:
// during a rolling deploy the old and the new container both run this
// service, and the DB-backed lease is what stops them from purging the
// same tables or validating the same staged upload twice.
func (s *IdentityCleanupService) setJobLeases(leases *db.JobLeaseRepository) {
	s.leases = newJobLeaseGuard(leases, s.logger)
}

// NewIdentityCleanupService constructs the sweeper, substituting package
// defaults for any zero/non-positive config field and applying any options.
func NewIdentityCleanupService(
	oidc oidcAuthStatePurger,
	sessions sessionPurger,
	invitations invitationPurger,
	cfg IdentityCleanupConfig,
	opts ...Option,
) *IdentityCleanupService {
	if cfg.Interval <= 0 {
		cfg.Interval = defaultIdentityCleanupInterval
	}
	if cfg.SessionRetention <= 0 {
		cfg.SessionRetention = defaultSessionRetention
	}
	if cfg.InvitationRetention <= 0 {
		cfg.InvitationRetention = defaultInvitationRetention
	}
	svc := &IdentityCleanupService{
		oidc:                oidc,
		sessions:            sessions,
		invitations:         invitations,
		interval:            cfg.Interval,
		sessionRetention:    cfg.SessionRetention,
		invitationRetention: cfg.InvitationRetention,
		now:                 models.Now,
		logger:              discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// WithUploadStaging connects private upload cleanup and validation.
func (s *IdentityCleanupService) WithUploadStaging(uploads *UploadService) *IdentityCleanupService {
	s.uploadStaging = uploads
	return s
}

// WithKOReaderProgress connects retry receipt pruning to the identity sweeper.
func (s *IdentityCleanupService) WithKOReaderProgress(progress koReaderReceiptPurger) *IdentityCleanupService {
	s.koReaderProgress = progress
	return s
}

// Start launches the sweeper and configured upload workers. It runs an
// initial sweep, then repeats until Stop cancels it.
// Calling Start twice is a no-op.
func (s *IdentityCleanupService) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return nil
	}
	s.started = true
	s.doneCh = make(chan struct{})
	// Root the sweeper at a detached copy of ctx so any observability values
	// carried on ctx (e.g. OTel baggage) propagate into every sweep while
	// SIGTERM-driven cancellation of ctx cannot tear the worker down — Stop()
	// remains the sole terminator.
	runCtx, cancel := context.WithCancel(detachedWorkerContext(ctx))
	s.cancelCtx = cancel
	s.mu.Unlock()

	go s.run(runCtx)
	return nil
}

// run is the long-running sweeper loop. Each sweep is panic-isolated so an
// unexpected sweeper panic is logged without ending the worker; the loop keeps
// sweeping until the context is cancelled.
func (s *IdentityCleanupService) run(ctx context.Context) {
	defer close(s.doneCh)

	ctx = WithActivity(ctx, identityCleanupActivity, identityCleanupActivity)

	var uploads sync.WaitGroup
	defer uploads.Wait()
	staging := s.uploadStaging
	if staging != nil && staging.intakeReady() {
		uploads.Go(func() {
			s.runUploadWork(ctx, nil, s.interval, "KOReader EPUB indexing", func(ctx context.Context, _ bool) error {
				return staging.indexPendingKOReaderEPUBs(ctx)
			})
		})
		uploads.Go(func() {
			s.runUploadWork(ctx, staging.coverWake, s.interval, "EPUB cover indexing", func(ctx context.Context, _ bool) error {
				return staging.indexPendingEPUBCovers(ctx)
			})
		})
	}
	s.safeSweep(ctx)
	// Keep initial cleanup ahead of staged validation and scan recovery so
	// cleanup cannot take the same stage locks on their first queue pass.
	if staging != nil {
		if staging.validationWake != nil {
			uploads.Go(func() {
				s.runUploadWork(ctx, staging.validationWake, uploadRetryInterval, "upload validation", func(ctx context.Context, _ bool) error {
					return staging.ValidatePending(ctx)
				})
			})
		}
		if staging.scanWake != nil {
			uploads.Go(func() {
				s.runUploadWork(ctx, staging.scanWake, uploadRetryInterval, "upload scan", staging.scanPending)
			})
		}
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.safeSweep(ctx)
		}
	}
}

func (s *IdentityCleanupService) runUploadWork(ctx context.Context, wake <-chan struct{}, retryInterval time.Duration, activity string, work func(context.Context, bool) error) {
	ticker := time.NewTicker(retryInterval)
	defer ticker.Stop()
	s.safeUploadWork(ctx, activity, work, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			s.safeUploadWork(ctx, activity, work, false)
		case <-ticker.C:
			s.safeUploadWork(ctx, activity, work, true)
		}
	}
}

func (s *IdentityCleanupService) safeUploadWork(ctx context.Context, activity string, work func(context.Context, bool) error, retry bool) {
	defer func() {
		if recover() != nil {
			s.logger.Error("upload worker panic recovered", slog.String("worker", activity), slog.String("stack", string(debug.Stack())))
		}
	}()
	// Per-activity lease so each worker pass is exclusive across processes;
	// the names are stable slugs of the human-readable activity so the old
	// and the new container contend for the same row. Pass length is not
	// bounded by a known ceiling (a large upload backlog on slow storage),
	// so the lease renews while the pass runs and the pass stops if the
	// lease is lost mid-run.
	leaseName := jobLeaseUploadWorker + ":" + jobLeaseActivitySlug(activity)
	if _, err := s.leases.runExclusiveRenewing(ctx, leaseName, jobLeaseSweepTTL, func(workCtx context.Context) error {
		return work(workCtx, retry)
	}); err != nil && ctx.Err() == nil {
		s.logger.Error("upload worker pass failed", slog.String("worker", activity), slog.Any("error", err))
	}
}

// jobLeaseActivitySlug folds a worker's display activity into a stable
// lease-name suffix: letters and digits survive (lowercased), every other
// rune becomes a hyphen, repeated hyphens collapse, and the edges are
// trimmed. "KOReader EPUB indexing" and "upload validation" become
// "koreader-epub-indexing" and "upload-validation", so every process
// computes the same name.
func jobLeaseActivitySlug(activity string) string {
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, activity)
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	return strings.Trim(slug, "-")
}

// safeSweep runs one sweep behind a panic boundary. Individual table purges
// have their own narrower recovery; this outer guard protects the ticker loop
// from unexpected panics in sweep setup code, such as clock or cutoff
// calculation helpers.
func (s *IdentityCleanupService) safeSweep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("identity_cleanup: sweeper sweep panic recovered",
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())))
		}
	}()
	// The lease makes the sweep exclusive across processes: during a deploy
	// overlap only the lease holder purges, so the old and the new
	// container never run the same delete pass twice. The sweep length is
	// not bounded by a known ceiling, so the lease renews while the sweep
	// runs and the sweep's context cancels if the lease is lost mid-run —
	// the pass stops at its next database call instead of running on a
	// lease that now belongs to the successor.
	if _, err := s.leases.runExclusiveRenewing(ctx, jobLeaseIdentityCleanup, jobLeaseSweepTTL, func(sweepCtx context.Context) error {
		s.sweep(sweepCtx)
		return nil
	}); err != nil {
		if ctx.Err() == nil {
			s.logger.Error("identity_cleanup: sweep pass failed", slog.Any("error", err))
		}
	}
}

// Stop cancels the workers and waits, bounded by ctx, for them to exit.
// It returns ctx.Err() if ctx is cancelled before the workers drain.
// Stop is idempotent and safe to call when the service was never started (so a
// defer-Stop-before-Start pattern works).
func (s *IdentityCleanupService) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.started || s.stopped {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	cancel := s.cancelCtx
	doneCh := s.doneCh
	s.mu.Unlock()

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

// sweep purges each table independently: a failing or panicking purge is
// logged and the remaining purges still run, so one unhealthy repo cannot
// block the rest of the sweep.
func (s *IdentityCleanupService) sweep(ctx context.Context) {
	now := s.now()

	s.purge(ctx, "oidc_auth_states", func(ctx context.Context) (int64, error) {
		return s.oidc.DeleteExpired(ctx, now)
	})
	sessionCutoff := models.UnixTime{Time: now.Time.Add(-s.sessionRetention)}
	s.purge(ctx, "sessions", func(ctx context.Context) (int64, error) {
		return s.sessions.DeleteTerminalBefore(ctx, sessionCutoff)
	})
	invitationCutoff := models.UnixTime{Time: now.Time.Add(-s.invitationRetention)}
	s.purge(ctx, "invitations", func(ctx context.Context) (int64, error) {
		return s.invitations.DeleteTerminalBefore(ctx, invitationCutoff)
	})
	if s.koReaderProgress != nil {
		s.purge(ctx, "koreader_receipts", func(ctx context.Context) (int64, error) {
			return s.koReaderProgress.PruneKOReaderReceipts(ctx, now)
		})
	}
	if s.uploadStaging != nil {
		s.purge(ctx, "upload_sessions", s.uploadStaging.Cleanup)
	}
}

// purge runs one table's delete with panic recovery (rule 11) and structured
// logging. A recovered panic or returned error is logged at Error and does not
// propagate, so the caller continues with the next table.
func (s *IdentityCleanupService) purge(ctx context.Context, table string, fn func(context.Context) (int64, error)) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("identity_cleanup: purge panic recovered",
				slog.String("table", table),
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())))
		}
	}()

	deleted, err := fn(ctx)
	if err != nil {
		s.logger.Error("identity_cleanup: purge failed",
			slog.String("table", table),
			slog.Any("err", err))
		return
	}
	if deleted > 0 {
		s.logger.Info("identity_cleanup: purged rows",
			slog.String("table", table),
			slog.Int64("deleted", deleted))
	}
}
