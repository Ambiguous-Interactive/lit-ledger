package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// LoanRepository provides database operations for loans.
type LoanRepository struct {
	db *DB
}

// NewLoanRepository returns a LoanRepository backed by the given DB.
func NewLoanRepository(db *DB) *LoanRepository {
	return &LoanRepository{db: db}
}

// Create inserts a new loan and returns its ID.
//
// Uses portable `INSERT ... RETURNING id` instead of `LastInsertId` so the
// repository works against Postgres (lib/pq does not support
// `Result.LastInsertId`) while remaining valid SQLite ≥ 3.35 syntax.
func (r *LoanRepository) Create(ctx context.Context, loan *models.Loan) (int64, error) {
	if loan.CreatedAt.Time.IsZero() {
		loan.CreatedAt = models.Now()
	}
	if loan.DateOut.Time.IsZero() {
		loan.DateOut = models.Now()
	}

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO loans (book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; loan fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		loan.BookInstanceID,
		loan.ContactID,
		loan.Type,
		loan.DateOut,
		nullUnixTime(loan.ExpectedReturnDate),
		nullUnixTime(loan.ActualReturnDate),
		nullString(loan.Notes),
		loan.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting loan: %w", err)
	}

	loan.ID = id
	return id, nil
}

// GetByID retrieves a single loan by ID.
func (r *LoanRepository) GetByID(ctx context.Context, id int64) (*models.Loan, error) {
	var l models.Loan
	var expectedReturn, actualReturn sql.NullInt64
	var notes sql.NullString

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&l.ID, &l.BookInstanceID, &l.ContactID, &l.Type, &l.DateOut,
		&expectedReturn, &actualReturn, &notes, &l.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning loan: %w", err)
	}

	l.ExpectedReturnDate = toUnixTimePtr(expectedReturn)
	l.ActualReturnDate = toUnixTimePtr(actualReturn)
	l.Notes = notes.String
	return &l, nil
}

// GetByIDVisibleToUser retrieves a loan only when its book is in a library
// where userID has an active membership.
func (r *LoanRepository) GetByIDVisibleToUser(ctx context.Context, id, userID int64) (*models.Loan, error) {
	if err := requirePositiveUserID("LoanRepository.GetByIDVisibleToUser", userID); err != nil {
		return nil, err
	}
	var l models.Loan
	var expectedReturn, actualReturn sql.NullInt64
	var notes sql.NullString

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT l.id, l.book_instance_id, l.contact_id, l.type, l.date_out, l.expected_return_date, l.actual_return_date, l.notes, l.created_at
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE l.id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	args := appendBookVisibleToUserArgs([]any{id}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(
		&l.ID, &l.BookInstanceID, &l.ContactID, &l.Type, &l.DateOut,
		&expectedReturn, &actualReturn, &notes, &l.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning visible loan: %w", err)
	}

	l.ExpectedReturnDate = toUnixTimePtr(expectedReturn)
	l.ActualReturnDate = toUnixTimePtr(actualReturn)
	l.Notes = notes.String
	return &l, nil
}

// GetBookIDByLoanID returns the parent book id for a loan.
func (r *LoanRepository) GetBookIDByLoanID(ctx context.Context, id int64) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT e.book_id
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		WHERE l.id = ?`)
	var bookID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("resolving loan book id: %w", err)
	}
	return bookID, nil
}

// GetBookIDByBookInstanceID returns the parent book id for a book instance.
func (r *LoanRepository) GetBookIDByBookInstanceID(ctx context.Context, bookInstanceID int64) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT e.book_id
		FROM book_instances bi
		JOIN editions e ON e.id = bi.edition_id
		WHERE bi.id = ?`)
	var bookID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book instance id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, bookInstanceID).Scan(&bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("resolving book instance book id: %w", err)
	}
	return bookID, nil
}

// ListByContact retrieves all loans for a given contact, ordered by
// date_out DESC (newest loans first).
func (r *LoanRepository) ListByContact(ctx context.Context, contactID int64) ([]models.Loan, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE contact_id = ? ORDER BY date_out DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; contact id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, contactID)
	if err != nil {
		return nil, fmt.Errorf("listing loans by contact: %w", err)
	}
	defer rows.Close()

	return scanLoanRows(rows)
}

// ListByContactVisibleToUser retrieves loans for a contact, restricted to
// books in libraries where userID has an active membership.
func (r *LoanRepository) ListByContactVisibleToUser(ctx context.Context, contactID, userID int64) ([]models.Loan, error) {
	if err := requirePositiveUserID("LoanRepository.ListByContactVisibleToUser", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT l.id, l.book_instance_id, l.contact_id, l.type, l.date_out, l.expected_return_date, l.actual_return_date, l.notes, l.created_at
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE l.contact_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY l.date_out DESC, l.id DESC`)
	args := appendBookVisibleToUserArgs([]any{contactID}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; contact id and user id are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing visible loans by contact: %w", err)
	}
	defer rows.Close()

	return scanLoanRows(rows)
}

// ListByBook retrieves all loans for book instances belonging to the given
// book, ordered by date_out DESC (newest loans first).
func (r *LoanRepository) ListByBook(ctx context.Context, bookID int64) ([]models.Loan, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT l.id, l.book_instance_id, l.contact_id, l.type, l.date_out, l.expected_return_date, l.actual_return_date, l.notes, l.created_at
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		WHERE e.book_id = ?
		ORDER BY l.date_out DESC, l.id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing loans by book: %w", err)
	}
	defer rows.Close()

	return scanLoanRows(rows)
}

// ListActive retrieves all active loans (rows with actual_return_date IS NULL),
// ordered by date_out DESC, with SQL-level pagination. Returns the page slice
// plus the total active-loan count so callers can render pagination controls.
//
// limit is clamped to [1, 1000] to mirror the API layer's parsePagination
// bounds and prevent a malformed caller from forcing an unbounded scan; offset
// is clamped to [0, ∞). The total counter and page rows are read inside one
// read-only transaction so both values come from the same snapshot.
func (r *LoanRepository) ListActive(ctx context.Context, limit, offset int) ([]models.Loan, int, error) {
	limit, offset = normalizePagination(limit, offset)

	tx, err := r.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("beginning active-loans snapshot tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*) FROM loans WHERE actual_return_date IS NULL`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; it takes no bound parameters
	if err := tx.QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting active loans: %w", err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE actual_return_date IS NULL ORDER BY date_out DESC, id DESC LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := tx.QueryContext(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing active loans (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	loans, err := scanLoanRows(rows)
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("committing active-loans snapshot tx: %w", err)
	}
	return loans, total, nil
}

// ListActiveVisibleToUser retrieves active loans restricted to books in
// libraries where userID has an active membership.
func (r *LoanRepository) ListActiveVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.Loan, int, error) {
	if err := requirePositiveUserID("LoanRepository.ListActiveVisibleToUser", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	tx, err := r.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("beginning visible active-loans snapshot tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*)
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE l.actual_return_date IS NULL AND ` + bookVisibleToUserCondition("b.library_id"))
	countArgs := appendBookVisibleToUserArgs(nil, userID)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible active loans: %w", err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT l.id, l.book_instance_id, l.contact_id, l.type, l.date_out, l.expected_return_date, l.actual_return_date, l.notes, l.created_at
		FROM loans l
		JOIN book_instances bi ON bi.id = l.book_instance_id
		JOIN editions e ON e.id = bi.edition_id
		JOIN books b ON b.id = e.book_id
		WHERE l.actual_return_date IS NULL AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY l.date_out DESC, l.id DESC LIMIT ? OFFSET ?`)
	listArgs := appendBookVisibleToUserArgs(nil, userID)
	listArgs = append(listArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination and user id are still bound as parameters
	rows, err := tx.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible active loans (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	loans, err := scanLoanRows(rows)
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("committing visible active-loans snapshot tx: %w", err)
	}
	return loans, total, nil
}

// Return sets the actual_return_date for a loan.
// The UPDATE only matches loans that have not yet been returned (actual_return_date IS NULL).
func (r *LoanRepository) Return(ctx context.Context, id int64, returnDate models.UnixTime) error {
	updateQuery := r.db.Dialect().RewritePlaceholders(
		`UPDATE loans SET actual_return_date = ? WHERE id = ? AND actual_return_date IS NULL`)
	//#nosec G701 -- updateQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; returnDate and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, updateQuery, returnDate, id)
	if err != nil {
		return fmt.Errorf("returning loan: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		// Check if loan exists at all so the caller gets the right sentinel
		// (ErrAlreadyReturned vs ErrNotFound).
		// EXISTS is portable to SQLite and Postgres; the probe runs through
		// the dialect placeholder rewriter alongside the UPDATE.
		existsQuery := r.db.Dialect().RewritePlaceholders(
			"SELECT EXISTS(SELECT 1 FROM loans WHERE id = ?)")
		var exists bool
		//#nosec G701 -- existsQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
		err := r.db.Reader().QueryRowContext(ctx, existsQuery, id).Scan(&exists)
		if err != nil {
			return fmt.Errorf("checking loan existence: %w", err)
		}
		if exists {
			return fmt.Errorf("loan %d: %w", id, ErrAlreadyReturned)
		}
		return fmt.Errorf("loan %d: %w", id, ErrNotFound)
	}
	return nil
}

// scanLoanRows scans multiple loan rows from *sql.Rows.
func scanLoanRows(rows *sql.Rows) ([]models.Loan, error) {
	var loans []models.Loan
	for rows.Next() {
		var l models.Loan
		var expectedReturn, actualReturn sql.NullInt64
		var notes sql.NullString

		if err := rows.Scan(
			&l.ID, &l.BookInstanceID, &l.ContactID, &l.Type, &l.DateOut,
			&expectedReturn, &actualReturn, &notes, &l.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning loan row: %w", err)
		}

		l.ExpectedReturnDate = toUnixTimePtr(expectedReturn)
		l.ActualReturnDate = toUnixTimePtr(actualReturn)
		l.Notes = notes.String
		loans = append(loans, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating loan rows: %w", err)
	}
	return loans, nil
}

// nullUnixTime converts a *models.UnixTime to a driver.Value-compatible value.
// Returns nil if the pointer is nil or the time is zero.
func nullUnixTime(t *models.UnixTime) interface{} {
	if t == nil || t.Time.IsZero() {
		return nil
	}
	return t.Time.UnixMilli()
}

// toUnixTimePtr converts a sql.NullInt64 to a *models.UnixTime.
func toUnixTimePtr(n sql.NullInt64) *models.UnixTime {
	if !n.Valid {
		return nil
	}
	ut := models.UnixTime{Time: time.UnixMilli(n.Int64).UTC()}
	return &ut
}
