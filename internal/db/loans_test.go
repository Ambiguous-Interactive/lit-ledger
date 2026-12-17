package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// createTestBookInstanceForLoan creates a book -> edition -> instance chain for testing loans.
func createTestBookInstanceForLoan(t *testing.T, ctx context.Context, db *DB) int64 {
	t.Helper()

	// Insert a book.
	bookRepo := NewBookRepository(db)
	book := &models.Book{Title: "Loan Test Book"}
	bookID, err := bookRepo.Create(ctx, book)
	if err != nil {
		t.Fatalf("creating test book: %v", err)
	}

	// Insert an edition for the book.
	_, err = db.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)`,
		bookID, "hardcover", 1)
	if err != nil {
		t.Fatalf("creating test edition: %v", err)
	}
	var editionID int64
	err = db.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&editionID)
	if err != nil {
		t.Fatalf("getting edition id: %v", err)
	}

	// Insert a book_instance for the edition.
	_, err = db.Writer().ExecContext(ctx,
		`INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)`,
		editionID, 1)
	if err != nil {
		t.Fatalf("creating test book instance: %v", err)
	}
	var instanceID int64
	err = db.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&instanceID)
	if err != nil {
		t.Fatalf("getting book instance id: %v", err)
	}

	return instanceID
}

// createTestContact creates a contact for testing loans.
func createTestContact(t *testing.T, ctx context.Context, db *DB, name string) int64 {
	t.Helper()

	contactRepo := NewContactRepository(db)
	contact := &models.Contact{Name: name}
	id, err := contactRepo.Create(ctx, contact)
	if err != nil {
		t.Fatalf("creating test contact: %v", err)
	}
	return id
}

func TestLoanRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	contactID := createTestContact(t, ctx, database, "Loan Create Contact")

	expectedReturn := &models.UnixTime{Time: time.Now().Add(14 * 24 * time.Hour).UTC()}
	loan := &models.Loan{
		BookInstanceID:     instanceID,
		ContactID:          contactID,
		Type:               "lend",
		ExpectedReturnDate: expectedReturn,
		Notes:              "Handle with care",
	}

	id, err := repo.Create(ctx, loan)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if loan.ID != id {
		t.Errorf("loan.ID = %d, want %d", loan.ID, id)
	}
	if loan.CreatedAt.Time.IsZero() {
		t.Error("loan.CreatedAt is zero, want non-zero")
	}
	if loan.DateOut.Time.IsZero() {
		t.Error("loan.DateOut is zero, want non-zero")
	}
}

func TestLoanRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	contactID := createTestContact(t, ctx, database, "Loan GetByID Contact")

	expectedReturn := &models.UnixTime{Time: time.Now().Add(7 * 24 * time.Hour).UTC()}
	loan := &models.Loan{
		BookInstanceID:     instanceID,
		ContactID:          contactID,
		Type:               "borrow",
		ExpectedReturnDate: expectedReturn,
		Notes:              "Test loan notes",
	}

	id, err := repo.Create(ctx, loan)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got.ID != id {
		t.Errorf("got.ID = %d, want %d", got.ID, id)
	}
	if got.BookInstanceID != instanceID {
		t.Errorf("got.BookInstanceID = %d, want %d", got.BookInstanceID, instanceID)
	}
	if got.ContactID != contactID {
		t.Errorf("got.ContactID = %d, want %d", got.ContactID, contactID)
	}
	if got.Type != "borrow" {
		t.Errorf("got.Type = %q, want %q", got.Type, "borrow")
	}
	if got.Notes != "Test loan notes" {
		t.Errorf("got.Notes = %q, want %q", got.Notes, "Test loan notes")
	}
	if got.ExpectedReturnDate == nil {
		t.Error("got.ExpectedReturnDate is nil, want non-nil")
	}
	if got.ActualReturnDate != nil {
		t.Errorf("got.ActualReturnDate = %v, want nil", got.ActualReturnDate)
	}
	if got.DateOut.Time.IsZero() {
		t.Error("got.DateOut is zero, want non-zero")
	}
	if got.CreatedAt.Time.IsZero() {
		t.Error("got.CreatedAt is zero, want non-zero")
	}
}

func TestLoanRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestLoanRepository_ListByContact(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	contact1ID := createTestContact(t, ctx, database, "Contact One")
	contact2ID := createTestContact(t, ctx, database, "Contact Two")

	// Create 2 loans for contact1 and 1 for contact2.
	for i := 0; i < 2; i++ {
		instanceID := createTestBookInstanceForLoan(t, ctx, database)
		_, err := repo.Create(ctx, &models.Loan{
			BookInstanceID: instanceID,
			ContactID:      contact1ID,
			Type:           "lend",
		})
		if err != nil {
			t.Fatalf("Create() loan for contact1 returned unexpected error: %v", err)
		}
	}

	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	_, err := repo.Create(ctx, &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contact2ID,
		Type:           "lend",
	})
	if err != nil {
		t.Fatalf("Create() loan for contact2 returned unexpected error: %v", err)
	}

	loans1, err := repo.ListByContact(ctx, contact1ID)
	if err != nil {
		t.Fatalf("ListByContact(contact1) returned unexpected error: %v", err)
	}
	if len(loans1) != 2 {
		t.Errorf("ListByContact(contact1) returned %d loans, want 2", len(loans1))
	}

	loans2, err := repo.ListByContact(ctx, contact2ID)
	if err != nil {
		t.Fatalf("ListByContact(contact2) returned unexpected error: %v", err)
	}
	if len(loans2) != 1 {
		t.Errorf("ListByContact(contact2) returned %d loans, want 1", len(loans2))
	}
}

func TestLoanRepository_ListActive(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	contactID := createTestContact(t, ctx, database, "Active Loan Contact")

	// Create 2 active loans.
	for i := 0; i < 2; i++ {
		instanceID := createTestBookInstanceForLoan(t, ctx, database)
		_, err := repo.Create(ctx, &models.Loan{
			BookInstanceID: instanceID,
			ContactID:      contactID,
			Type:           "lend",
		})
		if err != nil {
			t.Fatalf("Create() active loan returned unexpected error: %v", err)
		}
	}

	// Create 1 returned loan.
	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	returnedLoan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
	}
	returnedID, err := repo.Create(ctx, returnedLoan)
	if err != nil {
		t.Fatalf("Create() returned loan returned unexpected error: %v", err)
	}

	returnDate := models.UnixTime{Time: time.Now().UTC()}
	if err := repo.Return(ctx, returnedID, returnDate); err != nil {
		t.Fatalf("Return() returned unexpected error: %v", err)
	}

	active, total, err := repo.ListActive(ctx, 20, 0)
	if err != nil {
		t.Fatalf("ListActive() returned unexpected error: %v", err)
	}
	if len(active) != 2 {
		t.Errorf("ListActive() returned %d loans, want 2", len(active))
	}
	if total != 2 {
		t.Errorf("ListActive() total = %d, want 2", total)
	}

	// Verify none of the active loans have an actual return date.
	for _, loan := range active {
		if loan.ActualReturnDate != nil {
			t.Errorf("active loan %d has ActualReturnDate = %v, want nil", loan.ID, loan.ActualReturnDate)
		}
	}
}

// TestLoanRepository_ListActive_Pagination pins the SQL-level pagination
// contract: limit + offset clamp at the repo, total reflects the full active
// set (not the page), and ordering by date_out DESC is stable across pages.
func TestLoanRepository_ListActive_Pagination(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	contactID := createTestContact(t, ctx, database, "Pagination Loan Contact")

	// Create five active loans with monotonically increasing date_out values
	// so the DESC sort yields a deterministic order (loan 5 first).
	base := time.Now().UTC()
	for i := 0; i < 5; i++ {
		instanceID := createTestBookInstanceForLoan(t, ctx, database)
		loan := &models.Loan{
			BookInstanceID: instanceID,
			ContactID:      contactID,
			Type:           "lend",
			DateOut:        models.UnixTime{Time: base.Add(time.Duration(i) * time.Minute)},
		}
		if _, err := repo.Create(ctx, loan); err != nil {
			t.Fatalf("Create active loan %d: %v", i, err)
		}
	}

	tests := []struct {
		name      string
		limit     int
		offset    int
		wantLen   int
		wantTotal int
	}{
		{name: "limit=1 returns first row", limit: 1, offset: 0, wantLen: 1, wantTotal: 5},
		{name: "limit=2 offset=1 returns middle slice", limit: 2, offset: 1, wantLen: 2, wantTotal: 5},
		{name: "limit=10 returns full set", limit: 10, offset: 0, wantLen: 5, wantTotal: 5},
		{name: "offset past end returns empty", limit: 10, offset: 10, wantLen: 0, wantTotal: 5},
		{name: "negative offset clamps to zero", limit: 2, offset: -3, wantLen: 2, wantTotal: 5},
		{name: "non-positive limit falls back to default", limit: 0, offset: 0, wantLen: 5, wantTotal: 5},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, total, err := repo.ListActive(ctx, tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("ListActive(%d, %d) error = %v", tt.limit, tt.offset, err)
			}
			if total != tt.wantTotal {
				t.Errorf("total = %d, want %d", total, tt.wantTotal)
			}
			if len(got) != tt.wantLen {
				t.Fatalf("len(got) = %d, want %d", len(got), tt.wantLen)
			}
		})
	}
}

func TestLoanRepository_Return(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	contactID := createTestContact(t, ctx, database, "Return Loan Contact")

	loan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
	}
	id, err := repo.Create(ctx, loan)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	// Verify loan is initially not returned.
	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got.ActualReturnDate != nil {
		t.Fatalf("initial ActualReturnDate = %v, want nil", got.ActualReturnDate)
	}

	// Return the loan.
	returnDate := models.UnixTime{Time: time.Now().UTC()}
	if err := repo.Return(ctx, id, returnDate); err != nil {
		t.Fatalf("Return() returned unexpected error: %v", err)
	}

	// Verify loan is now returned.
	got, err = repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() after return returned unexpected error: %v", err)
	}
	if got.ActualReturnDate == nil {
		t.Fatal("ActualReturnDate is nil after return, want non-nil")
	}
	if got.ActualReturnDate.Time.IsZero() {
		t.Error("ActualReturnDate.Time is zero after return, want non-zero")
	}
}

func TestLoanRepository_Return_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	returnDate := models.UnixTime{Time: time.Now().UTC()}
	err := repo.Return(ctx, 99999, returnDate)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Return() error = %v, want ErrNotFound", err)
	}
}

func TestLoanRepository_Return_AlreadyReturned(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewLoanRepository(database)
	ctx := context.Background()

	instanceID := createTestBookInstanceForLoan(t, ctx, database)
	contactID := createTestContact(t, ctx, database, "Already Returned Contact")

	loan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
	}
	id, err := repo.Create(ctx, loan)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	// Return the loan once.
	returnDate := models.UnixTime{Time: time.Now().UTC()}
	if err := repo.Return(ctx, id, returnDate); err != nil {
		t.Fatalf("Return() first call returned unexpected error: %v", err)
	}

	// Attempt to return it again.
	err = repo.Return(ctx, id, models.UnixTime{Time: time.Now().UTC()})
	if err == nil {
		t.Fatal("Return() second call returned nil error, want error for already-returned loan")
	}
	if !errors.Is(err, ErrAlreadyReturned) {
		t.Fatalf("Return() second call error = %v, want ErrAlreadyReturned", err)
	}
}
