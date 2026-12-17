package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCollectionRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "collections", func(t *testing.T, database *DB) {
		runCollectionRepositoryContract(t, database)
	})
}

func runCollectionRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	libraryRepo := NewLibraryRepository(database)
	membershipRepo := NewLibraryMembershipRepository(database)
	collectionRepo := NewCollectionRepository(database)

	creator := createLibraryContractUser(t, userRepo, "Collection Creator", "collection-creator@example.test")
	member := createLibraryContractUser(t, userRepo, "Collection Member", "collection-member@example.test")
	revoked := createLibraryContractUser(t, userRepo, "Collection Revoked", "collection-revoked@example.test")
	nonMember := createLibraryContractUser(t, userRepo, "Collection Nonmember", "collection-nonmember@example.test")

	libraryA := createCollectionContractLibrary(t, libraryRepo, "Collection Contract A", creator.ID)
	libraryB := createCollectionContractLibrary(t, libraryRepo, "Collection Contract B", creator.ID)
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{LibraryID: libraryA.ID, UserID: member.ID, Role: models.InvitationRoleReader}); err != nil {
		t.Fatalf("Upsert(member reader) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{LibraryID: libraryA.ID, UserID: revoked.ID, Role: models.InvitationRoleRevoked}); err != nil {
		t.Fatalf("Upsert(revoked) returned error: %v", err)
	}

	for _, bad := range []int64{0, -1} {
		if _, err := collectionRepo.GetByID(ctx, bad); err == nil {
			t.Fatalf("GetByID(collectionID=%d) returned nil error, want positive-id guard", bad)
		}
		if _, _, err := collectionRepo.ListByLibrary(ctx, bad, 10, 0); err == nil {
			t.Fatalf("ListByLibrary(libraryID=%d) returned nil error, want positive-id guard", bad)
		}
		if err := collectionRepo.AddBook(ctx, bad, 1, &creator.ID); err == nil {
			t.Fatalf("AddBook(collectionID=%d) returned nil error, want positive-id guard", bad)
		}
	}
	if _, _, err := collectionRepo.ListVisibleByLibraryForUser(ctx, libraryA.ID, 0, 10, 0); err == nil {
		t.Fatal("ListVisibleByLibraryForUser(userID=0) returned nil error, want positive-user guard")
	}

	collectionA := &models.Collection{
		LibraryID:       libraryA.ID,
		Name:            "  Contract Favorites  ",
		Description:     "  first shelf  ",
		CreatedByUserID: &creator.ID,
	}
	if _, err := collectionRepo.Create(ctx, collectionA); err != nil {
		t.Fatalf("Create(collectionA) returned error: %v", err)
	}
	if collectionA.ID <= 0 || collectionA.Name != "Contract Favorites" || collectionA.Description != "first shelf" ||
		collectionA.CreatedByUserID == nil || *collectionA.CreatedByUserID != creator.ID ||
		collectionA.CreatedAt.Time.IsZero() || collectionA.UpdatedAt.Time.IsZero() {
		t.Fatalf("Create(collectionA) persisted %+v, want trimmed collection with timestamps and creator", collectionA)
	}

	if _, err := collectionRepo.Create(ctx, &models.Collection{LibraryID: libraryA.ID, Name: "Contract Favorites"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("Create(duplicate same library) error = %v, want ErrDuplicate", err)
	}
	collectionB := &models.Collection{LibraryID: libraryB.ID, Name: "Contract Favorites"}
	if _, err := collectionRepo.Create(ctx, collectionB); err != nil {
		t.Fatalf("Create(same name other library) returned error: %v", err)
	}

	gotA, err := collectionRepo.GetByID(ctx, collectionA.ID)
	if err != nil {
		t.Fatalf("GetByID(collectionA) returned error: %v", err)
	}
	if gotA.ID != collectionA.ID || gotA.LibraryID != libraryA.ID || gotA.Name != collectionA.Name {
		t.Fatalf("GetByID(collectionA) = %+v, want %+v", gotA, collectionA)
	}

	listA, totalA, err := collectionRepo.ListByLibrary(ctx, libraryA.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListByLibrary(A) returned error: %v", err)
	}
	if totalA != 1 || len(listA) != 1 || listA[0].ID != collectionA.ID {
		t.Fatalf("ListByLibrary(A) total=%d list=%+v, want only collectionA", totalA, listA)
	}
	visibleA, visibleTotalA, err := collectionRepo.ListVisibleByLibraryForUser(ctx, libraryA.ID, member.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListVisibleByLibraryForUser(member A) returned error: %v", err)
	}
	if visibleTotalA != 1 || len(visibleA) != 1 || visibleA[0].ID != collectionA.ID {
		t.Fatalf("ListVisibleByLibraryForUser(member A) total=%d list=%+v, want collectionA", visibleTotalA, visibleA)
	}
	for _, user := range []*models.User{revoked, nonMember} {
		visible, total, err := collectionRepo.ListVisibleByLibraryForUser(ctx, libraryA.ID, user.ID, 10, 0)
		if err != nil {
			t.Fatalf("ListVisibleByLibraryForUser(%s) returned error: %v", user.Email, err)
		}
		if total != 0 || len(visible) != 0 {
			t.Fatalf("ListVisibleByLibraryForUser(%s) total=%d list=%+v, want empty", user.Email, total, visible)
		}
		if _, err := collectionRepo.GetVisibleByID(ctx, collectionA.ID, user.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetVisibleByID(%s) error = %v, want ErrNotFound", user.Email, err)
		}
	}
	if _, err := collectionRepo.GetVisibleByID(ctx, collectionA.ID, member.ID); err != nil {
		t.Fatalf("GetVisibleByID(member) returned error: %v", err)
	}

	collectionA.Name = "  Contract Favorites Updated  "
	collectionA.Description = "  "
	if err := collectionRepo.Update(ctx, collectionA); err != nil {
		t.Fatalf("Update(collectionA) returned error: %v", err)
	}
	updatedA, err := collectionRepo.GetByID(ctx, collectionA.ID)
	if err != nil {
		t.Fatalf("GetByID(updated collectionA) returned error: %v", err)
	}
	if updatedA.Name != "Contract Favorites Updated" || updatedA.Description != "" {
		t.Fatalf("updated collection = %+v, want trimmed name and cleared description", updatedA)
	}
	collectionB.Name = updatedA.Name
	if err := collectionRepo.Update(ctx, collectionB); err != nil {
		t.Fatalf("Update(collectionB same name different library) returned error: %v", err)
	}

	bookA1 := createCollectionContractBook(t, database, libraryA.ID, "Collection Book A1")
	bookA2 := createCollectionContractBook(t, database, libraryA.ID, "Collection Book A2")
	bookB := createCollectionContractBook(t, database, libraryB.ID, "Collection Book B")
	if err := collectionRepo.AddBook(ctx, collectionA.ID, bookA1, &creator.ID); err != nil {
		t.Fatalf("AddBook(bookA1) returned error: %v", err)
	}
	if err := collectionRepo.AddBook(ctx, collectionA.ID, bookA1, &member.ID); err != nil {
		t.Fatalf("AddBook(bookA1 duplicate) returned error: %v", err)
	}
	if err := collectionRepo.AddBook(ctx, collectionA.ID, bookA2, nil); err != nil {
		t.Fatalf("AddBook(bookA2 nil addedBy) returned error: %v", err)
	}
	if err := collectionRepo.AddBook(ctx, collectionA.ID, bookB, &creator.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AddBook(cross-library book) error = %v, want ErrNotFound", err)
	}
	crossLibraryInsert := database.Dialect().RewritePlaceholders(`
		INSERT INTO collection_books (collection_id, book_id, library_id, created_at)
		VALUES (?, ?, ?, ?)`)
	//#nosec G701 -- contract test SQL is fixed and only dialect placeholder rewriting changes it; all values are bound parameters
	if _, err := database.Writer().ExecContext(ctx, crossLibraryInsert, collectionA.ID, bookB, libraryA.ID, models.Now()); err == nil {
		t.Fatal("raw cross-library collection_books insert succeeded, want composite foreign-key violation")
	}

	assignment, err := collectionRepo.GetBook(ctx, collectionA.ID, bookA1)
	if err != nil {
		t.Fatalf("GetBook(bookA1) returned error: %v", err)
	}
	if assignment.AddedByUserID == nil || *assignment.AddedByUserID != creator.ID {
		t.Fatalf("GetBook(bookA1) AddedByUserID = %v, want creator %d", assignment.AddedByUserID, creator.ID)
	}
	books, bookTotal, err := collectionRepo.ListBooks(ctx, collectionA.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListBooks(collectionA) returned error: %v", err)
	}
	if bookTotal != 2 || len(books) != 2 || books[0].BookID != bookA1 || books[1].BookID != bookA2 {
		t.Fatalf("ListBooks(collectionA) total=%d books=%+v, want A1 then A2", bookTotal, books)
	}

	if err := collectionRepo.RemoveBook(ctx, collectionA.ID, bookA1); err != nil {
		t.Fatalf("RemoveBook(bookA1) returned error: %v", err)
	}
	if _, err := collectionRepo.GetBook(ctx, collectionA.ID, bookA1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBook(removed bookA1) error = %v, want ErrNotFound", err)
	}
	if err := collectionRepo.RemoveBook(ctx, collectionA.ID, bookA1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RemoveBook(bookA1 second) error = %v, want ErrNotFound", err)
	}
	if err := collectionRepo.Delete(ctx, collectionA.ID); err != nil {
		t.Fatalf("Delete(collectionA) returned error: %v", err)
	}
	if _, err := collectionRepo.GetByID(ctx, collectionA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(deleted collectionA) error = %v, want ErrNotFound", err)
	}
	if _, err := collectionRepo.GetBook(ctx, collectionA.ID, bookA2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBook(cascade deleted assignment) error = %v, want ErrNotFound", err)
	}
}

func createCollectionContractLibrary(t *testing.T, repo *LibraryRepository, name string, creatorID int64) *models.Library {
	t.Helper()

	library := &models.Library{Name: name, CreatedByUserID: &creatorID}
	if _, err := repo.Create(context.Background(), library); err != nil {
		t.Fatalf("Create(library %q) returned error: %v", name, err)
	}
	return library
}

func createCollectionContractBook(t *testing.T, database *DB, libraryID int64, title string) int64 {
	t.Helper()

	book := &models.Book{LibraryID: libraryID, Title: title, Source: "manual", MediaType: models.MediaTypeDigital}
	id, err := NewBookRepository(database).Create(context.Background(), book)
	if err != nil {
		t.Fatalf("Create(book %q) returned error: %v", title, err)
	}
	return id
}
