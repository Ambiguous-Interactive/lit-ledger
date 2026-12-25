package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// mappedTagNames reads the linked tag names for the mapping's book.
func mappedTagNames(t *testing.T, database *db.DB, bookID int64) []string {
	t.Helper()
	rows, err := database.Reader().Query(
		`SELECT t.name FROM book_tags bt JOIN tags t ON t.id = bt.tag_id
		 WHERE bt.book_id = ? ORDER BY t.name`, bookID)
	if err != nil {
		t.Fatalf("query book tags: %v", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan tag name: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tag names: %v", err)
	}
	return names
}

// baselineTags decodes the tags key of the mapping's seeded field baseline,
// read from the column the list endpoint deliberately omits.
func baselineTags(t *testing.T, database *db.DB, mappingID int64) []string {
	t.Helper()
	var raw sql.NullString
	if err := database.Reader().QueryRow(
		`SELECT source_fields_baseline FROM calibre_book_mappings WHERE id = ?`, mappingID).Scan(&raw); err != nil || !raw.Valid {
		t.Fatalf("source_fields_baseline = %q, err %v, want the import-seeded baseline", raw.String, err)
	}
	var doc struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal([]byte(raw.String), &doc); err != nil {
		t.Fatalf("decode baseline: %v", err)
	}
	return doc.Tags
}

// calibreLinkTag mutates the source metadata.db so the next sync observes
// the changed tag set, the way a librarian editing Calibre between syncs does.
func calibreLinkTag(t *testing.T, dir, name string, tagID, bookID int64) {
	t.Helper()
	cdb, err := sql.Open(db.DriverName(), filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatalf("open metadata.db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(`INSERT OR IGNORE INTO tags (id, name) VALUES (?, ?)`, tagID, name); err != nil {
		t.Fatalf("insert source tag %q: %v", name, err)
	}
	if _, err := cdb.Exec(`INSERT OR IGNORE INTO books_tags_link (id, book, tag) VALUES (?, ?, ?)`, 900+tagID, bookID, tagID); err != nil {
		t.Fatalf("link source tag %q: %v", name, err)
	}
}

func calibreUnlinkTag(t *testing.T, dir string, tagID int64) {
	t.Helper()
	cdb, err := sql.Open(db.DriverName(), filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatalf("open metadata.db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(`DELETE FROM books_tags_link WHERE tag = ?`, tagID); err != nil {
		t.Fatalf("unlink source tag %d: %v", tagID, err)
	}
}

// seedUUID adds the Calibre books.uuid column and stamps one book, using
// the same ALTER pattern the other uuid-bearing fixtures apply.
func seedUUID(t *testing.T, dir string, bookID int64, uuid string) {
	t.Helper()
	cdb, err := sql.Open(db.DriverName(), filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatalf("open metadata.db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(`ALTER TABLE books ADD COLUMN uuid TEXT; UPDATE books SET uuid = ? WHERE id = ?`, uuid, bookID); err != nil {
		t.Fatalf("seed book uuid: %v", err)
	}
}

// TestCalibreSyncService_TagOwnershipSecondSync proves the second Calibre
// sync owns tags: the import seeds the tag baseline, a curator-untouched set
// follows the source in the same transaction as the other fields, a
// curator-only removal keeps the curated links, and both-sides edits record
// the per-field conflict on the sync log.
func TestCalibreSyncService_TagOwnershipSecondSync(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithEnrichment(t, dir)
	// Give book 10 a source UUID so the second sync confirms identity and
	// the ownership contract may WRITE refreshed links — the uuid-less
	// path only adopts equal values and reports drift.
	seedUUID(t, dir, 10, "calibre-tag-ownership-uuid-10")

	lib, err := svc.AddLibrary(ctx, "Tag Ownership Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("mappings = %d, want 1", len(mappings))
	}
	mapping := mappings[0]

	// The import seeds the baseline with the observed tag set.
	baseline := baselineTags(t, database, mapping.ID)
	if !slices.Equal(slices.Sorted(slices.Values(baseline)), []string{"classic", "fiction"}) {
		t.Fatalf("baseline tags = %v, want the seeded {classic, fiction}", baseline)
	}

	// Calibre drops "classic" and adds "space opera"; the library never
	// touched the links, so the second sync follows the source.
	calibreUnlinkTag(t, dir, 51)
	calibreLinkTag(t, dir, "space opera", 52, 10)

	log2, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(log2.FieldConflicts) != 0 {
		t.Fatalf("second sync conflicts = %+v, want a clean source-following refresh", log2.FieldConflicts)
	}
	if names := mappedTagNames(t, database, mapping.BookID); !slices.Equal(names, []string{"fiction", "space opera"}) {
		t.Fatalf("tags after second sync = %v, want the source set {fiction, space opera}", names)
	}

	// The curator removes "fiction" in Lit Ledger. The source still links
	// it, so the third sync keeps the curated set without a conflict.
	if _, err := database.Writer().Exec(`DELETE FROM book_tags WHERE book_id = ? AND tag_id = (SELECT id FROM tags WHERE name = 'fiction')`, mapping.BookID); err != nil {
		t.Fatalf("curator tag removal: %v", err)
	}
	log3, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("third sync: %v", err)
	}
	if len(log3.FieldConflicts) != 0 {
		t.Fatalf("third sync conflicts = %+v, want the curator's removal kept", log3.FieldConflicts)
	}
	if names := mappedTagNames(t, database, mapping.BookID); !slices.Equal(names, []string{"space opera"}) {
		t.Fatalf("tags after third sync = %v, want the curated {space opera} kept", names)
	}

	// Both sides edit: Calibre re-links its existing "classic" tag (tag
	// id 51 — Calibre reuses the tag row, only the link was deleted)
	// while Lit Ledger still misses it, and the sync records the
	// per-field tags conflict.
	calibreLinkTag(t, dir, "classic", 51, 10)
	log4, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("fourth sync: %v", err)
	}
	found := false
	for _, conflict := range log4.FieldConflicts {
		if conflict.Field == models.CalibreFieldTags {
			found = true
			if conflict.BookID != mapping.BookID {
				t.Fatalf("tags conflict book = %d, want %d", conflict.BookID, mapping.BookID)
			}
			if conflict.SourceValue != "classic\x00fiction\x00space opera" || conflict.CatalogValue != "space opera" {
				t.Fatalf("tags conflict values = %q / %q, want the sorted source set next to the curated set",
					conflict.SourceValue, conflict.CatalogValue)
			}
		}
	}
	if !found {
		t.Fatalf("fourth sync conflicts = %+v, want the per-field tags conflict", log4.FieldConflicts)
	}
	// The conflicted links keep the catalog's value.
	if names := mappedTagNames(t, database, mapping.BookID); !slices.Equal(names, []string{"space opera"}) {
		t.Fatalf("tags after conflict = %v, want the curated links preserved", names)
	}
}
