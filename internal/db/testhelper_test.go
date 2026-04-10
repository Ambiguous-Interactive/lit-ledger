package db

import (
	"context"
	"testing"
)

// newTestDBWithMigrations creates a fresh SQLite database, runs all migrations,
// and returns the DB and a cleanup function.
func newTestDBWithMigrations(t *testing.T) *DB {
	t.Helper()
	database := newTestDB(t)
	if err := RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}
	return database
}
