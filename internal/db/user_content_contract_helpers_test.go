package db

import (
	"context"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

// userContentContractBookTimestampMillis is the fixed `created_at` / `updated_at`
// millis (2023-11-14T22:13:20Z) stamped onto every seeded book row used by the
// user_content.go contract slices. The deterministic value is deliberately chosen
// to differ from the embeddings_contract_test.go::createEmbeddingBook seed (which
// shares the same literal but the helpers are intentionally separate so each slice
// can evolve independently). Using a fixed past millis instead of wall-clock millis
// makes ORDER BY assertions on dependent tables deterministic across test runs.
const userContentContractBookTimestampMillis = int64(1_700_000_000_000)

// createUserContentContractBook inserts a books row with the given title via
// raw SQL routed through the dialect placeholder rewriter so the test seeds
// work on both SQLite and Postgres. The shared helper backs every contract
// test file in the user_content.go slice family (user_ratings,
// user_reviews, reading_status) so each file's `create<X>ContractBook`
// helper is a thin titled wrapper around this one — matching the
// embeddings_contract_test.go::createEmbeddingBook pattern.
//
// Deliberate difference vs. createEmbeddingBook: this helper stamps the
// fixed `userContentContractBookTimestampMillis` into both `created_at`
// and `updated_at`, while createEmbeddingBook ALSO uses a fixed past
// millis (not the wall clock). The two helpers are kept separate so the
// user_content slice family can evolve its seed shape independently of
// the embeddings slice; both intentionally avoid the wall-clock pattern
// used by repository implementations so dependent-table ORDER BY
// assertions are deterministic.
func createUserContentContractBook(t *testing.T, database *DB, title string) int64 {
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
		userContentContractBookTimestampMillis,
		userContentContractBookTimestampMillis,
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating user content contract book %q: %v", title, err)
	}
	return id
}
