package db

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// acquireJobLeaseHeadSQL is the single source of truth for the
// exclusive-lease acquire statement's INSERT head. The conditional upsert is
// the whole locking protocol: INSERT when no row exists yet, and
// ON CONFLICT overwrite the row only when the stored lease has expired, so
// an unexpired holder can never lose the lease to a racing acquirer.
// `excluded` and the `WHERE` tail are valid in both SQLite (3.24+) and
// Postgres (9.5+), keeping one portable statement.
const acquireJobLeaseHeadSQL = `
INSERT INTO job_leases (job_name, owner_token, expires_at)
VALUES (?, ?, ?)
`

// renewJobLeaseSQL extends only the caller's own lease; a stolen or released
// lease no longer matches owner_token, so the write affects zero rows.
const renewJobLeaseSQL = `
UPDATE job_leases
SET expires_at = ?
WHERE job_name = ? AND owner_token = ?`

// releaseJobLeaseSQL deletes only the caller's own lease; rows held by
// another process are left untouched.
const releaseJobLeaseSQL = `
DELETE FROM job_leases
WHERE job_name = ? AND owner_token = ?`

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
// process owns the job and this caller must skip its run.
func (r *JobLeaseRepository) TryAcquire(ctx context.Context, jobName, ownerToken string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(jobName, ownerToken, ttl); err != nil {
		return false, err
	}
	now := time.Now().UnixMilli()
	query := r.db.Dialect().RewritePlaceholders(
		acquireJobLeaseHeadSQL + r.db.Dialect().OnConflictDoUpdate(
			" (job_name)",
			"owner_token = excluded.owner_token, expires_at = excluded.expires_at WHERE job_leases.expires_at <= ?",
		),
	)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; every value is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, jobName, ownerToken, now+ttl.Milliseconds(), now)
	if err != nil {
		return false, fmt.Errorf("acquiring job lease %q: %w", jobName, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reading job lease %q acquire result: %w", jobName, err)
	}
	return affected == 1, nil
}

// Renew extends the caller's lease to now+ttl and reports whether it still
// belongs to ownerToken. renewed=false means the lease was lost (stolen
// after expiry, or released); the caller must stop the job run.
func (r *JobLeaseRepository) Renew(ctx context.Context, jobName, ownerToken string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(jobName, ownerToken, ttl); err != nil {
		return false, err
	}
	now := time.Now().UnixMilli()
	query := r.db.Dialect().RewritePlaceholders(renewJobLeaseSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; every value is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, now+ttl.Milliseconds(), jobName, ownerToken)
	if err != nil {
		return false, fmt.Errorf("renewing job lease %q: %w", jobName, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reading job lease %q renew result: %w", jobName, err)
	}
	return affected == 1, nil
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
