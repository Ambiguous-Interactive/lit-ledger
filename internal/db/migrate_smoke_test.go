package db_test

import (
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// Keep the smoke test self-contained so go test can run this file on its own.
func TestRunMigrationsCreatesSchemaTable(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "migrate-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	writer := database.Writer()

	if err := db.RunMigrations(t.Context(), writer); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	var tableName string
	err = writer.QueryRowContext(t.Context(),
		"SELECT name FROM sqlite_master WHERE type='table' AND name='schema_migrations'",
	).Scan(&tableName)
	if err != nil {
		t.Fatalf("schema_migrations table lookup: %v", err)
	}
	if tableName != "schema_migrations" {
		t.Errorf("table name = %q, want schema_migrations", tableName)
	}
}
