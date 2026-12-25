package api_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

func TestCalibreCopySplitKeepsTheOriginalReaderState(t *testing.T) {
	t.Parallel()

	e, database, calibreService, _ := setupSchedulerTestServer(t)
	ctx := t.Context()
	bus := eventbus.New()
	services.WithBus(bus)(calibreService)
	_, bookEvents, unsubscribe := bus.Subscribe([]string{eventbus.TopicBooks}, 2)
	defer unsubscribe()
	const title = "Ender's Game"
	ownerID := seedCalibreOwnerLibrary(t, database, "Science fiction")
	admin := seedCalibreAuthzPrincipal(t, database, "split-admin@example.test")
	reader := seedCalibreAuthzPrincipal(t, database, "split-reader@example.test")
	seedCalibreMembership(t, database, ownerID, admin.UserID, models.InvitationRoleLibraryAdmin)
	seedCalibreMembership(t, database, ownerID, reader.UserID, models.InvitationRoleReader)
	headers := calibreAuthHeaders(admin.Token)

	books := db.NewBookRepository(database)
	original := &models.Book{
		LibraryID: ownerID, Source: sources.CalibreID, Title: title, PublicationDate: "1977-08-01",
		Description: "Curated description of the short story",
	}
	originalID, err := books.Create(ctx, original)
	if err != nil {
		t.Fatal(err)
	}
	editions := db.NewEditionsRepository(database)
	originalEditionID, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: originalID, SourceID: sources.CalibreID, Format: "epub", ExternalID: "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	reviews := db.NewUserReviewRepository(database)
	if _, err := reviews.Create(ctx, reader.UserID, &models.UserReview{
		BookID: originalID, ReviewText: "My review of the short story",
	}); err != nil {
		t.Fatal(err)
	}
	reading := db.NewReadingStatusRepository(database)
	if err := reading.Upsert(ctx, reader.UserID, &models.ReadingStatus{BookID: originalID, Status: "read"}); err != nil {
		t.Fatal(err)
	}

	root, source := seedCalibreRepairMetadata(t)
	if _, err := source.ExecContext(ctx, `
		UPDATE data SET name = 'novel', uncompressed_size = 9 WHERE book = 2 AND format = 'PDF';
		INSERT INTO tags (id, name) VALUES (1, 'Space Academy');
		INSERT INTO books_tags_link (book, tag) VALUES (2, 1);
	`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "novel", "novel.pdf"), []byte("novel PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	var afterAuthors func() error
	calibreService.SetReaderOpenerForTest(func(path string) (services.CalibreReaderForTest, error) {
		reader, err := calibre.NewReader(filepath.Join(path, "metadata.db"))
		if err != nil {
			return nil, err
		}
		return splitTestCalibreReader{Reader: reader, afterAuthors: afterAuthors}, nil
	})
	repo := db.NewCalibreRepository(database)
	registration := &models.CalibreLibrary{OwnerLibraryID: ownerID, Name: "Fiction in Calibre", LibraryPath: root, IsActive: true}
	if _, err := repo.CreateLibrary(ctx, registration); err != nil {
		t.Fatal(err)
	}

	var mappingIDs []int64
	for i, name := range []string{"short", "novel"} {
		uuid := name + "-uuid"
		mapping := &models.CalibreBookMapping{
			LibraryID: registration.ID, CalibreBookID: int64(i + 1), BookID: originalID,
			SourceBookUUID: uuid, SourceTitleBaseline: &original.Title,
		}
		mappingID, err := repo.CreateBookMapping(ctx, mapping)
		if err != nil {
			t.Fatal(err)
		}
		mappingIDs = append(mappingIDs, mappingID)
		assets := []db.CalibreFormatAsset{{
			Format: "epub", EditionFormat: "epub", Path: filepath.Join(name, name+".epub"),
			Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(name))), Size: int64(len(name)),
		}}
		if name == "novel" {
			assets = append(assets, db.CalibreFormatAsset{
				Format: "pdf", EditionFormat: "pdf", Path: filepath.Join(name, "novel.pdf"),
				Hash: fmt.Sprintf("%x", sha256.Sum256([]byte("novel PDF"))), Size: 9,
			}, db.CalibreFormatAsset{
				Format: "mobi", EditionFormat: "mobi", Path: filepath.Join(name, "missing.mobi"),
				Hash: fmt.Sprintf("%x", sha256.Sum256([]byte("withdrawn MOBI"))), Size: 30,
			})
		}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, mappingID, root, title, uuid, "", assets, db.CalibreSourceFields{}); err != nil {
			t.Fatal(err)
		}
		if name == "novel" {
			if _, _, _, _, err := repo.RefreshMappedBook(ctx, mappingID, root, title, uuid, "", assets[:len(assets)-1], db.CalibreSourceFields{}); err != nil {
				t.Fatal(err)
			}
		}
	}

	download := func(bookID int64, expected string) {
		t.Helper()
		rec := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), "", "", calibreAuthHeaders(reader.Token))
		if rec.Code != http.StatusOK || rec.Body.String() != expected {
			t.Fatalf("download book %d = %d, %q, want 200, %q", bookID, rec.Code, rec.Body.String(), expected)
		}
	}
	download(originalID, "short")

	path := fmt.Sprintf("/api/calibre/copy-repair?bookId=%d&mappingId=%d", originalID, mappingIDs[1])
	if _, err := source.ExecContext(ctx, `
		UPDATE books SET pubdate = '1977-08-01' WHERE id = 2;
		INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '0-312-93208-1');
	`); err != nil {
		t.Fatal(err)
	}
	sameEdition := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if sameEdition.Code != http.StatusConflict {
		t.Fatalf("same edition proposal = %d, want 409. Body = %s", sameEdition.Code, sameEdition.Body.String())
	}
	if _, err := source.ExecContext(ctx, `
		UPDATE books SET pubdate = '1985-01-15' WHERE id = 2;
		DELETE FROM identifiers WHERE book = 1;
	`); err != nil {
		t.Fatal(err)
	}

	preview := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if preview.Code != http.StatusOK {
		t.Fatalf("preview = %d, want 200. Body = %s", preview.Code, preview.Body.String())
	}
	var inspected struct {
		Data services.CalibreCopyRepairPreview `json:"data"`
	}
	parseJSON(t, preview.Body, &inspected)
	proposal := inspected.Data.Proposal
	if proposal == nil || proposal.Token == "" || proposal.MappingID != mappingIDs[1] || len(proposal.Editions) != 3 {
		t.Fatalf("proposal = %+v, want the novel mapping and each affected edition", proposal)
	}
	epub, pdf, mobi := proposal.Editions[0], proposal.Editions[1], proposal.Editions[2]
	if epub.EditionID != originalEditionID || !slices.Equal(epub.MovedFormats, []string{"epub"}) ||
		!slices.Equal(epub.RetainedFormats, []string{"epub"}) ||
		!slices.Equal(pdf.MovedFormats, []string{"pdf"}) || len(pdf.RetainedFormats) != 0 ||
		len(mobi.MovedFormats) != 0 || len(mobi.RetainedFormats) != 0 {
		t.Fatalf("proposal editions = %+v, want one shared EPUB, one moved PDF and withheld MOBI", proposal.Editions)
	}

	rec := doRequestWithHeaders(t, e, http.MethodPut, path, `{"token":"expired"}`, headers)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale preview = %d, want 409. Body = %s", rec.Code, rec.Body.String())
	}
	download(originalID, "short")
	if m, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2); err != nil || m.BookID != originalID {
		t.Fatalf("mapping after rejected repair = %+v, %v, want original book %d", m, err, originalID)
	}

	novelPath := filepath.Join(root, "novel", "novel.epub")
	if err := os.WriteFile(novelPath, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	requestBody := fmt.Sprintf(`{"token":%q}`, proposal.Token)
	changed := doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
	if changed.Code != http.StatusConflict {
		t.Fatalf("changed file = %d, want 409. Body = %s", changed.Code, changed.Body.String())
	}
	if err := os.WriteFile(novelPath, []byte("novel"), 0o600); err != nil {
		t.Fatal(err)
	}

	afterAuthors = func() error { return os.WriteFile(novelPath, []byte("other"), 0o600) }
	changed = doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
	afterAuthors = nil
	if changed.Code != http.StatusConflict {
		t.Fatalf("file replaced during apply = %d, want 409. Body = %s", changed.Code, changed.Body.String())
	}
	if err := os.WriteFile(novelPath, []byte("novel"), 0o600); err != nil {
		t.Fatal(err)
	}

	const peerAvailability = "UPDATE digital_files SET calibre_available = ? WHERE calibre_mapping_id = ?"
	afterAuthors = func() error {
		_, err := database.Writer().ExecContext(ctx, peerAvailability, 0, mappingIDs[0])
		return err
	}
	changed = doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
	afterAuthors = nil
	if changed.Code != http.StatusConflict {
		t.Fatalf("retained mapping changed during apply = %d, want 409. Body = %s", changed.Code, changed.Body.String())
	}
	if _, err := database.Writer().ExecContext(ctx, peerAvailability, 1, mappingIDs[0]); err != nil {
		t.Fatal(err)
	}
	download(originalID, "short")

	shortPath := filepath.Join(root, "short", "short.epub")
	updateRetainedBytes := func(contents string) {
		t.Helper()
		if err := os.WriteFile(shortPath, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
		if _, err := database.Writer().ExecContext(ctx, "UPDATE digital_files SET file_hash = ? WHERE calibre_mapping_id = ?", hash, mappingIDs[0]); err != nil {
			t.Fatal(err)
		}
	}
	updateRetainedBytes("novel")
	changed = doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if changed.Code != http.StatusConflict {
		t.Fatalf("retained copy with overlapping live bytes = %d, want 409. Body = %s", changed.Code, changed.Body.String())
	}
	updateRetainedBytes("short")

	// Multiple distinct ISBNs make the selected source ambiguous even if a
	// later entry matches the original catalog ISBN.
	if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780306406157')"); err != nil {
		t.Fatal(err)
	}
	if err := books.SetWorkKey(ctx, originalID, "isbn:9780312932084"); err != nil {
		t.Fatal(err)
	}
	inspection := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/calibre/copy-repair?bookId=%d", originalID), "", headers)
	var conflicting struct {
		Data services.CalibreCopyRepairPreview `json:"data"`
	}
	parseJSON(t, inspection.Body, &conflicting)
	selectedIndex := slices.IndexFunc(conflicting.Data.Copies, func(copy services.CalibreCopyEvidence) bool {
		return copy.MappingID == mappingIDs[1]
	})
	if selectedIndex < 0 || conflicting.Data.Copies[selectedIndex].EditionEvidence != "ambiguous" ||
		!slices.Equal(conflicting.Data.Copies[selectedIndex].ISBNs, []string{"9780306406157", "9780312932084"}) {
		t.Fatalf("inspection with competing source ISBNs = %+v, want both ISBNs flagged as ambiguous", conflicting.Data.Copies)
	}
	for _, attempt := range []struct{ method, body string }{{http.MethodGet, ""}, {http.MethodPut, requestBody}} {
		rejected := doRequestWithHeaders(t, e, attempt.method, path, attempt.body, headers)
		if rejected.Code != http.StatusConflict {
			t.Fatalf("%s split with competing source ISBNs = %d, want 409. Body = %s", attempt.method, rejected.Code, rejected.Body.String())
		}
	}
	if mapping, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2); err != nil || mapping.BookID != originalID {
		t.Fatalf("mapping after conflicting ISBN evidence = %+v, %v, want original book %d", mapping, err, originalID)
	}
	if _, err := source.ExecContext(ctx, "DELETE FROM identifiers WHERE book = 2 AND val = '9780306406157'"); err != nil {
		t.Fatal(err)
	}

	changed = doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if changed.Code != http.StatusConflict || !strings.Contains(changed.Body.String(), "Keep this source on the original book") {
		t.Fatalf("shared catalog ISBN anchor = %d, want 409 with guidance. Body = %s", changed.Code, changed.Body.String())
	}
	if _, err := database.Writer().ExecContext(ctx, "UPDATE books SET work_key = NULL WHERE id = ?", originalID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx, "INSERT INTO identifiers (book_id, type, value) VALUES (?, 'isbn10', '0-312-93208-1')", originalID); err != nil {
		t.Fatal(err)
	}
	changed = doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
	if changed.Code != http.StatusConflict || !strings.Contains(changed.Body.String(), "Keep this source on the original book") {
		t.Fatalf("shared identifier in ISBN-10 form = %d, want 409 with guidance. Body = %s", changed.Code, changed.Body.String())
	}
	if _, err := database.Writer().ExecContext(ctx, "DELETE FROM identifiers WHERE book_id = ?", originalID); err != nil {
		t.Fatal(err)
	}

	if _, err := database.Writer().ExecContext(ctx, `CREATE TRIGGER reject_calibre_copy_split
		BEFORE INSERT ON calibre_copy_splits BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END`); err != nil {
		t.Fatal(err)
	}
	rejected := doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("final write failure = %d, want 400. Body = %s", rejected.Code, rejected.Body.String())
	}
	download(originalID, "short")
	if m, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2); err != nil || m.BookID != originalID {
		t.Fatalf("mapping after rollback = %+v, %v, want original book %d", m, err, originalID)
	}
	var bookCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM books WHERE library_id = ?", ownerID).
		Scan(&bookCount); err != nil || bookCount != 1 {
		t.Fatalf("catalog count after rollback = %d, %v, want 1", bookCount, err)
	}
	if _, err := db.NewAuthorRepository(database).GetByName(ctx, "Orson Scott Card"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unlinked author survived the rollback: %v", err)
	}
	if _, err := db.NewTagRepository(database).GetByName(ctx, "Space Academy"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unlinked tag survived the rollback: %v", err)
	}
	select {
	case event := <-bookEvents:
		t.Fatalf("rolled-back split sent %+v", event)
	default:
	}

	if _, err := database.Writer().ExecContext(ctx, `DROP TRIGGER reject_calibre_copy_split`); err != nil {
		t.Fatal(err)
	}

	var newBookID int64
	for range 2 {
		rec := doRequestWithHeaders(t, e, http.MethodPut, path, requestBody, headers)
		if rec.Code != http.StatusOK {
			t.Fatalf("apply repair = %d, want 200. Body = %s", rec.Code, rec.Body.String())
		}
		var applied struct {
			Data struct {
				BookID int64 `json:"bookId"`
			} `json:"data"`
		}
		parseJSON(t, rec.Body, &applied)
		if applied.Data.BookID <= 0 || applied.Data.BookID == originalID || (newBookID != 0 && applied.Data.BookID != newBookID) {
			t.Fatalf("repair returned %d after returning %d, original %d", applied.Data.BookID, newBookID, originalID)
		}
		newBookID = applied.Data.BookID
	}
	download(originalID, "short")
	download(newBookID, "novel")
	select {
	case event := <-bookEvents:
		if event.Resource != nil || len(event.Payload) != 0 ||
			len(event.Invalidate) != 1 || !slices.Equal(event.Invalidate[0], []string{"books"}) {
			t.Fatalf("split catalog invalidation includes unexpected scope: %+v", event)
		}
	default:
		t.Fatal("split did not invalidate the catalog")
	}
	select {
	case event := <-bookEvents:
		t.Fatalf("idempotent retry emitted a second event: %+v", event)
	default:
	}
	if _, err := db.NewAuthorRepository(database).GetByName(ctx, "Orson Scott Card"); err != nil {
		t.Fatalf("successful split did not resolve author: %v", err)
	}
	if _, err := db.NewTagRepository(database).GetByName(ctx, "Space Academy"); err != nil {
		t.Fatalf("successful split did not resolve tag: %v", err)
	}
	if m, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2); err != nil || m.ID != mappingIDs[1] || m.BookID != newBookID {
		t.Fatalf("novel mapping = %+v, %v, want original mapping %d on new book %d", m, err, mappingIDs[1], newBookID)
	}
	if novel, err := books.GetByID(ctx, newBookID); err != nil || novel.LibraryID != ownerID || novel.PublicationDate != "1985-01-15" {
		t.Fatalf("separate book = %+v, %v, want the novel in library %d", novel, err, ownerID)
	}
	if original, err := books.GetByID(ctx, originalID); err != nil || original.Description != "Curated description of the short story" {
		t.Fatalf("original book = %+v, %v, want curator description preserved", original, err)
	}
	if status, err := reading.GetByBookID(ctx, reader.UserID, originalID); err != nil || status.Status != "read" {
		t.Fatalf("original reading status = %+v, %v, want read", status, err)
	}
	if _, err := reading.GetByBookID(ctx, reader.UserID, newBookID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("separate book reading status = %v, want not found", err)
	}
	if review, err := reviews.GetByBookID(ctx, reader.UserID, originalID); err != nil || review.ReviewText != "My review of the short story" {
		t.Fatalf("original book review = %+v, %v", review, err)
	}
	if _, err := reviews.GetByBookID(ctx, reader.UserID, newBookID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("separate book review = %v, want not found", err)
	}
	items, err := editions.ListByBookID(ctx, newBookID)
	if err != nil || len(items) != 3 || !slices.ContainsFunc(items, func(edition models.Edition) bool {
		return edition.Format == "epub" && edition.ExternalID == "2"
	}) {
		t.Fatalf("new book editions = %+v, %v, want scoped EPUB/PDF/MOBI history", items, err)
	}
	originalEditions, err := editions.ListByBookID(ctx, originalID)
	if err != nil || len(originalEditions) != 3 {
		t.Fatalf("original book editions = %+v, %v, want historical edition IDs kept", originalEditions, err)
	}
	assertBookFormats := func(bookID int64, want []string) []models.Edition {
		t.Helper()
		rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "", calibreAuthHeaders(reader.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("book %d = %d, want 200. Body = %s", bookID, rec.Code, rec.Body.String())
		}
		var detail struct {
			Data struct {
				Formats  *[]string        `json:"calibreDownloadFormats"`
				Editions []models.Edition `json:"editions"`
			} `json:"data"`
		}
		parseJSON(t, rec.Body, &detail)
		if detail.Data.Formats == nil {
			t.Fatalf("book %d does not advertise its tracked Calibre formats", bookID)
		}
		if formats := *detail.Data.Formats; !slices.Equal(formats, want) {
			t.Fatalf("book %d downloadable formats = %v, want %v", bookID, formats, want)
		}
		return detail.Data.Editions
	}
	assertFormats := func() {
		t.Helper()
		assertBookFormats(originalID, []string{"epub"})
		assertBookFormats(newBookID, []string{"epub", "pdf"})
		pdf := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/pdf/download", newBookID), "", "", calibreAuthHeaders(reader.Token))
		if pdf.Code != http.StatusOK || pdf.Body.String() != "novel PDF" {
			t.Fatalf("destination PDF = %d, %q", pdf.Code, pdf.Body.String())
		}
		for _, route := range []string{
			fmt.Sprintf("/api/books/%d/formats/pdf/download", originalID),
			fmt.Sprintf("/api/books/%d/formats/mobi/download", originalID),
			fmt.Sprintf("/api/books/%d/formats/mobi/download", newBookID),
		} {
			if rec := doRequestRaw(t, e, http.MethodGet, route, "", "", calibreAuthHeaders(reader.Token)); rec.Code != http.StatusNotFound {
				t.Fatalf("download %s = %d, want 404", route, rec.Code)
			}
		}
	}
	assertFormats()

	trigger := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/sync", registration.ID), "")
	if trigger.Code != http.StatusAccepted {
		t.Fatalf("start re-sync = %d, want 202. Body = %s", trigger.Code, trigger.Body.String())
	}
	syncCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		logs, _, err := repo.ListSyncLogs(syncCtx, registration.ID, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) == 1 && logs[0].Status != "running" {
			if logs[0].Status != "completed" {
				t.Fatalf("re-sync = %+v, want completed", logs[0])
			}
			break
		}
		select {
		case <-syncCtx.Done():
			t.Fatal(syncCtx.Err())
		case <-ticker.C:
		}
	}
	download(originalID, "short")
	download(newBookID, "novel")
	assertFormats()
	if m, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2); err != nil || m.ID != mappingIDs[1] || m.BookID != newBookID {
		t.Fatalf("novel mapping after re-sync = %+v, %v, want mapping %d on book %d", m, err, mappingIDs[1], newBookID)
	}

	if err := repo.DeleteBookMapping(ctx, mappingIDs[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetCompletedCopySplit(ctx, ownerID, originalID, mappingIDs[1], proposal.Token); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("split receipt after removing selected mapping = %v, want not found", err)
	}
	historical := assertBookFormats(originalID, []string{"epub"})
	if !slices.ContainsFunc(historical, func(edition models.Edition) bool { return edition.Format == "pdf" }) {
		t.Fatalf("original editions after removing the split source = %+v, want historical PDF edition preserved", historical)
	}
	assertBookFormats(newBookID, []string{})
	download(originalID, "short")
	unlinked := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", newBookID), "", "", calibreAuthHeaders(reader.Token))
	if unlinked.Code != http.StatusNotFound {
		t.Fatalf("download for the removed mapping = %d, want 404", unlinked.Code)
	}
}

type splitTestCalibreReader struct {
	*calibre.Reader
	afterAuthors func() error
}

func (r splitTestCalibreReader) GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error) {
	authors, err := r.Reader.GetBookAuthors(ctx, bookID)
	if err == nil && r.afterAuthors != nil {
		err = r.afterAuthors()
	}
	return authors, err
}
