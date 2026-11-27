package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
)

// EnrichmentJobsRepository persists bulk metadata enrichment job state.
//
// The repository enforces three invariants beyond the SQL CHECK constraints
// in migration 023_enrichment_jobs.sql:
//
//   - Status transitions are validated server-side. Illegal moves
//     (e.g. completed → running) return a Go-side error rather than
//     silently mutating the row. Legal transitions are documented on
//     legalTransition.
//   - CreateJob is atomic: the parent row + every per-book child row are
//     inserted in one transaction so a partial create cannot leave a job
//     with TotalBooks > len(child rows).
//   - MarkBookProcessed updates the child row AND the parent counters in
//     a single transaction so processed/succeeded/failed counts always
//     match the per-book outcomes.
//
// RepairOrphans is the boot-time companion to GetActiveJob: it rewrites
// any 'running' rows to 'failed' so a process restart cannot leave a
// permanently-stuck active job. See services.EnrichmentJobService.Start.
type EnrichmentJobsRepository struct {
	db *DB
}

// NewEnrichmentJobsRepository returns a repository backed by the given DB.
func NewEnrichmentJobsRepository(db *DB) *EnrichmentJobsRepository {
	return &EnrichmentJobsRepository{db: db}
}

// legalTransition reports whether moving a job from `from` to `to` is
// permitted. The state machine:
//
//	queued    → running, cancelled, failed
//	running   → completed, failed, cancelled
//	completed → (terminal)
//	failed    → (terminal)
//	cancelled → (terminal)
//
// Same-state transitions are rejected: callers that want to refresh a
// counter without changing status should use MarkBookProcessed (which
// does not transition the parent's status).
func legalTransition(from, to models.EnrichmentJobStatus) bool {
	if from == to {
		return false
	}
	switch from {
	case models.EnrichmentJobStatusQueued:
		return to == models.EnrichmentJobStatusRunning ||
			to == models.EnrichmentJobStatusCancelled ||
			to == models.EnrichmentJobStatusFailed
	case models.EnrichmentJobStatusRunning:
		return to == models.EnrichmentJobStatusCompleted ||
			to == models.EnrichmentJobStatusFailed ||
			to == models.EnrichmentJobStatusCancelled
	}
	return false
}

// CreateJob inserts an enrichment_jobs row and one enrichment_job_books
// child row per id in bookIDs. The whole operation is atomic: either every
// row is committed or none are.
//
// The job's Status is forced to 'queued' regardless of any caller-supplied
// value — callers that want a job to start immediately rely on the worker's
// notification channel, not on inserting a 'running' row directly.
//
// TotalBooks is set from len(bookIDs); the four counter columns are zeroed.
// CreatedAt is stamped to models.Now() if the caller did not provide one.
//
// Returns ErrInvalidArgument equivalent (a wrapped error) if bookIDs is
// empty — an enrichment job over zero books has no semantic meaning and
// would leave a permanently-zero job in the history.
func (r *EnrichmentJobsRepository) CreateJob(ctx context.Context, job *models.EnrichmentJob, bookIDs []int64) error {
	if job == nil {
		return fmt.Errorf("enrichment repo: create job: nil job")
	}
	if len(bookIDs) == 0 {
		return fmt.Errorf("enrichment repo: create job: bookIDs must not be empty")
	}
	for _, id := range bookIDs {
		if id <= 0 {
			return fmt.Errorf("enrichment repo: create job: bookIDs must be positive")
		}
	}

	// Every job belongs to exactly one library. A zero value defaults to the
	// shared default library so old binaries (and tests) that do not bind the
	// column keep working; a negative value is rejected.
	libraryID, err := defaultLibraryIDWhenUnset("enrichment jobs repository", job.LibraryID)
	if err != nil {
		return err
	}
	job.LibraryID = libraryID

	job.Status = models.EnrichmentJobStatusQueued
	job.TotalBooks = len(bookIDs)
	job.ProcessedBooks = 0
	job.SucceededBooks = 0
	job.FailedBooks = 0
	if job.CreatedAt.Time.IsZero() {
		job.CreatedAt = models.Now()
	}
	job.StartedAt = nil
	job.FinishedAt = nil
	job.LastError = nil

	filterJSON, err := json.Marshal(job.Filter)
	if err != nil {
		return fmt.Errorf("enrichment repo: marshal filter: %w", err)
	}

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("enrichment repo: begin create-job tx: %w", err)
	}
	defer tx.Rollback()

	var floorVal sql.NullFloat64
	if job.ConfidenceFloor != nil {
		floorVal = sql.NullFloat64{Float64: *job.ConfidenceFloor, Valid: true}
	}
	var strategyVal sql.NullString
	if job.MergeStrategy != nil && *job.MergeStrategy != "" {
		strategyVal = sql.NullString{String: *job.MergeStrategy, Valid: true}
	}
	insertJobQuery := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO enrichment_jobs (
			library_id, status, filter_json, total_books,
			processed_books, succeeded_books, failed_books,
			created_at, confidence_floor, merge_strategy
		) VALUES (?, ?, ?, ?, 0, 0, 0, ?, ?, ?)
		RETURNING id`)
	var jobID int64
	//#nosec G701 -- insertJobQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; job fields are still bound as parameters
	err = tx.QueryRowContext(ctx,
		insertJobQuery,
		job.LibraryID,
		string(job.Status),
		string(filterJSON),
		job.TotalBooks,
		job.CreatedAt,
		floorVal,
		strategyVal,
	).Scan(&jobID)
	if err != nil {
		// idx_enrichment_jobs_one_active (migration 024) is a partial
		// UNIQUE index that closes the GetActiveJob → CreateJob race
		// window: two goroutines that both observed "no active job"
		// race to insert, and the second hits the constraint. Surface
		// ErrDuplicate so the service layer can map it to
		// ErrJobInProgress with the existing job's id.
		if IsUniqueConstraintErr(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("enrichment repo: insert job: %w", err)
	}
	job.ID = jobID

	childInsertQuery := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO enrichment_job_books (job_id, book_id, status) VALUES (?, ?, 'pending')`)
	//#nosec G701 -- childInsertQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; job/book ids are still bound as parameters
	stmt, err := tx.PrepareContext(ctx, childInsertQuery)
	if err != nil {
		return fmt.Errorf("enrichment repo: prepare child insert: %w", err)
	}
	defer stmt.Close()

	for _, id := range bookIDs {
		if _, err := stmt.ExecContext(ctx, jobID, id); err != nil {
			return fmt.Errorf("enrichment repo: insert child row for book %d: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("enrichment repo: commit create-job tx: %w", err)
	}
	job.ComputeProgress()
	return nil
}

// MarkRunning transitions a 'queued' job to 'running' and stamps started_at.
// Returns ErrNotFound if the row does not exist; returns a transition error
// when the existing status is not 'queued'.
func (r *EnrichmentJobsRepository) MarkRunning(ctx context.Context, jobID int64) error {
	current, err := r.statusOf(ctx, jobID)
	if err != nil {
		return err
	}
	if !legalTransition(current, models.EnrichmentJobStatusRunning) {
		return fmt.Errorf("enrichment repo: cannot transition job %d from %s to running", jobID, current)
	}
	startedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs SET status='running', started_at=? WHERE id=? AND status='queued'`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	res, err := r.db.Writer().ExecContext(ctx, query, startedAt, jobID)
	if err != nil {
		return fmt.Errorf("enrichment repo: mark running: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("enrichment repo: mark running rows affected: %w", err)
	}
	if affected == 0 {
		// Race: another caller transitioned the row between our status
		// check and the UPDATE. Surface as a transition error so the
		// caller can refetch and decide.
		return fmt.Errorf("enrichment repo: job %d no longer in queued state", jobID)
	}
	return nil
}

// MarkBookProcessed updates one enrichment_job_books row AND the parent
// counters in a single transaction. status must be one of 'succeeded',
// 'failed', or 'skipped'; 'pending' is rejected (a processed book has by
// definition left the pending state).
//
// Failed and skipped rows can include errStr in the per-book history.
// Succeeded rows leave the error column empty.
func (r *EnrichmentJobsRepository) MarkBookProcessed(
	ctx context.Context,
	jobID, bookID int64,
	status models.EnrichmentJobBookStatus,
	errStr string,
) error {
	if !status.Valid() {
		return fmt.Errorf("enrichment repo: invalid book status %q", status)
	}
	if status == models.EnrichmentJobBookStatusPending {
		return fmt.Errorf("enrichment repo: mark-processed status must not be pending")
	}

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("enrichment repo: begin mark-processed tx: %w", err)
	}
	defer tx.Rollback()

	now := models.Now()
	var errVal sql.NullString
	// Failed rows record the underlying error; Skipped rows record an
	// optional "reason" string (e.g. low-confidence floor message)
	// using the same column. Succeeded rows leave the column NULL.
	if errStr != "" && (status == models.EnrichmentJobBookStatusFailed ||
		status == models.EnrichmentJobBookStatusSkipped) {
		errVal = sql.NullString{String: errStr, Valid: true}
	}

	childUpdateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_job_books
		   SET status=?, error=?, processed_at=?
		 WHERE job_id=? AND book_id=? AND status='pending'`)
	//#nosec G701 -- childUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	res, err := tx.ExecContext(ctx, childUpdateQuery,
		string(status), errVal, now, jobID, bookID,
	)
	if err != nil {
		return fmt.Errorf("enrichment repo: update child row: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("enrichment repo: child row rows affected: %w", err)
	}
	if affected == 0 {
		// Either the (job, book) pair does not exist or the row already
		// left pending state. The deferred rollback closes the empty
		// transaction without a commit, preserving idempotent processing.
		return nil
	}

	var succInc, failInc int
	switch status {
	case models.EnrichmentJobBookStatusSucceeded:
		succInc = 1
	case models.EnrichmentJobBookStatusFailed:
		failInc = 1
	}

	parentUpdateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs
		    SET processed_books = processed_books + 1,
		        succeeded_books = succeeded_books + ?,
		        failed_books    = failed_books    + ?
		  WHERE id = ?`)
	//#nosec G701 -- parentUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; counter increments and id are still bound as parameters
	if _, err := tx.ExecContext(ctx, parentUpdateQuery,
		succInc, failInc, jobID,
	); err != nil {
		return fmt.Errorf("enrichment repo: update parent counters: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("enrichment repo: commit mark-processed tx: %w", err)
	}
	return nil
}

// MarkJobCompleted moves a running or queued job to a terminal state and
// stamps finished_at. lastErr is persisted into last_error when non-nil
// (typical use: 'failed' status with a wrap-up error message).
//
// status must be one of 'completed', 'failed', or 'cancelled'. Other
// statuses return a transition error.
func (r *EnrichmentJobsRepository) MarkJobCompleted(
	ctx context.Context,
	jobID int64,
	status models.EnrichmentJobStatus,
	lastErr *string,
) error {
	if !status.IsTerminal() {
		return fmt.Errorf("enrichment repo: status %q is not terminal", status)
	}
	current, err := r.statusOf(ctx, jobID)
	if err != nil {
		return err
	}
	if !legalTransition(current, status) {
		return fmt.Errorf("enrichment repo: cannot transition job %d from %s to %s", jobID, current, status)
	}
	finishedAt := models.Now()
	var errVal sql.NullString
	if lastErr != nil && *lastErr != "" {
		errVal = sql.NullString{String: *lastErr, Valid: true}
	}
	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs
		    SET status=?, finished_at=?, last_error=?
		  WHERE id=? AND status=?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, string(status), finishedAt, errVal, jobID, string(current))
	if err != nil {
		return fmt.Errorf("enrichment repo: mark job completed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("enrichment repo: mark completed rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("enrichment repo: job %d is no longer %s", jobID, current)
	}
	return nil
}

// MarkJobAuditIncomplete records an unconfirmed per-book write or cancellation
// sweep. Pending rows remain available for inspection. A cancellation
// already written by the API keeps its status and finish time.
func (r *EnrichmentJobsRepository) MarkJobAuditIncomplete(ctx context.Context, jobID int64, cancelled bool, reason string) (models.EnrichmentJobStatus, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs
		    SET status=CASE
		            WHEN status IN ('failed','cancelled') THEN status
		            WHEN ? THEN 'cancelled'
		            ELSE 'failed' END,
		        finished_at=COALESCE(finished_at, ?), last_error=?
		  WHERE id=? AND (status IN ('running','cancelled') OR (status='failed' AND last_error=?))
		  RETURNING status`)
	var status models.EnrichmentJobStatus
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx, query, cancelled, models.Now(), reason, jobID, reason).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("enrichment repo: record incomplete audit: %w", err)
	}
	return status, nil
}

// CancelJob flips a queued or running job to 'cancelled'. Already-terminal
// jobs return a transition error; callers that want idempotent cancel
// semantics can ignore that error.
func (r *EnrichmentJobsRepository) CancelJob(ctx context.Context, jobID int64) error {
	current, err := r.statusOf(ctx, jobID)
	if err != nil {
		return err
	}
	if !legalTransition(current, models.EnrichmentJobStatusCancelled) {
		return fmt.Errorf("enrichment repo: cannot cancel job %d in state %s", jobID, current)
	}
	finishedAt := models.Now()
	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs SET status='cancelled', finished_at=? WHERE id=? AND status IN ('queued','running')`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, finishedAt, jobID)
	if err != nil {
		return fmt.Errorf("enrichment repo: cancel job: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("enrichment repo: cancel job rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("enrichment repo: job %d is no longer queued or running", jobID)
	}
	return nil
}

// GetActiveJob returns the single queued OR running job, or (nil, nil) when
// none exists. The single-active-job invariant is enforced at the service
// layer — Enqueue rejects when this method returns non-nil.
//
// If multiple active rows somehow exist (data corruption / out-of-band
// writes), the lowest-id row wins; the schema does not forbid the shape
// because the FK from queued+running back to a SINGLE row would require
// either a partial unique index or a trigger, both of which add cost
// without buying more than the application-level guard already provides.
func (r *EnrichmentJobsRepository) GetActiveJob(ctx context.Context) (*models.EnrichmentJob, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT ` + enrichmentJobColumns + `
		   FROM enrichment_jobs
		  WHERE status IN ('queued','running')
		  ORDER BY id ASC
		  LIMIT 1`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	row := r.db.Reader().QueryRowContext(ctx, query)
	job, err := scanEnrichmentJob(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return job, nil
}

// GetActiveJobForLibraries returns the single active (queued OR running) job
// whose library_id is in the supplied set, or (nil, nil) when none exists. It
// is the membership-scoped companion to GetActiveJob used by the API's
// GetActive handler for a non-instance-admin library_admin: because the
// single-active-job invariant is server-wide, a job active in a library the
// caller cannot administer is correctly hidden (returns nil, indistinguishable
// from "no active job"). An empty/nil id set returns (nil, nil) WITHOUT
// touching the database. The internal worker keeps using the unscoped
// GetActiveJob — it processes jobs from every library.
func (r *EnrichmentJobsRepository) GetActiveJobForLibraries(ctx context.Context, libraryIDs []int64) (*models.EnrichmentJob, error) {
	libraryIDs = libraryIDsIncludingLegacyDefault(libraryIDs)
	if len(libraryIDs) == 0 {
		return nil, nil
	}
	placeholders, args := int64InClauseArgs(libraryIDs)
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT ` + enrichmentJobColumns + ` FROM enrichment_jobs` +
			` WHERE status IN ('queued','running') AND library_id IN (` + placeholders + `)` +
			` ORDER BY id ASC LIMIT 1`)
	//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(libraryIDs); every library id is bound as a parameter, never interpolated
	row := r.db.Reader().QueryRowContext(ctx, query, args...)
	job, err := scanEnrichmentJob(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return job, nil
}

// GetJob returns the job with the given id. Returns ErrNotFound when the
// row does not exist.
func (r *EnrichmentJobsRepository) GetJob(ctx context.Context, jobID int64) (*models.EnrichmentJob, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT ` + enrichmentJobColumns + ` FROM enrichment_jobs WHERE id=?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, jobID)
	return scanEnrichmentJob(row)
}

// ListJobs returns a page of jobs ordered by created_at DESC and the total
// row count. The total count enables the UI's pagination controls without
// a separate request.
func (r *EnrichmentJobsRepository) ListJobs(ctx context.Context, limit, offset int) ([]models.EnrichmentJob, int, error) {
	limit, offset = normalizeUnboundedPagination(limit, offset, defaultPaginationLimit)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM enrichment_jobs`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: count jobs: %w", err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT ` + enrichmentJobColumns + `
		   FROM enrichment_jobs
		  ORDER BY created_at DESC, id DESC
		  LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: list jobs: %w", err)
	}
	defer rows.Close()

	var out []models.EnrichmentJob
	for rows.Next() {
		job, err := scanEnrichmentJobRows(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: iterate job rows: %w", err)
	}
	if out == nil {
		out = []models.EnrichmentJob{}
	}
	return out, total, nil
}

// ListJobsByLibraryIDs returns a page of jobs whose library_id is in the
// supplied set, ordered identically to ListJobs (created_at DESC, id DESC), and
// the total count for that filtered set. It is the membership-scoped read used
// when a non-instance-admin library_admin lists jobs: the library filter lives
// at the SQL layer so jobs in libraries the caller does not administer are never
// fetched. An empty/nil id set returns (empty slice, 0, nil) WITHOUT touching
// the database. A library admin administers a small number of libraries, so a
// single IN clause is sufficient — there is no cross-batch pagination here.
// Mirrors SyncRepository.ListEventsByLibraryIDs.
func (r *EnrichmentJobsRepository) ListJobsByLibraryIDs(ctx context.Context, libraryIDs []int64, limit, offset int) ([]models.EnrichmentJob, int, error) {
	libraryIDs = libraryIDsIncludingLegacyDefault(libraryIDs)
	if len(libraryIDs) == 0 {
		return []models.EnrichmentJob{}, 0, nil
	}
	limit, offset = normalizeUnboundedPagination(limit, offset, defaultPaginationLimit)

	placeholders, libArgs := int64InClauseArgs(libraryIDs)
	whereClause := ` WHERE library_id IN (` + placeholders + `)`
	countArgs := append([]any{}, libArgs...)
	queryArgs := append([]any{}, libArgs...)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM enrichment_jobs` + whereClause)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; library ids are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: count jobs by libraries: %w", err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT ` + enrichmentJobColumns + ` FROM enrichment_jobs` + whereClause +
			` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`)
	queryArgs = append(queryArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; library ids and pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: list jobs by libraries: %w", err)
	}
	defer rows.Close()

	var out []models.EnrichmentJob
	for rows.Next() {
		job, err := scanEnrichmentJobRows(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: iterate job-by-library rows: %w", err)
	}
	if out == nil {
		out = []models.EnrichmentJob{}
	}
	return out, total, nil
}

// ListJobBooks returns a page of per-book outcome rows for the given job
// and the total child count for that job. Ordering is by book_id ASC for
// stable paginate-and-render behavior in the UI.
func (r *EnrichmentJobsRepository) ListJobBooks(ctx context.Context, jobID int64, limit, offset int) ([]models.EnrichmentJobBook, int, error) {
	limit, offset = normalizeUnboundedPagination(limit, offset, 50)

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*) FROM enrichment_job_books WHERE job_id=?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; job id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, jobID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: count job books: %w", err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT job_id, book_id, status, error, processed_at
		   FROM enrichment_job_books
		  WHERE job_id=?
		  ORDER BY book_id ASC
		  LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; job id and pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, jobID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: list job books: %w", err)
	}
	defer rows.Close()

	var out []models.EnrichmentJobBook
	for rows.Next() {
		var b models.EnrichmentJobBook
		var errVal sql.NullString
		var processedAt sql.NullInt64
		if err := rows.Scan(&b.JobID, &b.BookID, &b.Status, &errVal, &processedAt); err != nil {
			return nil, 0, fmt.Errorf("enrichment repo: scan child row: %w", err)
		}
		if errVal.Valid {
			s := errVal.String
			b.Error = &s
		}
		if processedAt.Valid {
			ut := models.UnixTime{}
			if err := ut.Scan(processedAt.Int64); err != nil {
				return nil, 0, fmt.Errorf("enrichment repo: scan child processed_at: %w", err)
			}
			b.ProcessedAt = &ut
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("enrichment repo: iterate child rows: %w", err)
	}
	if out == nil {
		out = []models.EnrichmentJobBook{}
	}
	return out, total, nil
}

// ListPendingBookIDs returns every enrichment_job_books.book_id whose
// status is 'pending' for the given job, in book_id ASC order. Used by
// the worker to pick up the next batch of books at the start of each
// run (and after a process restart, where some pending rows may already
// exist on a 'queued' job).
func (r *EnrichmentJobsRepository) ListPendingBookIDs(ctx context.Context, jobID int64) ([]int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT book_id FROM enrichment_job_books
		  WHERE job_id=? AND status='pending'
		  ORDER BY book_id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; job id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, jobID)
	if err != nil {
		return nil, fmt.Errorf("enrichment repo: list pending book ids: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("enrichment repo: scan pending book id: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("enrichment repo: iterate pending book ids: %w", err)
	}
	return out, nil
}

// RepairOrphans rewrites every 'running' job to 'failed' with a fixed
// last_error message AND marks every still-pending child row of any
// orphaned job as 'skipped' so the per-book audit view never shows
// permanently-pending rows for a job whose process is gone. Returns the
// number of parent rows fixed. Called from
// services.EnrichmentJobService.Start at boot so a process restart cannot
// leave a permanently-stuck active job.
//
// 'queued' jobs are intentionally LEFT ALONE: a queued job can be picked
// up by the worker on the next start, and rewriting it to 'failed' would
// surprise operators who submitted a job seconds before a restart. The
// worker will mark it running normally.
//
// Both UPDATEs run in a single transaction so the parent and child
// rows transition atomically — a partial repair would leave the audit
// view inconsistent with the parent state.
func (r *EnrichmentJobsRepository) RepairOrphans(ctx context.Context) (int, error) {
	finishedAt := models.Now()
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: begin repair tx: %w", err)
	}
	defer tx.Rollback()

	parentUpdateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs
		    SET status='failed',
		        finished_at=?,
		        last_error='interrupted by process restart'
		  WHERE status='running'`)
	//#nosec G701 -- parentUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; finished_at is still bound as a parameter
	res, err := tx.ExecContext(ctx, parentUpdateQuery, finishedAt)
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: repair orphans: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: repair orphans rows affected: %w", err)
	}
	// Mark child rows of every now-failed job as skipped. We scope the
	// child UPDATE to jobs that are currently 'failed' AND whose
	// finished_at matches the sweep timestamp so we only touch the
	// rows this sweep just transitioned (idempotent across boots: a
	// previously-repaired job whose finished_at differs is left alone).
	if affected > 0 {
		childUpdateQuery := r.db.Dialect().RewritePlaceholders(
			`UPDATE enrichment_job_books
			    SET status='skipped', processed_at=?
			  WHERE status='pending'
			    AND job_id IN (
			        SELECT id FROM enrichment_jobs
			         WHERE status='failed' AND finished_at=?
			    )`)
		//#nosec G701 -- childUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; finished_at is still bound as a parameter (twice)
		if _, err := tx.ExecContext(ctx, childUpdateQuery,
			finishedAt, finishedAt,
		); err != nil {
			return 0, fmt.Errorf("enrichment repo: repair orphan child rows: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("enrichment repo: commit repair tx: %w", err)
	}
	return int(affected), nil
}

// MarkRemainingSkipped marks every still-pending child row of jobID as
// 'skipped' in a single bulk UPDATE and increments the parent's
// processed_books counter accordingly. Returns the number of child rows
// transitioned. Called by the service worker after wg.Wait() returns
// when cancellation was observed: at that point no per-book goroutine
// is still racing the per-row state, so the bulk write is unambiguous.
//
// Atomic: parent counter and child rows transition in one transaction.
// Idempotent: re-running on a job with no pending rows returns 0 with
// no side effects.
func (r *EnrichmentJobsRepository) MarkRemainingSkipped(ctx context.Context, jobID int64) (int, error) {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: begin mark-skipped tx: %w", err)
	}
	defer tx.Rollback()

	now := models.Now()
	childUpdateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_job_books
		    SET status='skipped', processed_at=?
		  WHERE job_id=? AND status='pending'`)
	//#nosec G701 -- childUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	res, err := tx.ExecContext(ctx, childUpdateQuery, now, jobID)
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: mark remaining skipped: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("enrichment repo: mark-skipped rows affected: %w", err)
	}
	if affected == 0 {
		// Empty no-op: short-circuit without committing the empty tx
		// so the deferred Rollback handles cleanup. Mirrors the
		// MarkBookProcessed no-op path.
		return 0, nil
	}
	parentUpdateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE enrichment_jobs
		    SET processed_books = processed_books + ?
		  WHERE id = ?`)
	//#nosec G701 -- parentUpdateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; values are still bound as parameters
	if _, err := tx.ExecContext(ctx, parentUpdateQuery, affected, jobID); err != nil {
		return 0, fmt.Errorf("enrichment repo: mark-skipped parent counter: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("enrichment repo: commit mark-skipped tx: %w", err)
	}
	return int(affected), nil
}

// statusOf returns the row's current status. Returns ErrNotFound when the
// row does not exist.
func (r *EnrichmentJobsRepository) statusOf(ctx context.Context, jobID int64) (models.EnrichmentJobStatus, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT status FROM enrichment_jobs WHERE id=?`)
	var s string
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, jobID).Scan(&s)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("enrichment repo: lookup status: %w", err)
	}
	return models.EnrichmentJobStatus(s), nil
}

// enrichmentJobColumns is the canonical SELECT projection used by every
// path that materializes a *models.EnrichmentJob. Adding a column is a
// three-touchpoint change: this constant, scanEnrichmentJob, and the
// Create/MarkBook/MarkJob INSERT/UPDATE statements above.
const enrichmentJobColumns = `id, library_id, status, filter_json,
		total_books, processed_books, succeeded_books, failed_books,
		created_at, started_at, finished_at, last_error,
		confidence_floor, merge_strategy`

// scanRow is the minimal interface satisfied by both *sql.Row and *sql.Rows
// for shared scan helpers.
type enrichmentScannable interface {
	Scan(dest ...any) error
}

// scanEnrichmentJob materializes a single job row from a *sql.Row. Returns
// ErrNotFound when the row does not exist.
func scanEnrichmentJob(row enrichmentScannable) (*models.EnrichmentJob, error) {
	job, err := scanEnrichmentJobRows(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return job, nil
}

// scanEnrichmentJobRows is the shared scan helper for *sql.Row and *sql.Rows.
// Caller is responsible for translating sql.ErrNoRows into ErrNotFound when
// the source is a *sql.Row.
func scanEnrichmentJobRows(scanner enrichmentScannable) (*models.EnrichmentJob, error) {
	var (
		job             models.EnrichmentJob
		statusStr       string
		filterJSON      string
		startedAt       sql.NullInt64
		finishedAt      sql.NullInt64
		lastErrStr      sql.NullString
		confidenceFloor sql.NullFloat64
		mergeStrategy   sql.NullString
	)
	if err := scanner.Scan(
		&job.ID,
		&job.LibraryID,
		&statusStr,
		&filterJSON,
		&job.TotalBooks,
		&job.ProcessedBooks,
		&job.SucceededBooks,
		&job.FailedBooks,
		&job.CreatedAt,
		&startedAt,
		&finishedAt,
		&lastErrStr,
		&confidenceFloor,
		&mergeStrategy,
	); err != nil {
		return nil, fmt.Errorf("enrichment repo: scan job row: %w", err)
	}
	job.LibraryID = models.NormalizeLibraryIDForRead(job.LibraryID)
	job.Status = models.EnrichmentJobStatus(statusStr)
	if startedAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(startedAt.Int64); err != nil {
			return nil, fmt.Errorf("enrichment repo: scan started_at: %w", err)
		}
		job.StartedAt = &ut
	}
	if finishedAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(finishedAt.Int64); err != nil {
			return nil, fmt.Errorf("enrichment repo: scan finished_at: %w", err)
		}
		job.FinishedAt = &ut
	}
	if lastErrStr.Valid {
		s := lastErrStr.String
		job.LastError = &s
	}
	if confidenceFloor.Valid {
		v := confidenceFloor.Float64
		job.ConfidenceFloor = &v
	}
	if mergeStrategy.Valid {
		s := mergeStrategy.String
		job.MergeStrategy = &s
	}
	if strings.TrimSpace(filterJSON) != "" {
		if err := json.Unmarshal([]byte(filterJSON), &job.Filter); err != nil {
			return nil, fmt.Errorf("enrichment repo: unmarshal filter: %w", err)
		}
	}
	job.ComputeProgress()
	return &job, nil
}
