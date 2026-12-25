package api_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
)

func TestOPDSScopedEPUBAcquisition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, publicOrigin, requestOrigin string
		headers                           map[string]string
	}{
		{name: "default"},
		{name: "direct", publicOrigin: "http://books.local:8080", requestOrigin: "http://books.local:8080"},
		{
			name: "TLS proxy", publicOrigin: "https://books.example.test:8443", requestOrigin: "http://backend.local:8080",
			headers: map[string]string{
				"Forwarded":         "host=elsewhere.example.test;proto=http",
				"X-Forwarded-Host":  "elsewhere.example.test",
				"X-Forwarded-Proto": "http",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testOPDSScopedEPUBAcquisition(t, tc.publicOrigin, tc.requestOrigin, tc.headers)
		})
	}
}

func testOPDSScopedEPUBAcquisition(t *testing.T, publicOrigin, requestOrigin string, forwardedHeaders map[string]string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage:          storage.Config{Kind: storage.KindLocal, LocalRoot: root},
		OPDSPublicOrigin: publicOrigin, TrustProxyHeaders: true,
	})
	first := seedBookAuthzLibrary(t, database, "First library")
	second := seedBookAuthzLibrary(t, database, "Second library")
	third := seedBookAuthzLibrary(t, database, "Inaccessible library")
	reader := seedBookAuthzPrincipal(t, database, "opds-reader@example.test")
	peer := seedBookAuthzPrincipal(t, database, "opds-peer@example.test")
	seedBookAuthzMembership(t, database, first.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, second.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, first.ID, peer.UserID, models.InvitationRoleReader)

	const credentials = "/api/opds-credentials"
	const catalog = "/opds"
	const searchDescription = "/opds/search.xml"
	check := func(method, path, body string, headers map[string]string, want int) string {
		t.Helper()
		rec := doRequestRaw(t, e, method, path, body, "", headers)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	anonymous := doRequestRaw(t, e, http.MethodGet, catalog, "", "", nil)
	if anonymous.Code != http.StatusUnauthorized || !strings.HasPrefix(anonymous.Header().Get("WWW-Authenticate"), "Basic ") {
		t.Fatalf("anonymous catalog returned %d, headers %v", anonymous.Code, anonymous.Header())
	}
	readerHeaders := bearer(reader.Token)
	order := fmt.Sprintf(`{"libraryId":%d,"label":"KOReader"}`, first.ID)
	check(http.MethodPost, credentials, order, nil, http.StatusUnauthorized)
	check(http.MethodPost, credentials, fmt.Sprintf(`{"libraryId":%d,"label":"KOReader"}`, third.ID), readerHeaders, http.StatusNotFound)
	var issued api.ItemResponse[struct {
		ID         string `json:"id"`
		Token      string `json:"token"`
		Username   string `json:"username"`
		CatalogURL string `json:"catalogUrl"`
	}]
	created := doRequestWithHeaders(t, e, http.MethodPost, credentials, order, readerHeaders)
	if created.Code != http.StatusCreated || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("issuing credential returned %d, headers %v: %s", created.Code, created.Header(), created.Body)
	}
	parseJSON(t, created.Body, &issued)
	if issued.Data.ID == "" || issued.Data.Username != "lit-ledger" || issued.Data.Token == "" {
		t.Fatal("issuance omitted the credential ID, username, or password")
	}
	expectedCatalogURL := ""
	if publicOrigin != "" {
		expectedCatalogURL = publicOrigin + catalog
	}
	if issued.Data.CatalogURL != expectedCatalogURL {
		t.Fatalf("issued catalog URL = %q, want %q", issued.Data.CatalogURL, expectedCatalogURL)
	}
	basic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(issued.Data.Username+":"+issued.Data.Token))}
	check(http.MethodGet, "/api/auth/me", "", bearer(issued.Data.Token), http.StatusUnauthorized)
	check(http.MethodGet, catalog, "", readerHeaders, http.StatusUnauthorized)
	listed := check(http.MethodGet, credentials, "", readerHeaders, http.StatusOK)
	if !strings.Contains(listed, issued.Data.ID) || strings.Contains(listed, issued.Data.Token) || strings.Contains(listed, "tokenHash") {
		t.Fatal("credential listing omitted its ID or exposed its secret")
	}
	if listed := check(http.MethodGet, credentials, "", bearer(peer.Token), http.StatusOK); strings.Contains(listed, issued.Data.ID) {
		t.Fatal("another reader saw the credential")
	}

	epub := privateIntakeEPUB(t)
	otherEPUB := privateIntakeEPUBEdition(t, "c33629ee-8ef2-4434-abab-dd95f4ce6b80", "Alternate chapter")
	if epub == otherEPUB {
		t.Fatal("duplicate-title fixtures must contain different EPUB bytes")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	publish := func(libraryID, bookID int64, content string, published bool) string {
		t.Helper()
		assetID := uuid.NewString()
		editionID, err := db.NewEditionsRepository(database).Create(t.Context(), &models.Edition{BookID: bookID, Format: "epub", SourceID: "fixture-" + assetID})
		if err != nil {
			t.Fatal(err)
		}
		key := "library-asset-" + assetID + ".epub"
		var publishedAt any
		if published {
			publishedAt = models.FromUnixMilli(1700000000000)
		}
		_, err = database.Writer().ExecContext(t.Context(), `
			INSERT INTO storage_assets (id, library_id, edition_id, source_upload_key, storage_key,
				provider, format, content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at)
			VALUES (?, ?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', ?, ?, '', 'clean', ?, ?)`,
			assetID, libraryID, editionID, "fixture-"+assetID, key, len(content), fmt.Sprintf("%x", sha256.Sum256([]byte(content))), models.Now(), publishedAt)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, key), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return assetID
	}
	const title = "A & B <Reader>"
	const normalizedTitle = "A & B _Reader_"
	const longPrefix = "100%2F! "
	longTitle := longPrefix + strings.Repeat("界", 100)
	seedOPDSEntryAuthor := func(bookID int64, name, sortName string) {
		t.Helper()
		authorID, err := db.NewAuthorRepository(database).Create(t.Context(), &models.Author{Name: name, SortName: sortName})
		if err != nil {
			t.Fatal(err)
		}
		query := database.Dialect().RewritePlaceholders(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, ?)`)
		if _, err := database.Writer().ExecContext(t.Context(), query, bookID, authorID, "author"); err != nil {
			t.Fatal(err)
		}
	}
	work := seedBookAuthzBook(t, database, models.Book{Title: title, Source: "manual", LibraryID: first.ID})
	seedOPDSEntryAuthor(work, "Poe & Co. <Authors>", "Poe, Poe &")
	seedOPDSEntryAuthor(work, "Ann Leckie", "Leckie, Ann")
	workAuthors := []string{"Ann Leckie", "Poe & Co. <Authors>"}
	const normalizedDescription = "A curated blurb with <tags> & entities for the reader."
	normalizedWork := seedBookAuthzBook(t, database, models.Book{Title: normalizedTitle, Description: normalizedDescription, Source: "manual", LibraryID: first.ID})
	longWork := seedBookAuthzBook(t, database, models.Book{Title: longTitle, Source: "manual", LibraryID: first.ID})
	otherWork := seedBookAuthzBook(t, database, models.Book{Title: "Second library EPUB", Source: "manual", LibraryID: second.ID})
	pendingWork := seedBookAuthzBook(t, database, models.Book{Title: "Pending EPUB", Source: "manual", LibraryID: first.ID})
	assetID := publish(first.ID, work, epub, true)
	otherAssetID := publish(first.ID, work, otherEPUB, true)
	normalizedAssetID := publish(first.ID, normalizedWork, otherEPUB, true)
	longAssetID := publish(first.ID, longWork, epub, true)
	foreignID := publish(second.ID, otherWork, epub, true)
	pendingID := publish(first.ID, pendingWork, epub, false)
	for _, item := range []struct {
		id          string
		publishedAt int64
	}{
		// Sub-second precision: the feed's Last-Modified is a whole-second
		// HTTP date, and revalidating against it must still answer 304.
		{longAssetID, 1700000001999},
		{otherAssetID, 1700000002000},
		{normalizedAssetID, 1700000003000},
		{foreignID, 1700000004000},
	} {
		if _, err := database.Writer().ExecContext(t.Context(),
			"UPDATE storage_assets SET published_at = ? WHERE id = ?", item.publishedAt, item.id); err != nil {
			t.Fatal(err)
		}
	}
	download := func(id string) string { return catalog + "/epubs/" + id }
	feed := doRequestRaw(t, e, http.MethodGet, catalog, "", "", basic)
	if feed.Code != http.StatusOK || !strings.Contains(feed.Header().Get("Content-Type"), "kind=acquisition") ||
		feed.Header().Get("Cache-Control") != "private, no-cache" || feed.Header().Get("ETag") == "" ||
		feed.Header().Get("Last-Modified") == "" {
		t.Fatalf("catalog returned %d, headers %v: %s", feed.Code, feed.Header(), feed.Body)
	}
	type catalogLink struct {
		Href   string `xml:"href,attr"`
		Rel    string `xml:"rel,attr"`
		Type   string `xml:"type,attr"`
		Title  string `xml:"title,attr"`
		Group  string `xml:"http://opds-spec.org/2010/catalog facetGroup,attr"`
		Active string `xml:"http://opds-spec.org/2010/catalog activeFacet,attr"`
	}
	type acquisitionPage struct {
		XMLName xml.Name      `xml:"http://www.w3.org/2005/Atom feed"`
		Title   string        `xml:"title"`
		Links   []catalogLink `xml:"link"`
		Entries []struct {
			Title   string `xml:"title"`
			Content struct {
				Type string `xml:"type,attr"`
				Text string `xml:",chardata"`
			} `xml:"content"`
			Authors []struct {
				Name string `xml:"name"`
			} `xml:"author"`
			Links []catalogLink `xml:"link"`
		} `xml:"entry"`
	}
	type expectedCopy struct {
		id, title, label, stem, asciiStem, bytes string
		authors                                  []string
		description                              string
	}
	// Sorted below by title then copy ID: the long title ("100%2F! …")
	// sorts before "A & B …", so copies[1:3] are the two copies of work —
	// the only ones carrying authors — and copies[3] is the normalized
	// copy with the description.
	copies := []expectedCopy{
		{id: assetID, title: title, label: title + " - " + assetID, stem: title, asciiStem: normalizedTitle, bytes: epub, authors: workAuthors},
		{id: otherAssetID, title: title, label: title + " - " + otherAssetID, stem: title, asciiStem: normalizedTitle, bytes: otherEPUB, authors: workAuthors},
		{
			id: normalizedAssetID, title: normalizedTitle, label: normalizedTitle + " - " + normalizedAssetID,
			stem: normalizedTitle, asciiStem: normalizedTitle, bytes: otherEPUB, description: normalizedDescription,
		},
		{
			id: longAssetID, title: longTitle, label: longAssetID + " - " + longTitle,
			stem: longPrefix + strings.Repeat("界", 62), asciiStem: "100_2F! " + strings.Repeat("_", 62), bytes: epub,
		},
	}
	slices.SortFunc(copies, func(a, b expectedCopy) int {
		if order := strings.Compare(a.title, b.title); order != 0 {
			return order
		}
		return strings.Compare(a.id, b.id)
	})
	expectEntries := func(body []byte, wanted []expectedCopy) {
		t.Helper()
		var page acquisitionPage
		if err := xml.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Entries) != len(wanted) {
			t.Fatalf("unexpected catalog entries: %+v", page.Entries)
		}
		for i, copy := range wanted {
			entry := page.Entries[i]
			wantType := ""
			if copy.description != "" {
				wantType = "text"
			}
			if entry.Title != copy.label || len(entry.Links) != 1 || entry.Content.Type != wantType || entry.Content.Text != copy.description {
				t.Fatalf("unexpected catalog entry for %s: %+v", copy.id, entry)
			}
			authors := make([]string, len(entry.Authors))
			for i, author := range entry.Authors {
				authors[i] = author.Name
			}
			if !slices.Equal(authors, copy.authors) {
				t.Fatalf("entry %s authors = %q, want %q", copy.id, authors, copy.authors)
			}
			link := entry.Links[0]
			if link.Href != download(copy.id) || link.Rel != "http://opds-spec.org/acquisition" || link.Type != "application/epub+zip" {
				t.Fatalf("unexpected acquisition link: %+v", link)
			}
		}
	}
	expectEntries(feed.Body.Bytes(), copies)

	// Search matches author-role names in any spelling, so a device search
	// for an author finds the same copies the catalog lists them under.
	for _, tc := range []struct {
		query string
		want  []expectedCopy
	}{
		{"Leckie", copies[1:3]},
		{"leckie, ann", copies[1:3]},
		{"Poe & Co.", copies[1:3]},
		// Curated descriptions match too, punctuation included, any case.
		{"curated blurb", copies[3:4]},
		{"CURATED BLURB", copies[3:4]},
		{"<tags> & entities", copies[3:4]},
		{"Banks", nil},
	} {
		expectEntries([]byte(check(http.MethodGet, catalog+"?q="+url.QueryEscape(tc.query), "", basic, http.StatusOK)), tc.want)
	}
	// Conditional requests revalidate the feed by bytes: a matching ETag or
	// the feed's Last-Modified answer 304, anything else gets the body.
	catalogETag := feed.Header().Get("ETag")
	lastModified := feed.Header().Get("Last-Modified")
	auth := map[string]string{"Authorization": basic["Authorization"]}
	// A query that matches nothing leaves the feed at the documented epoch
	// placeholder, distinct from a real catalog timestamp, and carries no
	// Last-Modified: removals cannot advance a maximum, so date-based
	// revalidation must not 304 a scope that just emptied.
	empty := doRequestRaw(t, e, http.MethodGet, catalog+"?q=%25_", "", "", basic)
	if empty.Code != http.StatusOK || !strings.Contains(empty.Body.String(), "<updated>1970-01-01T00:00:00Z</updated>") ||
		empty.Header().Get("Last-Modified") != "" {
		t.Fatalf("empty filtered catalog returned %d, headers %v, want the epoch feed timestamp and no Last-Modified: %s", empty.Code, empty.Header(), empty.Body)
	}
	datedEmpty := maps.Clone(auth)
	datedEmpty["If-Modified-Since"] = lastModified
	if got := doRequestRaw(t, e, http.MethodGet, catalog+"?q=%25_", "", "", datedEmpty); got.Code != http.StatusOK ||
		len(got.Body.Bytes()) == 0 {
		t.Fatalf("revalidation of an emptied scope returned %d, want the current empty feed body", got.Code)
	}
	for name, headers := range map[string]map[string]string{
		"matching etag": {"If-None-Match": catalogETag},
		"weak etag":     {"If-None-Match": "W/" + catalogETag},
		"etag list":     {"If-None-Match": `"beef", ` + catalogETag},
		"etag star":     {"If-None-Match": "*"},
		// A raw DQUOTE terminates an opaque tag (no escape mechanism), so
		// this list is a backslash-tag plus the current ETag.
		"backslash-terminated tag": {"If-None-Match": "\"a\\\"," + catalogETag},
		"current last-modified":    {"If-Modified-Since": lastModified},
	} {
		t.Run("revalidates with "+name, func(t *testing.T) {
			conditional := maps.Clone(auth)
			maps.Copy(conditional, headers)
			notModified := doRequestRaw(t, e, http.MethodGet, catalog, "", "", conditional)
			if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 ||
				notModified.Header().Get("ETag") != catalogETag || notModified.Header().Get("Cache-Control") != "private, no-cache" ||
				notModified.Header().Get("Content-Length") != "" {
				t.Fatalf("catalog with %s returned %d, headers %v", name, notModified.Code, notModified.Header())
			}
		})
	}
	for name, headers := range map[string]map[string]string{
		"stale etag":    {"If-None-Match": `"deadbeef"`},
		"older date":    {"If-Modified-Since": "Mon, 02 Jan 2006 15:04:05 GMT"},
		"broken date":   {"If-Modified-Since": "not a date"},
		"mismatch only": {"If-Modified-Since": lastModified, "If-None-Match": `"deadbeef"`},
		// Commas and asterisks inside a quoted opaque tag are not list
		// separators, so this single tag must not match as a wildcard.
		"quoted wildcard": {"If-None-Match": `"a,*,` + catalogETag[1:]},
	} {
		t.Run("serves the body with "+name, func(t *testing.T) {
			conditional := maps.Clone(auth)
			maps.Copy(conditional, headers)
			modified := doRequestRaw(t, e, http.MethodGet, catalog, "", "", conditional)
			if modified.Code != http.StatusOK || modified.Body.Len() != len(feed.Body.Bytes()) {
				t.Fatalf("catalog with %s returned %d, %d body bytes", name, modified.Code, modified.Body.Len())
			}
		})
	}
	headCatalog := doRequestRaw(t, e, http.MethodHead, catalog, "", "", auth)
	if headCatalog.Code != http.StatusOK || headCatalog.Body.Len() != 0 ||
		headCatalog.Header().Get("ETag") != catalogETag ||
		headCatalog.Header().Get("Content-Length") != fmt.Sprint(feed.Body.Len()) {
		t.Fatalf("unexpected catalog HEAD response: %v", headCatalog.Result())
	}
	headConditional := maps.Clone(auth)
	headConditional["If-None-Match"] = catalogETag
	if got := doRequestRaw(t, e, http.MethodHead, catalog, "", "", headConditional); got.Code != http.StatusNotModified {
		t.Fatalf("catalog HEAD with the stored ETag returned %d, want 304", got.Code)
	}
	// The ETag pins the exact bytes: a curated edit flips it and the stale
	// validator gets the changed body, restoring the description (and the
	// book's edit time, which feeds the timestamp) restores the validator
	// byte-for-byte, while the search description carries no Last-Modified.
	var originalUpdatedAt models.UnixTime
	if err := database.Reader().QueryRowContext(t.Context(),
		database.Dialect().RewritePlaceholders(`SELECT updated_at FROM books WHERE title = ?`), normalizedTitle).
		Scan(&originalUpdatedAt); err != nil {
		t.Fatal(err)
	}
	// A book edit moves the feed's Last-Modified, so date-based revalidation
	// observes curator edits too, not just new publications.
	originalModified, parseErr := http.ParseTime(lastModified)
	if parseErr != nil {
		t.Fatalf("catalog Last-Modified %q is not an HTTP date: %v", lastModified, parseErr)
	}
	bumpedUpdatedAt := models.FromUnixMilli(originalModified.Add(time.Hour).UnixMilli())
	if _, err := database.Writer().ExecContext(t.Context(),
		database.Dialect().RewritePlaceholders(`UPDATE books SET description = ?, updated_at = ? WHERE title = ?`),
		"Edited after the first fetch.", bumpedUpdatedAt, normalizedTitle); err != nil {
		t.Fatal(err)
	}
	changed := doRequestRaw(t, e, http.MethodGet, catalog, "", "", auth)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == catalogETag {
		t.Fatalf("catalog after a description edit = %d with the old ETag %q", changed.Code, changed.Header().Get("ETag"))
	}
	changedModified, err := http.ParseTime(changed.Header().Get("Last-Modified"))
	if err != nil || !changedModified.After(originalModified) {
		t.Fatalf("description edit left Last-Modified at %v, want it after %v (headers %v)", changedModified, originalModified, changed.Header())
	}
	stale := maps.Clone(auth)
	stale["If-None-Match"] = catalogETag
	if got := doRequestRaw(t, e, http.MethodGet, catalog, "", "", stale); got.Code != http.StatusOK ||
		got.Header().Get("ETag") == catalogETag || !strings.Contains(got.Body.String(), "Edited after the first fetch.") {
		t.Fatalf("revalidation with a stale ETag returned %d, headers %v", got.Code, got.Header())
	}
	if _, err := database.Writer().ExecContext(t.Context(),
		database.Dialect().RewritePlaceholders(`UPDATE books SET description = ?, updated_at = ? WHERE title = ?`),
		normalizedDescription, originalUpdatedAt, normalizedTitle); err != nil {
		t.Fatal(err)
	}
	restored := doRequestRaw(t, e, http.MethodGet, catalog, "", "", auth)
	if restored.Code != http.StatusOK || restored.Header().Get("ETag") != catalogETag {
		t.Fatalf("catalog after restoring the description = %d with ETag %q, want the original %q", restored.Code, restored.Header().Get("ETag"), catalogETag)
	}
	if got := doRequestRaw(t, e, http.MethodGet, catalog, "", "", stale); got.Code != http.StatusNotModified {
		t.Fatalf("revalidation with the original ETag after restore returned %d, want 304", got.Code)
	}
	searchResponse := doRequestRaw(t, e, http.MethodGet, searchDescription, "", "", auth)
	if searchResponse.Code != http.StatusOK || searchResponse.Header().Get("Last-Modified") != "" || searchResponse.Header().Get("ETag") == "" {
		t.Fatalf("search description validators = %d, headers %v, want an ETag and no Last-Modified", searchResponse.Code, searchResponse.Header())
	}

	const browse = "/opds/browse"
	collections := db.NewCollectionRepository(database)
	createCollection := func(libraryID int64, name string, books ...int64) int64 {
		t.Helper()
		id, err := collections.Create(t.Context(), &models.Collection{LibraryID: libraryID, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		for _, book := range books {
			if err := collections.AddBook(t.Context(), id, book, nil); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	collectionID := createCollection(first.ID, "family & friends", work, pendingWork)
	emptyID := createCollection(first.ID, "To shelve")
	foreignCollectionID := createCollection(second.ID, "Other library's collection", otherWork)
	collectionPage := fmt.Sprintf("%s?collection=%d", catalog, collectionID)

	check(http.MethodGet, browse, "", nil, http.StatusUnauthorized)
	navigation := doRequestRaw(t, e, http.MethodGet, browse, "", "", basic)
	if navigation.Code != http.StatusOK || !strings.Contains(navigation.Header().Get("Content-Type"), "kind=navigation") ||
		navigation.Header().Get("Cache-Control") != "private, no-cache" || navigation.Header().Get("ETag") == "" {
		t.Fatalf("navigation returned %d, headers %v: %s", navigation.Code, navigation.Header(), navigation.Body)
	}
	var browsePage acquisitionPage
	if err := xml.Unmarshal(navigation.Body.Bytes(), &browsePage); err != nil {
		t.Fatal(err)
	}
	wantNavigation := []struct {
		title, href, content string
	}{
		{"All EPUBs", catalog, "Browse every published EPUB in this library."},
		{"Collection: family & friends", collectionPage, "Browse published EPUBs in this collection."},
		{"Collection: To shelve", fmt.Sprintf("%s?collection=%d", catalog, emptyID), "Browse published EPUBs in this collection."},
	}
	if len(browsePage.Entries) != len(wantNavigation) {
		t.Fatalf("navigation entries = %+v", browsePage.Entries)
	}
	for i, want := range wantNavigation {
		entry := browsePage.Entries[i]
		if entry.Title != want.title || entry.Content.Type != "text" || entry.Content.Text != want.content ||
			!slices.Contains(entry.Links, catalogLink{
				Href: want.href, Rel: "subsection", Type: feed.Header().Get("Content-Type"),
			}) {
			t.Errorf("navigation entry = %+v, want %s at %s", entry, want.title, want.href)
		}
	}
	navigationHead := doRequestRaw(t, e, http.MethodHead, browse, "", "", basic)
	if navigationHead.Code != http.StatusOK || navigationHead.Body.Len() != 0 ||
		navigationHead.Header().Get("Content-Length") != fmt.Sprint(navigation.Body.Len()) ||
		navigationHead.Header().Get("Content-Type") != navigation.Header().Get("Content-Type") {
		t.Fatalf("unexpected navigation HEAD response: %v", navigationHead.Result())
	}
	sameNameID := createCollection(first.ID, "All EPUBs")
	for i := range 48 {
		createCollection(first.ID, fmt.Sprintf("Z Collection %02d", i))
	}
	browsePage = acquisitionPage{}
	if err := xml.Unmarshal([]byte(check(http.MethodGet, browse, "", basic, http.StatusOK)), &browsePage); err != nil {
		t.Fatal(err)
	}
	if len(browsePage.Entries) != 51 {
		t.Fatalf("first navigation page has %d entries, want 51", len(browsePage.Entries))
	}
	if builtin, curated := browsePage.Entries[0].Title, browsePage.Entries[1].Title; builtin != "All EPUBs" || curated != "Collection: All EPUBs" {
		t.Fatalf("built-in link and same-name collection must have distinct titles: %q, %q", builtin, curated)
	}
	if !slices.Contains(browsePage.Links, catalogLink{Rel: "next", Href: browse + "?offset=50", Type: navigation.Header().Get("Content-Type")}) {
		t.Fatalf("missing next navigation link: %+v", browsePage.Links)
	}
	browsePage = acquisitionPage{}
	if err := xml.Unmarshal([]byte(check(http.MethodGet, browse+"?offset=50", "", basic, http.StatusOK)), &browsePage); err != nil {
		t.Fatal(err)
	}
	if len(browsePage.Entries) != 1 || browsePage.Entries[0].Title != "Collection: Z Collection 47" {
		t.Fatalf("unexpected second navigation page: %+v", browsePage.Entries)
	}
	collectionCopies := slices.DeleteFunc(slices.Clone(copies), func(copy expectedCopy) bool {
		return copy.id != assetID && copy.id != otherAssetID
	})
	collectionBody := []byte(check(http.MethodGet, collectionPage, "", basic, http.StatusOK))
	expectEntries(collectionBody, collectionCopies)
	var collectionFeed acquisitionPage
	if err := xml.Unmarshal(collectionBody, &collectionFeed); err != nil {
		t.Fatal(err)
	}
	scopedDescription := searchDescription + fmt.Sprintf("?collection=%d", collectionID)
	if collectionFeed.Title != "family & friends" || !slices.Contains(collectionFeed.Links, catalogLink{
		Rel: "search", Href: scopedDescription, Type: "application/opensearchdescription+xml",
	}) {
		t.Fatalf("unexpected collection title or search link: %+v", collectionFeed)
	}
	type searchDescriptor struct {
		URL struct {
			Template string `xml:"template,attr"`
		} `xml:"Url"`
	}
	var scopedSearch searchDescriptor
	searchBody := check(http.MethodGet, requestOrigin+scopedDescription, "", basic, http.StatusOK)
	if err := xml.Unmarshal([]byte(searchBody), &scopedSearch); err != nil {
		t.Fatal(err)
	}
	if want := publicOrigin + collectionPage + "&q={searchTerms}"; scopedSearch.URL.Template != want {
		t.Fatalf("collection search template = %q, want %q", scopedSearch.URL.Template, want)
	}
	expectEntries([]byte(check(http.MethodGet, strings.Replace(scopedSearch.URL.Template, "{searchTerms}", "100", 1), "", basic, http.StatusOK)), nil)
	expectEntries([]byte(check(http.MethodGet, strings.Replace(scopedSearch.URL.Template, "{searchTerms}", "", 1), "", basic, http.StatusOK)), collectionCopies)
	expectEntries([]byte(check(http.MethodGet, collectionPage+"&q=Reader&sort=recent", "", basic, http.StatusOK)), []expectedCopy{
		{id: otherAssetID, label: title + " - " + otherAssetID, authors: workAuthors},
		{id: assetID, label: title + " - " + assetID, authors: workAuthors},
	})
	expectEntries([]byte(check(http.MethodGet, fmt.Sprintf("%s?collection=%d", catalog, emptyID), "", basic, http.StatusOK)), nil)
	check(http.MethodGet, fmt.Sprintf("%s?collection=%d", catalog, foreignCollectionID), "", basic, http.StatusNotFound)
	if err := collections.Delete(t.Context(), sameNameID); err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, fmt.Sprintf("%s?collection=%d", catalog, sameNameID), "", basic, http.StatusNotFound)
	check(http.MethodGet, catalog+"?collection=0", "", basic, http.StatusBadRequest)
	check(http.MethodGet, searchDescription+"?collection=", "", basic, http.StatusBadRequest)
	const facet = "http://opds-spec.org/facet"
	const recent = "/opds?sort=recent"
	expectFacet := func(body []byte, title, href, active string) {
		t.Helper()
		var page acquisitionPage
		if err := xml.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		want := catalogLink{Title: title, Href: href, Rel: facet, Type: feed.Header().Get("Content-Type"), Group: "Sort", Active: active}
		// The KOReader parser uses the literal prefix as well as the facet relation.
		if !slices.Contains(page.Links, want) || !strings.Contains(string(body), ` opds:facetGroup="Sort"`) ||
			!strings.Contains(string(body), ` opds:activeFacet="true"`) {
			t.Fatalf("missing sort facet %+v in %+v", want, page.Links)
		}
	}
	expectFacet(feed.Body.Bytes(), "Title", catalog, "true")
	expectFacet(feed.Body.Bytes(), "Recently added", recent, "")
	recentBody := []byte(check(http.MethodGet, recent, "", basic, http.StatusOK))
	expectFacet(recentBody, "Recently added", recent, "true")
	expectFacet(recentBody, "Title", catalog, "")
	recentCopies := make([]expectedCopy, 0, len(copies))
	for _, id := range []string{normalizedAssetID, otherAssetID, longAssetID, assetID} {
		i := slices.IndexFunc(copies, func(copy expectedCopy) bool { return copy.id == id })
		recentCopies = append(recentCopies, copies[i])
	}
	expectEntries(recentBody, recentCopies)
	expectEntries([]byte(check(http.MethodGet, recent+"&offset=1", "", basic, http.StatusOK)), recentCopies[1:])
	t.Run("search keeps selected sort", func(t *testing.T) {
		for _, tc := range []struct {
			name, pageURL, descriptorURL, template string
			want                                   []expectedCopy
		}{
			{"catalog", recent, searchDescription + "?sort=recent", catalog + "?q={searchTerms}&sort=recent", []expectedCopy{recentCopies[1], recentCopies[3]}},
			{"collection", collectionPage + "&sort=recent", scopedDescription + "&sort=recent", collectionPage + "&q={searchTerms}&sort=recent", []expectedCopy{recentCopies[1], recentCopies[3]}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var page acquisitionPage
				body := check(http.MethodGet, tc.pageURL+"&offset=1", "", basic, http.StatusOK)
				if err := xml.Unmarshal([]byte(body), &page); err != nil {
					t.Fatal(err)
				}
				link := slices.IndexFunc(page.Links, func(link catalogLink) bool { return link.Rel == "search" })
				if link < 0 || page.Links[link].Href != tc.descriptorURL {
					t.Fatalf("want search link %q in %+v", tc.descriptorURL, page.Links)
				}
				var descriptor searchDescriptor
				body = check(http.MethodGet, page.Links[link].Href, "", basic, http.StatusOK)
				if err := xml.Unmarshal([]byte(body), &descriptor); err != nil {
					t.Fatal(err)
				}
				if want := publicOrigin + tc.template; descriptor.URL.Template != want {
					t.Fatalf("search template = %q, want %q", descriptor.URL.Template, want)
				}
				resultURL := strings.Replace(descriptor.URL.Template, "{searchTerms}", url.QueryEscape(title), 1)
				expectEntries([]byte(check(http.MethodGet, resultURL, "", basic, http.StatusOK)), tc.want)
			})
		}
	})
	check(http.MethodGet, searchDescription+"?sort=invalid", "", basic, http.StatusBadRequest)
	check(http.MethodGet, catalog+"?sort=invalid", "", basic, http.StatusBadRequest)
	check(http.MethodGet, recent, "", nil, http.StatusUnauthorized)

	expectEntries([]byte(check(http.MethodGet, catalog+"?offset=1", "", basic, http.StatusOK)), copies[1:])
	expectEntries([]byte(check(http.MethodGet, catalog+"?offset=50", "", basic, http.StatusOK)), nil)

	repository := db.NewOPDSRepository(database)
	hash, err := models.HashOPDSCredential(issued.Data.Token)
	if err != nil {
		t.Fatal(err)
	}
	access, err := repository.Authenticate(t.Context(), hash)
	if err != nil {
		t.Fatal(err)
	}
	expectDeniedCatalog := func(reason string, access db.OPDSAccess) {
		t.Helper()
		if page, err := repository.ListEPUBs(t.Context(), access, db.OPDSAcquisitionFilter{TextQuery: "Reader", RecentlyAdded: true}, 51, 0); !errors.Is(err, db.ErrNotFound) || len(page.Entries) != 0 {
			t.Errorf("catalog using %s returned %d copies and %v, want not found", reason, len(page.Entries), err)
		}
	}
	otherScope := access
	otherScope.LibraryID = second.ID
	expectDeniedCatalog("a credential from another library", otherScope)
	otherOwner := access
	otherOwner.UserID = peer.UserID
	expectDeniedCatalog("another reader's credential", otherOwner)
	expectCatalogChallenge := func() {
		t.Helper()
		rec := doRequestRaw(t, e, http.MethodGet, catalog, "", "", basic)
		if rec.Code != http.StatusUnauthorized || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic ") {
			t.Fatalf("unauthorized catalog returned %d, headers %v", rec.Code, rec.Header())
		}
	}

	expectDownload := func(method string, copy expectedCopy, body string) {
		t.Helper()
		rec := doRequestRaw(t, e, method, download(copy.id), "", "", basic)
		header := rec.Header().Get("Content-Disposition")
		disposition, fields, err := mime.ParseMediaType(header)
		plainHeader, _, _ := strings.Cut(header, "; filename*=")
		_, fallback, fallbackErr := mime.ParseMediaType(plainHeader)
		filename, ascii := fields["filename"], fallback["filename"]
		suffix := " - " + copy.id + ".epub"
		if rec.Code != http.StatusOK || err != nil || fallbackErr != nil || disposition != "attachment" ||
			filename != copy.stem+suffix || ascii != copy.asciiStem+suffix ||
			!utf8.ValidString(filename) || len(filename) > 240 || len(ascii) > 240 || rec.Body.String() != body {
			t.Fatalf("acquisition %s %s returned %d, %d body bytes, headers %v", method, copy.id, rec.Code, rec.Body.Len(), rec.Header())
		}
	}
	for _, copy := range copies {
		expectDownload(http.MethodHead, copy, "")
	}
	downloadAudits := func(want int) []models.AuditEvent {
		t.Helper()
		events, total, err := db.NewAuditEventRepository(database).List(t.Context(), db.AuditEventListFilter{
			EventType: models.AuditEventBookFormatDownloaded,
		})
		if err != nil || total != want || len(events) != want {
			t.Fatalf("download audit count = %d, events = %v, want %d: %v", total, events, want, err)
		}
		return events
	}
	downloadAudits(0)
	auditedAssets := make(map[string]bool, len(copies))
	for _, copy := range copies {
		expectDownload(http.MethodGet, copy, copy.bytes)
		auditedAssets[copy.id] = false
	}
	for _, event := range downloadAudits(len(copies)) {
		id := event.Metadata["assetId"]
		seen, known := auditedAssets[id]
		if !known || seen || event.ActorUserID == nil || *event.ActorUserID != reader.UserID ||
			event.LibraryID == nil || *event.LibraryID != first.ID || event.ActorSessionID != nil ||
			event.Metadata["opdsCredentialId"] != issued.Data.ID {
			t.Fatalf("incorrectly attributed OPDS download: %+v", event)
		}
		auditedAssets[id] = true
	}
	check(http.MethodGet, download(foreignID), "", basic, http.StatusNotFound)
	check(http.MethodGet, download(pendingID), "", basic, http.StatusNotFound)
	{
		const descriptionType = "application/opensearchdescription+xml"
		check(http.MethodGet, searchDescription, "", nil, http.StatusUnauthorized)
		var page acquisitionPage
		if err := xml.Unmarshal(feed.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(page.Links, func(link catalogLink) bool {
			return link.Rel == "search" && link.Href == searchDescription && link.Type == descriptionType
		}) {
			t.Fatalf("missing OpenSearch discovery link: %+v", page.Links)
		}
		descriptionHeaders := map[string]string{"Authorization": basic["Authorization"]}
		maps.Copy(descriptionHeaders, forwardedHeaders)
		description := doRequestRaw(t, e, http.MethodGet, requestOrigin+searchDescription, "", "", descriptionHeaders)
		head := doRequestRaw(t, e, http.MethodHead, requestOrigin+searchDescription, "", "", descriptionHeaders)
		if description.Code != http.StatusOK || description.Header().Get("Content-Type") != descriptionType ||
			description.Header().Get("Cache-Control") != "private, no-cache" ||
			head.Code != http.StatusOK || head.Body.Len() != 0 ||
			head.Header().Get("Content-Length") != fmt.Sprint(description.Body.Len()) {
			t.Fatalf("unexpected OpenSearch GET/HEAD responses: %v / %v", description.Result(), head.Result())
		}
		var descriptor struct {
			XMLName xml.Name `xml:"http://a9.com/-/spec/opensearch/1.1/ OpenSearchDescription"`
			URL     struct {
				Template string `xml:"template,attr"`
				Type     string `xml:"type,attr"`
			} `xml:"Url"`
		}
		if err := xml.Unmarshal(description.Body.Bytes(), &descriptor); err != nil {
			t.Fatal(err)
		}
		search := func(query string) string {
			return strings.Replace(descriptor.URL.Template, "{searchTerms}", url.QueryEscape(query), 1)
		}
		if publicOrigin != "" {
			expanded, err := url.ParseRequestURI(search("test"))
			if err != nil || !expanded.IsAbs() || expanded.Host == "" {
				t.Fatalf("strict OpenSearch parser rejected template %q", descriptor.URL.Template)
			}
		}
		if descriptor.URL.Template != publicOrigin+catalog+"?q={searchTerms}" || descriptor.URL.Type != feed.Header().Get("Content-Type") {
			t.Fatalf("unexpected OpenSearch template: %+v", descriptor.URL)
		}
		for _, tc := range []struct {
			query string
			want  []expectedCopy
		}{
			{" a & b <reader> ", copies[1:3]},
			{"_Reader_", copies[3:]},
			{"%2F! 界", copies[:1]},
			{"%_", nil},
			{"Second library EPUB", nil},
			{"Pending EPUB", nil},
			{"  ", copies},
		} {
			t.Logf("checking title search for %q", tc.query)
			expectEntries([]byte(check(http.MethodGet, search(tc.query), "", basic, http.StatusOK)), tc.want)
		}
		for _, invalid := range []string{"\x00", "\xff", strings.Repeat("x", 1025)} {
			check(http.MethodGet, search(invalid), "", basic, http.StatusBadRequest)
		}
		check(http.MethodGet, catalog+"?q=%ZZ", "", basic, http.StatusBadRequest)
		check(http.MethodGet, catalog+"?q=one;two", "", basic, http.StatusBadRequest)
		for range 49 {
			publish(first.ID, work, epub, true)
		}
		query := url.QueryEscape(title)
		collectionSearch := collectionPage + "&q=" + query
		recentCollectionSearch := collectionSearch + "&sort=recent"
		var scopedPage acquisitionPage
		scopedBody := []byte(check(http.MethodGet, recentCollectionSearch, "", basic, http.StatusOK))
		expectScopedLink := func(rel, href string) {
			t.Helper()
			if !slices.ContainsFunc(scopedPage.Links, func(link catalogLink) bool {
				return link.Rel == rel && link.Href == href
			}) {
				t.Fatalf("missing %s link to %s in %+v", rel, href, scopedPage.Links)
			}
		}
		if err := xml.Unmarshal(scopedBody, &scopedPage); err != nil {
			t.Fatal(err)
		}
		nextCollectionSearch := collectionPage + "&offset=50&q=" + query + "&sort=recent"
		expectScopedLink(facet, collectionSearch)
		expectScopedLink("self", recentCollectionSearch)
		expectScopedLink("next", nextCollectionSearch)
		var nextScopedPage acquisitionPage
		if err := xml.Unmarshal([]byte(check(http.MethodGet, nextCollectionSearch, "", basic, http.StatusOK)), &nextScopedPage); err != nil {
			t.Fatal(err)
		}
		if len(scopedPage.Entries) != 50 || len(nextScopedPage.Entries) != 1 {
			t.Fatalf("unexpected collection search page lengths: %d, %d", len(scopedPage.Entries), len(nextScopedPage.Entries))
		}
		unsorted := []byte(check(http.MethodGet, search(title), "", basic, http.StatusOK))
		recentSearch := catalog + "?" + url.Values{"q": {title}, "sort": {"recent"}}.Encode()
		expectFacet(unsorted, "Recently added", recentSearch, "")
		for _, tc := range []struct {
			firstPage string
			sort      string
		}{
			{search(title), ""},
			{publicOrigin + recentSearch, "recent"},
		} {
			page = acquisitionPage{}
			if err := xml.Unmarshal([]byte(check(http.MethodGet, tc.firstPage, "", basic, http.StatusOK)), &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Entries) != 50 {
				t.Fatalf("search (%q sort) returned %d entries on its first page", tc.sort, len(page.Entries))
			}
			if tc.sort == "recent" && page.Entries[0].Links[0].Href != download(otherAssetID) {
				t.Fatalf("recent search did not put the latest matching copy first: %+v", page.Entries[0])
			}
			next := ""
			for _, link := range page.Links {
				if link.Rel == "next" {
					next = link.Href
				}
			}
			if next == "" {
				t.Fatalf("missing next search page for %q sort", tc.sort)
			}
			firstEntries := page.Entries
			page = acquisitionPage{}
			firstPageURL, err := url.Parse(tc.firstPage)
			if err != nil {
				t.Fatal(err)
			}
			nextPageURL, err := firstPageURL.Parse(next)
			if err != nil {
				t.Fatal(err)
			}
			if params := nextPageURL.Query(); params.Get("sort") != tc.sort || params.Get("q") != title || params.Get("offset") != "50" {
				t.Fatalf("next page dropped the current search or sort: %s", nextPageURL)
			}
			if nextPageURL.Scheme != firstPageURL.Scheme || nextPageURL.Host != firstPageURL.Host {
				t.Fatalf("next page changed origin: %s", nextPageURL)
			}
			if err := xml.Unmarshal([]byte(check(http.MethodGet, nextPageURL.String(), "", basic, http.StatusOK)), &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Entries) != 1 || !strings.HasPrefix(page.Entries[0].Title, title+" - ") {
				t.Fatalf("unexpected second search page: %+v", page.Entries)
			}
			for _, entry := range firstEntries {
				if entry.Title == page.Entries[0].Title {
					t.Fatalf("search repeated an EPUB across pages: %q", entry.Title)
				}
			}
		}
	}
	seedBookAuthzMembership(t, database, first.ID, reader.UserID, models.InvitationRoleRevoked)
	expectDeniedCatalog("a stale library grant", access)
	expectCatalogChallenge()
	check(http.MethodGet, browse, "", basic, http.StatusUnauthorized)
	check(http.MethodGet, collectionPage, "", basic, http.StatusUnauthorized)
	check(http.MethodHead, download(assetID), "", basic, http.StatusUnauthorized)
	seedBookAuthzMembership(t, database, first.ID, reader.UserID, models.InvitationRoleReader)

	path := credentials + "?credentialId=" + issued.Data.ID
	check(http.MethodDelete, path, "", bearer(peer.Token), http.StatusNotFound)
	check(http.MethodGet, catalog, "", basic, http.StatusOK)
	check(http.MethodDelete, path, "", readerHeaders, http.StatusNoContent)
	expectDeniedCatalog("a stale credential", access)
	expectCatalogChallenge()
	check(http.MethodGet, browse, "", basic, http.StatusUnauthorized)
	check(http.MethodGet, collectionPage, "", basic, http.StatusUnauthorized)
	check(http.MethodGet, searchDescription, "", basic, http.StatusUnauthorized)
	check(http.MethodGet, catalog+"?q=Reader", "", basic, http.StatusUnauthorized)
	check(http.MethodGet, recent, "", basic, http.StatusUnauthorized)
	check(http.MethodGet, download(assetID), "", basic, http.StatusUnauthorized)
}
