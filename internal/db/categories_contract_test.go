package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	categoryContractSlug        = "category"
	categoryContractSlugPrefix  = "contract-category-"
	categoryContractSlugPattern = categoryContractSlugPrefix + "%"
)

func TestCategoryRepositoryContract(t *testing.T) {
	runRepositoryContract(t, categoryContractSlug, func(t *testing.T, database *DB) {
		cleanCategoryContractTables(t, database)
		runCategoryRepositoryContract(t, database)
	})
}

func cleanCategoryContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, categoryContractSlug, "")

	ctx := context.Background()
	for _, query := range []string{
		"DELETE FROM book_categories WHERE category_id IN (SELECT id FROM categories WHERE slug LIKE ?)",
		"DELETE FROM categories WHERE slug LIKE ?",
	} {
		query = database.Dialect().RewritePlaceholders(query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract slug pattern is still bound as a parameter
		if _, err := database.Writer().ExecContext(ctx, query, categoryContractSlugPattern); err != nil {
			t.Fatalf("cleaning category contract table with %q: %v", query, err)
		}
	}
}

func runCategoryRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewCategoryRepository(database)

	assertCategoryNotFound(t, repo, -1)
	assertCategorySlugNotFound(t, repo, categoryContractSlugPrefix+"missing")

	first := &models.Category{
		Name: "Contract Category Zebra",
		Slug: "contract-category-beta",
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) category.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertCategoryFields(t, got, first)

	gotBySlug, err := repo.GetBySlug(ctx, first.Slug)
	if err != nil {
		t.Fatalf("GetBySlug(first) returned error: %v", err)
	}
	assertCategoryFields(t, gotBySlug, first)

	second := &models.Category{
		Name: "Contract Category Alpha",
		Slug: "contract-category-gamma",
	}
	if _, err := repo.Create(ctx, second); err != nil {
		t.Fatalf("Create(second) returned error: %v", err)
	}

	child := &models.Category{
		Name:     "Contract Category Middle",
		ParentID: &firstID,
		Slug:     "contract-category-alpha",
	}
	childID, err := repo.Create(ctx, child)
	if err != nil {
		t.Fatalf("Create(child) returned error: %v", err)
	}
	if child.ID != childID {
		t.Fatalf("Create(child) category.ID = %d, want %d", child.ID, childID)
	}
	if got, err := repo.ListByIDs(ctx, nil); err != nil {
		t.Fatalf("ListByIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("ListByIDs(nil) = %+v, want non-nil empty slice", got)
	}
	byIDs, err := repo.ListByIDs(ctx, []int64{child.ID, first.ID, second.ID, first.ID, -1})
	if err != nil {
		t.Fatalf("ListByIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	if len(byIDs) != 3 {
		t.Fatalf("ListByIDs(unsorted with duplicate and missing) len = %d, want 3 (rows=%+v)", len(byIDs), byIDs)
	}
	for i, want := range []*models.Category{first, second, child} {
		assertCategoryFields(t, &byIDs[i], want)
	}

	got, err = repo.GetByID(ctx, childID)
	if err != nil {
		t.Fatalf("GetByID(child) returned error: %v", err)
	}
	assertCategoryFields(t, got, child)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	if _, err := repo.Create(ctx, &models.Category{Name: "Seed Decoy Category", Slug: "seed-decoy-category"}); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	categories, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	contractCategories := filterCategoryContractRows(categories)
	if len(contractCategories) != 3 {
		t.Fatalf("List() contract category len = %d, want 3 in all categories %+v", len(contractCategories), categories)
	}
	for i, want := range []*models.Category{second, child, first} {
		assertCategoryFields(t, &contractCategories[i], want)
	}

	child.ParentID = &second.ID
	if err := repo.UpdateParentID(ctx, childID, child.ParentID); err != nil {
		t.Fatalf("UpdateParentID(child to second) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, childID)
	if err != nil {
		t.Fatalf("GetByID(reparented child) returned error: %v", err)
	}
	assertCategoryFields(t, got, child)

	child.ParentID = nil
	if err := repo.UpdateParentID(ctx, childID, nil); err != nil {
		t.Fatalf("UpdateParentID(child to nil) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, childID)
	if err != nil {
		t.Fatalf("GetByID(unparented child) returned error: %v", err)
	}
	assertCategoryFields(t, got, child)

	if err := repo.UpdateParentID(ctx, -1, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateParentID(missing) error = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertCategoryNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func filterCategoryContractRows(categories []models.Category) []models.Category {
	var contractCategories []models.Category
	for _, category := range categories {
		if strings.HasPrefix(category.Slug, categoryContractSlugPrefix) {
			contractCategories = append(contractCategories, category)
		}
	}
	return contractCategories
}

func assertCategoryFields(t *testing.T, got, want *models.Category) {
	t.Helper()

	if got == nil {
		t.Fatal("category = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("category.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Name != want.Name {
		t.Fatalf("category.Name = %q, want %q", got.Name, want.Name)
	}
	if got.Slug != want.Slug {
		t.Fatalf("category.Slug = %q, want %q", got.Slug, want.Slug)
	}
	if got.ParentID == nil || want.ParentID == nil {
		if got.ParentID != want.ParentID {
			t.Fatalf("category.ParentID = %v, want %v", got.ParentID, want.ParentID)
		}
		return
	}
	if *got.ParentID != *want.ParentID {
		t.Fatalf("category.ParentID = %d, want %d", *got.ParentID, *want.ParentID)
	}
}

func assertCategoryNotFound(t *testing.T, repo *CategoryRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) category = %+v, want nil", id, got)
	}
}

func assertCategorySlugNotFound(t *testing.T, repo *CategoryRepository, slug string) {
	t.Helper()

	got, err := repo.GetBySlug(context.Background(), slug)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBySlug(%q) error = %v, want ErrNotFound", slug, err)
	}
	if got != nil {
		t.Fatalf("GetBySlug(%q) category = %+v, want nil", slug, got)
	}
}
