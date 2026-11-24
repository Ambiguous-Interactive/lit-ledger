package db

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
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
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, ""); err != nil {
			t.Fatalf("finishing after revocation: %v", err)
		}
		setRole(models.InvitationRoleContributor)
		before, err := repo.Get(ctx, owner, session.ID)
		if err != nil || before.EPUBMetadata != nil {
			t.Fatalf("result committed without a write grant: %+v, %v", before, err)
		}
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, models.UploadEPUBMetadata{}, models.UploadContentMismatch); err != nil {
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
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, ""); err != nil {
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
		if err := repo.FinishScan(ctx, mainUpload.StorageKey, models.UploadScanFailed, false); err != nil {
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
		if err := repo.FinishValidation(ctx, mainUpload.StorageKey, title, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(ctx, mainUpload.StorageKey, false); err != nil {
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
		keys, err = repo.ValidationKeys(ctx, "")
		if err != nil || !slices.Equal(keys, baselineKeys) {
			t.Fatalf("pending checks after completion = %v, want baseline %v, error=%v", keys, baselineKeys, err)
		}
		discarded, err := repo.Reject(ctx, owner, session.ID)
		if err != nil || discarded.EPUBMetadata != nil || discarded.ScanStatus != "" {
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
		if err != nil || len(owned) == 0 {
			t.Fatalf("listing uploads before erasure: %v, error=%v", owned, err)
		}
		toErase := owned[0]
		if _, err := repo.MarkUploaded(ctx, other, toErase.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(ctx, toErase.StorageKey, title, ""); err != nil {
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
	})
}
