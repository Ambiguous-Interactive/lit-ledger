package db

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestUploadSessionRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "upload_sessions", func(t *testing.T, database *DB) {
		ctx := t.Context()
		libraryID := models.DefaultLibraryID
		users := NewUserRepository(database)
		memberships := NewLibraryMembershipRepository(database)
		createWriter := func(name string) UploadOwner {
			t.Helper()
			id, err := users.Create(ctx, &models.User{DisplayName: name})
			if err != nil {
				t.Fatal(err)
			}
			if err := memberships.Upsert(ctx, &models.LibraryMembership{
				LibraryID: libraryID, UserID: id, Role: models.InvitationRoleContributor,
			}); err != nil {
				t.Fatal(err)
			}
			return UploadOwner{LibraryID: libraryID, UserID: id}
		}
		owner := createWriter("STAGING WRITER")
		other := createWriter("OTHER STAGING WRITER")
		probe := createWriter("STAGING QUOTA PROBE")
		repo := NewUploadSessionRepository(database)
		request := func(n int, size int64) models.UploadSession {
			return models.UploadSession{
				ID: fmt.Sprintf("10001000-1000-4000-8000-%012d", n), FileName: "book.epub",
				SizeBytes: size, SHA256: strings.Repeat("a", 64), StorageKey: fmt.Sprintf("staging/%d", n),
			}
		}
		decoy := request(1000, 17)
		decoy.StorageKey = "unrelated/staging/1000"
		if _, err := repo.Reserve(ctx, probe, decoy); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, probe, decoy.ID); err != nil {
			t.Fatal(err)
		}
		baselineKeys, err := repo.ValidationKeys(ctx, "")
		if err != nil || !slices.Contains(baselineKeys, decoy.StorageKey) {
			t.Fatalf("unrelated pending check missing: keys=%v, error=%v", baselineKeys, err)
		}
		mainUpload := request(1, 16)
		session, err := repo.Reserve(ctx, owner, mainUpload)
		if err != nil || session.Status != models.UploadUploading {
			t.Fatalf("reserve session = %+v, err=%v", session, err)
		}
		if _, err := repo.Get(ctx, other, session.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("different uploader lookup error = %v, want not found", err)
		}
		if err := memberships.Upsert(ctx, &models.LibraryMembership{
			LibraryID: libraryID, UserID: owner.UserID, Role: models.InvitationRoleReader,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, owner, session.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("role changed before upload completion: error=%v, want not found", err)
		}
		if err := memberships.Upsert(ctx, &models.LibraryMembership{
			LibraryID: libraryID, UserID: owner.UserID, Role: models.InvitationRoleContributor,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, owner, session.ID); err != nil {
			t.Fatal(err)
		}
		keys, err := repo.ValidationKeys(ctx, "")
		if err != nil || len(keys) != len(baselineKeys)+1 || !slices.Contains(keys, mainUpload.StorageKey) {
			t.Fatalf("pending checks = %v before %v, error=%v", keys, baselineKeys, err)
		}
		if _, err := repo.GetPendingValidation(ctx, mainUpload.StorageKey); err != nil {
			t.Fatalf("getting pending upload: %v", err)
		}
		title := models.UploadEPUBMetadata{Title: "An édition 🐈", Creator: "A. Writer"}
		setRole := func(role string) {
			t.Helper()
			if err := memberships.Upsert(ctx, &models.LibraryMembership{LibraryID: libraryID, UserID: owner.UserID, Role: role}); err != nil {
				t.Fatal(err)
			}
		}
		setRole(models.InvitationRoleReader)
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, "", false); err != nil {
			t.Fatalf("finishing after revocation: %v", err)
		}
		setRole(models.InvitationRoleContributor)
		before, err := repo.Get(ctx, owner, session.ID)
		if err != nil || before.EPUBMetadata != nil {
			t.Fatalf("result committed without a write grant: %+v, %v", before, err)
		}
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, models.UploadEPUBMetadata{}, models.UploadContentMismatch, false); err != nil {
			t.Fatalf("reporting a changed staged file: %v", err)
		}
		changed, err := repo.Get(ctx, owner, session.ID)
		if err != nil || changed.Status != models.UploadUploading || changed.ValidationError != models.UploadContentMismatch {
			t.Fatalf("changed file cannot be retried: %+v, %v", changed, err)
		}
		retried, err := repo.MarkUploaded(ctx, owner, session.ID)
		if err != nil || retried.Status != models.UploadUploaded || retried.ValidationError != "" {
			t.Fatalf("staging a retry kept a stale error: %+v, %v", retried, err)
		}
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, "", false); err != nil {
			t.Fatalf("finishing validation: %v", err)
		}
		events, count, err := NewAuditEventRepository(database).List(ctx, AuditEventListFilter{
			EventType: "upload.epub_validated", TargetUserID: owner.UserID, LibraryID: libraryID,
		})
		if err != nil || count != 1 || len(events) != 1 {
			t.Fatalf("expected one validation audit scoped to uploader: %+v, count=%d, err=%v", events, count, err)
		}
		if event := events[0]; event.TargetID != session.ID || event.TargetType != "upload_session" ||
			event.ActorUserID != nil || event.ActorSessionID != nil {
			t.Fatalf("validation audit did not identify the upload and system actor: %+v", event)
		}
		replay, err := repo.MarkUploaded(ctx, owner, session.ID)
		if err != nil || replay.EPUBMetadata == nil || *replay.EPUBMetadata != title {
			t.Fatalf("replay lost result: %+v, %v", replay, err)
		}
		scanKeys, err := repo.ScanKeys(ctx, "", false)
		if err != nil || !slices.Contains(scanKeys, mainUpload.StorageKey) || slices.Contains(scanKeys, decoy.StorageKey) {
			t.Fatalf("scan queue must require a checked EPUB: keys=%v, error=%v", scanKeys, err)
		}
		for _, retry := range []bool{false, true} {
			scanning, err := repo.StartScan(ctx, mainUpload.StorageKey, retry)
			if err != nil || scanning.ScanStatus != models.UploadScanRunning {
				t.Fatalf("claiming or resuming scan: session=%+v, error=%v", scanning, err)
			}
		}
		// Validate both transfers before the first failure to exercise uploader scoping.
		sameIDUpload := mainUpload
		sameIDUpload.StorageKey = "staging/other-uploader"
		if _, err := repo.Reserve(ctx, probe, sameIDUpload); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, probe, sameIDUpload.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, sameIDUpload.StorageKey, title, "", false); err != nil {
			t.Fatal(err)
		}
		assertFailedScanAudits := func(uploader UploadOwner, want int) {
			t.Helper()
			events, count, err := NewAuditEventRepository(database).List(ctx, AuditEventListFilter{
				EventType: "upload.scan_failed", TargetUserID: uploader.UserID, LibraryID: uploader.LibraryID,
			})
			if err != nil || count != want || len(events) != want {
				t.Fatalf("expected %d failed-scan audits for uploader %d: %+v, count=%d, error=%v", want, uploader.UserID, events, count, err)
			}
		}
		if database.Dialect().Name() == dialect.NameSQLite {
			checkScanAuditRollback(t, repo, owner, mainUpload)
			assertFailedScanAudits(owner, 0)
		}
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanFailed, false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, true); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanFailed, false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, sameIDUpload.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, sameIDUpload.StorageKey, models.UploadScanFailed, false); err != nil {
			t.Fatal(err)
		}
		assertFailedScanAudits(owner, 1)
		assertFailedScanAudits(probe, 1)
		if _, err := repo.Reject(ctx, probe, sameIDUpload.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkDiscarded(ctx, probe, sameIDUpload.ID); err != nil {
			t.Fatal(err)
		}
		for _, retry := range []bool{false, true} {
			scanKeys, err := repo.ScanKeys(ctx, "", retry)
			if err != nil || slices.Contains(scanKeys, mainUpload.StorageKey) != retry {
				t.Fatalf("scan queue with retry=%t: keys=%v, error=%v", retry, scanKeys, err)
			}
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("fresh wake reclaimed failed scan: %v", err)
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, true); err != nil {
			t.Fatal(err)
		}
		setRole(models.InvitationRoleReader)
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		setRole(models.InvitationRoleContributor)
		interrupted, err := repo.Get(ctx, owner, session.ID)
		if err != nil || interrupted.ScanStatus != models.UploadScanRunning {
			t.Fatalf("scan finished without a write grant: session=%+v, error=%v", interrupted, err)
		}
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, "", true); err != nil {
			t.Fatal(err)
		}
		changedAfterValidation, err := repo.Get(ctx, owner, session.ID)
		if err != nil || changedAfterValidation.Status != models.UploadUploading || changedAfterValidation.ScanStatus != "" ||
			changedAfterValidation.ValidationError != models.UploadContentMismatch || changedAfterValidation.EPUBMetadata != nil {
			t.Fatalf("scan mismatch did not restore the reservation: session=%+v, error=%v", changedAfterValidation, err)
		}
		if _, err := repo.MarkUploaded(ctx, owner, session.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanFailed, false); err != nil {
			t.Fatal(err)
		}
		assertFailedScanAudits(owner, 2)
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, true); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		clean, err := repo.Get(ctx, owner, session.ID)
		if err != nil || clean.ScanStatus != models.UploadScanClean || clean.EPUBMetadata == nil {
			t.Fatalf("clean scan result: session=%+v, error=%v", clean, err)
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("clean upload remained eligible for scan: %v", err)
		}
		reviewBook := checkUploadEditionReview(t, database, owner, session.ID, setRole)
		keys, err = repo.ValidationKeys(ctx, "")
		if err != nil || !slices.Equal(keys, baselineKeys) {
			t.Fatalf("pending checks after completion = %v, want baseline %v, error=%v", keys, baselineKeys, err)
		}
		discarded, err := repo.Reject(ctx, owner, session.ID)
		if err != nil || discarded.EPUBMetadata != nil || discarded.ScanStatus != "" || discarded.EditionReview != nil {
			t.Fatalf("discard kept metadata or scan state: %+v, %v", discarded, err)
		}
		if err := repo.MarkDiscarded(ctx, owner, session.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, owner, session.ID); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("discarded upload returned %v, want conflict", err)
		}
		if _, err := repo.Reject(ctx, probe, decoy.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkDiscarded(ctx, probe, decoy.ID); err != nil {
			t.Fatal(err)
		}

		// A library may reserve 10 concurrent 50 MiB sessions within the 512 MiB budget.
		const concurrent = 12
		writers := [2]UploadOwner{owner, other}
		var ready, wg sync.WaitGroup
		ready.Add(concurrent)
		start := make(chan struct{})
		errs := make(chan error, concurrent)
		for i := range concurrent {
			wg.Go(func() {
				ready.Done()
				<-start
				_, err := repo.Reserve(ctx, writers[i%len(writers)], request(i+2, MaxStagedUploadBytes))
				errs <- err
			})
		}
		ready.Wait()
		close(start)
		wg.Wait()
		close(errs)
		var accepted, limited int
		for err := range errs {
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, ErrUploadCapacity):
				limited++
			default:
				t.Errorf("reserving concurrently: %v", err)
			}
		}
		if accepted != 10 || limited != 2 {
			t.Fatalf("concurrent reservations accepted=%d limited=%d, want 10 and 2", accepted, limited)
		}

		owned, err := repo.ListOwned(ctx, other.UserID)
		if err != nil || len(owned) < 2 {
			t.Fatalf("listing uploads before erasure: %v, error=%v", owned, err)
		}
		toErase := owned[0]
		if _, err := repo.MarkUploaded(ctx, other, toErase.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, toErase.StorageKey, title, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, toErase.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, toErase.StorageKey, models.UploadScanInfected, false); err != nil {
			t.Fatal(err)
		}
		infected, err := repo.Get(ctx, other, toErase.ID)
		if err != nil || infected.Status != models.UploadRejected || infected.ScanStatus != models.UploadScanInfected {
			t.Fatalf("infected scan result: session=%+v, error=%v", infected, err)
		}
		reviewToErase := owned[1]
		if _, err := repo.MarkUploaded(ctx, other, reviewToErase.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, reviewToErase.StorageKey, title, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, reviewToErase.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(ctx, reviewToErase.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.SaveEditionReview(ctx, other, reviewToErase.ID, models.UploadEditionReview{BookID: reviewBook, NewEdition: true}); err != nil {
			t.Fatal(err)
		}
		for _, writer := range writers {
			erased, err := users.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, writer.UserID, models.Now())
			if err != nil || !erased.Erased {
				t.Fatalf("erasing uploader %d = %+v, err=%v", writer.UserID, erased, err)
			}
		}
		readErased := database.Dialect().RewritePlaceholders(`SELECT epub_title, epub_creator, validation_error, scan_status
			FROM upload_sessions WHERE storage_key = ?`)
		var erasedTitle, erasedCreator, erasedReason, erasedScan string
		//#nosec G701 -- dialect-rewritten test SQL uses a bound key
		if err := database.Reader().QueryRowContext(ctx, readErased, toErase.StorageKey).Scan(&erasedTitle, &erasedCreator, &erasedReason, &erasedScan); err != nil ||
			erasedTitle != "" || erasedCreator != "" || erasedReason != "" || erasedScan != "" {
			t.Fatalf("erasure left private package metadata or scan state before file cleanup: title=%q creator=%q reason=%q scan=%q error=%v",
				erasedTitle, erasedCreator, erasedReason, erasedScan, err)
		}
		readReview := database.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM upload_sessions
			WHERE storage_key = ? AND review_book_id IS NULL AND review_edition_id IS NULL AND review_new_edition = 0`)
		var scrubbed int
		//#nosec G701 -- dialect-rewritten test SQL uses a bound key
		if err := database.Reader().QueryRowContext(ctx, readReview, reviewToErase.StorageKey).Scan(&scrubbed); err != nil || scrubbed != 1 {
			t.Fatalf("account erasure did not scrub the pending edition choice: count=%d, error=%v", scrubbed, err)
		}
		keys, err = repo.CleanupKeys(ctx, "")
		if err != nil || len(keys) != accepted {
			t.Fatalf("erasure cleanup keys = %d, want %d, error=%v", len(keys), accepted, err)
		}
		if _, err := repo.Reserve(ctx, probe, request(99, MaxStagedUploadBytes)); !errors.Is(err, ErrUploadCapacity) {
			t.Fatalf("unremoved bytes should still count against quota: %v", err)
		}
		for _, key := range keys {
			claimed, err := repo.ClaimCleanup(ctx, key)
			if err != nil || !claimed {
				t.Fatalf("claiming erased upload = %t, err=%v", claimed, err)
			}
			if err := repo.FinishCleanup(ctx, key); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repo.Reserve(ctx, probe, request(99, MaxStagedUploadBytes)); err != nil {
			t.Fatalf("finished cleanup should free the library's staging budget: %v", err)
		}
		checkUploadPublication(t, database, probe, request(101, 12), title, reviewBook)
	})
}

func checkScanAuditRollback(t *testing.T, repo *UploadSessionRepository, owner UploadOwner, upload models.UploadSession) {
	t.Helper()
	ctx := t.Context()
	writer := repo.db.Writer()
	if _, err := writer.ExecContext(ctx, `
		CREATE TRIGGER fail_scan_audit BEFORE INSERT ON audit_events
		WHEN NEW.event_type = 'upload.scan_failed'
		BEGIN SELECT RAISE(ABORT, 'test scan audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishScan(ctx, upload.StorageKey, models.UploadScanFailed, false); err == nil ||
		!strings.Contains(err.Error(), "test scan audit failure") {
		t.Fatalf("finishing scan with unavailable audit: %v", err)
	}
	session, err := repo.Get(ctx, owner, upload.ID)
	if err != nil || session.Status != models.UploadUploaded || session.ScanStatus != models.UploadScanRunning {
		t.Fatalf("audit failure did not roll back the verdict: session=%+v, error=%v", session, err)
	}
	if _, err := writer.ExecContext(ctx, "DROP TRIGGER fail_scan_audit"); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := repo.StartScan(ctx, upload.StorageKey, true)
	if err != nil || reclaimed.ScanStatus != models.UploadScanRunning {
		t.Fatalf("reclaiming the rolled-back scan: session=%+v, error=%v", reclaimed, err)
	}
}

func checkUploadPublication(t *testing.T, database *DB, owner UploadOwner, upload models.UploadSession, metadata models.UploadEPUBMetadata, bookID int64) {
	t.Helper()
	ctx := t.Context()
	checkPublicationSyncMode(t, database)
	repo := NewUploadSessionRepository(database)
	existing, err := NewEditionsRepository(database).Create(ctx, &models.Edition{BookID: bookID, Format: "epub", SourceID: "fixture.published"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Reserve(ctx, owner, upload); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.MarkUploaded(ctx, owner, upload.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishValidation(ctx, upload.StorageKey, metadata, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartScan(ctx, upload.StorageKey, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishScan(ctx, upload.StorageKey, models.UploadScanClean, false); err != nil {
		t.Fatal(err)
	}
	distinctTarget := models.UploadEditionReview{BookID: bookID, NewEdition: true}
	existingTarget := models.UploadEditionReview{BookID: bookID, EditionID: &existing}
	if _, err := repo.SaveEditionReview(ctx, owner, upload.ID, distinctTarget); err != nil {
		t.Fatal(err)
	}
	const document = "0dc9e426fac6aba8c4606eb84a247311"
	id := "9e88f68c-9db9-402c-9838-ca50326e52f0"
	if _, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, id, "local", &existingTarget); !errors.Is(err, ErrEPUBReviewChanged) {
		t.Fatalf("preparing a different confirmation returned %v, want review changed", err)
	}
	first, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, id, "local", &distinctTarget)
	if err != nil || first.Asset.ID != id || first.Asset.PublishedAt != nil {
		t.Fatalf("reserving private publication: %+v, %v", first, err)
	}
	memberships := NewLibraryMembershipRepository(database)
	removerID, err := NewUserRepository(database).Create(ctx, &models.User{DisplayName: "EPUB REMOVAL LIBRARIAN"})
	if err != nil {
		t.Fatal(err)
	}
	if err := memberships.Upsert(ctx, &models.LibraryMembership{
		LibraryID: owner.LibraryID, UserID: removerID, Role: models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RemovePublishedEPUB(ctx, id, removerID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removing an unpublished copy returned %v, want not found", err)
	}
	membership := &models.LibraryMembership{LibraryID: owner.LibraryID, UserID: owner.UserID, Role: models.InvitationRoleReader}
	if err := memberships.Upsert(ctx, membership); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, id, "local", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("preparing after lost write access returned %v, want not found", err)
	}
	if _, err := repo.FinishEPUBPublication(ctx, owner, first, document); !errors.Is(err, ErrNotFound) {
		t.Fatalf("committing a pending copy after lost write access returned %v, want not found", err)
	}
	if got, err := repo.ListPublishedEPUBs(ctx, bookID, owner.UserID); err != nil || len(got) != 0 {
		t.Fatalf("pending publication was visible: %+v, %v", got, err)
	}
	if _, err := repo.GetPublishedEPUBMedia(ctx, id, owner.UserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pending copy is downloadable: %v", err)
	}
	membership.Role = models.InvitationRoleContributor
	if err := memberships.Upsert(ctx, membership); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveEditionReview(ctx, owner, upload.ID, existingTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FinishEPUBPublication(ctx, owner, first, document); !errors.Is(err, ErrUploadNotPublishable) {
		t.Fatalf("publishing a changed target returned %v", err)
	}
	retry, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, "946b8f3a-1570-4777-9789-5b9418e70ee8", "local", &existingTarget)
	if err != nil || retry.Asset.ID != id {
		t.Fatalf("retry did not reuse the reserved object: %+v, %v", retry, err)
	}
	formatChange := database.Dialect().RewritePlaceholders("UPDATE editions SET format = ? WHERE id = ?")
	//#nosec G701 -- dialect-rewritten test statement binds the selected edition
	if _, err := database.Writer().ExecContext(ctx, formatChange, "pdf", existing); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FinishEPUBPublication(ctx, owner, retry, document); !errors.Is(err, ErrUploadNotPublishable) {
		t.Fatalf("publishing after selected edition changed format returned %v", err)
	}
	//#nosec G701 -- dialect-rewritten test statement binds the selected edition
	if _, err := database.Writer().ExecContext(ctx, formatChange, "epub", existing); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishCleanupEPUBAsset(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FinishEPUBPublication(ctx, owner, retry, document); !errors.Is(err, ErrNotFound) {
		t.Fatalf("publishing a reclaimed copy returned %v, want not found", err)
	}
	retry, err = repo.PrepareEPUBPublication(ctx, owner, upload.ID, id, "local", nil)
	if err != nil {
		t.Fatal(err)
	}
	retry.CoverPaths.Legacy = "Images/Front Cover.jpg"
	asset, err := repo.FinishEPUBPublication(ctx, owner, retry, document)
	if err != nil || asset.EditionID != existing || asset.PublishedAt == nil {
		t.Fatalf("publication did not attach to the existing edition: %+v, %v", asset, err)
	}
	media, err := repo.GetPublishedEPUBMedia(ctx, id, owner.UserID)
	if err != nil || media.StorageKey != asset.StorageKey || media.BookID != bookID ||
		media.LibraryID != owner.LibraryID || media.SizeBytes != upload.SizeBytes || media.CoverPath != retry.CoverPaths.Legacy {
		t.Fatalf("published media had incorrect download scope or storage metadata: %+v, %v", media, err)
	}
	completed, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, "f31baa33-4c14-4225-acbd-720a6ab0062e", "local", nil)
	if err != nil || completed.Asset.ID != id || completed.Upload.Status != models.UploadPublished {
		t.Fatalf("a completed retry changed the result: %+v, %v", completed, err)
	}
	if _, err := repo.PrepareEPUBPublication(ctx, owner, upload.ID, id, "local", &existingTarget); !errors.Is(err, ErrEPUBAlreadyPublished) {
		t.Fatalf("a confirmation after completion returned %v, want already published", err)
	}
	if finished, err := repo.FinishEPUBPublication(ctx, owner, retry, document); err != nil || finished.ID != id || finished.EditionID != existing {
		t.Fatalf("replaying the final transaction changed the attachment: %+v, %v", finished, err)
	}
	if _, err := repo.GetCleanupEPUBAsset(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("published attachment became eligible for cleanup: %v", err)
	}
	if err := repo.RemovePublishedEPUB(ctx, id, owner.UserID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removing a copy as a contributor returned %v, want not found", err)
	}
	// Simulate erasure by a version that had no asset attribution cleanup.
	tombstone := database.Dialect().RewritePlaceholders("UPDATE users SET status = 'deleted' WHERE id = ?")
	//#nosec G701 -- dialect-rewritten test statement binds the fixture account
	if _, err := database.Writer().ExecContext(ctx, tombstone, owner.UserID); err != nil {
		t.Fatal(err)
	}
	if err := repo.ScrubErasedEPUBAttribution(ctx); err != nil {
		t.Fatal(err)
	}
	query := database.Dialect().RewritePlaceholders(`
		SELECT COALESCE(uploader_user_id, 0), original_filename, COALESCE(source_upload_key, ''), edition_id
		FROM storage_assets WHERE id = ?`)
	var uploaderID, editionID int64
	var filename, intakeKey string
	//#nosec G701 -- dialect-rewritten test statement binds the fixture asset
	err = database.Reader().QueryRowContext(ctx, query, id).Scan(&uploaderID, &filename, &intakeKey, &editionID)
	if err != nil || uploaderID != 0 || filename != "" || intakeKey != "" || editionID != existing {
		t.Fatalf("erasure reconciliation did not preserve an anonymous library asset: owner=%d file=%q intake=%q edition=%d error=%v",
			uploaderID, filename, intakeKey, editionID, err)
	}
	if err := repo.RemovePublishedEPUB(ctx, id, removerID, 0); err != nil {
		t.Fatalf("removing an attached copy: %v", err)
	}
	if _, err := repo.GetPublishedEPUBMedia(ctx, id, removerID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed attachment is still downloadable: %v", err)
	}
	if copy, err := repo.GetCleanupEPUBAsset(ctx, id); err != nil || copy.EditionID != 0 || copy.LibraryID != owner.LibraryID {
		t.Fatalf("removed attachment did not queue an isolated copy for cleanup: %+v, %v", copy, err)
	}
}

// TestStorageAssetsAcceptEveryConfiguredProviderKind pins the widened
// storage_assets provider CHECK: the publication ledger must accept every
// provider the router can configure, and record exactly what the publisher
// wrote, so an s3 deployment can name the backend that holds its copies.
func TestStorageAssetsAcceptEveryConfiguredProviderKind(t *testing.T) {
	t.Parallel()

	runRepositoryContract(t, "upload_sessions", func(t *testing.T, database *DB) {
		ctx := t.Context()
		seed := func(id, provider string) error {
			query := database.Dialect().RewritePlaceholders(`
				INSERT INTO storage_assets (id, library_id, source_upload_key, storage_key, provider, format,
					content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at)
				VALUES (?, ?, ?, ?, ?, 'epub', 'application/epub+zip', 1, ?, 'book.epub', 'clean', ?, ?)`)
			//#nosec G701 -- fixed fixture SQL with bound asset identity values
			_, err := database.Writer().ExecContext(ctx, query, id, models.DefaultLibraryID,
				"intake/s3/"+id, "library-asset-"+id+".epub", provider,
				strings.Repeat("b", 64), models.Now(), models.Now())
			return err
		}
		const s3Asset = "33333333-3333-4333-8333-333333333301"
		if err := seed(s3Asset, "s3"); err != nil {
			t.Fatalf("storage_assets refused the configured s3 provider: %v", err)
		}
		var provider string
		read := database.Dialect().RewritePlaceholders(`SELECT provider FROM storage_assets WHERE id = ?`)
		//#nosec G701 -- dialect-rewritten test statement binds the fixture asset
		if err := database.Reader().QueryRowContext(ctx, read, s3Asset).Scan(&provider); err != nil || provider != "s3" {
			t.Fatalf("recorded provider = %q, error=%v, want s3", provider, err)
		}
		const unknownAsset = "33333333-3333-4333-8333-333333333302"
		if err := seed(unknownAsset, "gcs"); err == nil {
			t.Fatalf("storage_assets accepted the unconfigured provider gcs")
		}
		if err := seed("33333333-3333-4333-8333-333333333303", ""); err == nil {
			t.Fatalf("storage_assets accepted an empty provider")
		}
	})
}

func TestPublicationTargetConflictPreservesUnrelatedDatabaseErrors(t *testing.T) {
	t.Parallel()
	staleTarget := fmt.Errorf("attaching edition: %w", &pgconn.PgError{Code: "23503"})
	if got := epubPublicationTargetError(staleTarget); !errors.Is(got, ErrUploadNotPublishable) {
		t.Fatalf("catalog reference violation returned %v, want publication conflict", got)
	}
	unrelated := &pgconn.PgError{Code: "23505"}
	if got := epubPublicationTargetError(unrelated); !errors.Is(got, unrelated) {
		t.Fatalf("unrelated database violation returned %v, want original error", got)
	}
}

func checkPublicationSyncMode(t *testing.T, database *DB) {
	t.Helper()
	ctx := t.Context()
	if database.Dialect().Name() == dialect.NamePostgres {
		mode, err := withDurablePublicationTx(ctx, database, "publication test", func(tx *sql.Tx) (string, error) {
			var inside string
			err := tx.QueryRowContext(ctx, "SHOW synchronous_commit").Scan(&inside)
			return inside, err
		})
		if err != nil || mode != "on" {
			t.Fatalf("expected durable PostgreSQL publication: mode=%q, error=%v", mode, err)
		}
		return
	}
	var before, after int
	if err := database.Writer().QueryRowContext(ctx, "PRAGMA synchronous").Scan(&before); err != nil {
		t.Fatal(err)
	}
	mode, err := withDurablePublicationTx(ctx, database, "publication test", func(tx *sql.Tx) (int, error) {
		var inside int
		err := tx.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&inside)
		return inside, err
	})
	if err != nil || mode < 2 {
		t.Fatalf("expected durable SQLite publication: mode=%d, error=%v", mode, err)
	}
	if err := database.Writer().QueryRowContext(ctx, "PRAGMA synchronous").Scan(&after); err != nil || after != before {
		t.Fatalf("publication changed the writer setting: before=%d, after=%d, error=%v", before, after, err)
	}
}

func checkUploadEditionReview(t *testing.T, database *DB, owner UploadOwner, id string, setRole func(string)) int64 {
	t.Helper()
	ctx := t.Context()
	repo := NewUploadSessionRepository(database)
	bookID := createEditionsContractBook(t, database, "Upload review contract book")
	editions := NewEditionsRepository(database)
	editionID, err := editions.Create(ctx, &models.Edition{BookID: bookID, Format: "epub", SourceID: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	choice := models.UploadEditionReview{BookID: bookID, EditionID: &editionID}
	for _, invalid := range []models.UploadEditionReview{
		{BookID: bookID},
		{BookID: bookID, EditionID: &editionID, NewEdition: true},
		{BookID: bookID, EditionID: new(int64)},
		{NewEdition: true},
	} {
		if _, err := repo.SaveEditionReview(ctx, owner, id, invalid); !errors.Is(err, ErrInvalidUploadReview) {
			t.Fatalf("invalid edition choice %+v: error=%v, want %v", invalid, err, ErrInvalidUploadReview)
		}
	}
	setRole(models.InvitationRoleReader)
	if _, err := repo.SaveEditionReview(ctx, owner, id, choice); !errors.Is(err, ErrNotFound) {
		t.Fatalf("saving without a write grant: error=%v", err)
	}
	setRole(models.InvitationRoleContributor)
	for range 2 {
		saved, err := repo.SaveEditionReview(ctx, owner, id, choice)
		if err != nil || saved.EditionReview == nil || saved.EditionReview.EditionID == nil || *saved.EditionReview.EditionID != editionID {
			t.Fatalf("saving and replaying an edition choice: session=%+v, error=%v", saved, err)
		}
	}
	events, total, err := NewAuditEventRepository(database).List(ctx, AuditEventListFilter{
		ActorUserID: owner.UserID, LibraryID: owner.LibraryID, EventType: "upload.edition_reviewed",
	})
	if err != nil || total != 1 || len(events) != 1 || events[0].TargetID != id {
		t.Fatalf("an identical retry should record one audit event: %v, total=%d, error=%v", events, total, err)
	}
	checkConcurrentUploadEditionReviews(t, repo, owner, id, choice)
	if _, err := repo.SaveEditionReview(ctx, owner, id, choice); err != nil {
		t.Fatal(err)
	}
	if _, err := editions.DeleteByBookAndSource(ctx, bookID, "manual"); err != nil {
		t.Fatal(err)
	}
	session, err := repo.Get(ctx, owner, id)
	if err != nil || session.EditionReview != nil {
		t.Fatalf("deleting a chosen edition should require a new choice: session=%+v, error=%v", session, err)
	}
	if _, err := repo.SaveEditionReview(ctx, owner, id, choice); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replaying a deleted edition choice: error=%v", err)
	}
	if _, err := repo.SaveEditionReview(ctx, owner, id, models.UploadEditionReview{BookID: bookID, NewEdition: true}); err != nil {
		t.Fatal(err)
	}
	return bookID
}

func checkConcurrentUploadEditionReviews(t *testing.T, repo *UploadSessionRepository, owner UploadOwner, id string, existing models.UploadEditionReview) {
	t.Helper()
	distinct := models.UploadEditionReview{BookID: existing.BookID, NewEdition: true}
	for range 16 {
		if _, err := repo.SaveEditionReview(t.Context(), owner, id, existing); err != nil {
			t.Fatal(err)
		}
		var writers sync.WaitGroup
		start := make(chan struct{})
		for _, choice := range []models.UploadEditionReview{existing, distinct} {
			writers.Go(func() {
				<-start
				saved, err := repo.SaveEditionReview(t.Context(), owner, id, choice)
				if err != nil || saved.EditionReview == nil || saved.EditionReview.BookID != choice.BookID ||
					saved.EditionReview.NewEdition != choice.NewEdition {
					t.Errorf("concurrent save for newEdition=%v: session=%+v, error=%v", choice.NewEdition, saved, err)
					return
				}
				if choice.EditionID != nil && (saved.EditionReview.EditionID == nil || *saved.EditionReview.EditionID != *choice.EditionID) {
					t.Errorf("concurrent retry returned the wrong edition: %+v", saved.EditionReview)
				}
			})
		}
		close(start)
		writers.Wait()
	}
}
