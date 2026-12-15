package db

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

// TestMigration012_BackfillsCalibreSource verifies the 012 migration backfills
// source='calibre' for books with a row in calibre_book_mappings, backfills
// source='ebook_sync' for books with a deterministic ebook_sync_events
// linkage, and leaves everything else at the 'manual' default.
func TestMigration012_BackfillsCalibreSource(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()

	// Run migrations up to 011 so we can insert pre-migration state.
	if err := runMigrationsThrough(ctx, writer, "011_device_registrations.sql"); err != nil {
		t.Fatalf("runMigrationsThrough: %v", err)
	}

	// Insert four books with no source column (it doesn't exist yet).
	now := int64(1_700_000_000_000)
	for i, title := range []string{"Calibre Book", "LibraryThing Book", "Manual Book", "Ebook Sync Book"} {
		_, err := writer.ExecContext(ctx,
			`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			i+1, title, now, now)
		if err != nil {
			t.Fatalf("insert book %d: %v", i+1, err)
		}
	}

	// Seed a calibre library + mapping for book 1.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_libraries (id, name, library_path, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		1, "Test", "/tmp/calibre", now, now); err != nil {
		t.Fatalf("insert library: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_mappings (library_id, calibre_book_id, book_id, last_sync_at) VALUES (?, ?, ?, ?)`,
		1, 42, 1, now); err != nil {
		t.Fatalf("insert mapping: %v", err)
	}

	// Seed an ebook_sync_events row linking book 4 to a synthetic event.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO ebook_sync_events (source, file_path, file_name, format, status, book_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"watcher", "/tmp/watched/x.epub", "x.epub", "epub", "completed", 4, now); err != nil {
		t.Fatalf("insert ebook_sync_events row: %v", err)
	}

	// Apply the 012 migration.
	if err := runMigration(ctx, writer, "012_book_source.sql"); err != nil {
		t.Fatalf("run 012: %v", err)
	}

	tests := []struct {
		bookID     int64
		wantSource string
		label      string
	}{
		{bookID: 1, wantSource: "calibre", label: "calibre"},
		{bookID: 2, wantSource: "manual", label: "manual-librarything-unlinked"},
		{bookID: 3, wantSource: "manual", label: "manual-default"},
		{bookID: 4, wantSource: "ebook_sync", label: "ebook_sync"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.label, func(t *testing.T) {
			var src string
			if err := writer.QueryRowContext(ctx, `SELECT source FROM books WHERE id = ?`, tc.bookID).Scan(&src); err != nil {
				t.Fatalf("select source: %v", err)
			}
			if src != tc.wantSource {
				t.Errorf("book %d source = %q, want %q", tc.bookID, src, tc.wantSource)
			}
		})
	}
}

// TestMigration012_CheckConstraintRejectsUnknownSource asserts the books.source
// CHECK constraint rejects values outside the registry.
func TestMigration012_CheckConstraintRejectsUnknownSource(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	_, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		"Bad", "goodreads", now, now)
	if err == nil {
		t.Fatal("insert with unknown source succeeded, want CHECK violation")
	}
}

// TestMigration012_CheckConstraintAcceptsAllRegistryIDs asserts every ID in the
// registry is accepted by the CHECK constraint — i.e. the migration SQL and
// registry are in sync.
func TestMigration012_CheckConstraintAcceptsAllRegistryIDs(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	for _, id := range sources.IDs() {
		_, err := writer.ExecContext(ctx,
			`INSERT INTO books (title, source, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			"Book "+id, id, now, now)
		if err != nil {
			t.Errorf("insert with source=%q failed: %v", id, err)
		}
	}
}

// TestMigration012_CheckConstraintMatchesRegistry asserts zero drift between
// the CHECK constraint baked into the migration SQL and the registry — in
// BOTH directions. The constraint set (parsed from sqlite_master) must equal
// sources.IDs() exactly: no missing entries (registry adds), no extra entries
// (migration drift). The migration file itself must contain an exact substring
// match of sources.CheckConstraintList() so the canonical sorted list is the
// only source of truth for both runtime DB schema and on-disk SQL.
func TestMigration012_CheckConstraintMatchesRegistry(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	reader := database.Reader()
	ctx := context.Background()

	var sqlText sql.NullString
	if err := reader.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type='table' AND name='books'`).Scan(&sqlText); err != nil {
		t.Fatalf("read books schema: %v", err)
	}
	if !sqlText.Valid {
		t.Fatal("books schema sql is null")
	}

	parsed := parseCheckSourceLiterals(t, sqlText.String)
	wantSet := make(map[string]struct{}, len(sources.IDs()))
	for _, id := range sources.IDs() {
		wantSet[id] = struct{}{}
	}
	gotSet := make(map[string]struct{}, len(parsed))
	for _, id := range parsed {
		gotSet[id] = struct{}{}
	}

	for id := range wantSet {
		if _, ok := gotSet[id]; !ok {
			t.Errorf("books CHECK constraint missing registry id %q; full schema: %s", id, sqlText.String)
		}
	}
	for id := range gotSet {
		if _, ok := wantSet[id]; !ok {
			t.Errorf("books CHECK constraint has extra literal %q not in registry; full schema: %s", id, sqlText.String)
		}
	}

	// Second invariant: the migration file on disk must contain the exact
	// canonical sorted literal list produced by sources.CheckConstraintList().
	raw, err := migrationFS.ReadFile("migrations/012_book_source.sql")
	if err != nil {
		t.Fatalf("read migration file: %v", err)
	}
	want := sources.CheckConstraintList()
	if !strings.Contains(string(raw), want) {
		t.Errorf("migration 012 missing canonical CHECK literal list %q; got:\n%s", want, string(raw))
	}
}

// parseCheckSourceLiterals extracts single-quoted literals from the first
// "source IN (...)" CHECK clause in the books schema returned by sqlite_master.
func parseCheckSourceLiterals(t *testing.T, schema string) []string {
	t.Helper()

	// Match ...source IN (...) where the dots allow whitespace, accept the
	// exact shape emitted by SQLite.
	re := regexp.MustCompile(`(?is)source\s+IN\s*\(([^)]*)\)`)
	m := re.FindStringSubmatch(schema)
	if m == nil {
		t.Fatalf("could not locate source IN (...) CHECK in schema: %s", schema)
	}

	litRe := regexp.MustCompile(`'([^']*)'`)
	matches := litRe.FindAllStringSubmatch(m[1], -1)
	out := make([]string, 0, len(matches))
	for _, mm := range matches {
		out = append(out, mm[1])
	}
	sort.Strings(out)
	return out
}

// runMigrationsThrough applies every migration up to and including stopAt.
func runMigrationsThrough(ctx context.Context, db *sql.DB, stopAt string) error {
	if err := createMigrationsTable(ctx, db); err != nil {
		return err
	}
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if applied[name] {
			continue
		}
		if err := runMigration(ctx, db, name); err != nil {
			return err
		}
		if name == stopAt {
			break
		}
	}
	return nil
}
