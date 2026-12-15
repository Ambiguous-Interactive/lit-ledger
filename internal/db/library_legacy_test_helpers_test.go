package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func ensureLegacyZeroLibraryForContract(t *testing.T, database *DB, name string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO libraries (id, name, description, created_at, updated_at)
		VALUES (0, ?, ?, ?, ?)
		ON CONFLICT(id) DO NOTHING`)
	//#nosec G701 -- test-owned compatibility fixture SQL is routed through the dialect placeholder rewriter; values are still bound as parameters
	if _, err := database.Writer().ExecContext(
		context.Background(),
		query,
		name,
		"legacy default-library compatibility fixture",
		models.Now(),
		models.Now(),
	); err != nil {
		t.Fatalf("creating legacy zero library fixture: %v", err)
	}
}

func insertLegacyZeroLibraryBookForContract(t *testing.T, database *DB, title string) int64 {
	t.Helper()
	ensureLegacyZeroLibraryForContract(t, database, title+" Library")

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (library_id, title, source, media_type, created_at, updated_at)
		VALUES (0, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- test-owned compatibility fixture SQL is routed through the dialect placeholder rewriter; values are still bound as parameters
	if err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		title,
		"manual",
		models.MediaTypeUnknown,
		models.Now(),
		models.Now(),
	).Scan(&id); err != nil {
		t.Fatalf("creating legacy zero-library book fixture %q: %v", title, err)
	}
	return id
}
