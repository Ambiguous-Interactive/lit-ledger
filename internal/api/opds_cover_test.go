package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
	"github.com/wallstop/lit-ledger/internal/storage"
)

func TestOPDSCoverFollowsPublishedCopyAccess(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mediaRoot := filepath.Join(dir, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "catalog.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: mediaRoot},
	})
	library := seedBookAuthzLibrary(t, database, "Books with covers")
	other := seedBookAuthzLibrary(t, database, "Other covers")
	uploader := seedBookAuthzPrincipal(t, database, "opds-cover-uploader@example.test")
	reader := seedBookAuthzPrincipal(t, database, "opds-cover-reader@example.test")
	outsider := seedBookAuthzPrincipal(t, database, "opds-cover-outsider@example.test")
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, other.ID, outsider.UserID, models.InvitationRoleReader)
	book := seedBookAuthzBook(t, database, models.Book{Title: "EPUB with a cover", Source: "manual", LibraryID: library.ID})
	const credentials = "/api/opds-credentials"
	const coverRel = "http://opds-spec.org/image"
	type credential struct{ ID, Username, Token string }
	issue := func(libraryID int64, actor string) (credential, map[string]string) {
		t.Helper()
		res := doRequestWithHeaders(t, e, http.MethodPost, credentials, fmt.Sprintf(`{"libraryId":%d,"label":"Cover reader"}`, libraryID), bearer(actor))
		if res.Code != http.StatusCreated {
			t.Fatalf("issue OPDS credential = %d: %s", res.Code, res.Body)
		}
		var issued api.ItemResponse[credential]
		parseJSON(t, res.Body, &issued)
		value := issued.Data
		return value, map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(value.Username+":"+value.Token))}
	}
	device, read := issue(library.ID, reader.Token)
	_, unrelated := issue(other.ID, outsider.Token)
	upload := func(uploadID, contents string) string {
		t.Helper()
		scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, uploadID)
		send := func(method, endpoint, payload string, headers map[string]string) *bytes.Buffer {
			t.Helper()
			response := doRequestWithHeaders(t, e, method, endpoint+scope, payload, headers)
			if response.Code != http.StatusOK {
				t.Fatalf("%s %s = %d: %s", method, endpoint, response.Code, response.Body)
			}
			return response.Body
		}
		send(http.MethodPut, "/api/upload-sessions", fmt.Sprintf(`{"fileName":"Fixture.epub","sizeBytes":%d,"sha256":"%x"}`, len(contents), sha256.Sum256([]byte(contents))), bearer(uploader.Token))
		binary := bearer(uploader.Token)
		binary["Content-Type"] = "application/octet-stream"
		send(http.MethodPut, "/api/upload-session-content", contents, binary)
		repo := db.NewUploadSessionRepository(database)
		session, err := repo.Get(t.Context(), db.UploadOwner{LibraryID: library.ID, UserID: uploader.UserID}, uploadID)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(t.Context(), session.StorageKey, models.UploadEPUBMetadata{Title: "EPUB with a cover"}, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(t.Context(), session.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(t.Context(), session.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		choice := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, book)
		send(http.MethodPut, "/api/upload-session-review", choice, bearer(uploader.Token))
		var asset api.ItemResponse[models.LibraryEPUBAsset]
		parseJSON(t, send(http.MethodPost, "/api/upload-session-publication", choice, bearer(uploader.Token)), &asset)
		return asset.Data.ID
	}
	with := upload("ef07cd66-d323-4fdb-bdde-e0f47927da43", opdsCoverFixture(t, false))
	without := upload("ef07cd66-d323-4fdb-bdde-e0f47927da44", privateIntakeEPUB(t))
	damagedEPUB := opdsCoverFixture(t, true)
	damaged := upload("ef07cd66-d323-4fdb-bdde-e0f47927da45", damagedEPUB)

	if pending, err := db.NewUploadSessionRepository(database).PendingEPUBCoverIDs(t.Context(), ""); err != nil || len(pending) != 0 {
		t.Fatalf("new publications appeared in the legacy cover queue: %v, %v", pending, err)
	}
	cover := "/opds/epubs/" + with + "/cover"
	collections := db.NewCollectionRepository(database)
	collectionID, err := collections.Create(t.Context(), &models.Collection{LibraryID: library.ID, Name: "Cover examples"})
	if err != nil {
		t.Fatal(err)
	}
	if err := collections.AddBook(t.Context(), collectionID, book, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/opds", "/opds?q=EPUB", fmt.Sprintf("/opds?collection=%d", collectionID)} {
		feedResponse := doRequestRaw(t, e, http.MethodGet, path, "", "", read)
		var parsed struct {
			Entries []struct {
				ID    string `xml:"id"`
				Links []struct {
					Rel  string `xml:"rel,attr"`
					Href string `xml:"href,attr"`
					Type string `xml:"type,attr"`
				} `xml:"link"`
			} `xml:"entry"`
		}
		if err := xml.Unmarshal(feedResponse.Body.Bytes(), &parsed); err != nil || feedResponse.Code != http.StatusOK {
			t.Fatalf("OPDS feed %s = %d: %v", path, feedResponse.Code, err)
		}
		found := false
		for _, item := range parsed.Entries {
			for _, link := range item.Links {
				if link.Rel != coverRel {
					continue
				}
				if item.ID != "urn:uuid:"+with || link.Href != cover || link.Type != "image/jpeg" {
					t.Fatalf("wrong cover link in %s: %s %+v", path, item.ID, link)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("OPDS feed %s omitted the cover for its published EPUB", path)
		}
	}
	res := doRequestRaw(t, e, http.MethodGet, cover, "", "", read)
	img, err := jpeg.Decode(bytes.NewReader(res.Body.Bytes()))
	if err != nil || res.Code != http.StatusOK || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 24 ||
		res.Header().Get("Content-Type") != "image/jpeg" || res.Header().Get("Cache-Control") != "private, no-store" ||
		res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("cover response status = %d, error = %v, headers = %v", res.Code, err, res.Header())
	}
	r, g, b, _ := img.At(0, 0).RGBA()
	if r < 0xe800 || g < 0xe800 || b < 0xe800 {
		t.Fatalf("transparent corner should have a white background, got (%d, %d, %d)", r, g, b)
	}
	r, g, b, _ = img.At(8, 12).RGBA()
	if r < 2*g || r < 2*b {
		t.Fatalf("cover lost its red center, got (%d, %d, %d)", r, g, b)
	}
	head := doRequestRaw(t, e, http.MethodHead, cover, "", "", read)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Type") != "image/jpeg" ||
		head.Header().Get("Cache-Control") != "private, no-store" ||
		head.Header().Get("Content-Length") != fmt.Sprint(res.Body.Len()) || head.Header().Get("Content-Length") != res.Header().Get("Content-Length") {
		t.Fatalf("cover HEAD = %d, %s", head.Code, head.Body)
	}
	withRange := map[string]string{"Authorization": read["Authorization"], "Range": "bytes=1000000-"}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", withRange); got.Code != http.StatusOK ||
		got.Header().Get("Cache-Control") != "private, no-store" || !bytes.Equal(got.Body.Bytes(), res.Body.Bytes()) {
		t.Fatalf("cover request with Range = %d, headers = %v, expected the full private cover", got.Code, got.Header())
	}
	for _, q := range []struct {
		path    string
		headers map[string]string
		want    int
	}{
		{cover, unrelated, http.StatusNotFound},
		{cover, nil, http.StatusUnauthorized},
		{"/opds/epubs/" + without + "/cover", read, http.StatusNotFound},
		{"/opds/epubs/" + damaged + "/cover", read, http.StatusNotFound},
	} {
		if got := doRequestRaw(t, e, http.MethodGet, q.path, "", "", q.headers); got.Code != q.want {
			t.Fatalf("GET %s = %d, want %d", q.path, got.Code, q.want)
		}
	}
	if got := doRequestRaw(t, e, http.MethodGet, "/opds/epubs/"+damaged, "", "", read); got.Code != http.StatusOK || got.Body.String() != damagedEPUB {
		t.Fatalf("EPUB with a damaged cover could not be acquired unchanged, status = %d", got.Code)
	}
	_, remaining := issue(library.ID, reader.Token)
	hash, err := models.HashOPDSCredential(device.Token)
	if err != nil {
		t.Fatal(err)
	}
	access, err := db.NewOPDSRepository(database).Authenticate(t.Context(), hash)
	if err != nil {
		t.Fatal(err)
	}
	if res := doRequestWithHeaders(t, e, http.MethodDelete, credentials+"?credentialId="+device.ID, "", bearer(reader.Token)); res.Code != http.StatusNoContent {
		t.Fatalf("revoke OPDS credential = %d: %s", res.Code, res.Body)
	}
	// Retain the scope a request could have obtained just before revocation.
	store, err := storage.NewLocalProvider(mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("closing OPDS test storage: %v", err)
		}
	})
	uploads := services.NewUploadService(db.NewUploadSessionRepository(database), store)
	assetID := uuid.MustParse(with)
	file, _, err := uploads.OpenOPDSEPUB(t.Context(), access, assetID)
	if file != nil {
		_ = file.Close()
	}
	if file != nil || !errors.Is(err, db.ErrNotFound) {
		t.Errorf("stale OPDS access opened the EPUB or returned an unexpected error: %v", err)
	}
	if data, err := uploads.ReadOPDSEPUBCover(t.Context(), access, assetID); len(data) != 0 || !errors.Is(err, db.ErrNotFound) {
		t.Errorf("stale OPDS access returned %d cover bytes and error %v", len(data), err)
	}
	if denied := doRequestRaw(t, e, http.MethodGet, cover, "", "", read); denied.Code != http.StatusUnauthorized {
		t.Fatalf("revoked credential got cover status %d", denied.Code)
	}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", remaining); got.Code != http.StatusOK {
		t.Fatalf("active credential got cover status %d after a different credential was revoked", got.Code)
	}
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleLibraryAdmin)
	revokeBody := fmt.Sprintf(`{"libraryId":%d,"userId":%d,"role":"revoked"}`, library.ID, reader.UserID)
	if membership := doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", revokeBody, bearer(uploader.Token)); membership.Code != http.StatusOK {
		t.Fatalf("revoke reader membership = %d: %s", membership.Code, membership.Body)
	}
	if denied := doRequestRaw(t, e, http.MethodGet, cover, "", "", remaining); denied.Code != http.StatusUnauthorized {
		t.Fatalf("credential after membership revocation got cover status %d", denied.Code)
	}
	_, adminRead := issue(library.ID, uploader.Token)
	if detached := doRequestWithHeaders(t, e, http.MethodDelete, "/api/book-epub-assets?assetId="+with, "", bearer(uploader.Token)); detached.Code != http.StatusNoContent {
		t.Fatalf("detach covered copy = %d: %s", detached.Code, detached.Body)
	}
	if hidden := doRequestRaw(t, e, http.MethodGet, cover, "", "", adminRead); hidden.Code != http.StatusNotFound {
		t.Fatalf("detached copy returned cover status %d", hidden.Code)
	}
}

func opdsCoverFixture(t *testing.T, damaged bool) string {
	t.Helper()
	return opdsCoverFixtureWithComment(t, damaged, "")
}

func opdsCoverFixtureWithComment(t *testing.T, damaged bool, comment string) string {
	t.Helper()
	var epub, art bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 24))
	for y := 7; y < 17; y++ {
		for x := 4; x < 12; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 180, G: uint8(x * 6), B: uint8(y * 4), A: 255})
		}
	}
	if err := png.Encode(&art, img); err != nil {
		t.Fatal(err)
	}
	if damaged {
		art.Truncate(art.Len() - 16)
	}
	writer := zip.NewWriter(&epub)
	if err := writer.SetComment(comment); err != nil {
		t.Fatal(err)
	}
	add := func(name string, method uint16, body string) {
		t.Helper()
		member, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(member, body); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", zip.Store, "application/epub+zip")
	add("META-INF/container.xml", zip.Deflate, `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("OEBPS/content.opf", zip.Deflate, `<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>EPUB with a cover</dc:title></metadata><manifest><item id="cover" href="../Images/Front%20Cover.png" media-type="image/png" properties="cover-image"/></manifest></package>`)
	add("Images/Front Cover.png", zip.Deflate, art.String())
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return epub.String()
}
