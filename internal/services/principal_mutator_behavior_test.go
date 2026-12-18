package services

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
)

func TestBookServicePrincipalDeleteBehavior(t *testing.T) {
	t.Parallel()

	database := newWiringTestDB(t)
	ctx := context.Background()

	libraryA := seedPrincipalMutationLibrary(t, database, "Principal Delete A")
	libraryB := seedPrincipalMutationLibrary(t, database, "Principal Delete B")
	reader := seedPrincipalMutationPrincipal(t, database, "principal-delete-reader@example.test", false)
	contributor := seedPrincipalMutationPrincipal(t, database, "principal-delete-contributor@example.test", false)
	admin := seedPrincipalMutationPrincipal(t, database, "principal-delete-admin@example.test", true)
	seedPrincipalMutationMembership(t, database, libraryA, reader.User.ID, models.InvitationRoleReader)
	seedPrincipalMutationMembership(t, database, libraryA, contributor.User.ID, models.InvitationRoleContributor)

	bookRepo := db.NewBookRepository(database)
	bookSvc := NewBookService(bookRepo).WithLibraryMemberships(db.NewLibraryMembershipRepository(database))
	adminBookSvc := NewBookService(bookRepo)
	visibleBook := seedPrincipalMutationBook(t, database, libraryA, "Visible Delete")
	hiddenBook := seedPrincipalMutationBook(t, database, libraryB, "Hidden Delete")
	adminBook := seedPrincipalMutationBook(t, database, libraryB, "Admin Delete")

	if err := bookSvc.DeleteForPrincipal(ctx, reader, visibleBook); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader DeleteForPrincipal visible error = %v, want ErrForbidden", err)
	}
	assertPrincipalMutationBookExists(t, ctx, bookRepo, visibleBook)
	if err := bookSvc.DeleteForPrincipal(ctx, contributor, hiddenBook); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("contributor DeleteForPrincipal hidden error = %v, want db.ErrNotFound", err)
	}
	assertPrincipalMutationBookExists(t, ctx, bookRepo, hiddenBook)
	if err := adminBookSvc.DeleteForPrincipal(ctx, admin, adminBook); err != nil {
		t.Fatalf("admin DeleteForPrincipal without membership repo returned error: %v", err)
	}
	if _, err := bookRepo.GetByID(ctx, adminBook); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admin-deleted book fetch error = %v, want db.ErrNotFound", err)
	}
	if err := adminBookSvc.DeleteForPrincipal(ctx, admin, 9_999_999); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admin DeleteForPrincipal missing error = %v, want db.ErrNotFound", err)
	}
}

func TestLoanServicePrincipalMutationsPreserveAuthzAndSentinels(t *testing.T) {
	t.Parallel()

	database := newWiringTestDB(t)
	ctx := context.Background()

	libraryA := seedPrincipalMutationLibrary(t, database, "Principal Loan A")
	libraryB := seedPrincipalMutationLibrary(t, database, "Principal Loan B")
	reader := seedPrincipalMutationPrincipal(t, database, "principal-loan-reader@example.test", false)
	contributor := seedPrincipalMutationPrincipal(t, database, "principal-loan-contributor@example.test", false)
	admin := seedPrincipalMutationPrincipal(t, database, "principal-loan-admin@example.test", true)
	seedPrincipalMutationMembership(t, database, libraryA, reader.User.ID, models.InvitationRoleReader)
	seedPrincipalMutationMembership(t, database, libraryA, contributor.User.ID, models.InvitationRoleContributor)

	bookRepo := db.NewBookRepository(database)
	contactRepo := db.NewContactRepository(database)
	loanRepo := db.NewLoanRepository(database)
	bookSvc := NewBookService(bookRepo).WithLibraryMemberships(db.NewLibraryMembershipRepository(database))
	loanSvc := NewLoanService(loanRepo, bookRepo, contactRepo).WithBookService(bookSvc)
	adminLoanSvc := NewLoanService(loanRepo, bookRepo, contactRepo)

	bookA := seedPrincipalMutationBook(t, database, libraryA, "Visible Loan")
	instanceA := seedPrincipalMutationBookInstance(t, database, bookA)
	bookB := seedPrincipalMutationBook(t, database, libraryB, "Hidden Loan")
	instanceB := seedPrincipalMutationBookInstance(t, database, bookB)
	contactID := seedPrincipalMutationContact(t, database, "Principal Loan Contact")

	expectedReturn := models.FromUnixMilli(4_102_444_800_000)
	createLoan := &models.Loan{
		BookInstanceID:     instanceA,
		ContactID:          contactID,
		Type:               "lend",
		ExpectedReturnDate: &expectedReturn,
		Notes:              "preserve expected return and notes",
	}
	if _, err := loanSvc.CreateForPrincipal(ctx, reader, createLoan); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader CreateForPrincipal error = %v, want ErrForbidden", err)
	}
	if _, total, err := loanRepo.ListActive(ctx, 10, 0); err != nil {
		t.Fatalf("counting loans after rejected create: %v", err)
	} else if total != 0 {
		t.Fatalf("rejected CreateForPrincipal created %d active loan(s), want 0", total)
	}
	createdID, err := loanSvc.CreateForPrincipal(ctx, contributor, createLoan)
	if err != nil {
		t.Fatalf("contributor CreateForPrincipal returned error: %v", err)
	}
	created, err := loanRepo.GetByID(ctx, createdID)
	if err != nil {
		t.Fatalf("fetching created loan: %v", err)
	}
	if created.ExpectedReturnDate == nil || !created.ExpectedReturnDate.Time.Equal(expectedReturn.Time) {
		t.Fatalf("created ExpectedReturnDate = %v, want %v", created.ExpectedReturnDate, expectedReturn)
	}
	if created.ActualReturnDate != nil {
		t.Fatalf("created ActualReturnDate = %v, want nil", created.ActualReturnDate)
	}
	if created.Notes != createLoan.Notes {
		t.Fatalf("created Notes = %q, want %q", created.Notes, createLoan.Notes)
	}

	hiddenLoanID, err := loanRepo.Create(ctx, &models.Loan{BookInstanceID: instanceB, ContactID: contactID, Type: "lend"})
	if err != nil {
		t.Fatalf("seeding hidden loan: %v", err)
	}
	if err := loanSvc.ReturnForPrincipal(ctx, contributor, hiddenLoanID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("contributor ReturnForPrincipal hidden error = %v, want db.ErrNotFound", err)
	}
	hiddenLoan, err := loanRepo.GetByID(ctx, hiddenLoanID)
	if err != nil {
		t.Fatalf("fetching rejected-return hidden loan: %v", err)
	}
	if hiddenLoan.ActualReturnDate != nil {
		t.Fatalf("rejected ReturnForPrincipal set ActualReturnDate = %v, want nil", hiddenLoan.ActualReturnDate)
	}
	adminLoanID, err := loanRepo.Create(ctx, &models.Loan{BookInstanceID: instanceB, ContactID: contactID, Type: "lend"})
	if err != nil {
		t.Fatalf("seeding admin loan: %v", err)
	}
	if err := adminLoanSvc.ReturnForPrincipal(ctx, admin, adminLoanID); err != nil {
		t.Fatalf("admin ReturnForPrincipal without book service returned error: %v", err)
	}
	returned, err := loanRepo.GetByID(ctx, adminLoanID)
	if err != nil {
		t.Fatalf("fetching returned loan: %v", err)
	}
	if returned.ActualReturnDate == nil {
		t.Fatal("admin ReturnForPrincipal left ActualReturnDate nil")
	}
	if err := adminLoanSvc.ReturnForPrincipal(ctx, admin, 9_999_999); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admin ReturnForPrincipal missing error = %v, want db.ErrNotFound", err)
	}
}

func TestLoanServicePrincipalBookServiceRequiredBeforeRepositoryAccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	principal := &AuthPrincipal{User: UserView{ID: 1}}
	svc := NewLoanService(nil, nil, nil)

	checks := []struct {
		name string
		run  func() error
	}{
		{name: "require visible book", run: func() error {
			return svc.requireBookVisibleForPrincipal(ctx, principal, 10)
		}},
		{name: "require editable book", run: func() error {
			return svc.requireBookEditForPrincipal(ctx, principal, 10)
		}},
		{name: "require editable book instance", run: func() error {
			return svc.requireBookInstanceEditForPrincipal(ctx, principal, 20)
		}},
		{name: "require editable loan", run: func() error {
			return svc.requireLoanEditForPrincipal(ctx, principal, 30)
		}},
		{name: "create loan", run: func() error {
			_, err := svc.CreateForPrincipal(ctx, principal, &models.Loan{
				BookInstanceID: 20,
				ContactID:      40,
				Type:           "lend",
			})
			return err
		}},
		{name: "list by book", run: func() error {
			_, err := svc.ListByBookForPrincipal(ctx, principal, 10)
			return err
		}},
		{name: "return loan", run: func() error {
			return svc.ReturnForPrincipal(ctx, principal, 30)
		}},
	}
	for _, tc := range checks {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.run(); !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s error = %v, want ErrForbidden", tc.name, err)
			}
		})
	}
}

func TestLoanServicePrincipalBookMembershipsRequiredBeforeRepositoryAccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	principal := &AuthPrincipal{User: UserView{ID: 1}}
	svc := NewLoanService(nil, nil, nil).WithBookService(NewBookService(nil))

	checks := []struct {
		name string
		run  func() error
	}{
		{name: "require editable book", run: func() error {
			return svc.requireBookEditForPrincipal(ctx, principal, 10)
		}},
		{name: "require editable book instance", run: func() error {
			return svc.requireBookInstanceEditForPrincipal(ctx, principal, 20)
		}},
		{name: "require editable loan", run: func() error {
			return svc.requireLoanEditForPrincipal(ctx, principal, 30)
		}},
		{name: "create loan", run: func() error {
			_, err := svc.CreateForPrincipal(ctx, principal, &models.Loan{
				BookInstanceID: 20,
				ContactID:      40,
				Type:           "lend",
			})
			return err
		}},
		{name: "return loan", run: func() error {
			return svc.ReturnForPrincipal(ctx, principal, 30)
		}},
	}
	for _, tc := range checks {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.run(); !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s error = %v, want ErrForbidden", tc.name, err)
			}
		})
	}
}

func TestBookServiceLibraryMembershipsRequiredBeforeEditRepositoryAccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	principal := &AuthPrincipal{User: UserView{ID: 1}}
	svc := NewBookService(nil)

	checks := []struct {
		name string
		run  func() error
	}{
		{name: "require edit", run: func() error {
			_, err := svc.RequireBookEditForPrincipal(ctx, principal, 10)
			return err
		}},
		{name: "create", run: func() error {
			_, err := svc.CreateForPrincipal(ctx, principal, &models.Book{
				LibraryID: 10,
				Title:     "Membership Required Create",
				Source:    "manual",
			})
			return err
		}},
		{name: "update", run: func() error {
			return svc.UpdateForPrincipal(ctx, principal, &models.Book{
				ID:    10,
				Title: "Membership Required Update",
			})
		}},
		{name: "delete", run: func() error {
			return svc.DeleteForPrincipal(ctx, principal, 10)
		}},
		{name: "relationships", run: func() error {
			return svc.SetBookRelationshipsForPrincipal(ctx, principal, 10, nil, nil, nil)
		}},
	}
	for _, tc := range checks {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.run(); !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s error = %v, want ErrForbidden", tc.name, err)
			}
		})
	}
}

func TestRecommendationServiceDismissForPrincipalBehavior(t *testing.T) {
	t.Parallel()

	database := newWiringTestDB(t)
	ctx := context.Background()

	libraryA := seedPrincipalMutationLibrary(t, database, "Principal Recommendation A")
	libraryB := seedPrincipalMutationLibrary(t, database, "Principal Recommendation B")
	alice := seedPrincipalMutationPrincipal(t, database, "principal-rec-alice@example.test", false)
	admin := seedPrincipalMutationPrincipal(t, database, "principal-rec-admin@example.test", true)
	seedPrincipalMutationMembership(t, database, libraryA, alice.User.ID, models.InvitationRoleReader)

	bookRepo := db.NewBookRepository(database)
	recRepo := db.NewRecommendationRepository(database)
	recSvc := NewRecommendationService(
		recommendations.NewEngine(nil, db.NewRecommendationCacheRepository(database), bookRepo, db.NewAuthorRepository(database)),
		recRepo,
		db.NewEmbeddingRepository(database),
		bookRepo,
		db.NewAuthorRepository(database),
		db.NewTagRepository(database),
		nil,
	)

	bookA := seedPrincipalMutationBook(t, database, libraryA, "Visible Recommendation")
	bookB := seedPrincipalMutationBook(t, database, libraryB, "Hidden Recommendation")
	visibleRec := seedPrincipalMutationRecommendation(t, recRepo, bookA, "Visible")
	hiddenRec := seedPrincipalMutationRecommendation(t, recRepo, bookB, "Hidden")
	adminHiddenRec := seedPrincipalMutationRecommendation(t, recRepo, bookB, "Admin Hidden")

	if err := recSvc.DismissRecommendationForPrincipal(ctx, alice, hiddenRec); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("non-admin hidden DismissRecommendationForPrincipal error = %v, want db.ErrNotFound", err)
	}
	hidden, err := recRepo.GetByID(ctx, alice.User.ID, hiddenRec)
	if err != nil {
		t.Fatalf("fetching rejected hidden recommendation: %v", err)
	}
	if hidden.Dismissed {
		t.Fatal("rejected hidden recommendation dismiss marked the row dismissed")
	}
	if err := recSvc.DismissRecommendationForPrincipal(ctx, alice, visibleRec); err != nil {
		t.Fatalf("visible DismissRecommendationForPrincipal returned error: %v", err)
	}
	visible, err := recRepo.GetByID(ctx, alice.User.ID, visibleRec)
	if err != nil {
		t.Fatalf("fetching dismissed visible recommendation: %v", err)
	}
	if !visible.Dismissed {
		t.Fatal("visible recommendation was not marked dismissed for principal")
	}
	if err := recSvc.DismissRecommendationForPrincipal(ctx, admin, adminHiddenRec); err != nil {
		t.Fatalf("admin hidden DismissRecommendationForPrincipal returned error: %v", err)
	}
	if err := recSvc.DismissRecommendationForPrincipal(ctx, admin, 9_999_999); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admin missing DismissRecommendationForPrincipal error = %v, want db.ErrNotFound", err)
	}
}

func TestUserContentPrincipalMutationsPreserveVisibilityAndValidation(t *testing.T) {
	t.Parallel()

	database := newWiringTestDB(t)
	ctx := context.Background()

	libraryA := seedPrincipalMutationLibrary(t, database, "Principal User Content A")
	libraryB := seedPrincipalMutationLibrary(t, database, "Principal User Content B")
	alice := seedPrincipalMutationPrincipal(t, database, "principal-content-alice@example.test", false)
	admin := seedPrincipalMutationPrincipal(t, database, "principal-content-admin@example.test", true)
	seedPrincipalMutationMembership(t, database, libraryA, alice.User.ID, models.InvitationRoleReader)

	bookA := seedPrincipalMutationBook(t, database, libraryA, "Visible User Content")
	bookB := seedPrincipalMutationBook(t, database, libraryB, "Hidden User Content")
	contactID := seedPrincipalMutationContact(t, database, "Principal Content Contact")
	ratingRepo := db.NewUserRatingRepository(database)
	reviewRepo := db.NewUserReviewRepository(database)
	statusRepo := db.NewReadingStatusRepository(database)
	personalRecRepo := db.NewPersonalRecommendationRepository(database)
	progressRepo := db.NewReadingProgressRepository(database)
	svc := NewUserContentService(
		ratingRepo,
		reviewRepo,
		statusRepo,
		personalRecRepo,
		progressRepo,
		db.NewBookRepository(database),
		db.NewContactRepository(database),
	)

	rating, err := svc.SetRatingForPrincipal(ctx, alice, bookA, 4)
	if err != nil {
		t.Fatalf("visible SetRatingForPrincipal returned error: %v", err)
	}
	if rating.Rating != 4 || rating.BookID != bookA {
		t.Fatalf("visible rating = %+v, want rating=4 bookID=%d", rating, bookA)
	}
	review, err := svc.SetReviewForPrincipal(ctx, alice, bookA, "visible review", true)
	if err != nil {
		t.Fatalf("visible SetReviewForPrincipal returned error: %v", err)
	}
	if review.ReviewText != "visible review" || !review.ContainsSpoilers {
		t.Fatalf("visible review = %+v, want text and spoilers flag preserved", review)
	}
	status, err := svc.SetReadingStatusForPrincipal(ctx, alice, bookA, "reading")
	if err != nil {
		t.Fatalf("visible SetReadingStatusForPrincipal returned error: %v", err)
	}
	if status.Status != "reading" || status.BookID != bookA {
		t.Fatalf("visible reading status = %+v, want reading for book %d", status, bookA)
	}
	rec, err := svc.RecommendToContactForPrincipal(ctx, alice, bookA, contactID, "visible note")
	if err != nil {
		t.Fatalf("visible RecommendToContactForPrincipal returned error: %v", err)
	}
	if rec.BookID != bookA || rec.ContactID != contactID || rec.Note != "visible note" {
		t.Fatalf("visible personal recommendation = %+v, want book/contact/note preserved", rec)
	}

	hiddenWrites := []struct {
		name string
		run  func() error
	}{
		{name: "rating", run: func() error {
			_, err := svc.SetRatingForPrincipal(ctx, alice, bookB, 3)
			return err
		}},
		{name: "review", run: func() error {
			_, err := svc.SetReviewForPrincipal(ctx, alice, bookB, "hidden", false)
			return err
		}},
		{name: "reading status", run: func() error {
			_, err := svc.SetReadingStatusForPrincipal(ctx, alice, bookB, "read")
			return err
		}},
		{name: "personal recommendation", run: func() error {
			_, err := svc.RecommendToContactForPrincipal(ctx, alice, bookB, contactID, "hidden")
			return err
		}},
	}
	for _, tc := range hiddenWrites {
		if err := tc.run(); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("hidden %s error = %v, want db.ErrNotFound", tc.name, err)
		}
	}
	assertPrincipalMutationNotFound(t, "hidden rating", func() error {
		_, err := ratingRepo.GetByBookID(ctx, alice.User.ID, bookB)
		return err
	})
	assertPrincipalMutationNotFound(t, "hidden review", func() error {
		_, err := reviewRepo.GetByBookID(ctx, alice.User.ID, bookB)
		return err
	})
	assertPrincipalMutationNotFound(t, "hidden reading status", func() error {
		_, err := statusRepo.GetByBookID(ctx, alice.User.ID, bookB)
		return err
	})
	hiddenRecs, err := personalRecRepo.ListByBookID(ctx, alice.User.ID, bookB)
	if err != nil {
		t.Fatalf("listing hidden personal recommendations after rejected write: %v", err)
	}
	if len(hiddenRecs) != 0 {
		t.Fatalf("rejected hidden personal recommendation write created %d row(s): %+v", len(hiddenRecs), hiddenRecs)
	}

	if _, err := svc.SetRatingForPrincipal(ctx, admin, bookB, 5); err != nil {
		t.Fatalf("admin SetRatingForPrincipal hidden book returned error: %v", err)
	}
	if _, err := svc.SetReviewForPrincipal(ctx, admin, bookB, "admin review", false); err != nil {
		t.Fatalf("admin SetReviewForPrincipal hidden book returned error: %v", err)
	}
	if _, err := svc.SetReadingStatusForPrincipal(ctx, admin, bookB, "want_to_read"); err != nil {
		t.Fatalf("admin SetReadingStatusForPrincipal hidden book returned error: %v", err)
	}
	if _, err := svc.RecommendToContactForPrincipal(ctx, admin, bookB, contactID, "admin note"); err != nil {
		t.Fatalf("admin RecommendToContactForPrincipal hidden book returned error: %v", err)
	}
	if _, err := svc.RecommendToContactForPrincipal(ctx, admin, bookB, 9_999_999, "missing contact"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("admin RecommendToContactForPrincipal missing contact error = %v, want db.ErrNotFound", err)
	}
}

func assertPrincipalMutationBookExists(t *testing.T, ctx context.Context, repo *db.BookRepository, bookID int64) {
	t.Helper()
	if _, err := repo.GetByID(ctx, bookID); err != nil {
		t.Fatalf("book %d should still exist after rejected mutation: %v", bookID, err)
	}
}

func assertPrincipalMutationNotFound(t *testing.T, label string, fn func() error) {
	t.Helper()
	if err := fn(); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("%s lookup error = %v, want db.ErrNotFound", label, err)
	}
}

func seedPrincipalMutationPrincipal(t *testing.T, database *db.DB, email string, instanceAdmin bool) *AuthPrincipal {
	t.Helper()
	ctx := context.Background()
	user := &models.User{
		DisplayName: "Principal Mutation " + email,
		Email:       email,
		Status:      models.UserStatusActive,
	}
	userID, err := db.NewUserRepository(database).Create(ctx, user)
	if err != nil {
		t.Fatalf("creating principal user %q: %v", email, err)
	}
	return &AuthPrincipal{
		User: UserView{
			ID:          userID,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			Status:      user.Status,
			CreatedAt:   user.CreatedAt,
			UpdatedAt:   user.UpdatedAt,
		},
		InstanceAdmin: instanceAdmin,
	}
}

func seedPrincipalMutationLibrary(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	library := &models.Library{Name: name}
	id, err := db.NewLibraryRepository(database).Create(context.Background(), library)
	if err != nil {
		t.Fatalf("creating library %q: %v", name, err)
	}
	return id
}

func seedPrincipalMutationMembership(t *testing.T, database *db.DB, libraryID, userID int64, role string) {
	t.Helper()
	if err := db.NewLibraryMembershipRepository(database).Upsert(context.Background(), &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    userID,
		Role:      role,
	}); err != nil {
		t.Fatalf("upserting membership library=%d user=%d role=%q: %v", libraryID, userID, role, err)
	}
}

func seedPrincipalMutationBook(t *testing.T, database *db.DB, libraryID int64, title string) int64 {
	t.Helper()
	book := &models.Book{LibraryID: libraryID, Title: title, Source: "manual"}
	id, err := db.NewBookRepository(database).Create(context.Background(), book)
	if err != nil {
		t.Fatalf("creating book %q: %v", title, err)
	}
	return id
}

func seedPrincipalMutationBookInstance(t *testing.T, database *db.DB, bookID int64) int64 {
	t.Helper()
	ctx := context.Background()
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)`,
		bookID, "hardcover", 1,
	); err != nil {
		t.Fatalf("creating edition for book %d: %v", bookID, err)
	}
	var editionID int64
	if err := database.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&editionID); err != nil {
		t.Fatalf("reading edition id for book %d: %v", bookID, err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)`,
		editionID, 1,
	); err != nil {
		t.Fatalf("creating book instance for edition %d: %v", editionID, err)
	}
	var instanceID int64
	if err := database.Writer().QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&instanceID); err != nil {
		t.Fatalf("reading book instance id for edition %d: %v", editionID, err)
	}
	return instanceID
}

func seedPrincipalMutationContact(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	contact := &models.Contact{Name: name}
	id, err := db.NewContactRepository(database).Create(context.Background(), contact)
	if err != nil {
		t.Fatalf("creating contact %q: %v", name, err)
	}
	return id
}

func seedPrincipalMutationRecommendation(t *testing.T, repo *db.RecommendationRepository, bookID int64, title string) int64 {
	t.Helper()
	rec := &models.Recommendation{
		BookID:      bookID,
		Title:       title,
		Confidence:  0.9,
		Source:      "manual",
		GeneratedAt: models.Now(),
	}
	id, err := repo.Create(context.Background(), rec)
	if err != nil {
		t.Fatalf("creating recommendation %q: %v", title, err)
	}
	return id
}
