package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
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
func (r *LoanRepository) Create(ctx context.Context, loan *models.Loan) (int64, error) {
	if loan.CreatedAt.Time.IsZero() {
		loan.CreatedAt = models.Now()
	}
	if loan.DateOut.Time.IsZero() {
		loan.DateOut = models.Now()
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO loans (book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		loan.BookInstanceID,
		loan.ContactID,
		loan.Type,
		loan.DateOut,
		nullUnixTime(loan.ExpectedReturnDate),
		nullUnixTime(loan.ActualReturnDate),
		nullString(loan.Notes),
		loan.CreatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting loan: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	loan.ID = id
	return id, nil
}

// GetByID retrieves a single loan by ID.
func (r *LoanRepository) GetByID(ctx context.Context, id int64) (*models.Loan, error) {
	var l models.Loan
	var expectedReturn, actualReturn sql.NullInt64
	var notes sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE id = ?`, id).Scan(
		&l.ID, &l.BookInstanceID, &l.ContactID, &l.Type, &l.DateOut,
		&expectedReturn, &actualReturn, &notes, &l.CreatedAt,
	)
	if err == sql.ErrNoRows {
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

// ListByContact retrieves all loans for a given contact.
func (r *LoanRepository) ListByContact(ctx context.Context, contactID int64) ([]models.Loan, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE contact_id = ? ORDER BY date_out DESC`, contactID)
	if err != nil {
		return nil, fmt.Errorf("listing loans by contact: %w", err)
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
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	tx, err := r.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("beginning active-loans snapshot tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var total int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM loans WHERE actual_return_date IS NULL`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting active loans: %w", err)
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, book_instance_id, contact_id, type, date_out, expected_return_date, actual_return_date, notes, created_at
		FROM loans WHERE actual_return_date IS NULL ORDER BY date_out DESC LIMIT ? OFFSET ?`,
		limit, offset)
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

// Return sets the actual_return_date for a loan.
// The UPDATE only matches loans that have not yet been returned (actual_return_date IS NULL).
func (r *LoanRepository) Return(ctx context.Context, id int64, returnDate models.UnixTime) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE loans SET actual_return_date = ? WHERE id = ? AND actual_return_date IS NULL`,
		returnDate, id,
	)
	if err != nil {
		return fmt.Errorf("returning loan: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		// Check if loan exists at all
		var exists bool
		err := r.db.Reader().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM loans WHERE id = ?)", id).Scan(&exists)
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
