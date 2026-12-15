package api_test

import (
	"encoding/csv"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestStoryGraphReadingHistoryExport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{DBPath: filepath.Join(dir, "test.db"), DataDir: dir})
	ctx := t.Context()
	current := seedBookAuthzLibrary(t, database, "Current library")
	revoked := seedBookAuthzLibrary(t, database, "Revoked library")
	reader := seedBookAuthzPrincipal(t, database, "storygraph-reader@example.test")
	peer := seedBookAuthzPrincipal(t, database, "storygraph-peer@example.test")
	seedBookAuthzMembership(t, database, current.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, current.ID, peer.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, revoked.ID, reader.UserID, models.InvitationRoleReader)
	readBook := seedBookAuthzBook(t, database, models.Book{Title: "Pride and Prejudice", LibraryID: current.ID})
	catalogOnly := seedBookAuthzBook(t, database, models.Book{Title: "Only in the catalog", LibraryID: current.ID})
	revokedBook := seedBookAuthzBook(t, database, models.Book{Title: "Former library book", LibraryID: revoked.ID})
	author, err := db.NewAuthorRepository(database).Create(ctx, &models.Author{Name: "Jane Austen"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.NewBookRepository(database).SetBookAuthors(ctx, readBook, []int64{author}); err != nil {
		t.Fatal(err)
	}
	identifiers := db.NewMetadataRepository(database)
	if _, err := identifiers.CreateIdentifier(ctx, &models.Identifier{BookID: readBook, Type: "isbn10", Value: "0141439513"}); err != nil {
		t.Fatal(err)
	}
	started := models.UnixTime{Time: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}
	finished := models.UnixTime{Time: time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)}
	statuses := db.NewReadingStatusRepository(database)
	for _, record := range []struct {
		owner, book int64
		status      string
	}{
		{reader.UserID, readBook, "read"},
		{reader.UserID, revokedBook, "want_to_read"},
		{peer.UserID, catalogOnly, "reading"},
	} {
		if err := statuses.Upsert(ctx, record.owner, &models.ReadingStatus{BookID: record.book, Status: record.status, StartedAt: &started, FinishedAt: &finished}); err != nil {
			t.Fatal(err)
		}
	}
	ratings := db.NewUserRatingRepository(database)
	reviews := db.NewUserReviewRepository(database)
	const readerReview = "Wonderful, \"really\" wonderful.\nFirst\rSecond."
	for _, entry := range []struct {
		owner  int64
		rating int
		review string
	}{
		{reader.UserID, 4, readerReview},
		{peer.UserID, 1, "Peer-only review"},
	} {
		if _, err := ratings.Create(ctx, entry.owner, &models.UserRating{BookID: readBook, Rating: entry.rating}); err != nil {
			t.Fatal(err)
		}
		if _, err := reviews.Create(ctx, entry.owner, &models.UserReview{BookID: readBook, ReviewText: entry.review}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Writer().ExecContext(ctx, "UPDATE library_memberships SET role = 'revoked', revoked_at = ? WHERE user_id = ? AND library_id = ?", models.Now(), reader.UserID, revoked.ID); err != nil {
		t.Fatal(err)
	}

	const path = "/api/profile/export/storygraph"
	if rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request returned %d", rec.Code)
	}
	rec := doRequestRaw(t, e, http.MethodGet, path, "", "", bearer(reader.Token))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="lit-ledger-storygraph.csv"` || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("export returned %d, headers %v, body %s", rec.Code, rec.Header(), rec.Body)
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v", err)
	}
	// https://thestorygraph.freshdesk.com/helpdesk/attachments/79062118258
	header := strings.Split("Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies", ",")
	if len(rows) != 2 || !reflect.DeepEqual(rows[0], header) {
		t.Fatalf("want StoryGraph header and one scoped row, got %v", rows)
	}
	want := map[string]string{
		"Title": "Pride and Prejudice", "Author": "Jane Austen", "ISBN13": "9780141439518",
		"My Rating": "4", "Date Read": "2026/10/12", "Date Added": "2026/10/10", "Exclusive Shelf": "read",
		"My Review": readerReview, "Read Count": "1",
	}
	for i, key := range rows[0] {
		if value, ok := want[key]; ok && rows[1][i] != value {
			t.Errorf("%s = %q, want %q", key, rows[1][i], value)
		}
	}

	if _, err := identifiers.CreateIdentifier(ctx, &models.Identifier{BookID: readBook, Type: "isbn13", Value: "9780141439518"}); err != nil {
		t.Fatal(err)
	}
	rec = doRequestRaw(t, e, http.MethodGet, path, "", "", bearer(reader.Token))
	rows, err = csv.NewReader(rec.Body).ReadAll()
	if rec.Code != http.StatusOK || err != nil || len(rows) != 2 || rows[1][6] != "9780141439518" {
		t.Fatalf("export with equivalent ISBNs returned %v, code %d, error %v", rows, rec.Code, err)
	}

	unread := map[string]string{"want_to_read": "to-read", "reading": "currently-reading", "abandoned": "did-not-finish"}
	for status := range unread {
		book := seedBookAuthzBook(t, database, models.Book{Title: status, LibraryID: current.ID})
		if err := statuses.Upsert(ctx, reader.UserID, &models.ReadingStatus{BookID: book, Status: status}); err != nil {
			t.Fatal(err)
		}
		if _, err := ratings.Create(ctx, reader.UserID, &models.UserRating{BookID: book, Rating: 5}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := identifiers.CreateIdentifier(ctx, &models.Identifier{BookID: readBook, Type: "isbn13", Value: "9781904633013"}); err != nil {
		t.Fatal(err)
	}
	rec = doRequestRaw(t, e, http.MethodGet, path, "", "", bearer(reader.Token))
	rows, err = csv.NewReader(rec.Body).ReadAll()
	if rec.Code != http.StatusOK || err != nil || len(rows) != 5 {
		t.Fatalf("exported history rows = %v, code = %d, parse error = %v", rows, rec.Code, err)
	}
	column := make(map[string]int, len(header))
	for i, name := range header {
		column[name] = i
	}
	for _, row := range rows[1:] {
		title := row[column["Title"]]
		if title == "Pride and Prejudice" {
			if row[column["ISBN13"]] != "" {
				t.Errorf("ambiguous ISBN claims exported as %q", row[column["ISBN13"]])
			}
			continue
		}
		if row[column["Exclusive Shelf"]] != unread[title] || row[column["Date Read"]] != "" ||
			row[column["My Rating"]] != "0" || row[column["Read Count"]] != "0" ||
			row[column["Author"]] != "Unknown author" {
			t.Errorf("unexpected unread export row %v", row)
		}
		if _, err := time.Parse("2006/01/02", row[column["Date Added"]]); err != nil {
			t.Errorf("invalid fallback date for %s: %v", title, err)
		}
	}
}
