package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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

// userContentContractUserDisplayNamePrefix tags every user row seeded by
// createUserContentContractUser so the per-slice cleanup helpers can wipe the
// seeded users (after their child content rows + books) via a
// `display_name LIKE` pattern, mirroring the title-pattern convention used for
// seeded books. Each slice composes a slice-specific prefix onto this base so
// the three user_content contract files never collide on a shared user row.
const userContentContractUserDisplayNamePrefix = "Contract User Content User "

// createUserContentContractUser inserts a users row with the given display name
// via raw SQL routed through the dialect placeholder rewriter so the test seeds
// work on both SQLite and Postgres. It mirrors createUserContentContractBook:
// every nullable text column is bound (email is given a value derived from the
// display name so the per-user-content contracts can still seed multiple
// distinct users; avatar columns are NULL), status is forced to 'active', and
// both timestamps carry the fixed `userContentContractBookTimestampMillis` past
// stamp so any future ORDER BY assertion over users remains deterministic.
//
// Per-user scoping (Phase 5) made the three reading-data tables reference
// users(id) via a real FK, so the contract tests must seed a genuine user row
// before they can write rating/review/reading_status rows; this helper is the
// shared seed for that requirement.
func createUserContentContractUser(t *testing.T, database *DB, displayName string) int64 {
	t.Helper()

	// Reference the production const so the seed cannot drift from the real
	// INSERT (this test file is package db, so the unexported const is in
	// scope). The duplicate-SQL contract intentionally does not scan _test.go
	// files; fixing this same-package instance keeps the fixture honest.
	query := database.Dialect().RewritePlaceholders(insertUserReturningIDSQL)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		displayName,
		displayName+"@contract.user-content.example.test",
		nil,
		nil,
		"active",
		userContentContractBookTimestampMillis,
		userContentContractBookTimestampMillis,
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating user content contract user %q: %v", displayName, err)
	}
	return id
}
