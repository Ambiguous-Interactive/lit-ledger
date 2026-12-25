package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
)

// asyncWorkerWait scales the poll window for asynchronously completed work.
// Coverage-mode instrumentation slows the whole-package run far past the
// default, so the deadline widens there; the poll still returns as soon as
// the work lands, so the healthy path gains no wall time.
func asyncWorkerWait() time.Time {
	if testing.CoverMode() != "" {
		return time.Now().Add(90 * time.Second)
	}
	return time.Now().Add(5 * time.Second)
}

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
	const title = "The Paper Observatory"
	book := seedBookAuthzBook(t, database, models.Book{Title: title, Source: "manual", LibraryID: library.ID})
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
		if err := repo.FinishValidation(t.Context(), session.StorageKey, models.UploadEPUBMetadata{Title: title}, "", false); err != nil {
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
	coverlessEPUB := privateIntakeEPUB(t)
	without := upload("ef07cd66-d323-4fdb-bdde-e0f47927da44", coverlessEPUB)
	damagedEPUB := opdsCoverFixture(t, true)
	damaged := upload("ef07cd66-d323-4fdb-bdde-e0f47927da45", damagedEPUB)
	withGIF := upload("ef07cd66-d323-4fdb-bdde-e0f47927da46", opdsGIFCoverFixture(t))
	withWebP := upload("ef07cd66-d323-4fdb-bdde-e0f47927da47", opdsWebPCoverFixture(t))

	if pending, err := db.NewUploadSessionRepository(database).PendingEPUBCoverIDs(t.Context(), ""); err != nil || len(pending) != 0 {
		t.Fatalf("new publications appeared in the legacy cover queue: %v, %v", pending, err)
	}
	cover := "/opds/epubs/" + with + "/cover"
	wantCoverLinks := map[string]string{
		"urn:uuid:" + with:     cover,
		"urn:uuid:" + withGIF:  "/opds/epubs/" + withGIF + "/cover",
		"urn:uuid:" + withWebP: "/opds/epubs/" + withWebP + "/cover",
	}
	collections := db.NewCollectionRepository(database)
	collectionID, err := collections.Create(t.Context(), &models.Collection{LibraryID: library.ID, Name: "Cover examples"})
	if err != nil {
		t.Fatal(err)
	}
	if err := collections.AddBook(t.Context(), collectionID, book, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/opds", "/opds?q=Observatory", fmt.Sprintf("/opds?collection=%d", collectionID)} {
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
		found := make(map[string]string)
		for _, item := range parsed.Entries {
			for _, link := range item.Links {
				if link.Rel != coverRel {
					continue
				}
				if link.Href != wantCoverLinks[item.ID] || link.Type != "image/jpeg" {
					t.Fatalf("wrong cover link in %s: %s %+v", path, item.ID, link)
				}
				found[item.ID] = link.Href
			}
		}
		if len(found) != len(wantCoverLinks) {
			t.Fatalf("OPDS feed %s linked %v, want %v", path, found, wantCoverLinks)
		}
	}
	for _, asset := range []string{withGIF, withWebP} {
		res := doRequestRaw(t, e, http.MethodGet, wantCoverLinks["urn:uuid:"+asset], "", "", read)
		img, err := jpeg.Decode(bytes.NewReader(res.Body.Bytes()))
		if err != nil || res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("raster cover for %s: status %d, decode error %v", asset, res.Code, err)
		}
		if got := img.Bounds().Size(); got != (image.Point{X: 16, Y: 24}) {
			t.Fatalf("raster cover for %s dimensions = %v, want (16,24)", asset, got)
		}
		r, g, b, _ := img.At(0, 0).RGBA()
		if r < 0xe800 || g < 0xe800 || b < 0xe800 {
			t.Fatalf("raster cover for %s should have a white matte: (%d, %d, %d)", asset, r, g, b)
		}
		r, g, b, _ = img.At(8, 12).RGBA()
		if r < 2*g || r < 2*b {
			t.Fatalf("raster cover for %s lost its red artwork: (%d, %d, %d)", asset, r, g, b)
		}
		var legacyPath string
		var legacyChecked int
		if err := database.Reader().QueryRowContext(t.Context(),
			`SELECT epub_cover_path, epub_cover_checked FROM storage_assets WHERE id = ?`, asset).
			Scan(&legacyPath, &legacyChecked); err != nil || legacyPath != "" || legacyChecked != 1 {
			t.Fatalf("legacy reader sees raster cover for %s: path=%q checked=%d error=%v", asset, legacyPath, legacyChecked, err)
		}
	}
	res := doRequestRaw(t, e, http.MethodGet, cover, "", "", read)
	img, err := jpeg.Decode(bytes.NewReader(res.Body.Bytes()))
	if err != nil || res.Code != http.StatusOK || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 24 ||
		res.Header().Get("Content-Type") != "image/jpeg" || res.Header().Get("Cache-Control") != "private, no-cache" ||
		res.Header().Get("X-Content-Type-Options") != "nosniff" || res.Header().Get("ETag") == "" ||
		res.Header().Get("Last-Modified") != "" {
		t.Fatalf("cover response status = %d, error = %v, headers = %v, want an ETag and no Last-Modified", res.Code, err, res.Header())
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
		head.Header().Get("Cache-Control") != "private, no-cache" || head.Header().Get("ETag") != res.Header().Get("ETag") ||
		head.Header().Get("Content-Length") != fmt.Sprint(res.Body.Len()) || head.Header().Get("Content-Length") != res.Header().Get("Content-Length") {
		t.Fatalf("cover HEAD = %d, %s", head.Code, head.Body)
	}
	revalidating := map[string]string{"Authorization": read["Authorization"], "If-None-Match": res.Header().Get("ETag")}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", revalidating); got.Code != http.StatusNotModified ||
		got.Body.Len() != 0 || got.Header().Get("ETag") != res.Header().Get("ETag") {
		t.Fatalf("cover revalidation = %d, headers = %v, want a 304 with the same ETag", got.Code, got.Header())
	}
	withRange := map[string]string{"Authorization": read["Authorization"], "Range": "bytes=1000000-"}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", withRange); got.Code != http.StatusOK ||
		got.Header().Get("Cache-Control") != "private, no-cache" || !bytes.Equal(got.Body.Bytes(), res.Body.Bytes()) {
		t.Fatalf("cover request with Range = %d, headers = %v, expected the full private cover", got.Code, got.Header())
	}
	// A matching If-None-Match validates from the indexed served-cover
	// digest: with the stored EPUB renamed away, the 304 still answers while
	// an unconditional GET proves the bytes are really gone — the storage
	// read and decode the digest saves are the whole difference.
	storedObject := filepath.Join(mediaRoot, "library-asset-"+with+".epub")
	if err := os.Rename(storedObject, storedObject+".away"); err != nil {
		t.Fatal(err)
	}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", revalidating); got.Code != http.StatusNotModified ||
		got.Header().Get("ETag") != res.Header().Get("ETag") || got.Body.Len() != 0 {
		t.Fatalf("digest revalidation without the stored EPUB = %d, headers %v, want a 304 from the indexed digest", got.Code, got.Header())
	}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", read); got.Code != http.StatusNotFound {
		t.Fatalf("unconditional cover with the stored EPUB removed = %d, want 404", got.Code)
	}
	if err := os.Rename(storedObject+".away", storedObject); err != nil {
		t.Fatal(err)
	}
	// A row an older binary wrote without a digest backfills from its first
	// full read, and the backfilled digest equals the served body's ETag.
	if _, err := database.Writer().ExecContext(t.Context(),
		`UPDATE storage_assets SET epub_cover_sha256 = NULL WHERE id = ?`, with); err != nil {
		t.Fatal(err)
	}
	refetched := doRequestRaw(t, e, http.MethodGet, cover, "", "", read)
	if refetched.Code != http.StatusOK || !bytes.Equal(refetched.Body.Bytes(), res.Body.Bytes()) ||
		refetched.Header().Get("ETag") != res.Header().Get("ETag") {
		t.Fatalf("cover refetch after clearing the digest = %d, want byte-identical bytes and the same ETag", refetched.Code)
	}
	var backfilled *string
	if err := database.Reader().QueryRowContext(t.Context(),
		`SELECT epub_cover_sha256 FROM storage_assets WHERE id = ?`, with).Scan(&backfilled); err != nil ||
		backfilled == nil || *backfilled != strings.Trim(res.Header().Get("ETag"), `"`) {
		t.Fatalf("backfilled digest = %v, error = %v, want the served digest %q", backfilled, err, strings.Trim(res.Header().Get("ETag"), `"`))
	}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", revalidating); got.Code != http.StatusNotModified {
		t.Fatalf("revalidation after the backfill = %d, want the digest fast path", got.Code)
	}
	stale := map[string]string{"Authorization": read["Authorization"], "If-None-Match": `"0000000000000000000000000000000000000000000000000000000000000000"`}
	if got := doRequestRaw(t, e, http.MethodGet, cover, "", "", stale); got.Code != http.StatusOK ||
		!bytes.Equal(got.Body.Bytes(), res.Body.Bytes()) {
		t.Fatalf("cover revalidation with a stale ETag = %d, want the byte-identical JPEG", got.Code)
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
	generatedStore, err := storage.NewLocalProvider(mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = generatedStore.Close() })
	worker := services.NewIdentityCleanupService(db.NewOIDCAuthStateRepository(database), db.NewSessionRepository(database),
		db.NewInvitationRepository(database), services.IdentityCleanupConfig{Interval: 100 * time.Millisecond}).
		WithUploadStaging(services.NewLocalUploadService(db.NewUploadSessionRepository(database), generatedStore))
	if err := worker.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := worker.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	for asset, original := range map[string]string{without: coverlessEPUB, damaged: damagedEPUB} {
		url := "/opds/epubs/" + asset + "/cover"
		waitForCover := func() []byte {
			t.Helper()
			for deadline := asyncWorkerWait(); ; {
				generated := doRequestRaw(t, e, http.MethodGet, url, "", "", read)
				if generated.Code != http.StatusNotFound || time.Now().After(deadline) {
					if _, err := jpeg.Decode(bytes.NewReader(generated.Body.Bytes())); generated.Code != http.StatusOK || err != nil {
						t.Fatalf("generated EPUB cover for %s = %d, JPEG error %v", asset, generated.Code, err)
					}
					return generated.Body.Bytes()
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
		art := waitForCover()
		if got := doRequestRaw(t, e, http.MethodGet, url, "", "", unrelated); got.Code != http.StatusNotFound {
			t.Fatalf("unrelated reader received generated cover status %d", got.Code)
		}
		if got := doRequestRaw(t, e, http.MethodGet, "/opds/epubs/"+asset, "", "", read); got.Code != http.StatusOK || got.Body.String() != original {
			t.Fatalf("EPUB changed after generating its cover, status = %d", got.Code)
		}
		if asset == without {
			if err := generatedStore.WriteGeneratedEPUBCover(t.Context(), uuid.MustParse(asset), bytes.NewReader(art[:len(art)/2])); err != nil {
				t.Fatal(err)
			}
		} else if err := generatedStore.RemoveGeneratedEPUBCover(t.Context(), uuid.MustParse(asset)); err != nil {
			t.Fatal(err)
		}
		if bad := doRequestRaw(t, e, http.MethodGet, url, "", "", read); bad.Code != http.StatusNotFound {
			t.Fatalf("missing or corrupted generated cover returned %d", bad.Code)
		}
		if restored := waitForCover(); !bytes.Equal(art, restored) {
			t.Fatal("regenerated cover differs from the original art")
		}
	}
	if feed := doRequestRaw(t, e, http.MethodGet, "/opds", "", "", read); !strings.Contains(feed.Body.String(), "/opds/epubs/"+without+"/cover") {
		t.Fatalf("OPDS feed omitted the generated cover: %s", feed.Body)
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
	uploads := services.NewLocalUploadService(db.NewUploadSessionRepository(database), store)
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
	if detached := doRequestWithHeaders(t, e, http.MethodDelete, "/api/book-epub-assets?assetId="+without, "", bearer(uploader.Token)); detached.Code != http.StatusNoContent {
		t.Fatalf("detach copy with generated art = %d: %s", detached.Code, detached.Body)
	}
	if hidden := doRequestRaw(t, e, http.MethodGet, "/opds/epubs/"+without+"/cover", "", "", adminRead); hidden.Code != http.StatusNotFound {
		t.Fatalf("detached copy returned generated cover status %d", hidden.Code)
	}
	for deadline := asyncWorkerWait(); ; {
		file, _, err := generatedStore.OpenGeneratedEPUBCover(t.Context(), uuid.MustParse(without))
		if errors.Is(err, storage.ErrNotFound) {
			break
		}
		if file != nil {
			_ = file.Close()
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("waiting for generated cover cleanup: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func opdsCoverFixture(t *testing.T, damaged bool) string {
	t.Helper()
	return opdsCoverFixtureWithComment(t, damaged, "")
}

func opdsCoverFixtureWithComment(t *testing.T, damaged bool, comment string) string {
	t.Helper()
	var art bytes.Buffer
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
	return opdsEPUBWithCover(t, "png", art.Bytes(), comment)
}

func opdsGIFCoverFixture(t *testing.T) string {
	t.Helper()
	palette := color.Palette{color.Transparent, color.RGBA{R: 180, A: 255}, color.RGBA{G: 180, A: 255}}
	frame := func(index uint8) *image.Paletted {
		img := image.NewPaletted(image.Rect(4, 7, 12, 17), palette)
		for y := 7; y < 17; y++ {
			for x := 4; x < 12; x++ {
				img.SetColorIndex(x, y, index)
			}
		}
		return img
	}
	var art bytes.Buffer
	if err := gif.EncodeAll(&art, &gif.GIF{
		Image:  []*image.Paletted{frame(1), frame(2)},
		Delay:  []int{1, 1},
		Config: image.Config{ColorModel: palette, Width: 16, Height: 24},
	}); err != nil {
		t.Fatal(err)
	}
	return opdsEPUBWithCover(t, "gif", art.Bytes(), "")
}

func opdsWebPCoverFixture(t *testing.T) string {
	t.Helper()
	// Lossless 16×24 WebP with a red center on a transparent background.
	const raster = "UklGRiwAAABXRUJQVlA4TCAAAAAvD8AFEA8wKEM7KPMf8CDItpnB/C1vsSNE9H8CiPNBBA=="
	art, err := base64.StdEncoding.DecodeString(raster)
	if err != nil {
		t.Fatal(err)
	}
	return opdsEPUBWithCover(t, "webp", art, "")
}

func opdsEPUBWithCover(t *testing.T, format string, art []byte, comment string) string {
	t.Helper()
	var epub bytes.Buffer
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
	add("OEBPS/content.opf", zip.Deflate, fmt.Sprintf(`<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>EPUB with a cover</dc:title></metadata><manifest><item id="cover" href="../Images/Front%%20Cover.%s" media-type="image/%s" properties="cover-image"/></manifest></package>`, format, format))
	add("Images/Front Cover."+format, zip.Deflate, string(art))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return epub.String()
}
