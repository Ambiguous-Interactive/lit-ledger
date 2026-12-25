package services

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

// countingAssetStore counts the published-EPUB opens a cover read pays, so a
// contract can prove the conditional fast path reads no storage.
type countingAssetStore struct {
	stubAssetStore
	opens atomic.Int64
}

func (s *countingAssetStore) OpenLibraryAsset(ctx context.Context, key string) (*os.File, int64, error) {
	s.opens.Add(1)
	return s.stubAssetStore.OpenLibraryAsset(ctx, key)
}

func (s *countingAssetStore) reset() int64 { return s.opens.Swap(0) }

// coverDigestEPUB builds a published-EPUB fixture whose manifest names a PNG
// cover-image, the shape the cover endpoint rasterizes.
func coverDigestEPUB(t *testing.T) []byte {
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
	var epub bytes.Buffer
	writer := zip.NewWriter(&epub)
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
	return epub.Bytes()
}

// The served-cover digest must describe the exact bytes a cover read
// produces, and the conditional fast path must answer from it without any
// storage read: on object-storage deployments every avoided EPUB open is a
// billed operation, and a digest that drifted from the served bytes would
// answer 304 for a representation the server can no longer produce.
func TestOPDSCoverDigestServesWithoutStorageRead(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := newTestIdentityDB(t)
	user := &models.User{DisplayName: "Cover Digest Reader", Status: models.UserStatusActive}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	library := &models.Library{Name: "Cover digest fixture"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatal(err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID, UserID: user.ID, Role: models.InvitationRoleContributor,
	}); err != nil {
		t.Fatal(err)
	}
	credential := models.OPDSCredential{ID: uuid.NewString(), Label: "Digest device", LibraryID: library.ID, CreatedAt: models.Now()}
	hash, err := models.HashOPDSCredential("fixture-only-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.NewOPDSRepository(database).Issue(ctx, credential, user.ID, 0, hash, ""); err != nil {
		t.Fatal(err)
	}
	access := db.OPDSAccess{CredentialID: credential.ID, UserID: user.ID, LibraryID: library.ID}

	scratch, err := storage.NewLocalProvider(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scratch.Close() })
	assets := &countingAssetStore{stubAssetStore: stubAssetStore{objects: map[string][]byte{}, tmpDir: t.TempDir()}}
	covers := newStubCoverStore(t)
	uploads := NewUploadService(db.NewUploadSessionRepository(database), UploadStores{
		Staging: scratch, Assets: assets, Covers: covers, AssetProvider: storage.KindS3,
	})

	principal := &AuthPrincipal{
		User: UserView{ID: user.ID}, LibraryRoles: map[int64]string{library.ID: models.InvitationRoleContributor},
	}
	publish := func(t *testing.T, epub []byte) string {
		t.Helper()
		id := uuid.New()
		if _, err := uploads.Reserve(ctx, principal, library.ID, id, UploadReservation{
			FileName: "cover-digest-fixture.epub", SizeBytes: int64(len(epub)), SHA256: sha256Hex(epub),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := uploads.Stage(ctx, principal, library.ID, id, int64(len(epub)), bytes.NewReader(epub)); err != nil {
			t.Fatal(err)
		}
		repo := db.NewUploadSessionRepository(database)
		owner := db.UploadOwner{LibraryID: library.ID, UserID: user.ID}
		session, err := repo.Get(ctx, owner, id.String())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, session.StorageKey, models.UploadEPUBMetadata{Title: "Cover Digest Fixture", Creator: "Fixture Author"}, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, session.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, session.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{
			Title: "Cover Digest Fixture", Source: "manual", LibraryID: library.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		editionID, err := db.NewEditionsRepository(database).Create(ctx, &models.Edition{
			BookID: bookID, Format: "epub", SourceID: id.String(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.SaveEditionReview(ctx, owner, id.String(), models.UploadEditionReview{BookID: bookID, EditionID: &editionID}); err != nil {
			t.Fatal(err)
		}
		asset, err := uploads.PublishEPUB(ctx, principal, library.ID, id, nil)
		if err != nil {
			t.Fatalf("PublishEPUB through the stub provider: %v", err)
		}
		return asset.ID
	}
	digestOf := func(t *testing.T, assetID string) string {
		t.Helper()
		var digest *string
		if err := database.Reader().QueryRowContext(ctx,
			`SELECT epub_cover_sha256 FROM storage_assets WHERE id = ?`, assetID).Scan(&digest); err != nil {
			t.Fatal(err)
		}
		if digest == nil {
			return ""
		}
		return *digest
	}

	assetID := publish(t, coverDigestEPUB(t))
	served := digestOf(t, assetID)
	if served == "" {
		t.Fatal("publication recorded no served-cover digest")
	}
	body, err := uploads.ReadOPDSEPUBCover(ctx, access, uuid.MustParse(assetID))
	if err != nil {
		t.Fatalf("full cover read: %v", err)
	}
	if got := sha256Hex(body); got != served {
		t.Fatalf("publication digest %s != served bytes digest %s", served, got)
	}

	t.Run("conditional revalidation reads no storage", func(t *testing.T) {
		assets.reset()
		digest, eligible, err := uploads.OPDSCoverETag(ctx, access, uuid.MustParse(assetID))
		if err != nil || !eligible || digest != served {
			t.Fatalf("OPDSCoverETag = %q, %t, %v", digest, eligible, err)
		}
		if got := assets.opens.Load(); got != 0 {
			t.Fatalf("conditional revalidation opened the EPUB %d times, want zero storage reads", got)
		}
	})
	t.Run("denies a copy outside the credential's library", func(t *testing.T) {
		otherLibrary := &models.Library{Name: "Cover digest other"}
		if _, err := db.NewLibraryRepository(database).Create(ctx, otherLibrary); err != nil {
			t.Fatal(err)
		}
		foreign := db.OPDSAccess{CredentialID: credential.ID, UserID: user.ID, LibraryID: otherLibrary.ID}
		if digest, eligible, err := uploads.OPDSCoverETag(ctx, foreign, uuid.MustParse(assetID)); err != nil || eligible || digest != "" {
			t.Fatalf("foreign-scope digest = %q, %t, %v, want nothing", digest, eligible, err)
		}
	})
	t.Run("backfills legacy rows from the first full read", func(t *testing.T) {
		if _, err := database.Writer().ExecContext(ctx,
			`UPDATE storage_assets SET epub_cover_sha256 = NULL WHERE id = ?`, assetID); err != nil {
			t.Fatal(err)
		}
		if _, eligible, err := uploads.OPDSCoverETag(ctx, access, uuid.MustParse(assetID)); err != nil || eligible {
			t.Fatalf("cleared digest answered eligible=%t, %v, want a full-read fallback", eligible, err)
		}
		assets.reset()
		body, err := uploads.ReadOPDSEPUBCover(ctx, access, uuid.MustParse(assetID))
		if err != nil {
			t.Fatalf("full cover read after clearing: %v", err)
		}
		if got := assets.opens.Load(); got == 0 {
			t.Fatal("the full read never opened the EPUB")
		}
		if got := digestOf(t, assetID); got != sha256Hex(body) {
			t.Fatalf("backfilled digest %q != served bytes digest %q", got, sha256Hex(body))
		}
		assets.reset()
		if _, eligible, err := uploads.OPDSCoverETag(ctx, access, uuid.MustParse(assetID)); err != nil || !eligible {
			t.Fatalf("backfilled digest not eligible: %v", err)
		}
		if got := assets.opens.Load(); got != 0 {
			t.Fatalf("backfilled revalidation opened the EPUB %d times, want zero", got)
		}
	})
	t.Run("serves the digest-verified generated cover without an EPUB open", func(t *testing.T) {
		coverless := publish(t, minimalIntakeEPUB(t))
		if err := uploads.indexPendingEPUBCovers(ctx); err != nil {
			t.Fatalf("the cover workers over the coverless copy: %v", err)
		}
		generated := ""
		if err := database.Reader().QueryRowContext(ctx,
			`SELECT sha256 FROM epub_generated_covers WHERE asset_id = ?`, coverless).Scan(&generated); err != nil || generated == "" {
			t.Fatalf("the generated cover committed no digest: %q, %v", generated, err)
		}
		assets.reset()
		digest, eligible, err := uploads.OPDSCoverETag(ctx, access, uuid.MustParse(coverless))
		if err != nil || !eligible || digest != generated {
			t.Fatalf("generated OPDSCoverETag = %q, %t, %v", digest, eligible, err)
		}
		if got := assets.opens.Load(); got != 0 {
			t.Fatalf("generated revalidation opened the EPUB %d times, want zero", got)
		}
	})
	t.Run("refuses an unknown copy without storage reads", func(t *testing.T) {
		assets.reset()
		if _, eligible, err := uploads.OPDSCoverETag(ctx, access, uuid.New()); err != nil || eligible {
			t.Fatalf("unknown copy = eligible=%t, %v, want not-found", eligible, err)
		}
		if got := assets.opens.Load(); got != 0 {
			t.Fatalf("unknown-copy check opened the EPUB %d times, want zero", got)
		}
	})
}
