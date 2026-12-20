package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/md5" //#nosec G501 -- KOReader sends the MD5 of an OPDS token as its wire credential
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

const failKOReaderAliasInsert = `CREATE TRIGGER fail_alias_index BEFORE INSERT ON koreader_documents
	BEGIN SELECT RAISE(ABORT, 'fixture cannot save alias'); END`

func TestKOReaderIndexRejectsSharedSamplesAcrossDistinctLegacyDownloads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: root},
	})
	library := seedBookAuthzLibrary(t, database, "Collision fixture")
	user := seedBookAuthzPrincipal(t, database, "collision-reader@example.test")
	seedBookAuthzMembership(t, database, library.ID, user.UserID, models.InvitationRoleReader)
	bookID := seedBookAuthzBook(t, database, models.Book{Title: "Shared sample", Source: "manual", LibraryID: library.ID})
	type issuedCredential struct{ Username, Token string }
	issue := func(enabled bool) issuedCredential {
		t.Helper()
		body := fmt.Sprintf(`{"libraryId":%d,"label":"Reader","progressSync":%t}`, library.ID, enabled)
		rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/opds-credentials", body, bearer(user.Token))
		if rec.Code != http.StatusCreated {
			t.Fatalf("issuing credential returned %d: %s", rec.Code, rec.Body)
		}
		var response api.ItemResponse[issuedCredential]
		parseJSON(t, rec.Body, &response)
		return response.Data
	}
	catalogOnly := issue(false)
	syncCredential := issue(true)
	//#nosec G401 -- KOReader requires the MD5 of a randomly-issued credential
	key := fmt.Sprintf("%x", md5.Sum([]byte(syncCredential.Token)))
	headers := map[string]string{"X-Auth-User": syncCredential.Username, "X-Auth-Key": key, "Content-Type": "application/json"}
	const progress = "/opds/kosync/syncs/progress"
	oldContent := sharedSampleEPUB(t, "The old chapter")
	newContent := sharedSampleEPUB(t, "The new chapter")
	digest := koReaderFixtureDigest(oldContent)
	newDigest := koReaderFixtureDigest(newContent)
	if oldContent == newContent || len(oldContent) != len(newContent) || digest != newDigest {
		t.Fatalf("fixture must have distinct EPUB contents with the same size and sampled alias, got aliases %q and %q", digest, newDigest)
	}
	oldAsset := seedKOReaderEPUB(t, database, root, library.ID, bookID, oldContent)
	newAsset := seedKOReaderEPUB(t, database, root, library.ID, bookID, newContent)

	download := func(credential issuedCredential, asset, contents string) {
		t.Helper()
		basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Token))
		rec := doRequestRaw(t, e, http.MethodGet, "/opds/epubs/"+asset, "", "", map[string]string{"Authorization": basic})
		if rec.Code != http.StatusOK || rec.Body.String() != contents {
			t.Fatalf("download %s returned %d or different bytes", asset, rec.Code)
		}
	}
	download(syncCredential, newAsset, newContent)
	if rec := doRequestWithHeaders(t, e, http.MethodGet, progress+"/"+digest, "", headers); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("legacy unindexed copy did not block progress resolution: %d %s", rec.Code, rec.Body)
	}
	position := fmt.Sprintf(`{"document":%q,"progress":"/body/p[1]","percentage":0.5,"device":"reader","device_id":"one"}`, digest)
	if rec := doRequestWithHeaders(t, e, http.MethodPut, progress, position, headers); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("legacy unindexed copy did not block progress writes: %d %s", rec.Code, rec.Body)
	}
	// The wrong bytes have the same size and sampled alias as the catalog copy.
	oldPath := filepath.Join(root, "library-asset-"+oldAsset+".epub")
	if err := os.WriteFile(oldPath, []byte(newContent), 0o600); err != nil {
		t.Fatal(err)
	}
	catalogAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(catalogOnly.Username+":"+catalogOnly.Token))
	if rec := doRequestRaw(t, e, http.MethodGet, "/opds/epubs/"+oldAsset, "", "", map[string]string{"Authorization": catalogAuthorization}); rec.Code != http.StatusNotFound {
		t.Fatalf("download served same-size bytes with an incorrect SHA-256: %d", rec.Code)
	}
	if rec := doRequestWithHeaders(t, e, http.MethodGet, progress+"/"+digest, "", headers); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a same-size replacement allowed progress resolution: %d %s", rec.Code, rec.Body)
	}
	if err := os.WriteFile(oldPath, []byte(oldContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(t.Context(), failKOReaderAliasInsert); err != nil {
		t.Fatal(err)
	}
	download(catalogOnly, oldAsset, oldContent)
	if rec := doRequestWithHeaders(t, e, http.MethodGet, progress+"/"+digest, "", headers); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a failed alias write allowed progress resolution: %d %s", rec.Code, rec.Body)
	}
	if _, err := database.Writer().ExecContext(t.Context(), "DROP TRIGGER fail_alias_index"); err != nil {
		t.Fatal(err)
	}
	download(catalogOnly, oldAsset, oldContent)
	if rec := doRequestWithHeaders(t, e, http.MethodPut, progress, position, headers); rec.Code != http.StatusNotFound {
		t.Fatalf("indexed collision did not block progress writes: %d %s", rec.Code, rec.Body)
	}
	if rec := doRequestWithHeaders(t, e, http.MethodGet, progress+"/"+digest, "", headers); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Fatalf("indexed collision returned a reader position: %d %s", rec.Code, rec.Body)
	}
	var aliases int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM koreader_documents WHERE library_id = ? AND document = ?", library.ID, digest).Scan(&aliases); err != nil || aliases != 2 {
		t.Fatalf("expected the catalog-only and progress downloads to have recorded both aliases; count %d, err %v", aliases, err)
	}
}

func TestKOReaderIndexProtectsLegacyDetachedBytesDuringCleanup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	_, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: root},
	})
	library := seedBookAuthzLibrary(t, database, "Legacy fixture")
	bookID := seedBookAuthzBook(t, database, models.Book{Title: "Legacy EPUB", Source: "manual", LibraryID: library.ID})
	contents := privateIntakeEPUB(t)
	detached := seedKOReaderEPUB(t, database, root, library.ID, bookID, contents)
	attached := seedKOReaderEPUB(t, database, root, library.ID, bookID, contents)
	if _, err := database.Writer().ExecContext(t.Context(), "UPDATE storage_assets SET edition_id = NULL WHERE id = ?", detached); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(t.Context(), failKOReaderAliasInsert); err != nil {
		t.Fatal(err)
	}
	provider, err := storage.NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	repo := db.NewUploadSessionRepository(database)
	uploads := services.NewLocalUploadService(repo, provider)
	key := "library-asset-" + detached + ".epub"
	path := filepath.Join(root, key)
	index := func() error {
		media, err := repo.GetUnindexedKOReaderEPUB(t.Context(), detached)
		if err != nil {
			return err
		}
		file, _, err := provider.OpenLibraryAsset(t.Context(), key)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		document, err := services.VerifiedKOReaderDocument(t.Context(), file, media)
		if err != nil {
			return err
		}
		return repo.IndexKOReaderEPUB(t.Context(), detached, media, document)
	}
	if err := index(); err == nil {
		t.Fatal("trigger did not reject the legacy alias write")
	}
	if removed, err := uploads.Cleanup(t.Context()); err != nil || removed != 0 {
		t.Fatalf("cleanup with alias failure returned %d removed, err %v", removed, err)
	}
	if old, err := os.ReadFile(path); err != nil || string(old) != contents {
		t.Fatalf("detached legacy bytes disappeared before indexing: %v", err)
	}
	if _, err := database.Writer().ExecContext(t.Context(), "DROP TRIGGER fail_alias_index"); err != nil {
		t.Fatal(err)
	}
	altered := []byte(contents)
	altered[len(altered)/2] ^= 1
	if err := os.WriteFile(path, altered, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := index(); err == nil {
		t.Fatal("index accepted changed legacy bytes")
	}
	if removed, err := uploads.Cleanup(t.Context()); removed != 0 || err != nil {
		t.Fatalf("cleanup with a changed legacy EPUB removed %d and returned %v", removed, err)
	}
	if retained, err := os.ReadFile(path); err != nil || !bytes.Equal(retained, altered) {
		t.Fatalf("changed legacy bytes did not stay on disk: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := index(); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("index with a missing copy returned %v", err)
	}
	if removed, err := uploads.Cleanup(t.Context()); removed != 0 || err != nil {
		t.Fatalf("cleanup with a missing legacy EPUB removed %d and returned %v", removed, err)
	}
	var pending int
	if err := database.Reader().QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM storage_assets a
		WHERE a.id = ? AND NOT EXISTS (SELECT 1 FROM koreader_documents d WHERE d.asset_id = a.id)
	`, detached).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("changed or missing bytes did not remain unindexed: count %d, error %v", pending, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := index(); err != nil {
		t.Fatalf("indexing verified restored bytes: %v", err)
	}
	if removed, err := uploads.Cleanup(t.Context()); err != nil || removed != 1 {
		t.Fatalf("cleanup after indexing returned %d removed, err %v", removed, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("indexed detached asset is still on disk: %v", err)
	}
	digest := koReaderFixtureDigest(contents)
	var got string
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT document FROM koreader_documents WHERE asset_id = ?", detached).Scan(&got); err != nil || got != digest {
		t.Fatalf("detached asset did not retain a correct alias after cleanup: %q, %v", got, err)
	}
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM koreader_documents WHERE asset_id = ?", attached).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("cleanup indexed a published attachment: count %d, error %v", pending, err)
	}
}

func sharedSampleEPUB(t *testing.T, chapter string) string {
	t.Helper()
	var buf bytes.Buffer
	book := zip.NewWriter(&buf)
	entries := []struct {
		name, contents string
	}{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"book.opf", `<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">fixture</dc:identifier><dc:title>Shared sample</dc:title><dc:language>en</dc:language><meta property="dcterms:modified">2024-01-01T00:00:00Z</meta></metadata><manifest><item id="text" href="chapter.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="text"/></spine></package>`},
		{"chapter.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>Chapter</title></head><body><nav epub:type="toc"><ol><li><a href="#chapter">Chapter</a></li></ol></nav>` +
			strings.Repeat(" ", 2100) + `<p id="chapter">` + chapter + `</p></body></html>`},
	}
	for _, entry := range entries {
		file, err := book.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, entry.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= 2048 || buf.Len() > 4096 {
		t.Fatalf("fixture should differ only between sample ranges: length %d", buf.Len())
	}
	return buf.String()
}
