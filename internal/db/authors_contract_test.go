package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	authorContractSlug        = "author"
	authorContractNamePrefix  = "Contract Author "
	authorContractNamePattern = authorContractNamePrefix + "%"
)

func TestAuthorRepositoryContract(t *testing.T) {
	runRepositoryContract(t, authorContractSlug, func(t *testing.T, database *DB) {
		cleanAuthorContractTables(t, database)
		runAuthorRepositoryContract(t, database)
	})
}

func cleanAuthorContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, authorContractSlug, "")

	ctx := context.Background()
	for _, query := range []string{
		"DELETE FROM book_authors WHERE author_id IN (SELECT id FROM authors WHERE name LIKE ?)",
		"DELETE FROM authors WHERE name LIKE ?",
	} {
		query = database.Dialect().RewritePlaceholders(query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract name pattern is still bound as a parameter
		if _, err := database.Writer().ExecContext(ctx, query, authorContractNamePattern); err != nil {
			t.Fatalf("cleaning author contract table with %q: %v", query, err)
		}
	}
}

func runAuthorRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewAuthorRepository(database)

	assertAuthorNotFound(t, repo, -1)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	if _, err := repo.Create(ctx, &models.Author{Name: "Seed Decoy Author"}); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	// contract authors are created last so ORDER BY id places them after any seed/decoy rows; offsetting by the pre-insert baseline keeps the pagination contract seed-resilient
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}

	first := &models.Author{
		Name:        "Contract Author Alpha",
		SortName:    "Alpha, Contract Author",
		Bio:         "Author contract bio",
		ExternalIDs: `{"wikidata":"Q123"}`,
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) author.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertAuthorFields(t, got, first)

	gotByName, err := repo.GetByName(ctx, first.Name)
	if err != nil {
		t.Fatalf("GetByName(first) returned error: %v", err)
	}
	assertAuthorFields(t, gotByName, first)

	second := &models.Author{Name: "Contract Author Beta"}
	third := &models.Author{Name: "Contract Author Gamma", SortName: "Gamma, Contract Author"}
	for _, author := range []*models.Author{second, third} {
		if _, err := repo.Create(ctx, author); err != nil {
			t.Fatalf("Create(%q) returned error: %v", author.Name, err)
		}
	}
	if got, err := repo.ListByIDs(ctx, nil); err != nil {
		t.Fatalf("ListByIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("ListByIDs(nil) = %+v, want non-nil empty slice", got)
	}
	byIDs, err := repo.ListByIDs(ctx, []int64{third.ID, first.ID, second.ID, first.ID, -1})
	if err != nil {
		t.Fatalf("ListByIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	if len(byIDs) != 3 {
		t.Fatalf("ListByIDs(unsorted with duplicate and missing) len = %d, want 3 (rows=%+v)", len(byIDs), byIDs)
	}
	for i, want := range []*models.Author{first, second, third} {
		assertAuthorFields(t, &byIDs[i], want)
	}

	page, total, err := repo.List(ctx, 2, baselineTotal)
	if err != nil {
		t.Fatalf("List(first page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(first page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 2 {
		t.Fatalf("List(first page) len = %d, want 2", len(page))
	}
	if page[0].ID != first.ID || page[1].ID != second.ID {
		t.Fatalf("List(first page) ids = [%d, %d], want [%d, %d]", page[0].ID, page[1].ID, first.ID, second.ID)
	}

	page, total, err = repo.List(ctx, 2, baselineTotal+2)
	if err != nil {
		t.Fatalf("List(second page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(second page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 1 || page[0].ID != third.ID {
		t.Fatalf("List(second page) = %+v, want only author id %d", page, third.ID)
	}

	first.Name = "Contract Author Alpha Updated"
	first.SortName = "Alpha Updated, Contract Author"
	first.Bio = "Updated author contract bio"
	first.ExternalIDs = `{"openlibrary":"OL123A"}`
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("Update(first) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(updated first) returned error: %v", err)
	}
	assertAuthorFields(t, got, first)

	missing := *first
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertAuthorNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func assertAuthorFields(t *testing.T, got, want *models.Author) {
	t.Helper()

	if got == nil {
		t.Fatal("author = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("author.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Name != want.Name {
		t.Fatalf("author.Name = %q, want %q", got.Name, want.Name)
	}
	if got.SortName != want.SortName {
		t.Fatalf("author.SortName = %q, want %q", got.SortName, want.SortName)
	}
	if got.Bio != want.Bio {
		t.Fatalf("author.Bio = %q, want %q", got.Bio, want.Bio)
	}
	if got.ExternalIDs != want.ExternalIDs {
		t.Fatalf("author.ExternalIDs = %q, want %q", got.ExternalIDs, want.ExternalIDs)
	}
}

func assertAuthorNotFound(t *testing.T, repo *AuthorRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) author = %+v, want nil", id, got)
	}
}
