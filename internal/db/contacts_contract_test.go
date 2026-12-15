package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	contactContractSlug        = "contact"
	contactContractNamePrefix  = "Contract Contact "
	contactContractNamePattern = contactContractNamePrefix + "%"
)

func TestContactRepositoryContract(t *testing.T) {
	runRepositoryContract(t, contactContractSlug, func(t *testing.T, database *DB) {
		cleanContactContractTables(t, database)
		t.Cleanup(func() {
			cleanContactContractTables(t, database)
		})
		runContactRepositoryContract(t, database)
	})
}

func cleanContactContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, contactContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM contacts WHERE name LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract name pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, contactContractNamePattern); err != nil {
		t.Fatalf("cleaning contact contract table with %q: %v", query, err)
	}
}

func runContactRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewContactRepository(database)

	assertContactNotFound(t, repo, -1)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	if _, err := repo.Create(ctx, &models.Contact{Name: "Seed Decoy Contact"}); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	// contract contacts are created last so ORDER BY id places them after any seed/decoy rows; offsetting by the pre-insert baseline keeps the pagination contract seed-resilient
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}

	first := &models.Contact{
		Name:      "Contract Contact Alpha",
		Email:     "alpha@contract.example",
		Phone:     "+15555550001",
		Address:   "1 Contract Way",
		Notes:     "alpha contract notes",
		CreatedAt: models.FromUnixMilli(1_700_000_000_001),
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) contact.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertContactFields(t, got, first)

	second := &models.Contact{
		Name:      "Contract Contact Beta",
		CreatedAt: models.FromUnixMilli(1_700_000_000_002),
	}
	third := &models.Contact{
		Name:      "Contract Contact Gamma",
		Email:     "gamma@contract.example",
		Notes:     "gamma contract notes",
		CreatedAt: models.FromUnixMilli(1_700_000_000_003),
	}
	for _, contact := range []*models.Contact{second, third} {
		if _, err := repo.Create(ctx, contact); err != nil {
			t.Fatalf("Create(%q) returned error: %v", contact.Name, err)
		}
	}

	gotSecond, err := repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(second) returned error: %v", err)
	}
	assertContactFields(t, gotSecond, second)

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
		t.Fatalf("List(second page) = %+v, want only contact id %d", page, third.ID)
	}

	first.Name = "Contract Contact Alpha Updated"
	first.Email = "alpha-updated@contract.example"
	first.Phone = ""
	first.Address = "2 Updated Way"
	first.Notes = "alpha updated notes"
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("Update(first) returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(updated first) returned error: %v", err)
	}
	assertContactFields(t, got, first)

	missing := *first
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertContactNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func assertContactFields(t *testing.T, got, want *models.Contact) {
	t.Helper()

	if got == nil {
		t.Fatal("contact = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("contact.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Name != want.Name {
		t.Fatalf("contact.Name = %q, want %q", got.Name, want.Name)
	}
	if got.Email != want.Email {
		t.Fatalf("contact.Email = %q, want %q", got.Email, want.Email)
	}
	if got.Phone != want.Phone {
		t.Fatalf("contact.Phone = %q, want %q", got.Phone, want.Phone)
	}
	if got.Address != want.Address {
		t.Fatalf("contact.Address = %q, want %q", got.Address, want.Address)
	}
	if got.Notes != want.Notes {
		t.Fatalf("contact.Notes = %q, want %q", got.Notes, want.Notes)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("contact.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

func assertContactNotFound(t *testing.T, repo *ContactRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) contact = %+v, want nil", id, got)
	}
}
