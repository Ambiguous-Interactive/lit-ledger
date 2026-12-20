package db

import (
	"errors"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/google/uuid"
)

const uploadCoverQueueContractSHA256 = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"

// The cover queues (embedded-cover indexing and generated covers) must admit
// published copies regardless of which provider holds their bytes: an s3
// deployment indexes covers the same way a single-host server does, and the
// copy's provider kind is a storage detail the queues must not filter on.
func TestUploadCoverQueuesAdmitPublishedCopiesOnEveryProvider(t *testing.T) {
	runRepositoryContract(t, "upload_cover_queue", func(t *testing.T, database *DB) {
		ctx := t.Context()
		libraryID, err := NewLibraryRepository(database).Create(ctx, &models.Library{Name: "Cover queue library"})
		if err != nil {
			t.Fatal(err)
		}
		uploads := NewUploadSessionRepository(database)

		seedCopy := func(t *testing.T, provider, title string, embeddedCheckDone bool) string {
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
			// Without an embedded check the extended path stays NULL, which is
			// the pending-extended-cover queue's shape; the checked empty-string
			// paths are the generated-cover queue's candidates.
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, edition_id, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at,
					epub_cover_checked, epub_cover_path, epub_extended_cover_path)
				VALUES (?, ?, ?, ?, ?, 'epub', 'application/epub+zip', 1, ?, '', 'clean', ?, ?, ?, ?, ?)`)
			checked := 0
			extended := any(nil)
			if embeddedCheckDone {
				checked = 1
				extended = ""
			}
			//#nosec G701 -- fixed fixture SQL with bound asset scope and timestamp values
			if _, err := database.Writer().ExecContext(ctx, query,
				assetID, libraryID, editionID, assetID+".epub", provider,
				uploadCoverQueueContractSHA256, models.Now(), models.Now(), checked, "", extended); err != nil {
				t.Fatal(err)
			}
			return assetID
		}

		localPending := seedCopy(t, "local", "Local pending cover", false)
		s3Pending := seedCopy(t, "s3", "S3 pending cover", false)
		localCandidate := seedCopy(t, "local", "Local generated candidate", true)
		s3Candidate := seedCopy(t, "s3", "S3 generated candidate", true)
		// A non-contract decoy row keeps the queue isolation exercised.
		seedCopy(t, "s3", "Cover queue decoy", false)

		pending, err := uploads.PendingEPUBCoverIDs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{localPending, s3Pending} {
			if !slices.Contains(pending, want) {
				t.Fatalf("PendingEPUBCoverIDs = %v, want it to admit the %q copy %s", pending, providerOf(want, localPending, s3Pending), want)
			}
		}
		if media, err := uploads.GetPendingEPUBCover(ctx, s3Pending); err != nil || media.StorageKey != s3Pending+".epub" {
			t.Fatalf("GetPendingEPUBCover(s3 copy) = %+v, %v", media, err)
		}

		generated, err := uploads.PendingGeneratedEPUBCoverIDs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{localCandidate, s3Candidate} {
			if !slices.Contains(generated, want) {
				t.Fatalf("PendingGeneratedEPUBCoverIDs = %v, want it to admit the %q copy %s", generated, providerOf(want, localCandidate, s3Candidate), want)
			}
		}
		media, err := uploads.ReserveGeneratedEPUBCover(ctx, s3Candidate)
		if err != nil || media.StorageKey != s3Candidate+".epub" {
			t.Fatalf("ReserveGeneratedEPUBCover(s3 copy) = %+v, %v", media, err)
		}
		// Reservation alone records ownership: the empty digest keeps the
		// copy eligible until the derived art is committed.
		generated, err = uploads.PendingGeneratedEPUBCoverIDs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(generated, s3Candidate) {
			t.Fatalf("PendingGeneratedEPUBCoverIDs = %v, want the reserved s3 copy %s to stay eligible until its art commits", generated, s3Candidate)
		}
		// Committing the digest removes the copy from the queue on every
		// provider, and a committed copy refuses another reservation.
		const coverSHA256 = "8e5ff0ccc6e35c7c263c8af9badc1e1b3c3f0a5d6f6a4e4c9e3f2b0a1d4c5e69"
		if err := uploads.FinishGeneratedEPUBCover(ctx, s3Candidate, media, coverSHA256); err != nil {
			t.Fatal(err)
		}
		generated, err = uploads.PendingGeneratedEPUBCoverIDs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(generated, s3Candidate) {
			t.Fatalf("PendingGeneratedEPUBCoverIDs = %v, want the committed s3 copy %s to leave the queue", generated, s3Candidate)
		}
		if _, err := uploads.ReserveGeneratedEPUBCover(ctx, s3Candidate); !errors.Is(err, ErrNotFound) {
			t.Fatalf("re-reserving a committed copy returned %v, want ErrNotFound", err)
		}
		// Losing the derived bytes requeues the copy for regeneration.
		if err := uploads.RequeueGeneratedEPUBCover(ctx, s3Candidate, coverSHA256); err != nil {
			t.Fatal(err)
		}
		generated, err = uploads.PendingGeneratedEPUBCoverIDs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(generated, s3Candidate) {
			t.Fatalf("PendingGeneratedEPUBCoverIDs = %v, want the requeued s3 copy %s to return to the queue", generated, s3Candidate)
		}
	})
}

func providerOf(id, local, s3 string) string {
	if id == local {
		return "local"
	}
	if id == s3 {
		return "s3"
	}
	return "unknown"
}
