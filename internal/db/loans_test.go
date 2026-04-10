package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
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

	active, err := repo.ListActive(ctx)
	if err != nil {
		t.Fatalf("ListActive() returned unexpected error: %v", err)
	}
	if len(active) != 2 {
		t.Errorf("ListActive() returned %d loans, want 2", len(active))
	}

	// Verify none of the active loans have an actual return date.
	for _, loan := range active {
		if loan.ActualReturnDate != nil {
			t.Errorf("active loan %d has ActualReturnDate = %v, want nil", loan.ID, loan.ActualReturnDate)
		}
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
