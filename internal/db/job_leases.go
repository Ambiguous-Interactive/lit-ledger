package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// acquireJobLeaseHeadSQL is the single source of truth for the
// exclusive-lease acquire statement's INSERT head. The conditional upsert is
// the whole locking protocol: INSERT when no row exists yet, and
// ON CONFLICT overwrite the row only when the stored lease has expired, so
// an unexpired holder can never lose the lease to a racing acquirer. The %s
// tokens are the lease clock expressions — see leaseClock. `excluded` and
// the `WHERE` tail are valid in both SQLite (3.24+) and Postgres (9.5+),
// keeping one portable statement shape.
const acquireJobLeaseHeadSQL = `
INSERT INTO job_leases (job_name, owner_token, expires_at)
VALUES (?, ?, %s + ?)
`

// renewJobLeaseSQL extends only the caller's own lease; a stolen or released
// lease no longer matches owner_token, so the write affects zero rows. The
// %s token is the lease clock expression.
const renewJobLeaseSQL = `
UPDATE job_leases
SET expires_at = %s + ?
WHERE job_name = ? AND owner_token = ?`

// releaseJobLeaseSQL deletes only the caller's own lease; rows held by
// another process are left untouched.
const releaseJobLeaseSQL = `
DELETE FROM job_leases
WHERE job_name = ? AND owner_token = ?`

// leaseClock reads the lease clock in unix milliseconds. On Postgres the
// database's clock is authoritative: the deploy topology is multi-host, and
// two containers comparing one row's expiry with their own host clocks
// could disagree by their skew — a fast clock would steal a live lease and
// double-run the job. SQLite is the single-node dialect by contract, so the
// shared host clock is the only clock and binds as a parameter.
//
// expiryArgs returns the bound values for an "expires_at = clock + ttl"
// operand: SQLite binds now and ttl separately, Postgres binds only the ttl
// (the expression supplies now). compareArgs returns the extra "now" value
// the conditional acquire's WHERE tail needs on SQLite; on Postgres the
// expression supplies it.
type leaseClock struct {
	nowExpr string
}

func newLeaseClock(d dialect.Dialect) leaseClock {
	if d.Name() == dialect.NamePostgres {
		// clock_timestamp(), not now(): now() is frozen at the transaction
		// start, so an acquire that waits on a conflicting row lock would
		// compute its expiry from a stale clock and could hand out an
		// already-expired lease. clock_timestamp() reads the wall clock at
		// statement execution.
		return leaseClock{nowExpr: "(extract(epoch from clock_timestamp()) * 1000)::bigint"}
	}
	return leaseClock{nowExpr: "?"}
}

func (c leaseClock) expiryArgs(d dialect.Dialect, ttl time.Duration) []any {
	if d.Name() == dialect.NamePostgres {
		return []any{leaseTTLToMillis(ttl)}
	}
	now := time.Now().UnixMilli()
	return []any{now, leaseTTLToMillis(ttl)}
}

// leaseTTLToMillis converts a validated positive TTL to whole milliseconds,
// rounding sub-millisecond TTLs UP so a lease never stores an expiry that
// has already passed at the moment of the write.
func leaseTTLToMillis(ttl time.Duration) int64 {
	ms := ttl.Milliseconds()
	if ms < 1 {
		return 1
	}
	return ms
}

func (c leaseClock) compareArgs(d dialect.Dialect) []any {
	if d.Name() == dialect.NamePostgres {
		return nil
	}
	return []any{time.Now().UnixMilli()}
}

// JobLeaseRepository hands out exclusive, TTL-bounded leases for background
// jobs. During a rolling deploy the old and the new container both run
// in-process tickers; the lease row in the shared database is what stops
// them from running the same side effects twice. A lease is a hint with a
// deadline, not a lock: the TTL must outlast the longest expected job run,
// and a crashed holder's lease is stolen after it expires.
type JobLeaseRepository struct {
	db *DB
}

// NewJobLeaseRepository returns a JobLeaseRepository backed by the given DB.
func NewJobLeaseRepository(db *DB) *JobLeaseRepository {
	return &JobLeaseRepository{db: db}
}

// validateLeaseArgs rejects the lease identities that would otherwise
// silently collide (an empty job name or owner token would let unrelated
// callers share or steal one another's rows) and non-positive TTLs that
// would expire before the acquire is even observed.
func validateLeaseArgs(jobName, ownerToken string, ttl time.Duration) error {
	switch {
	case jobName == "":
		return errors.New("job lease: job name must not be empty")
	case ownerToken == "":
		return errors.New("job lease: owner token must not be empty")
	case ttl <= 0:
		return errors.New("job lease: ttl must be positive")
	}
	return nil
}

// TryAcquire grants the named job's lease to ownerToken for ttl when it is
// free or held by an expired lease, and reports whether the caller now owns
// it. A live (unexpired) holder always wins: acquired=false means another
// process owns the job and this caller must skip its run. Expiry is judged
// by the database's clock on Postgres (see leaseClock) so host clock skew
// cannot steal a live lease.
func (r *JobLeaseRepository) TryAcquire(ctx context.Context, jobName, ownerToken string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(jobName, ownerToken, ttl); err != nil {
		return false, err
	}
	d := r.db.Dialect()
	clock := newLeaseClock(d)
	query := d.RewritePlaceholders(
		fmt.Sprintf(acquireJobLeaseHeadSQL, clock.nowExpr) + r.db.Dialect().OnConflictDoUpdate(
			" (job_name)",
			"owner_token = excluded.owner_token, expires_at = excluded.expires_at WHERE job_leases.expires_at <= "+clock.nowExpr,
		),
	)
	args := append([]any{jobName, ownerToken}, append(clock.expiryArgs(d, ttl), clock.compareArgs(d)...)...)
	start := time.Now()
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; every value is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("acquiring job lease %q: %w", jobName, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reading job lease %q acquire result: %w", jobName, err)
	}
	if affected != 1 {
		return false, nil
	}
	// On SQLite the stored expiry was sampled before the write: a busy wait
	// on the single writer longer than the TTL would store an expiry that
	// has already passed while still reporting acquired=true — the exact
	// double-run this table exists to prevent. Re-extend from the current
	// clock; losing that renewal means someone took over during the wait,
	// and the caller must not run the job. On Postgres the clock lives in
	// the statement, so the commit-time now() already covers the wait.
	if d.Name() != dialect.NamePostgres && time.Since(start) > storedTTL(ttl) {
		return r.Renew(ctx, jobName, ownerToken, ttl)
	}
	return true, nil
}

// storedTTL is the TTL actually persisted by expiryArgs: whole
// milliseconds, rounded up. The slow-write checks compare elapsed time
// against this, not the raw duration, so a sub-millisecond TTL's 1ms
// floor is what "outlived the TTL" means.
func storedTTL(ttl time.Duration) time.Duration {
	return time.Duration(leaseTTLToMillis(ttl)) * time.Millisecond
}

// Renew extends the caller's lease to clockNow+ttl and reports whether it
// still belongs to ownerToken. renewed=false means the lease was lost
// (stolen after expiry, or released); the caller must stop the job run.
// Expiry is judged by the database's clock on Postgres (see leaseClock).
func (r *JobLeaseRepository) Renew(ctx context.Context, jobName, ownerToken string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(jobName, ownerToken, ttl); err != nil {
		return false, err
	}
	d := r.db.Dialect()
	clock := newLeaseClock(d)
	query := d.RewritePlaceholders(fmt.Sprintf(renewJobLeaseSQL, clock.nowExpr))
	args := append(clock.expiryArgs(d, ttl), jobName, ownerToken)
	start := time.Now()
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; every value is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("renewing job lease %q: %w", jobName, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reading job lease %q renew result: %w", jobName, err)
	}
	if affected != 1 {
		return false, nil
	}
	// On SQLite the stored expiry was sampled before the write: a writer
	// lock that blocked longer than the TTL stored an already-past expiry
	// while reporting renewed=true — the successor can steal the lease
	// while the original job keeps running. A renewal that outlived its own
	// stored TTL is therefore a loss, not a success; the caller stops the
	// work and the successor owns the next window. On Postgres the clock
	// lives in the statement, so the commit-time clock_timestamp() already
	// covers the wait.
	if d.Name() != dialect.NamePostgres && time.Since(start) > storedTTL(ttl) {
		return false, nil
	}
	return true, nil
}

// Release gives up the caller's lease so the next acquirer can take the job
// immediately instead of waiting for the TTL. It is owner-scoped and
// idempotent: releasing a lease this process does not hold changes nothing.
func (r *JobLeaseRepository) Release(ctx context.Context, jobName, ownerToken string) error {
	if jobName == "" {
		return errors.New("job lease: job name must not be empty")
	}
	if ownerToken == "" {
		return errors.New("job lease: owner token must not be empty")
	}
	query := r.db.Dialect().RewritePlaceholders(releaseJobLeaseSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; every value is still bound as a parameter
	if _, err := r.db.Writer().ExecContext(ctx, query, jobName, ownerToken); err != nil {
		return fmt.Errorf("releasing job lease %q: %w", jobName, err)
	}
	return nil
}
