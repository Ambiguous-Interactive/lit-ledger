package services

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// Job-lease names. One name per exclusive background job; the same names
// must be used by every process against the shared database so the old and
// the new container contend for the same row during a rolling deploy.
const (
	jobLeaseEnrichmentWorker = "enrichment-worker"
	jobLeaseCalibreSchedule  = "calibre-schedule" // suffixed ":<scheduleID>"
	jobLeaseSourceSync       = "source-sync"      // suffixed ":<configID>"
	jobLeaseIdentityCleanup  = "identity-cleanup"
	jobLeaseUploadWorker     = "upload-worker" // suffixed ":<activity slug>"
)

// jobLeaseSkipTTL bounds a cron-shaped lease whose work is already capped by
// the tick's own job timeout: the lease only has to outlast the tick plus
// its writeback, with a margin so the holder's release cannot race a steal.
const jobLeaseTickMargin = 30 * time.Second

// jobLeaseSweepTTL bounds the cleanup sweeps and upload worker passes. Both
// are bounded delete/validate passes over bounded tables; the TTL exists so
// a crashed holder cannot block the job forever.
const jobLeaseSweepTTL = 10 * time.Minute

// jobLeaseGuard hands a service its DB-backed exclusive-lease capability.
// A nil repository (the default: services constructed without
// [WithJobLeases]) keeps today's leaseless behavior so existing tests and
// embedded uses are untouched; production wiring always passes one.
type jobLeaseGuard struct {
	leases     *db.JobLeaseRepository
	ownerToken string
	logger     *slog.Logger
}

// newJobLeaseGuard builds the guard with a fresh process-unique owner
// token, so two services in one process (or one service restarted) never
// mistake another's lease row for their own.
func newJobLeaseGuard(leases *db.JobLeaseRepository, logger *slog.Logger) *jobLeaseGuard {
	if logger == nil {
		logger = discardLogger()
	}
	return &jobLeaseGuard{
		leases:     leases,
		ownerToken: uuid.NewString(),
		logger:     logger,
	}
}

// runExclusive acquires jobName's lease and runs fn only when the caller
// wins it. ran=false means another process holds the lease and fn was
// skipped — the deploy-overlap window working as intended. A DB-level
// acquire failure is returned so the caller's existing error path logs it;
// the work is then skipped, because a lease we cannot read is one we do
// not hold.
func (g *jobLeaseGuard) runExclusive(ctx context.Context, jobName string, ttl time.Duration, fn func(context.Context) error) (bool, error) {
	if g == nil || g.leases == nil {
		return true, fn(ctx)
	}
	acquired, err := g.leases.TryAcquire(ctx, jobName, g.ownerToken, ttl)
	if err != nil {
		return false, fmt.Errorf("acquiring lease %q: %w", jobName, err)
	}
	if !acquired {
		g.logger.Debug("job lease held by another process; skipping run",
			slog.String("job", jobName))
		return false, nil
	}
	defer g.release(ctx, jobName)
	return true, fn(ctx)
}

// runExclusiveRenewing is runExclusive for work with no known ceiling: the
// lease is renewed on a ticker for as long as fn runs, and fn's context is
// cancelled the moment a renewal fails — so a live holder keeps its lease
// indefinitely while a dead one stops renewing and the successor can steal
// the expired lease instead of waiting for the work to finish.
func (g *jobLeaseGuard) runExclusiveRenewing(ctx context.Context, jobName string, ttl time.Duration, fn func(ctx context.Context) error) (bool, error) {
	if g == nil || g.leases == nil {
		return true, fn(ctx)
	}
	acquired, err := g.leases.TryAcquire(ctx, jobName, g.ownerToken, ttl)
	if err != nil {
		return false, fmt.Errorf("acquiring lease %q: %w", jobName, err)
	}
	if !acquired {
		g.logger.Debug("job lease held by another process; skipping run",
			slog.String("job", jobName))
		return false, nil
	}
	defer g.release(ctx, jobName)

	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()
	renewInterval := ttl / 3
	if renewInterval < time.Millisecond {
		renewInterval = time.Millisecond
	}
	renewTicker := time.NewTicker(renewInterval)
	defer renewTicker.Stop()
	go func() {
		for {
			select {
			case <-workCtx.Done():
				return
			case <-renewTicker.C:
				// Bound every renewal call so a renewal that hangs cannot
				// stall the stop path for longer than the budget: the
				// budget is a fraction of the TTL with a one-second floor.
				// Exclusivity itself is enforced by the conditional
				// acquire — a late renewal against a stolen lease reports
				// lost — so the floor only bounds how long a wedged
				// renewal can delay the loss detection.
				renewBudget := ttl / 3
				if renewBudget < time.Second {
					renewBudget = time.Second
				}
				renewCtx, cancelRenew := context.WithTimeout(workCtx, renewBudget)
				renewed, renewErr := g.leases.Renew(renewCtx, jobName, g.ownerToken, ttl)
				cancelRenew()
				if renewErr != nil || !renewed {
					// Renewal failed (database refused or too slow), or the
					// lease was stolen: this process may no longer run the
					// job, so stop the pass at its next context boundary.
					g.logger.Warn("job lease lost mid-run; stopping the work",
						slog.String("job", jobName))
					cancelWork()
					return
				}
			}
		}
	}()
	return true, fn(workCtx)
}

// release gives the lease back immediately so the next acquirer (usually
// the surviving container after a deploy) does not wait out the TTL. The
// release context detaches from cancellation: a SIGTERM mid-tick must not
// strand the lease for ttl when one bounded write could have freed it.
func (g *jobLeaseGuard) release(ctx context.Context, jobName string) {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := g.leases.Release(releaseCtx, jobName, g.ownerToken); err != nil && releaseCtx.Err() == nil {
		g.logger.Warn("releasing job lease; it expires by ttl instead",
			slog.String("job", jobName), slog.Any("error", err))
	}
}

// jobLeaseSession is one held lease: acquire once, keep it renewed from a
// background ticker for the whole hold — so setup work between acquire and
// the first explicit renewal cannot let the lease lapse — and stop the
// renewal on release. A nil session (lost acquire or leaseless operation)
// means "do not run".
type jobLeaseSession struct {
	guard       *jobLeaseGuard
	jobName     string
	ttl         time.Duration
	stopRenewal context.CancelFunc
	renewDone   chan struct{}
}

// acquireJobLease returns a held session with its background renewal
// running, or nil when another process owns the job (or the service has no
// lease wiring, in which case the work runs leaseless for backward
// compatibility).
func (g *jobLeaseGuard) acquireJobLease(ctx context.Context, jobName string, ttl time.Duration) *jobLeaseSession {
	if g == nil || g.leases == nil {
		return &jobLeaseSession{}
	}
	acquired, err := g.leases.TryAcquire(ctx, jobName, g.ownerToken, ttl)
	if err != nil {
		g.logger.Warn("acquiring job lease; skipping this run",
			slog.String("job", jobName), slog.Any("error", err))
		return nil
	}
	if !acquired {
		g.logger.Debug("job lease held by another process; skipping run",
			slog.String("job", jobName))
		return nil
	}
	session := &jobLeaseSession{guard: g, jobName: jobName, ttl: ttl}
	session.startRenewal(ctx)
	return session
}

// startRenewal launches the session's renewal ticker: a third of the TTL
// per tick, so the lease never lapses while the holder is alive no matter
// how long the work between explicit renewals takes. A failed renewal
// stops the ticker; the loss itself is surfaced by the holder's next
// explicit renewal, which fences the work on ownership.
func (s *jobLeaseSession) startRenewal(ctx context.Context) {
	interval := s.ttl / 3
	if interval < time.Millisecond {
		interval = time.Millisecond
	}
	renewCtx, cancel := context.WithCancel(ctx)
	s.stopRenewal = cancel
	s.renewDone = make(chan struct{})
	ticker := time.NewTicker(interval)
	go func() {
		defer close(s.renewDone)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				budget := s.ttl / 3
				if budget < time.Second {
					budget = time.Second
				}
				budgetCtx, cancelBudget := context.WithTimeout(renewCtx, budget)
				renewed, renewErr := s.guard.leases.Renew(budgetCtx, s.jobName, s.guard.ownerToken, s.ttl)
				cancelBudget()
				if renewErr != nil || !renewed {
					s.guard.logger.Warn("job lease renewal failed; stopping the renewal ticker",
						slog.String("job", s.jobName))
					return
				}
			}
		}
	}()
}

// renew extends the session's lease; false means it was lost (stolen after
// the TTL, the DB refused, or the renewal could not complete within a
// fraction of the TTL) and the caller must stop the work. A leaseless
// session always reports renewal so the caller's behavior is unchanged.
func (s *jobLeaseSession) renew(ctx context.Context) bool {
	if s == nil || s.guard == nil {
		return true
	}
	// A renewal call that hangs must not stall the loss detection past all
	// bounds: cap it at a third of the TTL with a one-second floor. The
	// exclusivity contract does not depend on the budget — a late renewal
	// against a stolen lease reports lost — so the floor only bounds how
	// long a wedged renewal can delay the verdict.
	budget := s.ttl / 3
	if budget < time.Second {
		budget = time.Second
	}
	renewCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	renewed, err := s.guard.leases.Renew(renewCtx, s.jobName, s.guard.ownerToken, s.ttl)
	if err != nil {
		s.guard.logger.Warn("renewing job lease; stopping the run",
			slog.String("job", s.jobName), slog.Any("error", err))
		return false
	}
	if !renewed {
		s.guard.logger.Warn("job lease lost to another holder; stopping the run",
			slog.String("job", s.jobName))
	}
	return renewed
}

// release stops the background renewal and gives the lease back. Safe on a
// leaseless session.
func (s *jobLeaseSession) release(ctx context.Context) {
	if s == nil || s.guard == nil {
		return
	}
	if s.stopRenewal != nil {
		s.stopRenewal()
		<-s.renewDone
	}
	s.guard.release(ctx, s.jobName)
}
