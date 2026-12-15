package db

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	embeddingContractSlug         = "embedding"
	embeddingContractTitlePrefix  = "Contract Embedding Book "
	embeddingContractTitlePattern = embeddingContractTitlePrefix + "%"
	embeddingContractModelPrefix  = "contract.embedding."
	embeddingContractModelPattern = embeddingContractModelPrefix + "%"
)

func TestEmbeddingRepositoryContract(t *testing.T) {
	runRepositoryContract(t, embeddingContractSlug, func(t *testing.T, database *DB) {
		cleanEmbeddingContractTables(t, database)
		t.Cleanup(func() {
			cleanEmbeddingContractTables(t, database)
		})
		runEmbeddingRepositoryContract(t, database)
	})
}

func cleanEmbeddingContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, embeddingContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM book_embeddings
				WHERE model LIKE ?
				OR book_id IN (SELECT id FROM books WHERE title LIKE ?)`,
			args: []any{embeddingContractModelPattern, embeddingContractTitlePattern},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ?",
			args:  []any{embeddingContractTitlePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning embedding contract table with %q: %v", query, err)
		}
	}
}

func runEmbeddingRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewEmbeddingRepository(database)

	modelAlpha := embeddingContractModelPrefix + "alpha"
	modelBeta := embeddingContractModelPrefix + "beta"

	assertEmbeddingNotFound(t, repo, -1, modelAlpha)
	if err := repo.DeleteByBookID(ctx, -1, modelAlpha); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByBookID(missing) error = %v, want ErrNotFound", err)
	}

	bookAlphaID := createEmbeddingContractBook(t, database, embeddingContractTitlePrefix+"Alpha")
	bookBetaID := createEmbeddingContractBook(t, database, embeddingContractTitlePrefix+"Beta")
	bookGammaID := createEmbeddingContractBook(t, database, embeddingContractTitlePrefix+"Gamma")

	first := &models.BookEmbedding{
		BookID:    bookAlphaID,
		Model:     modelAlpha,
		Embedding: []byte(`[0.1,0.2]`),
		CreatedAt: models.FromUnixMilli(1_700_000_000_001),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_002),
	}
	firstID, err := repo.Upsert(ctx, first)
	if err != nil {
		t.Fatalf("Upsert(insert first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Upsert(insert first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Upsert(insert first) embedding.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByBookID(ctx, bookAlphaID, modelAlpha)
	if err != nil {
		t.Fatalf("GetByBookID(first) returned error: %v", err)
	}
	assertEmbeddingFields(t, got, first)

	update := &models.BookEmbedding{
		BookID:    bookAlphaID,
		Model:     modelAlpha,
		Embedding: []byte(`[9.9,8.8]`),
		CreatedAt: models.FromUnixMilli(1_700_000_009_999),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_003),
	}
	updateID, err := repo.Upsert(ctx, update)
	if err != nil {
		t.Fatalf("Upsert(update first) returned error: %v", err)
	}
	if updateID != firstID {
		t.Fatalf("Upsert(update first) id = %d, want %d", updateID, firstID)
	}
	if update.ID != firstID {
		t.Fatalf("Upsert(update first) embedding.ID = %d, want %d", update.ID, firstID)
	}

	wantUpdated := *update
	wantUpdated.ID = firstID
	wantUpdated.CreatedAt = first.CreatedAt
	got, err = repo.GetByBookID(ctx, bookAlphaID, modelAlpha)
	if err != nil {
		t.Fatalf("GetByBookID(updated first) returned error: %v", err)
	}
	assertEmbeddingFields(t, got, &wantUpdated)

	sameBookBeta := &models.BookEmbedding{
		BookID:    bookAlphaID,
		Model:     modelBeta,
		Embedding: []byte(`[2.2,3.3]`),
		CreatedAt: models.FromUnixMilli(1_700_000_000_010),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_011),
	}
	sameBookBetaID, err := repo.Upsert(ctx, sameBookBeta)
	if err != nil {
		t.Fatalf("Upsert(same book beta) returned error: %v", err)
	}
	if sameBookBetaID == firstID {
		t.Fatalf("Upsert(same book beta) id = %d, want distinct from alpha id %d", sameBookBetaID, firstID)
	}

	gotAlpha, err := repo.GetByBookID(ctx, bookAlphaID, modelAlpha)
	if err != nil {
		t.Fatalf("GetByBookID(same book alpha) returned error: %v", err)
	}
	assertEmbeddingFields(t, gotAlpha, &wantUpdated)

	gotSameBookBeta, err := repo.GetByBookID(ctx, bookAlphaID, modelBeta)
	if err != nil {
		t.Fatalf("GetByBookID(same book beta) returned error: %v", err)
	}
	assertEmbeddingFields(t, gotSameBookBeta, sameBookBeta)
	if gotAlpha.ID == gotSameBookBeta.ID {
		t.Fatalf("same book model lookups returned same id %d, want distinct embeddings", gotAlpha.ID)
	}

	second := &models.BookEmbedding{
		BookID:    bookBetaID,
		Model:     modelAlpha,
		Embedding: []byte(`[0.3,0.4]`),
		CreatedAt: models.FromUnixMilli(1_700_000_000_004),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_005),
	}
	if _, err := repo.Upsert(ctx, second); err != nil {
		t.Fatalf("Upsert(second alpha) returned error: %v", err)
	}

	third := &models.BookEmbedding{
		BookID:    bookGammaID,
		Model:     modelBeta,
		Embedding: []byte(`[0.5,0.6]`),
		CreatedAt: models.FromUnixMilli(1_700_000_000_006),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_007),
	}
	if _, err := repo.Upsert(ctx, third); err != nil {
		t.Fatalf("Upsert(third beta) returned error: %v", err)
	}

	// non-contract decoy row keeps the ListAll isolation logic exercised even when no migration seeds this table
	decoyBookID := createEmbeddingDecoyBook(t, database)
	decoy := &models.BookEmbedding{
		BookID:    decoyBookID,
		Model:     "seed.decoy.embedding",
		Embedding: []byte(`[7.7]`),
		CreatedAt: models.FromUnixMilli(1_700_000_000_008),
		UpdatedAt: models.FromUnixMilli(1_700_000_000_009),
	}
	if _, err := repo.Upsert(ctx, decoy); err != nil {
		t.Fatalf("Upsert(decoy) returned error: %v", err)
	}

	embeddings, err := repo.ListAll(ctx, modelAlpha)
	if err != nil {
		t.Fatalf("ListAll(%q) returned error: %v", modelAlpha, err)
	}
	assertEmbeddingListByBookID(t, embeddings, map[int64]*models.BookEmbedding{
		bookAlphaID: &wantUpdated,
		bookBetaID:  second,
	})

	embeddings, err = repo.ListAll(ctx, modelBeta)
	if err != nil {
		t.Fatalf("ListAll(%q) returned error: %v", modelBeta, err)
	}
	assertEmbeddingListByBookID(t, embeddings, map[int64]*models.BookEmbedding{
		bookAlphaID: sameBookBeta,
		bookGammaID: third,
	})

	assertEmbeddingCount(t, repo, modelAlpha, 2)
	assertEmbeddingCount(t, repo, modelBeta, 2)
	assertEmbeddingCount(t, repo, embeddingContractModelPrefix+"missing", 0)

	if err := repo.DeleteByBookID(ctx, bookAlphaID, modelAlpha); err != nil {
		t.Fatalf("DeleteByBookID(first) returned error: %v", err)
	}
	assertEmbeddingNotFound(t, repo, bookAlphaID, modelAlpha)
	gotSameBookBeta, err = repo.GetByBookID(ctx, bookAlphaID, modelBeta)
	if err != nil {
		t.Fatalf("GetByBookID(same book beta after alpha delete) returned error: %v", err)
	}
	assertEmbeddingFields(t, gotSameBookBeta, sameBookBeta)
	if err := repo.DeleteByBookID(ctx, bookAlphaID, modelAlpha); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByBookID(first again) error = %v, want ErrNotFound", err)
	}
	assertEmbeddingCount(t, repo, modelAlpha, 1)
	assertEmbeddingCount(t, repo, modelBeta, 2)
}

func createEmbeddingContractBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	return createEmbeddingBook(t, database, title)
}

func createEmbeddingDecoyBook(t *testing.T, database *DB) int64 {
	t.Helper()

	return createEmbeddingBook(t, database, "Seed Decoy Embedding Book")
}

func createEmbeddingBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		title,
		"manual",
		models.MediaTypeUnknown,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating embedding contract book %q: %v", title, err)
	}
	return id
}

func assertEmbeddingListByBookID(t *testing.T, got []models.BookEmbedding, want map[int64]*models.BookEmbedding) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("ListAll() len = %d, want %d in rows %+v", len(got), len(want), got)
	}
	for _, emb := range got {
		if !strings.HasPrefix(emb.Model, embeddingContractModelPrefix) {
			t.Fatalf("ListAll() included non-contract model row %+v", emb)
		}
		wantEmb, ok := want[emb.BookID]
		if !ok {
			t.Fatalf("ListAll() included unexpected book_id %d in rows %+v", emb.BookID, got)
		}
		assertEmbeddingFields(t, &emb, wantEmb)
	}
}

func assertEmbeddingCount(t *testing.T, repo *EmbeddingRepository, model string, want int) {
	t.Helper()

	got, err := repo.CountByModel(context.Background(), model)
	if err != nil {
		t.Fatalf("CountByModel(%q) returned error: %v", model, err)
	}
	if got != want {
		t.Fatalf("CountByModel(%q) = %d, want %d", model, got, want)
	}
}

func assertEmbeddingFields(t *testing.T, got, want *models.BookEmbedding) {
	t.Helper()

	if got == nil {
		t.Fatal("embedding = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("embedding.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("embedding.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Model != want.Model {
		t.Fatalf("embedding.Model = %q, want %q", got.Model, want.Model)
	}
	if !bytes.Equal(got.Embedding, want.Embedding) {
		t.Fatalf("embedding.Embedding = %q, want %q", got.Embedding, want.Embedding)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("embedding.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
	if got.UpdatedAt.Time.UnixMilli() != want.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("embedding.UpdatedAt = %d, want %d", got.UpdatedAt.Time.UnixMilli(), want.UpdatedAt.Time.UnixMilli())
	}
}

func assertEmbeddingNotFound(t *testing.T, repo *EmbeddingRepository, bookID int64, model string) {
	t.Helper()

	got, err := repo.GetByBookID(context.Background(), bookID, model)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(%d, %q) error = %v, want ErrNotFound", bookID, model, err)
	}
	if got != nil {
		t.Fatalf("GetByBookID(%d, %q) embedding = %+v, want nil", bookID, model, got)
	}
}
