package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

// stubAssetStore is an in-memory LibraryAssetStore standing in for a remote
// provider: it proves the publication path wires roles the router wires
// separately (local scratch staging, non-local durable assets) without a
// bucket.
type stubAssetStore struct {
	objects map[string][]byte
	tmpDir  string
}

func newStubAssetStore(t *testing.T) *stubAssetStore {
	t.Helper()
	return &stubAssetStore{objects: map[string][]byte{}, tmpDir: t.TempDir()}
}

func (s *stubAssetStore) Put(_ context.Context, key string, r io.Reader, _ storage.PutOptions) (storage.ObjectInfo, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	s.objects[key] = body
	return storage.ObjectInfo{Key: key, Size: int64(len(body))}, nil
}

func (s *stubAssetStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	body, ok := s.objects[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", storage.ErrNotFound, key)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func (s *stubAssetStore) ReadRange(_ context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	body, ok := s.objects[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", storage.ErrNotFound, key)
	}
	if offset < 0 || offset > int64(len(body)) {
		return nil, fmt.Errorf("%w: %s", storage.ErrInvalidRange, key)
	}
	window := body[offset:]
	if length >= 0 && length < int64(len(window)) {
		window = window[:length]
	}
	return io.NopCloser(bytes.NewReader(window)), nil
}

func (s *stubAssetStore) Stat(_ context.Context, key string) (storage.ObjectInfo, error) {
	body, ok := s.objects[key]
	if !ok {
		return storage.ObjectInfo{}, fmt.Errorf("%w: %s", storage.ErrNotFound, key)
	}
	return storage.ObjectInfo{Key: key, Size: int64(len(body))}, nil
}

func (s *stubAssetStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

func (s *stubAssetStore) PutUnpublishedLibraryAsset(ctx context.Context, key string, r io.Reader) error {
	_, err := s.Put(ctx, key, r, storage.PutOptions{})
	return err
}

// OpenLibraryAsset mirrors the remote-provider shape: the bytes come back
// through a seekable task-local file, not through the store's memory.
func (s *stubAssetStore) OpenLibraryAsset(_ context.Context, key string) (*os.File, int64, error) {
	body, ok := s.objects[key]
	if !ok {
		return nil, 0, fmt.Errorf("%w: %s", storage.ErrNotFound, key)
	}
	file, err := os.CreateTemp(s.tmpDir, "stub-asset-*")
	if err != nil {
		return nil, 0, err
	}
	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	return file, int64(len(body)), nil
}

func (s *stubAssetStore) RemoveLibraryAsset(_ context.Context, key string) error {
	return s.Delete(context.Background(), key)
}

// minimalIntakeEPUB builds a valid enough EPUB for the publication path: the
// cover check reads the package and records no supported cover without error.
func minimalIntakeEPUB(t *testing.T) []byte {
	t.Helper()
	var epub bytes.Buffer
	writer := zip.NewWriter(&epub)
	add := func(name, body string) {
		t.Helper()
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("content.opf", `<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">urn:uuid:35c30da6-a377-48f2-815a-f068afe03ac9</dc:identifier><dc:title>Provider Fixture</dc:title><dc:language>en</dc:language><meta property="dcterms:modified">2024-01-01T00:00:00Z</meta></metadata><manifest><item id="content" href="book.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="content"/></spine></package>`)
	add("book.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Provider Fixture</title></head><body><h1>Provider Fixture</h1></body></html>`)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return epub.Bytes()
}

// TestPublishEPUBRecordsTheConfiguredProviderKind pins the 45b wiring end to
// end at the service layer: publication writes the copy through the
// configured (non-local) asset store, and the ledger records that provider
// kind so an operator can audit where the copy lives.
func TestPublishEPUBRecordsTheConfiguredProviderKind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := newTestIdentityDB(t)
	user := &models.User{DisplayName: "Provider Contributor", Status: models.UserStatusActive}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	library := &models.Library{Name: "Provider fixture"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatal(err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID, UserID: user.ID, Role: models.InvitationRoleContributor,
	}); err != nil {
		t.Fatal(err)
	}
	bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{
		Title: "Provider fixture book", Source: "manual", LibraryID: library.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	editionID, err := db.NewEditionsRepository(database).Create(ctx, &models.Edition{
		BookID: bookID, Format: "epub", SourceID: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}

	scratch, err := storage.NewLocalProvider(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scratch.Close() })
	assets := newStubAssetStore(t)
	uploads := NewUploadService(db.NewUploadSessionRepository(database), UploadStores{
		Staging: scratch, Assets: assets, Covers: scratch, AssetProvider: storage.KindS3,
	})
	if !uploads.IntakeReady() {
		t.Fatal("the intake is not ready with separately wired storage roles")
	}

	principal := &AuthPrincipal{
		User: UserView{ID: user.ID}, LibraryRoles: map[int64]string{library.ID: models.InvitationRoleContributor},
	}
	id := uuid.New()
	epub := minimalIntakeEPUB(t)
	sum := sha256Sum(epub)
	if _, err := uploads.Reserve(ctx, principal, library.ID, id, UploadReservation{
		FileName: "provider-fixture.epub", SizeBytes: int64(len(epub)), SHA256: sum,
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
	if err := repo.FinishValidation(ctx, session.StorageKey, models.UploadEPUBMetadata{Title: "Provider Fixture", Creator: "Fixture Author"}, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartScan(ctx, session.StorageKey, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishScan(ctx, session.StorageKey, models.UploadScanClean, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveEditionReview(ctx, owner, id.String(), models.UploadEditionReview{BookID: bookID, EditionID: &editionID}); err != nil {
		t.Fatal(err)
	}

	asset, err := uploads.PublishEPUB(ctx, principal, library.ID, id, nil)
	if err != nil {
		t.Fatalf("PublishEPUB through the stub provider: %v", err)
	}
	stored, ok := assets.objects[asset.StorageKey]
	if !ok {
		t.Fatalf("the published copy never reached the configured provider (key %q)", asset.StorageKey)
	}
	if !bytes.Equal(stored, epub) {
		t.Fatalf("the provider copy differs from the staged bytes: %d vs %d bytes", len(stored), len(epub))
	}

	var provider string
	//#nosec G701 -- dialect-agnostic test statement binds the fixture intake key
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT provider FROM storage_assets WHERE id = ?`, asset.ID).Scan(&provider); err != nil {
		t.Fatal(err)
	}
	if provider != string(storage.KindS3) {
		t.Fatalf("the publication ledger recorded provider %q, want %q", provider, storage.KindS3)
	}

	file, media, err := uploads.OpenPublishedEPUB(ctx, principal, uuid.MustParse(asset.ID))
	if err != nil {
		t.Fatalf("OpenPublishedEPUB through the stub provider: %v", err)
	}
	defer func() { _ = file.Close() }()
	downloaded, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(downloaded, epub) || media.SizeBytes != int64(len(epub)) {
		t.Fatalf("the download over the configured provider is not byte-identical: %d bytes, size %d", len(downloaded), media.SizeBytes)
	}
}

func sha256Sum(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
