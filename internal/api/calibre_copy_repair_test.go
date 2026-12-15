package api_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCalibreCopyRepairPreview(t *testing.T) {
	t.Parallel()

	server, database := setupTestServer(t)
	ctx := t.Context()
	ownerID := seedCalibreOwnerLibrary(t, database, "Science fiction")
	bookID := seedCalibreOwnedBook(t, database, ownerID, "Ender's Game")
	admin := seedCalibreAuthzPrincipal(t, database, "repair-admin@example.test")
	contributor := seedCalibreAuthzPrincipal(t, database, "repair-contributor@example.test")
	outsider := seedCalibreAuthzPrincipal(t, database, "repair-outsider@example.test")
	otherOwnerID := seedCalibreOwnerLibrary(t, database, "Other library")
	seedCalibreMembership(t, database, ownerID, admin.UserID, models.InvitationRoleLibraryAdmin)
	seedCalibreMembership(t, database, ownerID, contributor.UserID, models.InvitationRoleContributor)
	seedCalibreMembership(t, database, otherOwnerID, contributor.UserID, models.InvitationRoleLibraryAdmin)
	seedCalibreMembership(t, database, otherOwnerID, outsider.UserID, models.InvitationRoleLibraryAdmin)

	root, source := seedCalibreRepairMetadata(t)

	repo := db.NewCalibreRepository(database)
	registration := &models.CalibreLibrary{OwnerLibraryID: ownerID, Name: "Fiction in Calibre", LibraryPath: root, IsActive: true}
	if _, err := repo.CreateLibrary(ctx, registration); err != nil {
		t.Fatal(err)
	}
	for i, uuid := range []string{"short-uuid", "novel-uuid"} {
		if _, err := repo.CreateBookMapping(ctx, &models.CalibreBookMapping{
			LibraryID: registration.ID, CalibreBookID: int64(i + 1), BookID: bookID, SourceBookUUID: uuid,
		}); err != nil {
			t.Fatal(err)
		}
	}

	path := fmt.Sprintf("/api/calibre/copy-repair?bookId=%d", bookID)
	rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(admin.Token))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview = %d with Cache-Control %q, want 200 with no-store. Body = %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}

	var response struct {
		Data struct {
			BookID int64 `json:"bookId"`
			Copies []struct {
				CalibreBookID   int64    `json:"calibreBookId"`
				SourceUUID      string   `json:"sourceUuid"`
				PublicationDate string   `json:"publicationDate"`
				ISBNs           []string `json:"isbns"`
				Formats         []string `json:"formats"`
				EvidenceStatus  string   `json:"evidenceStatus"`
				EditionEvidence string   `json:"editionEvidence"`
			} `json:"copies"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &response)
	copies := response.Data.Copies
	if response.Data.BookID != bookID || len(copies) != 2 {
		t.Fatalf("preview = %+v, want two copies of book %d", response.Data, bookID)
	}
	short, novel := copies[0], copies[1]
	if short.CalibreBookID != 1 || short.SourceUUID != "short-uuid" || short.PublicationDate != "1977-08-01" ||
		len(short.ISBNs) != 0 || !slices.Equal(short.Formats, []string{"epub"}) ||
		short.EvidenceStatus != "verified" || short.EditionEvidence != "distinct" {
		t.Fatalf("short story evidence = %+v", short)
	}
	if novel.CalibreBookID != 2 || novel.SourceUUID != "novel-uuid" || novel.PublicationDate != "1985-01-15" ||
		!slices.Equal(novel.ISBNs, []string{"9780312932084"}) || !slices.Equal(novel.Formats, []string{"epub"}) ||
		novel.EvidenceStatus != "verified" || novel.EditionEvidence != "distinct" {
		t.Fatalf("novel evidence = %+v", novel)
	}
	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{name: "contributor in target library and admin elsewhere", token: contributor.Token, want: http.StatusForbidden},
		{name: "other library admin", token: outsider.Token, want: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(tc.token))
			if rec.Code != tc.want || strings.Contains(rec.Body.String(), "novel-uuid") {
				t.Fatalf("preview = %d, want %d without source evidence. Body = %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
	t.Run("missing source formats preserve bibliography", func(t *testing.T) {
		epub := filepath.Join(root, "novel", "novel.epub")
		if err := os.Truncate(epub, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(epub, []byte("novel"), 0o600); err != nil {
				t.Error(err)
			}
		})
		rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(admin.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d, want 200. Body = %s", rec.Code, rec.Body.String())
		}
		parseJSON(t, rec.Body, &response)
		copies := response.Data.Copies
		if len(copies) != 2 || copies[0].EditionEvidence != "ambiguous" ||
			copies[1].EvidenceStatus != "verified" || copies[1].EditionEvidence != "ambiguous" ||
			copies[1].PublicationDate != "1985-01-15" ||
			!slices.Equal(copies[1].ISBNs, []string{"9780312932084"}) || len(copies[1].Formats) != 0 {
			t.Fatalf("preview with no available formats for the novel = %+v", copies)
		}
	})

	t.Run("shared UUID with conflicting dates", func(t *testing.T) {
		if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'short-uuid' WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'novel-uuid' WHERE id = 2`); err != nil {
				t.Error(err)
			}
		})
		const updateUUID = `UPDATE calibre_book_mappings SET source_book_uuid = ? WHERE library_id = ? AND calibre_book_id = 2`
		if _, err := database.Writer().ExecContext(ctx, updateUUID, "short-uuid", registration.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := database.Writer().ExecContext(ctx, updateUUID, "novel-uuid", registration.ID); err != nil {
				t.Error(err)
			}
		})
		rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(admin.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d, want 200. Body = %s", rec.Code, rec.Body.String())
		}
		parseJSON(t, rec.Body, &response)
		for _, copy := range response.Data.Copies {
			if copy.EvidenceStatus != "verified" || copy.EditionEvidence != "ambiguous" {
				t.Fatalf("conflicting source %d with a shared UUID = %+v, want ambiguous", copy.CalibreBookID, copy)
			}
		}
	})

	t.Run("matching ISBN editions", func(t *testing.T) {
		if _, err := source.ExecContext(ctx, `
			UPDATE books SET pubdate = '1985-01-15' WHERE id = 1;
			INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '0-312-93208-1');
		`); err != nil {
			t.Fatal(err)
		}
		rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(admin.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("preview = %d, want 200. Body = %s", rec.Code, rec.Body.String())
		}
		parseJSON(t, rec.Body, &response)
		for _, copy := range response.Data.Copies {
			if copy.EditionEvidence != "sameEdition" {
				t.Fatalf("matching source %d evidence = %q, want sameEdition", copy.CalibreBookID, copy.EditionEvidence)
			}
		}
	})

	t.Run("reused source ID", func(t *testing.T) {
		if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'replacement-uuid', title = 'Replacement title' WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
		rec := doRequestWithHeaders(t, server, http.MethodGet, path, "", calibreAuthHeaders(admin.Token))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Replacement title") || strings.Contains(rec.Body.String(), "replacement-uuid") {
			t.Fatalf("preview = %d, want 200 without replacement evidence. Body = %s", rec.Code, rec.Body.String())
		}
		parseJSON(t, rec.Body, &response)
		copies := response.Data.Copies
		if len(copies) != 2 || copies[0].EditionEvidence != "ambiguous" ||
			copies[1].SourceUUID != "novel-uuid" || copies[1].EvidenceStatus != "changed" ||
			copies[1].PublicationDate != "" || len(copies[1].Formats) != 0 || len(copies[1].ISBNs) != 0 {
			t.Fatalf("preview after source ID reuse = %+v", copies)
		}
	})
}

func seedCalibreRepairMetadata(t *testing.T) (string, *sql.DB) {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `
		CREATE TABLE books (
			id INTEGER PRIMARY KEY, title TEXT, sort TEXT, timestamp TEXT, pubdate TEXT,
			series_index REAL, author_sort TEXT, path TEXT, has_cover INTEGER,
			last_modified TEXT, uuid TEXT
		);
		CREATE TABLE comments (book INTEGER, text TEXT);
		CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT, sort TEXT, link TEXT);
		CREATE TABLE books_authors_link (book INTEGER, author INTEGER);
		CREATE TABLE tags (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE books_tags_link (book INTEGER, tag INTEGER);
		INSERT INTO authors (id, name, sort) VALUES (1, 'Orson Scott Card', 'Card, Orson Scott');
		INSERT INTO books_authors_link (book, author) VALUES (1, 1), (2, 1);
		CREATE TABLE identifiers (book INTEGER, type TEXT, val TEXT);
		CREATE TABLE data (id INTEGER PRIMARY KEY, book INTEGER, format TEXT, name TEXT, uncompressed_size INTEGER);
		INSERT INTO books (id, title, author_sort, pubdate, path, uuid) VALUES
			(1, 'Ender''s Game', 'Card, Orson Scott', '1977-08-01', 'short', 'short-uuid'),
			(2, 'Ender''s Game', 'Card, Orson Scott', '1985-01-15', 'novel', 'novel-uuid');
		INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084');
		INSERT INTO data (book, format, name, uncompressed_size) VALUES
			(1, 'EPUB', 'short', 5), (2, 'EPUB', 'novel', 5),
			(2, 'PDF', 'empty', 0), (2, 'MOBI', 'missing', 30);
	`); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"short", "novel"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, name+".epub"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "novel", "empty.pdf"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	return root, source
}
