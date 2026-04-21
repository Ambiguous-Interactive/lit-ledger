package db

import (
	"context"
	"database/sql"
	"testing"
)

// TestMigration016_ReattributesLibraryThingManualRows verifies the 016
// migration rewrites `books.source` from 'manual' to 'librarything' for rows
// whose `created_at` falls within the ±1h window of a completed LT import,
// leaves manual rows outside the window alone, and does not touch rows
// already tagged with a non-manual source.
func TestMigration016_ReattributesLibraryThingManualRows(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()

	// Apply everything up to and including 015; we want to stage pre-016 state
	// and then run 016 against it.
	if err := runMigrationsThrough(ctx, writer, "015_calibre_schedules.sql"); err != nil {
		t.Fatalf("runMigrationsThrough: %v", err)
	}

	const importedAt int64 = 1_700_000_000_000 // ms
	const windowMs int64 = 3_600_000           // 1 hour

	// Seed a completed LT import_history row centered on importedAt.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO import_history (id, source, filename, record_count, imported_at, status)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		1, "librarything", "lt.tsv", 3, importedAt, "completed"); err != nil {
		t.Fatalf("insert import_history: %v", err)
	}

	// Three books inside the window, tagged 'manual'. Should flip to librarything.
	for i, title := range []string{"LT Book A", "LT Book B", "LT Book C"} {
		created := importedAt + int64(i)*1000 // slightly staggered
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			i+1, title, "manual", created, created); err != nil {
			t.Fatalf("insert book %d: %v", i+1, err)
		}
	}

	// One manual book far outside any import window — must stay manual.
	outsideCreated := importedAt + 10*windowMs
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		10, "Outside Window", "manual", outsideCreated, outsideCreated); err != nil {
		t.Fatalf("insert outside book: %v", err)
	}

	// One calibre book inside the window — must stay calibre.
	calibreCreated := importedAt + 500
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		20, "Calibre Book In Window", "calibre", calibreCreated, calibreCreated); err != nil {
		t.Fatalf("insert calibre book: %v", err)
	}

	// Capture pre-migration updated_at for the books that will flip so we can
	// assert the migration bumped it.
	preUpdates := make(map[int64]int64)
	rows, err := writer.QueryContext(ctx, `SELECT id, updated_at FROM books`)
	if err != nil {
		t.Fatalf("select pre updated_at: %v", err)
	}
	for rows.Next() {
		var id, u int64
		if err := rows.Scan(&id, &u); err != nil {
			t.Fatalf("scan: %v", err)
		}
		preUpdates[id] = u
	}
	rows.Close()

	// Run migration 016.
	if err := runMigration(ctx, writer, "016_librarything_backfill.sql"); err != nil {
		t.Fatalf("run 016: %v", err)
	}

	// Positive assertions: the three in-window manual books flipped and had
	// updated_at bumped.
	for _, id := range []int64{1, 2, 3} {
		var src string
		var updated int64
		if err := writer.QueryRowContext(ctx,
			`SELECT source, updated_at FROM books WHERE id = ?`, id).Scan(&src, &updated); err != nil {
			t.Fatalf("select book %d: %v", id, err)
		}
		if src != "librarything" {
			t.Errorf("book %d source = %q, want %q", id, src, "librarything")
		}
		if updated <= preUpdates[id] {
			t.Errorf("book %d updated_at = %d, want > %d", id, updated, preUpdates[id])
		}
	}

	// Negative assertion: the out-of-window manual book stayed manual.
	var outsideSrc string
	if err := writer.QueryRowContext(ctx,
		`SELECT source FROM books WHERE id = ?`, 10).Scan(&outsideSrc); err != nil {
		t.Fatalf("select outside book: %v", err)
	}
	if outsideSrc != "manual" {
		t.Errorf("outside-window book source = %q, want %q", outsideSrc, "manual")
	}

	// Negative assertion: the calibre book inside the window stayed calibre.
	var calibreSrc string
	if err := writer.QueryRowContext(ctx,
		`SELECT source FROM books WHERE id = ?`, 20).Scan(&calibreSrc); err != nil {
		t.Fatalf("select calibre book: %v", err)
	}
	if calibreSrc != "calibre" {
		t.Errorf("calibre book source = %q, want %q (migration must only touch manual rows)", calibreSrc, "calibre")
	}
}

// TestMigration016_Idempotent verifies re-running the same SQL statement a
// second time leaves the database unchanged (no new writes to already-
// reattributed rows, no regressions on manual rows that were correctly left
// alone the first time).
func TestMigration016_Idempotent(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()

	if err := runMigrationsThrough(ctx, writer, "015_calibre_schedules.sql"); err != nil {
		t.Fatalf("runMigrationsThrough: %v", err)
	}

	const importedAt int64 = 1_700_000_000_000
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO import_history (id, source, filename, record_count, imported_at, status)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		1, "librarything", "lt.tsv", 1, importedAt, "completed"); err != nil {
		t.Fatalf("insert import_history: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		1, "LT Book", "manual", importedAt, importedAt); err != nil {
		t.Fatalf("insert book: %v", err)
	}

	// First run: via the migration file (records in schema_migrations).
	if err := runMigration(ctx, writer, "016_librarything_backfill.sql"); err != nil {
		t.Fatalf("run 016 first time: %v", err)
	}

	// Snapshot state after first run.
	var src1 string
	var updated1 int64
	if err := writer.QueryRowContext(ctx,
		`SELECT source, updated_at FROM books WHERE id = ?`, 1).Scan(&src1, &updated1); err != nil {
		t.Fatalf("snapshot after first run: %v", err)
	}
	if src1 != "librarything" {
		t.Fatalf("after first run, source = %q, want %q", src1, "librarything")
	}

	// Re-execute the migration SQL directly (we cannot re-run via runMigration
	// because schema_migrations blocks duplicate applications). The UPDATE
	// must be idempotent on its own.
	const reattributionSQL = `
UPDATE books
SET    source     = 'librarything',
       updated_at = (unixepoch() * 1000)
WHERE  source = 'manual'
  AND  EXISTS (
           SELECT 1
           FROM   import_history ih
           WHERE  ih.source      = 'librarything'
             AND  ih.status      = 'completed'
             AND  books.created_at >= ih.imported_at - 3600000
             AND  books.created_at <= ih.imported_at + 3600000
       );`
	if _, err := writer.ExecContext(ctx, reattributionSQL); err != nil {
		t.Fatalf("re-run reattribution SQL: %v", err)
	}

	// Positive assertion: source still 'librarything'.
	var src2 string
	var updated2 int64
	if err := writer.QueryRowContext(ctx,
		`SELECT source, updated_at FROM books WHERE id = ?`, 1).Scan(&src2, &updated2); err != nil {
		t.Fatalf("snapshot after re-run: %v", err)
	}
	if src2 != "librarything" {
		t.Errorf("after re-run, source = %q, want %q", src2, "librarything")
	}
	// Negative assertion: updated_at must NOT have moved forward because the
	// UPDATE's WHERE clause excludes non-manual rows. If it did, the migration
	// is needlessly rewriting rows on every run (not truly idempotent in the
	// "no side effects" sense).
	if updated2 != updated1 {
		t.Errorf("re-run bumped updated_at from %d to %d; WHERE source='manual' should have prevented any row from matching", updated1, updated2)
	}
}

// TestMigration016_IgnoresFailedImports asserts that only import_history rows
// with status='completed' drive reattribution. An LT import that crashed
// mid-way and is recorded as 'failed' or 'running' must not sweep up manual
// books just because they happen to share a timestamp window.
func TestMigration016_IgnoresFailedImports(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()

	if err := runMigrationsThrough(ctx, writer, "015_calibre_schedules.sql"); err != nil {
		t.Fatalf("runMigrationsThrough: %v", err)
	}

	const importedAt int64 = 1_700_000_000_000
	// A failed LT import — must not trigger reattribution.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO import_history (id, source, filename, record_count, imported_at, status)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		1, "librarything", "lt.tsv", 0, importedAt, "failed"); err != nil {
		t.Fatalf("insert import_history: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		1, "Genuinely Manual", "manual", importedAt, importedAt); err != nil {
		t.Fatalf("insert book: %v", err)
	}

	if err := runMigration(ctx, writer, "016_librarything_backfill.sql"); err != nil {
		t.Fatalf("run 016: %v", err)
	}

	var src string
	if err := writer.QueryRowContext(ctx,
		`SELECT source FROM books WHERE id = ?`, 1).Scan(&src); err != nil {
		t.Fatalf("select: %v", err)
	}
	if src != "manual" {
		t.Errorf("book source = %q, want %q (failed imports must not trigger reattribution)", src, "manual")
	}
}

// Compile-time assertion that *sql.DB is what runMigration expects.
var _ = func(db *sql.DB) { _ = db }
