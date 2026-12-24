package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	insertContentReportSQL = `
		INSERT INTO content_reports (
			library_id, book_id, reported_user_id, reporter_user_id, reason, status, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id, library_id, book_id, reported_user_id, reporter_user_id, reason, status,
			dismissed_by_user_id, dismissal_note, created_at, updated_at`

	selectContentReportByIDSQL = `
		SELECT id, library_id, book_id, reported_user_id, reporter_user_id, reason, status,
			dismissed_by_user_id, dismissal_note, created_at, updated_at
		FROM content_reports
		WHERE id = ?`

	// ListByLibrary returns OPEN reports only: the admin queue is the review
	// backlog, and dismissing a report retires it from the queue.
	selectOpenContentReportsByLibrarySQL = `
		SELECT r.id, r.library_id, r.book_id, r.reported_user_id, r.reporter_user_id, r.reason, r.status,
			r.dismissed_by_user_id, r.dismissal_note, r.created_at, r.updated_at,
			b.title, u.display_name
		FROM content_reports r
		LEFT JOIN books b ON b.id = r.book_id
		LEFT JOIN users u ON u.id = r.reported_user_id
		WHERE r.library_id = ? AND r.status = 'open'
		ORDER BY r.id DESC
		LIMIT ? OFFSET ?`

	countOpenContentReportsByLibrarySQL = `
		SELECT COUNT(*)
		FROM content_reports
		WHERE library_id = ? AND status = 'open'`

	// Dismiss updates ONLY the dismissal fields: the create-time scope,
	// subjects, reporter, reason, and created_at must survive untouched.
	dismissContentReportSQL = `
		UPDATE content_reports
		SET status = 'dismissed', dismissed_by_user_id = ?, dismissal_note = ?, updated_at = ?
		WHERE id = ? AND status = 'open'
		RETURNING id, library_id, book_id, reported_user_id, reporter_user_id, reason, status,
			dismissed_by_user_id, dismissal_note, created_at, updated_at`
)

// ContentReportRepository provides database operations for member-filed
// book and member reports awaiting library-admin review.
type ContentReportRepository struct {
	db *DB
}

// NewContentReportRepository returns a ContentReportRepository backed by the given DB.
func NewContentReportRepository(db *DB) *ContentReportRepository {
	return &ContentReportRepository{db: db}
}

// Create inserts a content report and returns the stored row. Status always
// starts 'open' — a report is never filed pre-dismissed — and the stored
// timestamps are write-time stamps, so callers cannot seed a backdated row.
func (r *ContentReportRepository) Create(ctx context.Context, report *models.ContentReport) (*models.ContentReport, error) {
	if err := requirePositiveLibraryID("content report repository", report.LibraryID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("content report repository", report.ReporterUserID); err != nil {
		return nil, err
	}
	if err := requireOptionalPositiveRefID("content report repository", "book", report.BookID); err != nil {
		return nil, err
	}
	if err := requireOptionalPositiveRefID("content report repository", "reported user", report.ReportedUserID); err != nil {
		return nil, err
	}

	now := models.Now()
	query := r.db.Dialect().RewritePlaceholders(insertContentReportSQL)
	var stored models.ContentReport
	var bookID, reportedUserID sql.NullInt64
	var dismissedByUserID sql.NullInt64
	var dismissalNote sql.NullString
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; report fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx, query,
		report.LibraryID,
		contentReportNullableInt64(report.BookID),
		contentReportNullableInt64(report.ReportedUserID),
		report.ReporterUserID,
		report.Reason,
		models.ContentReportStatusOpen,
		now,
		now,
	).Scan(
		&stored.ID, &stored.LibraryID, &bookID, &reportedUserID, &stored.ReporterUserID,
		&stored.Reason, &stored.Status, &dismissedByUserID, &dismissalNote,
		&stored.CreatedAt, &stored.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("creating content report: %w", err)
	}
	stored.BookID = contentReportInt64Ptr(bookID)
	stored.ReportedUserID = contentReportInt64Ptr(reportedUserID)
	stored.DismissedByUserID = contentReportInt64Ptr(dismissedByUserID)
	stored.DismissalNote = contentReportStringPtr(dismissalNote)
	return &stored, nil
}

// GetByID retrieves a content report by ID. A non-positive ID is not a
// database query: it returns ErrNotFound without touching the pool.
func (r *ContentReportRepository) GetByID(ctx context.Context, id int64) (*models.ContentReport, error) {
	if id <= 0 {
		return nil, ErrNotFound
	}
	query := r.db.Dialect().RewritePlaceholders(selectContentReportByIDSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; report id is still bound as a parameter
	report, err := scanContentReportRow(r.db.Reader().QueryRowContext(ctx, query, id))
	if err != nil {
		return nil, err
	}
	return report, nil
}

// ListByLibrary returns the library's OPEN reports newest-first (id DESC is
// the unique tie-breaker), paginated through the shared normalizer, joined
// with the reported book title and reported user display name. Both joins
// are LEFT JOINs, so reports whose subject row disappeared still list.
func (r *ContentReportRepository) ListByLibrary(ctx context.Context, libraryID int64, limit, offset int) ([]models.ContentReportView, error) {
	if err := requirePositiveLibraryID("content report repository", libraryID); err != nil {
		return nil, err
	}
	limit, offset = normalizePagination(limit, offset)

	query := r.db.Dialect().RewritePlaceholders(selectOpenContentReportsByLibrarySQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id and pagination bounds are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, libraryID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("listing content reports for library %d: %w", libraryID, err)
	}
	defer rows.Close()

	reports := []models.ContentReportView{}
	for rows.Next() {
		var report models.ContentReportView
		var bookID, reportedUserID, dismissedByUserID sql.NullInt64
		var dismissalNote, bookTitle, reportedUserName sql.NullString
		if err := rows.Scan(
			&report.ID, &report.LibraryID, &bookID, &reportedUserID, &report.ReporterUserID,
			&report.Reason, &report.Status, &dismissedByUserID, &dismissalNote,
			&report.CreatedAt, &report.UpdatedAt,
			&bookTitle, &reportedUserName,
		); err != nil {
			return nil, fmt.Errorf("scanning content report view: %w", err)
		}
		report.BookID = contentReportInt64Ptr(bookID)
		report.ReportedUserID = contentReportInt64Ptr(reportedUserID)
		report.DismissedByUserID = contentReportInt64Ptr(dismissedByUserID)
		report.DismissalNote = contentReportStringPtr(dismissalNote)
		report.BookTitle = contentReportStringPtr(bookTitle)
		report.ReportedUserName = contentReportStringPtr(reportedUserName)
		reports = append(reports, report)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating content report views: %w", err)
	}
	return reports, nil
}

// CountByLibrary returns the number of OPEN reports for the library — the
// total behind the ListByLibrary queue, for ListResponse metadata.
func (r *ContentReportRepository) CountByLibrary(ctx context.Context, libraryID int64) (int, error) {
	if err := requirePositiveLibraryID("content report repository", libraryID); err != nil {
		return 0, err
	}
	query := r.db.Dialect().RewritePlaceholders(countOpenContentReportsByLibrarySQL)
	var count int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, libraryID).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting content reports for library %d: %w", libraryID, err)
	}
	return int(count), nil
}

// Dismiss closes a report in ONE update that returns the stored row: status
// flips to 'dismissed' and only the dismissing admin, the note, and the
// update stamp change — scope, subjects, reporter, reason, and created_at
// are never rewritten. An empty note stores SQL NULL, not an empty string.
// A report deleted between the caller's read and this write answers
// ErrNotFound.
// Dismiss transitions one open report to dismissed, recording the admin and
// an optional note. The update is conditional on the row still being open,
// so two racing dismissals cannot overwrite the first admin's actor/note:
// the loser observes the winner's dismissal and returns it with changed
// false, which callers use to skip duplicate audit rows.
func (r *ContentReportRepository) Dismiss(ctx context.Context, reportID, dismissedByUserID int64, note string) (*models.ContentReport, bool, error) {
	if reportID <= 0 {
		return nil, false, ErrNotFound
	}
	if err := requirePositiveUserID("content report repository", dismissedByUserID); err != nil {
		return nil, false, err
	}

	query := r.db.Dialect().RewritePlaceholders(dismissContentReportSQL)
	var stored models.ContentReport
	var bookID, reportedUserID sql.NullInt64
	var noteArg sql.NullString
	if note != "" {
		noteArg = sql.NullString{String: note, Valid: true}
	}
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; report id, admin id, and note are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx, query,
		dismissedByUserID,
		noteArg,
		models.Now(),
		reportID,
	).Scan(
		&stored.ID, &stored.LibraryID, &bookID, &reportedUserID, &stored.ReporterUserID,
		&stored.Reason, &stored.Status, &stored.DismissedByUserID, &stored.DismissalNote,
		&stored.CreatedAt, &stored.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		// The dismissal is conditional on status = 'open': a zero-row result
		// means either the report is gone (ErrNotFound) or another admin
		// dismissed it first. The existing dismissal is authoritative —
		// never overwritten by a racing second call.
		existing, getErr := r.GetByID(ctx, reportID)
		if getErr != nil {
			return nil, false, ErrNotFound
		}
		return existing, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("dismissing content report %d: %w", reportID, err)
	}
	stored.BookID = contentReportInt64Ptr(bookID)
	stored.ReportedUserID = contentReportInt64Ptr(reportedUserID)
	return &stored, true, nil
}

// contentReportRowScanner is the row surface shared by *sql.Row.
type contentReportRowScanner interface {
	Scan(dest ...any) error
}

// scanContentReportRow reads one content_reports row into a model, mapping
// SQL NULL subjects and dismissal fields onto nil pointers.
func scanContentReportRow(row contentReportRowScanner) (*models.ContentReport, error) {
	var report models.ContentReport
	var bookID, reportedUserID, dismissedByUserID sql.NullInt64
	var dismissalNote sql.NullString
	//#nosec G701 -- scanning repository-owned SQL results; no caller data is interpolated
	err := row.Scan(
		&report.ID, &report.LibraryID, &bookID, &reportedUserID, &report.ReporterUserID,
		&report.Reason, &report.Status, &dismissedByUserID, &dismissalNote,
		&report.CreatedAt, &report.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning content report: %w", err)
	}
	report.BookID = contentReportInt64Ptr(bookID)
	report.ReportedUserID = contentReportInt64Ptr(reportedUserID)
	report.DismissedByUserID = contentReportInt64Ptr(dismissedByUserID)
	report.DismissalNote = contentReportStringPtr(dismissalNote)
	return &report, nil
}

// requireOptionalPositiveRefID fails fast when an optional subject pointer
// is set but carries a non-positive id — an explicit zero is never a valid
// subject reference.
func requireOptionalPositiveRefID(repository, subject string, id *int64) error {
	if id != nil && *id <= 0 {
		return fmt.Errorf("%s: optional %s id must be positive when set, got %d", repository, subject, *id)
	}
	return nil
}

// contentReportNullableInt64 converts an optional id pointer into a bindable
// NULL-able argument.
func contentReportNullableInt64(id *int64) sql.NullInt64 {
	if id == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *id, Valid: true}
}

// contentReportInt64Ptr resolves a scanned nullable id column into a nil
// pointer.
func contentReportInt64Ptr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	id := value.Int64
	return &id
}

// contentReportStringPtr resolves a scanned nullable text column into a nil
// pointer.
func contentReportStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	text := value.String
	return &text
}
