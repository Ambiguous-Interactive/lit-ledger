package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5" //#nosec G501 -- KOReader's wire document identity is an MD5 of the EPUB bytes
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// smokeChildEnv makes the test binary run main() instead of the tests, so the
// smoke test boots the real server and `migrate` command without a separate
// build.
const smokeChildEnv = "LIT_LEDGER_SMOKE_SERVER_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(smokeChildEnv) == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// smokeExpectedServerErrors lists GET routes that answer 5xx by design in the
// smoke environment, with the reason.
var smokeExpectedServerErrors = map[string]string{
	"/api/auth/oidc/start": "503 until an OIDC provider is configured",
}

// TestServerSmoke boots the server binary, runs `migrate` twice, drives a
// family flow (bootstrap, book CRUD, search, invitation, a member reading and
// syncing status, OPDS credentials), and sweeps every documented or
// allowlisted GET route. It runs on SQLite, and on Postgres when
// LIT_LEDGER_TEST_POSTGRES_DSN names a disposable server.
func TestServerSmoke(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		dataDir := t.TempDir()
		runServerSmoke(t, dialect.NameSQLite, []string{
			"DATA_DIR=" + dataDir,
			"DB_PATH=" + filepath.Join(dataDir, "smoke.db"),
		})
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres server to boot the server on Postgres")
		}
		assertConcurrentMigrateSerializes(t, dsn)
		smokeDSN := createSmokePostgresDatabase(t, dsn)
		runServerSmoke(t, dialect.NamePostgres, []string{
			"DATA_DIR=" + t.TempDir(),
			"DB_DIALECT=postgres",
			"DATABASE_URL=" + smokeDSN,
		})
		assertSmokeRowsInPostgres(t, smokeDSN)
	})
}

func runServerSmoke(t *testing.T, dialectName string, env []string) {
	port := freeLoopbackPort(t)
	env = append(env, "PORT="+strconv.Itoa(port), "LIT_LEDGER_OTEL_BUNDLED=false")
	// The EPUB intake stage needs the scan worker, and the worker needs a
	// clamd socket: the smoke's stub answers a clean verdict for every
	// INSTREAM scan. Unix-domain sockets do not exist on Windows, so the
	// intake stage (only) is skipped there and the rest of the smoke runs.
	if runtime.GOOS != "windows" {
		env = append(env, "STORAGE_CLAMD_SOCKET="+startSmokeClamd(t))
	}
	// The source-config stage syncs a LibraryThing feed through both base
	// URL overrides, so the connector talks to one stubbed httptest server
	// instead of librarything.com. The child env is scrubbed, so the stub
	// address must ride the env slice.
	ltStub := startSmokeLibraryThing(t)
	env = append(env, "LIBRARYTHING_REST_BASE="+ltStub.URL, "LIBRARYTHING_RSS_BASE="+ltStub.URL)

	first := runSmokeChild(t, env, "migrate")
	if !strings.Contains(first, "migrate: "+dialectName+" schema is current; applied ") || strings.Contains(first, "applied 0 migrations") {
		t.Fatalf("first migrate run did not apply the schema:\n%s", first)
	}
	if second := runSmokeChild(t, env, "migrate"); !strings.Contains(second, "applied 0 migrations") {
		t.Fatalf("second migrate run was not idempotent:\n%s", second)
	}

	base := startSmokeServer(t, env, port)
	client := smokeClient{t: t, base: base}

	bootstrap := client.do(http.MethodPost, "/api/auth/bootstrap", "", map[string]any{"displayName": "Smoke Admin"}, http.StatusCreated)
	admin := smokeString(t, bootstrap, "sessionToken")
	libraries := client.list("/api/libraries", admin)
	if len(libraries) == 0 {
		t.Fatal("GET /api/libraries returned no default library")
	}
	library := smokeInt(t, libraries[0], "id")

	book := smokeInt(t, client.do(http.MethodPost, "/api/books", admin, map[string]any{"title": "Smoke Signals", "libraryId": library}, http.StatusCreated), "id")
	bookPath := fmt.Sprintf("/api/books/%d", book)
	client.do(http.MethodPut, bookPath, admin, map[string]any{"title": "Smoke Signals Revised", "libraryId": library}, http.StatusOK)
	if hits := client.list("/api/search?q=Revised", admin); len(hits) != 1 {
		t.Errorf("GET /api/search?q=Revised returned %d books, want 1", len(hits))
	}
	client.do(http.MethodPut, bookPath+"/reading-status", admin, map[string]any{"status": "reading"}, http.StatusOK)
	client.do(http.MethodPut, bookPath+"/rating", admin, map[string]any{"rating": 4}, http.StatusOK)
	client.do(http.MethodPut, bookPath+"/review", admin, map[string]any{"reviewText": "Worth a reread"}, http.StatusOK)
	client.do(http.MethodPost, "/api/tags", admin, map[string]any{"name": "smoke"}, http.StatusCreated)
	client.do(http.MethodPost, "/api/authors", admin, map[string]any{"name": "Smoke Author"}, http.StatusCreated)
	contact := smokeInt(t, client.do(http.MethodPost, "/api/contacts", admin, map[string]any{"name": "Smoke Contact"}, http.StatusCreated), "id")
	collection := smokeInt(t, client.do(http.MethodPost, "/api/collections", admin, map[string]any{"libraryId": library, "name": "Smoke Shelf"}, http.StatusCreated), "id")
	client.do(http.MethodPut, "/api/collection-books", admin, map[string]any{"collectionId": collection, "bookId": book}, http.StatusOK)

	invitation := client.do(http.MethodPost, "/api/auth/invitations", admin, map[string]any{
		"role":         "reader",
		"label":        "Family",
		"libraryScope": fmt.Sprintf("library:%d", library),
	}, http.StatusCreated)
	redeemed := client.do(http.MethodPost, "/api/auth/invitations/redeem", "", map[string]any{
		"invitationToken": smokeString(t, invitation, "invitationToken"),
		"displayName":     "Family Member",
	}, http.StatusCreated)
	member := smokeString(t, redeemed, "sessionToken")
	client.do(http.MethodGet, bookPath, member, nil, http.StatusOK)
	// The member records in-app reading progress first: the client-neutral
	// update lands with its device metadata, and the first update flips the
	// work-level status to "reading" so the household tracker follows.
	client.do(http.MethodPut, bookPath+"/progress", member, map[string]any{
		"percentage": 0.42,
		"device":     "phone",
		"deviceId":   "smoke-device-1",
	}, http.StatusOK)
	progress := client.do(http.MethodGet, bookPath+"/progress", member, nil, http.StatusOK)
	if smokeString(t, progress, "device") != "phone" {
		t.Errorf("member GET /api/books/%d/progress returned device %q, want phone", book, smokeString(t, progress, "device"))
	}
	client.do(http.MethodPut, bookPath+"/reading-status", member, map[string]any{"status": "read"}, http.StatusOK)
	if statuses := client.list("/api/reading-status", member); len(statuses) != 1 {
		t.Errorf("member GET /api/reading-status returned %d rows, want 1", len(statuses))
	}
	// The invited member's reading-device credential doubles as the KOSync
	// identity, so the family-member journey below can sync progress.
	credential := client.do(http.MethodPost, "/api/opds-credentials", member, map[string]any{"libraryId": library, "label": "e-reader", "progressSync": true}, http.StatusCreated)

	// The admin stages a private EPUB, the scan worker clears it, and
	// publication attaches it to the family's book; the invited member then
	// syncs reading progress for that copy through KOSync. This is the
	// C-track journey: upload -> publish -> read -> sync progress. Windows
	// has no clamd socket, so the scan worker cannot clear an upload there.
	if runtime.GOOS != "windows" {
		smokeEPUBIntake(t, client, admin, member, credential, library, book)
	}

	// The admin registers a real Calibre library fixture and a LibraryThing
	// source config pointed at the stubbed feed: both sync paths must land
	// visible catalog rows before the GET-route sweep.
	smokeCalibreSync(t, client, admin)
	smokeSourceConfigSync(t, client, admin, library)
	// The admin lends a seeded physical copy of the family's book to the
	// smoke contact and takes it back, so the loan list routes carry a real
	// row during the sweep.
	smokeLoan(t, client, admin, dialectName, env, book, contact)

	// M5 exercises the store-required account surfaces end to end on a
	// second member, so the family journey's own rows stay intact: the
	// member exports their data, deletes the account, and the deleted
	// session stops authenticating while the first member's session keeps
	// working.
	invitation2 := client.do(http.MethodPost, "/api/auth/invitations", admin, map[string]any{
		"role":         "reader",
		"label":        "Family",
		"libraryScope": fmt.Sprintf("library:%d", library),
	}, http.StatusCreated)
	// The public redemption endpoint rate-limits by caller bucket, so the
	// second redemption waits out the cooldown the first one started.
	var member2 string
	for attempt := 0; ; attempt++ {
		status, payload := client.request(http.MethodPost, "/api/auth/invitations/redeem", "", map[string]any{
			"invitationToken": smokeString(t, invitation2, "invitationToken"),
			"displayName":     "Family Member Two",
		})
		if status == http.StatusTooManyRequests && attempt < 5 {
			time.Sleep(2 * time.Second)
			continue
		}
		if status != http.StatusCreated {
			t.Fatalf("POST /api/auth/invitations/redeem = %d, want 201: %s", status, bytes.TrimSpace(payload))
		}
		var envelope struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decoding the second redemption: %v", err)
		}
		member2 = smokeString(t, envelope.Data, "sessionToken")
		break
	}

	exported := client.do(http.MethodGet, "/api/profile/export", member2, nil, http.StatusOK)
	if exportedAt := smokeString(t, exported, "exportedAt"); exportedAt == "" {
		t.Error("GET /api/profile/export returned an empty exportedAt")
	}
	profileExport, ok := exported["profile"].(map[string]any)
	if !ok {
		t.Fatalf("profile export carries no profile object: %v", exported["profile"])
	}
	exportedUser, ok := profileExport["user"].(map[string]any)
	if !ok {
		t.Fatalf("profile export carries no user object: %v", profileExport)
	}
	if exportedUser["displayName"] != "Family Member Two" {
		t.Errorf("profile export carries displayName %v, want Family Member Two", exportedUser["displayName"])
	}
	for _, field := range []string{"ratings", "reviews", "readingStatus", "uploadSessions"} {
		if _, ok := exported[field].([]any); !ok {
			t.Errorf("profile export field %q is not a JSON array: %v", field, exported[field])
		}
	}

	client.do(http.MethodPost, "/api/profile/delete", member2, nil, http.StatusNoContent)
	status, _ := client.request(http.MethodGet, "/api/auth/me", member2, nil)
	if status != http.StatusUnauthorized {
		t.Errorf("GET /api/auth/me with the deleted member's session = %d, want 401", status)
	}
	status, _ = client.request(http.MethodGet, "/api/auth/me", member, nil)
	if status != http.StatusOK {
		t.Errorf("GET /api/auth/me with the surviving member's session = %d, want 200", status)
	}

	wantBackup := http.StatusCreated
	if dialectName == dialect.NamePostgres {
		wantBackup = http.StatusConflict
	}
	client.do(http.MethodPost, "/api/backups", admin, nil, wantBackup)

	sweepSmokeGetRoutes(t, client, admin)
	client.do(http.MethodDelete, bookPath, admin, nil, http.StatusNoContent)
}

// smokeUploadID is the fixed upload session id of the intake stage. A stable
// id keeps the stage retryable across the SQLite and Postgres subtests.
const smokeUploadID = "5f0cd9be-7f8e-4f22-9a63-4d0f0b3d2e91"

// smokeEPUB builds the minimal EPUB the intake stage uploads: a stored
// mimetype entry, a container pointing at the OPF, and one xhtml chapter.
func smokeEPUB(t *testing.T) []byte {
	t.Helper()
	var epub bytes.Buffer
	writer := zip.NewWriter(&epub)
	add := func(name, body string, method uint16) {
		t.Helper()
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip", zip.Store)
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="Smoke%20Signals.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, zip.Deflate)
	add("Smoke Signals.opf", `<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">urn:uuid:9da5d066-24fa-4eaa-b7e3-9f2b35783b5e</dc:identifier><dc:title>Smoke Signals</dc:title><dc:creator>Smoke Author</dc:creator><dc:language>en</dc:language><meta property="dcterms:modified">2026-12-01T00:00:00Z</meta></metadata><manifest><item id="content" href="book.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="content"/></spine></package>`, zip.Deflate)
	add("book.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="en" xml:lang="en"><head><title>Smoke Signals</title></head><body><nav epub:type="toc"><ol><li><a href="#test">Smoke</a></li></ol></nav><h1 id="test">Smoke Signals</h1></body></html>`, zip.Deflate)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return epub.Bytes()
}

// smokeDocumentDigest returns the KOReader document alias the server derives
// from a published copy: an MD5 over sampled 1 KiB ranges, which for a
// fixture smaller than the first two ranges is the digest of every byte.
func smokeDocumentDigest(content []byte) string {
	sample := content[:min(len(content), 2048)]
	//#nosec G401 -- KOReader's wire document identity, never an asset identity
	return fmt.Sprintf("%x", md5.Sum(sample))
}

// startSmokeClamd serves the clamd INSTREAM protocol on a private Unix
// socket and answers every scan with a clean verdict, so the real scan
// worker clears staged uploads. The socket path is absolute, as the storage
// configuration requires.
func startSmokeClamd(t *testing.T) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "smoke-clamd.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listening on the smoke clamd socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveSmokeClamdScan(conn)
		}
	}()
	return socket
}

// serveSmokeClamdScan drains one zINSTREAM scan and replies with a clean
// verdict. The client sends one scan per connection, so the reply ends it.
func serveSmokeClamdScan(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return
	}
	header := make([]byte, len("zINSTREAM\x00"))
	if _, err := io.ReadFull(conn, header); err != nil || string(header) != "zINSTREAM\x00" {
		return
	}
	var length [4]byte
	chunk := make([]byte, 64*1024)
	for {
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(length[:])
		if size == 0 {
			_, _ = io.WriteString(conn, "stream: OK\x00")
			return
		}
		if int(size) > len(chunk) {
			return
		}
		if _, err := io.ReadFull(conn, chunk[:size]); err != nil {
			return
		}
	}
}

// smokeEPUBIntake drives the private EPUB intake end to end: the admin
// reserves a session, stages the bytes, waits for the scan and validation
// workers to clear them, attaches the copy to the family's book as a new
// edition, and then the invited member syncs reading progress for that copy
// through KOSync with the credential issued above.
func smokeEPUBIntake(t *testing.T, client smokeClient, admin, member string, credential map[string]any, library, book int64) {
	t.Helper()
	content := smokeEPUB(t)
	scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library, smokeUploadID)
	sessionURL := "/api/upload-sessions" + scope

	client.do(http.MethodPut, sessionURL, admin, map[string]any{
		"fileName":  "Smoke Signals.epub",
		"sizeBytes": len(content),
		"sha256":    fmt.Sprintf("%x", sha256.Sum256(content)),
	}, http.StatusOK)

	contentURL := "/api/upload-session-content" + scope
	status, payload := client.requestHeaders(http.MethodPut, contentURL, map[string]string{
		"Authorization": "Bearer " + admin,
		"Content-Type":  "application/octet-stream",
	}, content)
	if status != http.StatusOK {
		t.Fatalf("PUT %s = %d, want 200: %s", contentURL, status, bytes.TrimSpace(payload))
	}

	// The scan and validation workers run asynchronously; wait until the
	// staged copy is clean and its metadata is parsed before the review.
	var session map[string]any
	for deadline := time.Now().Add(60 * time.Second); ; {
		session = client.do(http.MethodGet, sessionURL, admin, nil, http.StatusOK)
		status, _ := session["status"].(string)
		scan, _ := session["scanStatus"].(string)
		if status == string(models.UploadUploaded) && scan == string(models.UploadScanClean) && session["epubMetadata"] != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("upload session never became clean: status=%q scan=%q validationError=%v session=%v",
				status, scan, session["validationError"], session)
		}
		time.Sleep(100 * time.Millisecond)
	}

	review := map[string]any{"bookId": book, "newEdition": true}
	client.do(http.MethodPut, "/api/upload-session-review"+scope, admin, review, http.StatusOK)
	published := client.do(http.MethodPost, "/api/upload-session-publication"+scope, admin, review, http.StatusOK)
	assetID := smokeString(t, published, "id")
	if published["publishedAt"] == nil {
		t.Fatalf("published EPUB asset %s has no publishedAt: %v", assetID, published)
	}

	// The member's reading device authorizes, saves a position on the
	// published copy, and reads the same position back. KOSync routes answer
	// bare JSON objects rather than the API's data envelope, so these calls
	// read the raw body.
	device := map[string]string{
		"X-Auth-User": smokeString(t, credential, "username"),
		"X-Auth-Key":  fmt.Sprintf("%x", md5.Sum([]byte(smokeString(t, credential, "token")))), //#nosec G401 -- KOReader's credential digest
	}
	if status, payload := client.requestHeaders(http.MethodGet, "/opds/kosync/users/auth", device, nil); status != http.StatusOK {
		t.Fatalf("GET /opds/kosync/users/auth = %d, want 200: %s", status, bytes.TrimSpace(payload))
	}
	document := smokeDocumentDigest(content)
	position := map[string]any{
		"document":   document,
		"progress":   "/body/DocFragment[1]/body/h1.0",
		"percentage": 0.4,
		"device":     "smoke-reader",
		"device_id":  "smoke-reader",
	}
	positionBody, err := json.Marshal(position)
	if err != nil {
		t.Fatalf("encoding the KOSync position: %v", err)
	}
	putDevice := map[string]string{"Content-Type": "application/json"}
	for key, value := range device {
		putDevice[key] = value
	}
	if status, payload := client.requestHeaders(http.MethodPut, "/opds/kosync/syncs/progress", putDevice, positionBody); status != http.StatusOK {
		t.Fatalf("PUT /opds/kosync/syncs/progress = %d, want 200: %s", status, bytes.TrimSpace(payload))
	}
	status, payload = client.requestHeaders(http.MethodGet, "/opds/kosync/syncs/progress/"+document, device, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /opds/kosync/syncs/progress/%s = %d, want 200: %s", document, status, bytes.TrimSpace(payload))
	}
	var saved map[string]any
	if err := json.Unmarshal(payload, &saved); err != nil {
		t.Fatalf("decoding the saved KOSync position %s: %v", payload, err)
	}
	if saved["progress"] != position["progress"] {
		t.Fatalf("GET /opds/kosync/syncs/progress/%s returned progress %v, want %v", document, saved["progress"], position["progress"])
	}
}

// smokeCalibreSync registers a real Calibre library fixture, triggers the
// asynchronous import, and polls the paginated sync history until the run
// completes: the fixture book must land in the catalog and be searchable.
func smokeCalibreSync(t *testing.T, client smokeClient, admin string) {
	t.Helper()
	created := client.do(http.MethodPost, "/api/calibre/libraries", admin, map[string]any{
		"name":        "Smoke Calibre",
		"libraryPath": smokeCalibreLibrary(t),
	}, http.StatusCreated)
	if active, ok := created["isActive"].(bool); !ok || !active {
		t.Fatalf("POST /api/calibre/libraries returned isActive %v, want true", created["isActive"])
	}
	libraryID := smokeInt(t, created, "id")

	syncLog := client.do(http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/sync", libraryID), admin, nil, http.StatusAccepted)
	if smokeString(t, syncLog, "status") != "running" {
		t.Fatalf("POST /api/calibre/libraries/%d/sync returned status %q, want running", libraryID, smokeString(t, syncLog, "status"))
	}
	syncID := smokeInt(t, syncLog, "id")

	// The sync runs on a server goroutine, so the completed log row only
	// appears through the history endpoint once it is done.
	historyPath := fmt.Sprintf("/api/calibre/libraries/%d/sync/history", libraryID)
	for deadline := time.Now().Add(60 * time.Second); ; {
		var entry map[string]any
		for _, row := range client.list(historyPath, admin) {
			if smokeInt(t, row, "id") == syncID {
				entry = row
				break
			}
		}
		if entry != nil {
			switch smokeString(t, entry, "status") {
			case "completed":
				if added, ok := entry["booksAdded"].(float64); !ok || added < 1 {
					t.Fatalf("calibre sync %d completed with booksAdded %v, want at least 1", syncID, entry["booksAdded"])
				}
				if hits := client.list("/api/search?q=Calibre", admin); len(hits) != 1 {
					titles := make([]string, 0, len(hits))
					for _, hit := range hits {
						titles = append(titles, fmt.Sprint(hit["title"]))
					}
					t.Errorf("GET /api/search?q=Calibre returned %d books (%v), want the single Calibre import", len(hits), titles)
				}
				return
			case "failed":
				t.Fatalf("calibre sync %d failed: %v", syncID, entry["errorMessage"])
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("calibre sync %d never completed within 60s; history: %v", syncID, client.list(historyPath, admin))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// smokeCalibreLibrary builds a throwaway Calibre library directory: a
// metadata.db with the canonical Calibre schema and one seeded book carrying
// an ISBN. The format file named in the data row is deliberately absent so
// the sync also proves a missing file degrades to a skip rather than a
// failure.
func smokeCalibreLibrary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open(dialect.NewSQLite().DriverName(), filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatalf("opening smoke calibre metadata.db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(calibre.CanonicalCalibreSchema); err != nil {
		t.Fatalf("creating smoke calibre schema: %v", err)
	}
	seed := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		VALUES
			(1, 'Calibre Import Smoke', 'Calibre Import Smoke', '2026-01-15T10:30:00+00:00', '2026-01-15T00:00:00+00:00', 1.0, 'Calibre Author', 'Calibre Author/Calibre Import Smoke (1)', 0, '2026-01-15T10:30:00+00:00');
		INSERT INTO authors (id, name, sort, link) VALUES (1, 'Calibre Author', 'Calibre Author', '');
		INSERT INTO books_authors_link (id, book, author) VALUES (1, 1, 1);
		INSERT INTO tags (id, name) VALUES (1, 'smoke-calibre');
		INSERT INTO books_tags_link (id, book, tag) VALUES (1, 1, 1);
		INSERT INTO series (id, name, sort) VALUES (1, 'Smoke Calibre Series', 'Smoke Calibre Series');
		INSERT INTO books_series_link (id, book, series) VALUES (1, 1, 1);
		INSERT INTO publishers (id, name, sort) VALUES (1, 'Smoke Calibre Press', 'Smoke Calibre Press');
		INSERT INTO books_publishers_link (id, book, publisher) VALUES (1, 1, 1);
		INSERT INTO identifiers (id, book, type, val) VALUES (1, 1, 'isbn', '9780134190440');
		INSERT INTO data (id, book, format, uncompressed_size, name)
			VALUES (1, 1, 'EPUB', 2048, 'Calibre Import Smoke - Calibre Author');
		INSERT INTO comments (id, book, text) VALUES (1, 1, 'Seeded for the smoke import.');
	`
	if _, err := db.Exec(seed); err != nil {
		t.Fatalf("seeding smoke calibre metadata.db: %v", err)
	}
	return dir
}

// smokeSourceConfigSync registers a LibraryThing source config against the
// stubbed RSS feed and runs the synchronous connector sync: the feed's items
// must land in the family library, with the ISBN-bearing title searchable.
func smokeSourceConfigSync(t *testing.T, client smokeClient, admin string, library int64) {
	t.Helper()
	created := client.do(http.MethodPost, "/api/source-configs", admin, map[string]any{
		"libraryId": library,
		"sourceId":  "librarything",
		"label":     "Smoke LT",
		"settings":  map[string]any{"apiKey": "smoke-key", "username": "smoke-user"},
		"enabled":   true,
	}, http.StatusCreated)
	configID := smokeInt(t, created, "id")

	report := client.do(http.MethodPost, fmt.Sprintf("/api/source-configs/%d/sync", configID), admin, nil, http.StatusOK)
	if added, ok := report["added"].(float64); !ok || added < 1 {
		t.Fatalf("POST /api/source-configs/%d/sync reports added %v, want at least 1", configID, report["added"])
	}
	if hits := client.list("/api/search?q=Foundation", admin); len(hits) != 1 {
		t.Errorf("GET /api/search?q=Foundation returned %d books, want the single stub feed import", len(hits))
	}
}

// startSmokeLibraryThing serves the LibraryThing RSS feed the connector's
// sync path fetches at /rss/books/<username>. The two items copy the sample
// feed shape the connector tests use: one ISBN-bearing title and one
// ISBN-less title.
func startSmokeLibraryThing(t *testing.T) *httptest.Server {
	t.Helper()
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>smoke-user's library</title>
    <item>
      <title>Foundation</title>
      <link>https://www.librarything.com/work/1</link>
      <author>Asimov, Isaac</author>
      <isbn>9780553293357</isbn>
      <pubDate>Sat, 01 Jan 2022 00:00:00 GMT</pubDate>
      <description>The Foundation trilogy.</description>
    </item>
    <item>
      <title>Café Noir</title>
      <author>Renée Étienne</author>
      <isbn></isbn>
    </item>
  </channel>
</rss>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rss/books/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = io.WriteString(w, feed)
	}))
	t.Cleanup(server.Close)
	return server
}

// smokeLoan drives the lending journey: a physical copy of the family's book
// is seeded straight into the smoke database (no API creates editions or
// copies), lent to the smoke contact, read back through the loan list routes,
// and returned.
func smokeLoan(t *testing.T, client smokeClient, admin string, dialectName string, env []string, book, contact int64) {
	t.Helper()
	instance := smokeBookInstance(t, dialectName, env, book)
	created := client.do(http.MethodPost, "/api/loans", admin, map[string]any{
		"bookInstanceId":     instance,
		"contactId":          contact,
		"type":               "lend",
		"expectedReturnDate": nil,
		"notes":              "Smoke loan",
	}, http.StatusCreated)
	loanID := smokeInt(t, created, "id")
	if smokeInt(t, created, "bookInstanceId") != instance {
		t.Errorf("POST /api/loans returned bookInstanceId %v, want %d", created["bookInstanceId"], instance)
	}

	assertLoanListed := func(path string) {
		t.Helper()
		for _, entry := range client.list(path, admin) {
			if smokeInt(t, entry, "bookInstanceId") == instance {
				return
			}
		}
		t.Errorf("GET %s does not list the loan of instance %d", path, instance)
	}
	assertLoanListed("/api/loans")
	assertLoanListed(fmt.Sprintf("/api/contacts/%d/loans", contact))

	returned := client.do(http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanID), admin, nil, http.StatusOK)
	returnDate, ok := returned["actualReturnDate"].(string)
	if !ok || returnDate == "" {
		t.Errorf("POST /api/loans/%d/return returned actualReturnDate %v, want a timestamp", loanID, returned["actualReturnDate"])
	}
	// The returned loan stays listed under its book.
	assertLoanListed(fmt.Sprintf("/api/books/%d/loans", book))
	// The listed loan must carry the return timestamp persisted on the
	// stored row, not just one the return response echoed back.
	for _, entry := range client.list(fmt.Sprintf("/api/books/%d/loans", book), admin) {
		if smokeInt(t, entry, "id") != loanID {
			continue
		}
		if entry["actualReturnDate"] != returnDate {
			t.Errorf("GET /api/books/%d/loans lists loan %d with actualReturnDate %v, want the returned %q", book, loanID, entry["actualReturnDate"], returnDate)
		}
		return
	}
	t.Errorf("GET /api/books/%d/loans does not list the returned loan %d", book, loanID)
}

// smokeEnvValue reads one entry out of the smoke's env slice, which is the
// only environment the server child receives.
func smokeEnvValue(t *testing.T, env []string, key string) string {
	t.Helper()
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, key+"="); ok {
			return value
		}
	}
	t.Fatalf("smoke env has no %s entry", key)
	return ""
}

// smokeBookInstance inserts a hardcover edition of the catalog book and one
// active copy of it directly into the smoke database and returns the copy id.
// The statements run through the dialect's placeholder rewriter so the same
// helper serves the SQLite and Postgres legs.
func smokeBookInstance(t *testing.T, dialectName string, env []string, book int64) int64 {
	t.Helper()
	var d dialect.Dialect
	var dsn string
	if dialectName == dialect.NamePostgres {
		d = dialect.NewPostgres()
		dsn = smokeEnvValue(t, env, "DATABASE_URL")
	} else {
		d = dialect.NewSQLite()
		dsn = smokeEnvValue(t, env, "DB_PATH")
	}
	conn, err := sql.Open(d.DriverName(), dsn)
	if err != nil {
		t.Fatalf("opening the smoke database for the loan fixture: %v", err)
	}
	defer func() { _ = conn.Close() }()

	insert := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := conn.QueryRowContext(context.Background(), d.RewritePlaceholders(query), args...).Scan(&id); err != nil {
			t.Fatalf("seeding the loan fixture (%s): %v", query, err)
		}
		return id
	}
	edition := insert("INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, 1) RETURNING id", book, "hardcover")
	return insert("INSERT INTO book_instances (edition_id, is_active) VALUES (?, 1) RETURNING id", edition)
}

// assertConcurrentMigrateSerializes runs two `migrate` processes against one
// fresh Postgres database at the same time, the way overlapping deploys do.
// Serialization means both succeed and exactly one applies the full schema
// while the other applies nothing: a partial apply, a split apply, or a
// duplicate apply all fail the exact [0, full] comparison.
func assertConcurrentMigrateSerializes(t *testing.T, adminDSN string) {
	t.Helper()
	migrateFresh := func() string {
		t.Helper()
		return createSmokePostgresDatabase(t, adminDSN)
	}
	runMigrate := func(dsn string) string {
		t.Helper()
		env := []string{
			"DATA_DIR=" + t.TempDir(),
			"DB_DIALECT=postgres",
			"DATABASE_URL=" + dsn,
		}
		output, err := smokeChildCommand(t, env, "migrate").CombinedOutput()
		if err != nil {
			t.Fatalf("migrate run failed: %v\n%s", err, output)
		}
		return string(output)
	}
	appliedCount := func(output string) int {
		t.Helper()
		match := regexp.MustCompile(`applied (\d+) migrations`).FindStringSubmatch(output)
		if match == nil {
			t.Fatalf("migrate output has no applied count:\n%s", output)
		}
		count, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatalf("parsing the applied count from %q: %v", match[1], err)
		}
		return count
	}

	// Baseline: one clean run on a fresh database applies the whole schema.
	expected := appliedCount(runMigrate(migrateFresh()))
	if expected == 0 {
		t.Fatal("a clean migrate on a fresh database applied 0 migrations")
	}

	fresh := migrateFresh()
	children := []*exec.Cmd{
		smokeChildCommand(t, []string{
			"DATA_DIR=" + t.TempDir(),
			"DB_DIALECT=postgres",
			"DATABASE_URL=" + fresh,
		}, "migrate"),
		smokeChildCommand(t, []string{
			"DATA_DIR=" + t.TempDir(),
			"DB_DIALECT=postgres",
			"DATABASE_URL=" + fresh,
		}, "migrate"),
	}
	type migrateResult struct {
		output string
		err    error
	}
	results := make(chan migrateResult, len(children))
	for _, cmd := range children {
		go func() {
			output, err := cmd.CombinedOutput()
			results <- migrateResult{output: string(output), err: err}
		}()
	}
	applied := make([]int, 0, len(children))
	for range children {
		result := <-results
		if result.err != nil {
			t.Fatalf("a concurrent migrate run failed: %v\n%s", result.err, result.output)
		}
		applied = append(applied, appliedCount(result.output))
	}
	slices.Sort(applied)
	if want := []int{0, expected}; !slices.Equal(applied, want) {
		t.Fatalf("concurrent migrate runs applied %v, want exactly %v", applied, want)
	}
	t.Logf("concurrent migrate runs serialized: applied %v, want %v", applied, []int{0, expected})
}

// sweepSmokeGetRoutes requests every GET route in docs/openapi.yaml and the
// undocumented-route allowlist, with each path parameter set to 1, and fails
// on any 5xx outside smokeExpectedServerErrors.
func sweepSmokeGetRoutes(t *testing.T, client smokeClient, token string) {
	t.Helper()
	routes := smokeGetRoutes(t)
	pathParam := regexp.MustCompile(`\{[^}]+\}|:[A-Za-z]+`)
	var failures []string
	for _, route := range routes {
		if _, ok := smokeExpectedServerErrors[route]; ok {
			continue
		}
		if status, body := client.getStatus(pathParam.ReplaceAllString(route, "1"), token); status >= http.StatusInternalServerError {
			failures = append(failures, fmt.Sprintf("GET %s -> %d %s", route, status, bytes.TrimSpace(body)))
		}
	}
	if len(failures) > 0 {
		t.Errorf("%d of %d GET routes failed:\n%s", len(failures), len(routes), strings.Join(failures, "\n"))
	}
	t.Logf("swept %d GET routes", len(routes))
}

func smokeGetRoutes(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	spec, err := os.ReadFile(filepath.Join(root, "docs", "openapi.yaml"))
	if err != nil {
		t.Fatalf("reading OpenAPI spec: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatalf("parsing OpenAPI spec: %v", err)
	}
	var routes []string
	for route, operations := range doc.Paths {
		if _, ok := operations["get"]; ok && strings.HasPrefix(route, "/api/") {
			routes = append(routes, route)
		}
	}
	allowlist, err := os.ReadFile(filepath.Join(root, "internal", "api", "testdata", "openapi-undocumented-routes.txt"))
	if err != nil {
		t.Fatalf("reading undocumented-route allowlist: %v", err)
	}
	for line := range strings.Lines(string(allowlist)) {
		if route, ok := strings.CutPrefix(strings.TrimSpace(line), "GET "); ok {
			routes = append(routes, strings.TrimSpace(route))
		}
	}
	slices.Sort(routes)
	routes = slices.Compact(routes)
	if len(routes) < 100 {
		t.Fatalf("found %d GET routes, want at least 100; did the spec or allowlist format change?", len(routes))
	}
	return routes
}

type smokeClient struct {
	t    *testing.T
	base string
}

func (c smokeClient) request(method, path, token string, body any) (int, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("encoding %s %s body: %v", method, path, err)
		}
		reader = bytes.NewReader(encoded)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		c.t.Fatalf("building %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("reading %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, payload
}

// requestHeaders sends a request with explicit headers and a raw body, for
// the binary EPUB staging and the header-authenticated KOSync routes.
func (c smokeClient) requestHeaders(method, path string, headers map[string]string, body []byte) (int, []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("building %s %s: %v", method, path, err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("reading %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, payload
}

// getStatus returns a GET route's status without waiting for the whole body,
// because event-stream routes never finish. It reads a short body excerpt
// only to explain a server error.
func (c smokeClient) getStatus(path, token string) (int, []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		c.t.Fatalf("building GET %s: %v", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusInternalServerError {
		return resp.StatusCode, nil
	}
	excerpt, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return resp.StatusCode, excerpt
}

// do sends the request, reports a status other than want, and returns the
// response's data object (nil for an empty or non-object body).
func (c smokeClient) do(method, path, token string, body any, want int) map[string]any {
	c.t.Helper()
	status, payload := c.request(method, path, token, body)
	if status != want {
		c.t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, bytes.TrimSpace(payload))
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &envelope)
	}
	return envelope.Data
}

func (c smokeClient) list(path, token string) []map[string]any {
	c.t.Helper()
	status, payload := c.request(http.MethodGet, path, token, nil)
	if status != http.StatusOK {
		c.t.Fatalf("GET %s = %d, want 200: %s", path, status, bytes.TrimSpace(payload))
	}
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		c.t.Fatalf("decoding GET %s list: %v", path, err)
	}
	return envelope.Data
}

func smokeString(t *testing.T, data map[string]any, key string) string {
	t.Helper()
	value, ok := data[key].(string)
	if !ok || value == "" {
		t.Fatalf("response data has no %q string: %v", key, data)
	}
	return value
}

func smokeInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := data[key].(float64)
	if !ok || value < 1 {
		t.Fatalf("response data has no positive %q: %v", key, data)
	}
	return int64(value)
}

// smokeChildCommand returns the test binary re-invoked as the server with a
// minimal environment, so deployment settings in the caller's shell never
// leak into the smoke run.
func smokeChildCommand(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locating test binary: %v", err)
	}
	//#nosec G204 -- re-executes this test binary with the smoke's fixed subcommands.
	cmd := exec.Command(executable, args...)
	// A relative default such as DB_PATH=data/lit-ledger.db must never land in the source tree.
	cmd.Dir = t.TempDir()
	cmd.Env = []string{smokeChildEnv + "=1"}
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "LOCALAPPDATA", "APPDATA"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	return cmd
}

func runSmokeChild(t *testing.T, env []string, args ...string) string {
	t.Helper()
	output, err := smokeChildCommand(t, env, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("lit-ledger %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

// startSmokeServer starts the server and waits for /api/health. Cleanup
// interrupts it (kills it on Windows) and, where signals work, requires a
// clean exit.
func startSmokeServer(t *testing.T, env []string, port int) string {
	t.Helper()
	cmd := smokeChildCommand(t, env)
	output := &lockedBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting server: %v", err)
	}
	// done closes after Wait returns, so the readiness loop and cleanup can
	// both observe the exit; waitErr is safe to read once done is closed.
	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		graceful := runtime.GOOS != "windows"
		if graceful {
			_ = cmd.Process.Signal(os.Interrupt)
		} else {
			_ = cmd.Process.Kill()
		}
		select {
		case <-done:
			if graceful && waitErr != nil {
				t.Errorf("server exited with %v after interrupt:\n%s", waitErr, output.String())
			}
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Errorf("server did not stop within 30s of an interrupt (killed: %v):\n%s", waitErr, output.String())
		}
	})

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("server exited before readiness: %v\n%s", waitErr, output.String())
		default:
		}
		resp, err := http.Get(base + "/api/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return base
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server was not healthy within 60s:\n%s", output.String())
	return ""
}

// lockedBuffer collects a running child's output so a timeout can report it
// while os/exec is still copying into it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving a loopback port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("releasing loopback port: %v", err)
	}
	return port
}

// assertSmokeRowsInPostgres proves the server wrote to Postgres rather than
// to a SQLite file: the smoke's admin and family member are both there.
func assertSmokeRowsInPostgres(t *testing.T, dsn string) {
	t.Helper()
	conn, err := sql.Open(dialect.NewPostgres().DriverName(), dsn)
	if err != nil {
		t.Fatalf("opening smoke database: %v", err)
	}
	defer func() { _ = conn.Close() }()
	// The M5 deletion stage erases the second member's owned rows but the
	// users row only tombstones (status "deleted"), so three users remain.
	var users int
	if err := conn.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM users").Scan(&users); err != nil {
		t.Fatalf("counting smoke users in Postgres: %v", err)
	}
	if users != 3 {
		t.Fatalf("Postgres smoke database has %d users, want the admin, the family member, and the tombstoned erased member", users)
	}
	var tombstoned int
	if err := conn.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM users WHERE status = $1", models.UserStatusDeleted).Scan(&tombstoned); err != nil {
		t.Fatalf("counting tombstoned smoke users in Postgres: %v", err)
	}
	if tombstoned != 1 {
		t.Fatalf("Postgres smoke database has %d tombstoned users, want exactly the erased member", tombstoned)
	}
}

// createSmokePostgresDatabase creates a uniquely named database on the
// server adminDSN points at, drops it on cleanup, and returns its DSN.
func createSmokePostgresDatabase(t *testing.T, adminDSN string) string {
	t.Helper()
	name := fmt.Sprintf("lit_ledger_test_smoke_%d_%d", os.Getpid(), time.Now().UnixNano())
	admin, err := sql.Open(dialect.NewPostgres().DriverName(), adminDSN)
	if err != nil {
		t.Fatalf("opening Postgres admin connection: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("creating smoke database: %v", err)
	}
	// The server child has exited by the time this cleanup runs: t.Cleanup is LIFO.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping smoke database %s: %v", name, err)
		}
	})

	if !dialect.IsPostgresURL(adminDSN) {
		return strings.TrimSpace(adminDSN) + " dbname=" + name
	}
	parsed, err := url.Parse(strings.TrimSpace(adminDSN))
	if err != nil {
		t.Fatalf("parsing LIT_LEDGER_TEST_POSTGRES_DSN: %v", err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}
