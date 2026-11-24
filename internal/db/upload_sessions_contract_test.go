package db

import (
	"errors"
	"fmt"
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
		if _, err := repo.Reject(ctx, owner, session.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkDiscarded(ctx, owner, session.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.MarkUploaded(ctx, owner, session.ID); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("discarded upload returned %v, want conflict", err)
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

		for _, writer := range writers {
			erased, err := users.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, writer.UserID, models.Now())
			if err != nil || !erased.Erased {
				t.Fatalf("erasing uploader %d = %+v, err=%v", writer.UserID, erased, err)
			}
		}
		keys, err := repo.CleanupKeys(ctx, "")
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
