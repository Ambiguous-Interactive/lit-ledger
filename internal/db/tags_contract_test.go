package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	tagContractSlug        = "tag"
	tagContractNamePrefix  = "Contract Tag "
	tagContractNamePattern = tagContractNamePrefix + "%"
)

func TestTagRepositoryContract(t *testing.T) {
	runRepositoryContract(t, tagContractSlug, func(t *testing.T, database *DB) {
		cleanTagContractTables(t, database)
		runTagRepositoryContract(t, database)
	})
}

func cleanTagContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, tagContractSlug, "")

	ctx := context.Background()
	for _, query := range []string{
		"DELETE FROM book_tags WHERE tag_id IN (SELECT id FROM tags WHERE name LIKE ?)",
		"DELETE FROM tags WHERE name LIKE ?",
	} {
		query = database.Dialect().RewritePlaceholders(query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract name pattern is still bound as a parameter
		if _, err := database.Writer().ExecContext(ctx, query, tagContractNamePattern); err != nil {
			t.Fatalf("cleaning tag contract table with %q: %v", query, err)
		}
	}
}

func runTagRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewTagRepository(database)

	assertTagNotFound(t, repo, -1)

	first := &models.Tag{
		Name:  "Contract Tag Alpha",
		Color: "#112233",
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) tag.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertTagFields(t, got, first)

	gotByName, err := repo.GetByName(ctx, first.Name)
	if err != nil {
		t.Fatalf("GetByName(first) returned error: %v", err)
	}
	assertTagFields(t, gotByName, first)

	second := &models.Tag{Name: "Contract Tag Beta"}
	third := &models.Tag{Name: "Contract Tag Gamma", Color: "#445566"}
	for _, tag := range []*models.Tag{second, third} {
		if _, err := repo.Create(ctx, tag); err != nil {
			t.Fatalf("Create(%q) returned error: %v", tag.Name, err)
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
	for i, want := range []*models.Tag{first, second, third} {
		assertTagFields(t, &byIDs[i], want)
	}

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	if _, err := repo.Create(ctx, &models.Tag{Name: "Seed Decoy Tag", Color: "#000000"}); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	tags, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	contractTags := filterTagContractRows(tags)
	if len(contractTags) != 3 {
		t.Fatalf("List() contract tag len = %d, want 3 in all tags %+v", len(contractTags), tags)
	}
	for i, want := range []*models.Tag{first, second, third} {
		assertTagFields(t, &contractTags[i], want)
	}

	first.Name = "Contract Tag Alpha Updated"
	first.Color = "#AABBCC"
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("Update(first) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(updated first) returned error: %v", err)
	}
	assertTagFields(t, got, first)

	first.Color = ""
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("Update(clear color) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(cleared color) returned error: %v", err)
	}
	assertTagFields(t, got, first)

	missing := *first
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertTagNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func filterTagContractRows(tags []models.Tag) []models.Tag {
	var contractTags []models.Tag
	for _, tag := range tags {
		if strings.HasPrefix(tag.Name, tagContractNamePrefix) {
			contractTags = append(contractTags, tag)
		}
	}
	return contractTags
}

func assertTagFields(t *testing.T, got, want *models.Tag) {
	t.Helper()

	if got == nil {
		t.Fatal("tag = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("tag.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Name != want.Name {
		t.Fatalf("tag.Name = %q, want %q", got.Name, want.Name)
	}
	if got.Color != want.Color {
		t.Fatalf("tag.Color = %q, want %q", got.Color, want.Color)
	}
}

func assertTagNotFound(t *testing.T, repo *TagRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) tag = %+v, want nil", id, got)
	}
}
