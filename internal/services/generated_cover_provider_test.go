package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

const stubGeneratedCoverKeyPrefix = "library-cover-"

func stubGeneratedCoverKey(id uuid.UUID) string {
	return stubGeneratedCoverKeyPrefix + id.String() + ".jpg"
}

// stubCoverStore is an in-memory GeneratedCoverStore standing in for a
// remote provider. It reuses the asset stub's object map so a test can
// observe every derived cover the intake writes, and it never touches the
// host's durable paths.
type stubCoverStore struct {
	stubAssetStore
}

func newStubCoverStore(t *testing.T) *stubCoverStore {
	t.Helper()
	return &stubCoverStore{stubAssetStore: stubAssetStore{objects: map[string][]byte{}, tmpDir: t.TempDir()}}
}

func (s *stubCoverStore) TryLockGeneratedEPUBCover(context.Context, uuid.UUID) (func() error, error) {
	return func() error { return nil }, nil
}

func (s *stubCoverStore) WriteGeneratedEPUBCover(ctx context.Context, id uuid.UUID, r io.Reader) error {
	_, err := s.Put(ctx, stubGeneratedCoverKey(id), r, storage.PutOptions{})
	return err
}

// OpenGeneratedEPUBCover mirrors the remote-provider shape: the JPEG comes
// back through a seekable task-local file, not through the store's memory.
func (s *stubCoverStore) OpenGeneratedEPUBCover(_ context.Context, id uuid.UUID) (*os.File, int64, error) {
	return s.openStubObject(stubGeneratedCoverKey(id))
}

func (s *stubCoverStore) RemoveGeneratedEPUBCover(_ context.Context, id uuid.UUID) error {
	return s.Delete(context.Background(), stubGeneratedCoverKey(id))
}

// openStubObject is the shared seekable-file shape both stub stores expose.
func (s *stubAssetStore) openStubObject(key string) (*os.File, int64, error) {
	body, ok := s.objects[key]
	if !ok {
		return nil, 0, fmt.Errorf("%w: %s", storage.ErrNotFound, key)
	}
	file, err := os.CreateTemp(s.tmpDir, "stub-object-*")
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

// TestGeneratedCoversFollowTheConfiguredProvider pins the 45c wiring at the
// service layer: on a deployment whose durable roles are not local, cover
// generation writes the derived JPEG through the configured cover store,
// reader reads come back through the same seam, and orphan cleanup removes
// the object — never the host's local paths.
func TestGeneratedCoversFollowTheConfiguredProvider(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := newTestIdentityDB(t)
	user := &models.User{DisplayName: "Cover Provider Contributor", Status: models.UserStatusActive}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	library := &models.Library{Name: "Cover provider fixture"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatal(err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID, UserID: user.ID, Role: models.InvitationRoleContributor,
	}); err != nil {
		t.Fatal(err)
	}
	bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{
		Title: "Cover provider book", Source: "manual", LibraryID: library.ID,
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
	localRoot := scratch.Root()
	assets := newStubAssetStore(t)
	covers := newStubCoverStore(t)
	uploads := NewUploadService(db.NewUploadSessionRepository(database), UploadStores{
		Staging: scratch, Assets: assets, Covers: covers, AssetProvider: storage.KindS3,
	})
	if !uploads.IntakeReady() {
		t.Fatal("the intake is not ready with a non-local cover store")
	}

	principal := &AuthPrincipal{
		User: UserView{ID: user.ID}, LibraryRoles: map[int64]string{library.ID: models.InvitationRoleContributor},
	}
	id := uuid.New()
	epub := minimalIntakeEPUB(t)
	sum := sha256Sum(epub)
	if _, err := uploads.Reserve(ctx, principal, library.ID, id, UploadReservation{
		FileName: "cover-provider-fixture.epub", SizeBytes: int64(len(epub)), SHA256: sum,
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
	if err := repo.FinishValidation(ctx, session.StorageKey, models.UploadEPUBMetadata{Title: "Cover Provider Fixture", Creator: "Fixture Author"}, "", false); err != nil {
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
	assetID := uuid.MustParse(asset.ID)

	// The minimal fixture carries no usable embedded art, so the generated
	// queue owns this copy: the cover worker must draw and commit the JPEG
	// through the configured cover store.
	if err := uploads.indexPendingEPUBCovers(ctx); err != nil {
		t.Fatalf("the cover workers over the stub provider: %v", err)
	}
	coverKey := stubGeneratedCoverKey(assetID)
	derived, ok := covers.objects[coverKey]
	if !ok {
		t.Fatalf("the generated cover never reached the configured provider (key %q)", coverKey)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(derived))
	if err != nil || decoded == nil {
		t.Fatalf("the stored cover is not a decodable JPEG: %v", err)
	}
	digest := sha256.Sum256(derived)
	var recorded string
	//#nosec G701 -- dialect-agnostic test statement binds the fixture asset ID
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT sha256 FROM epub_generated_covers WHERE asset_id = ?`, asset.ID).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != hex.EncodeToString(digest[:]) {
		t.Fatalf("the cover ledger recorded %q, want the derived digest %x", recorded, digest)
	}

	// A reader's cover read comes back through the same seam.
	body, err := uploads.readGeneratedEPUBCover(ctx, assetID, recorded)
	if err != nil {
		t.Fatalf("readGeneratedEPUBCover through the stub provider: %v", err)
	}
	if !bytes.Equal(body, derived) {
		t.Fatalf("the reader's cover differs from the stored art: %d vs %d bytes", len(body), len(derived))
	}

	// Nothing was written to the host's local paths: the derived cover keys
	// are flat at the local root, so a root listing plus a direct read probe
	// covers the whole namespace the local provider could have written.
	if entries, err := os.ReadDir(localRoot); err == nil {
		for _, entry := range entries {
			if bytes.HasPrefix([]byte(entry.Name()), []byte(stubGeneratedCoverKeyPrefix)) {
				t.Errorf("the local root received a generated cover: %s", entry.Name())
			}
		}
	} else {
		t.Fatalf("listing the local root: %v", err)
	}
	if _, _, err := scratch.OpenGeneratedEPUBCover(ctx, assetID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("the local provider serves a generated cover: %v, want ErrNotFound", err)
	}

	// Detaching the copy orphans its derived cover: the cleanup worker must
	// remove the object through the provider and forget the record.
	//#nosec G701 -- dialect-agnostic test statement binds the fixture asset ID
	if _, err := database.Writer().ExecContext(ctx,
		`UPDATE storage_assets SET edition_id = NULL WHERE id = ?`, asset.ID); err != nil {
		t.Fatal(err)
	}
	if err := uploads.indexPendingEPUBCovers(ctx); err != nil {
		t.Fatalf("the cover cleanup worker over the stub provider: %v", err)
	}
	if _, ok := covers.objects[coverKey]; ok {
		t.Fatalf("the orphaned cover survived cleanup on the configured provider (key %q)", coverKey)
	}
	var count int
	//#nosec G701 -- dialect-agnostic test statement binds the fixture asset ID
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM epub_generated_covers WHERE asset_id = ?`, asset.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("the orphaned cover record survived cleanup: %d rows", count)
	}
}
