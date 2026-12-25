package db

import (
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/google/uuid"
)

const epubCoverSHAContractDigest = "aa5ff0ccc6e35c7c263c8af9badc1e1b3c3f0a5d6f6a4e4c9e3f2b0a1d4c5e69"
const epubCoverSHAContractGenerated = "bb5ff0ccc6e35c7c263c8af9badc1e1b3c3f0a5d6f6a4e4c9e3f2b0a1d4c5e69"

// The served-cover digest lets the OPDS cover endpoint answer a matching
// If-None-Match from one indexed row read, so every writer that produces the
// served JPEG must record it, the backfill must stay tied to the observed
// copy, and the reader must resolve the same digest the full read's bytes
// would hash to — or nothing at all, so the endpoint falls back instead of
// answering 304 from an unknown representation.
func TestEPUBCoverDigestPersistGuardAndScope(t *testing.T) {
	runRepositoryContract(t, "epub_cover_sha", func(t *testing.T, database *DB) {
		ctx := t.Context()
		libraryID, err := NewLibraryRepository(database).Create(ctx, &models.Library{Name: "Cover digest library"})
		if err != nil {
			t.Fatal(err)
		}
		uploads := NewUploadSessionRepository(database)
		seedCopy := func(t *testing.T, title string) (string, PublishedEPUBMedia) {
			t.Helper()
			bookID, err := NewBookRepository(database).Create(ctx, &models.Book{Title: title, Source: "manual", LibraryID: libraryID})
			if err != nil {
				t.Fatal(err)
			}
			assetID := uuid.NewString()
			editionID, err := NewEditionsRepository(database).Create(ctx, &models.Edition{BookID: bookID, Format: "epub", SourceID: assetID})
			if err != nil {
				t.Fatal(err)
			}
			media := PublishedEPUBMedia{
				StorageKey: assetID + ".epub", SHA256: uploadCoverQueueContractSHA256,
				SizeBytes: 1024, BookID: bookID, LibraryID: libraryID, Title: title,
			}
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at)
				VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', ?, ?, '', 'clean', ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound asset scope and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query,
				assetID, libraryID, editionID, assetID+".epub",
				media.SizeBytes, media.SHA256, models.Now(), models.Now()); err != nil {
				t.Fatal(err)
			}
			return assetID, media
		}
		embeddedID, embeddedMedia := seedCopy(t, "Digest embedded copy")
		generatedID, _ := seedCopy(t, "Digest generated copy")
		legacyID, legacyMedia := seedCopy(t, "Digest legacy copy")
		coverlessID, _ := seedCopy(t, "Digest coverless copy")
		var legacyDigest string

		seedCoverState := func(t *testing.T, assetID, coverPath string, generated bool) {
			t.Helper()
			extended := any("")
			if coverPath == "" && !generated {
				extended = nil
			}
			query := database.Dialect().RewritePlaceholders(`
				UPDATE storage_assets SET epub_cover_checked = 1,
					epub_cover_path = ?, epub_extended_cover_path = ?
				WHERE id = ?`)
			//#nosec G701 -- fixed fixture SQL with bound digest state values
			if _, err := database.Writer().ExecContext(ctx, query, coverPath, extended, assetID); err != nil {
				t.Fatal(err)
			}
			if generated {
				//#nosec G701 -- fixed fixture SQL with bound digest values
				if _, err := database.Writer().ExecContext(ctx,
					database.Dialect().RewritePlaceholders(`INSERT INTO epub_generated_covers (asset_id, sha256) VALUES (?, ?)`),
					assetID, epubCoverSHAContractGenerated); err != nil {
					t.Fatal(err)
				}
			}
		}
		// embedded: publication wrote a legacy path and its served JPEG digest.
		seedCoverState(t, embeddedID, "cover.jpeg", false)
		//#nosec G701 -- fixed fixture SQL with bound digest values
		if _, err := database.Writer().ExecContext(ctx,
			database.Dialect().RewritePlaceholders(`UPDATE storage_assets SET epub_cover_sha256 = ? WHERE id = ?`),
			epubCoverSHAContractDigest, embeddedID); err != nil {
			t.Fatal(err)
		}
		seedCoverState(t, generatedID, "", true)
		// legacy: an older binary recorded the cover before the column existed.
		seedCoverState(t, legacyID, "cover.jpeg", false)
		seedCoverState(t, coverlessID, "", false)

		digestOf := func(t *testing.T, assetID string) string {
			t.Helper()
			var digest *string
			//#nosec G701 -- fixed fixture SQL with a bound asset ID
			if err := database.Reader().QueryRowContext(ctx,
				database.Dialect().RewritePlaceholders(`SELECT epub_cover_sha256 FROM storage_assets WHERE id = ?`), assetID).Scan(&digest); err != nil {
				t.Fatal(err)
			}
			if digest == nil {
				return ""
			}
			return *digest
		}

		// The OPDS scope: a credential granted on the copy's library.
		users := NewUserRepository(database)
		userID, err := users.Create(ctx, &models.User{DisplayName: "Digest reader"})
		if err != nil {
			t.Fatal(err)
		}
		if err := NewLibraryMembershipRepository(database).Upsert(ctx,
			&models.LibraryMembership{LibraryID: libraryID, UserID: userID, Role: models.InvitationRoleReader}); err != nil {
			t.Fatal(err)
		}
		credential := models.OPDSCredential{ID: uuid.NewString(), Label: "Digest device", LibraryID: libraryID, CreatedAt: models.Now()}
		hash, err := models.HashOPDSCredential("fixture-only-password")
		if err != nil {
			t.Fatal(err)
		}
		if err := NewOPDSRepository(database).Issue(ctx, credential, userID, 0, hash, ""); err != nil {
			t.Fatal(err)
		}
		access := OPDSAccess{CredentialID: credential.ID, UserID: userID, LibraryID: libraryID}

		t.Run("resolves the embedded digest for a granted copy", func(t *testing.T) {
			digest, size, err := uploads.GetOPDSCoverSHA256(ctx, access, embeddedID)
			if err != nil || digest != epubCoverSHAContractDigest || size != embeddedMedia.SizeBytes {
				t.Fatalf("GetOPDSCoverSHA256(embedded) = %q, %d, %v", digest, size, err)
			}
		})
		t.Run("resolves the digest-verified generated cover", func(t *testing.T) {
			digest, _, err := uploads.GetOPDSCoverSHA256(ctx, access, generatedID)
			if err != nil || digest != epubCoverSHAContractGenerated {
				t.Fatalf("GetOPDSCoverSHA256(generated) = %q, %v", digest, err)
			}
		})
		t.Run("answers nothing when no digest is indexed", func(t *testing.T) {
			digest, _, err := uploads.GetOPDSCoverSHA256(ctx, access, coverlessID)
			if err != nil || digest != "" {
				t.Fatalf("GetOPDSCoverSHA256(coverless) = %q, %v, want empty with no error", digest, err)
			}
		})
		t.Run("refuses an asset outside the credential's grant", func(t *testing.T) {
			otherLibrary, err := NewLibraryRepository(database).Create(ctx, &models.Library{Name: "Digest other library"})
			if err != nil {
				t.Fatal(err)
			}
			otherBook, err := NewBookRepository(database).Create(ctx, &models.Book{Title: "Digest foreign copy", Source: "manual", LibraryID: otherLibrary})
			if err != nil {
				t.Fatal(err)
			}
			otherAsset := uuid.NewString()
			otherEdition, err := NewEditionsRepository(database).Create(ctx, &models.Edition{BookID: otherBook, Format: "epub", SourceID: otherAsset})
			if err != nil {
				t.Fatal(err)
			}
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at,
					epub_cover_checked, epub_cover_path, epub_extended_cover_path)
				VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', 1, ?, '', 'clean', ?, ?, 1, 'cover.jpeg', '')`)
			//#nosec G701 -- fixed fixture SQL with bound asset scope and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query,
				otherAsset, otherLibrary, otherEdition, otherAsset+".epub",
				uploadCoverQueueContractSHA256, models.Now(), models.Now()); err != nil {
				t.Fatal(err)
			}
			if _, _, err := uploads.GetOPDSCoverSHA256(ctx, access, otherAsset); !errors.Is(err, ErrNotFound) {
				t.Fatalf("GetOPDSCoverSHA256(foreign copy) = %v, want ErrNotFound", err)
			}
		})
		t.Run("backfill writes only the observed copy", func(t *testing.T) {
			if err := uploads.SaveEPUBCoverSHA256(ctx, legacyID, legacyMedia, epubCoverSHAContractDigest); err != nil {
				t.Fatal(err)
			}
			if got := digestOf(t, legacyID); got != epubCoverSHAContractDigest {
				t.Fatalf("SaveEPUBCoverSHA256 backfill = %q, want the served digest", got)
			}
			// A digest computed from different bytes must never land on the copy.
			mismatched := legacyMedia
			mismatched.SHA256 = strings.Repeat("f", 64)
			if err := uploads.SaveEPUBCoverSHA256(ctx, legacyID, mismatched, epubCoverSHAContractGenerated); err != nil {
				t.Fatal(err)
			}
			if got := digestOf(t, legacyID); got != epubCoverSHAContractDigest {
				t.Fatalf("backfill overwrote the digest with %q", got)
			}
			// The same copy re-observed with different bytes self-heals the
			// digest, so the indexed validator always describes the bytes a
			// full read produces today.
			if err := uploads.SaveEPUBCoverSHA256(ctx, legacyID, legacyMedia, epubCoverSHAContractGenerated); err != nil {
				t.Fatal(err)
			}
			if got := digestOf(t, legacyID); got != epubCoverSHAContractGenerated {
				t.Fatalf("re-observed digest = %q, want the fresh bytes' digest", got)
			}
			legacyDigest = epubCoverSHAContractGenerated
		})
		t.Run("finish writes the digest beside the paths", func(t *testing.T) {
			pendingID, pendingMedia := seedCopy(t, "Digest pending copy")
			if err := uploads.FinishEPUBCoverIndex(ctx, pendingID, pendingMedia,
				EPUBCoverPaths{Legacy: "cover.jpeg", Extended: ""}, epubCoverSHAContractDigest); err != nil {
				t.Fatal(err)
			}
			if got := digestOf(t, pendingID); got != epubCoverSHAContractDigest {
				t.Fatalf("FinishEPUBCoverIndex digest = %q, want the served digest", got)
			}
			if got := digestOf(t, legacyID); got != legacyDigest {
				t.Fatalf("FinishEPUBCoverIndex disturbed the legacy row: %q", got)
			}
		})
	})
}
