package services

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

func newJobLeaseTestRepository(t *testing.T) *db.JobLeaseRepository {
	t.Helper()
	d := dialect.NewSQLite()
	database, err := db.NewDBWithDialect(d, filepath.Join(t.TempDir(), "job-lease-guard.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(sqlite) returned error: %v", err)
		}
	})
	if err := db.RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
	}
	return db.NewJobLeaseRepository(database)
}

func TestJobLeaseGuardRunsWorkWhenLeaseFree(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	guard := newJobLeaseGuard(repo, discardLogger())

	ran, err := guard.runExclusive(context.Background(), "free-job", time.Minute, func(context.Context) error {
		return nil
	})
	if err != nil {
		t.Fatalf("runExclusive returned error: %v", err)
	}
	if !ran {
		t.Fatal("runExclusive skipped the work on an uncontended lease, want ran=true")
	}
}

func TestJobLeaseGuardSkipsWorkWhileAnotherProcessHolds(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	holder := newJobLeaseGuard(repo, discardLogger())
	other := newJobLeaseGuard(repo, discardLogger())

	workStarted := make(chan struct{})
	releaseWork := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := holder.runExclusive(context.Background(), "held-job", time.Minute, func(context.Context) error {
			close(workStarted)
			<-releaseWork
			return nil
		}); err != nil {
			t.Errorf("holder runExclusive returned error: %v", err)
		}
	}()
	<-workStarted

	ran, err := other.runExclusive(context.Background(), "held-job", time.Minute, func(context.Context) error {
		t.Error("the non-holder ran the job while the lease was held elsewhere")
		return nil
	})
	if err != nil {
		t.Fatalf("non-holder runExclusive returned error: %v", err)
	}
	if ran {
		t.Fatal("runExclusive ran the work while another guard held the lease, want ran=false")
	}

	close(releaseWork)
	wg.Wait()

	// The holder's release frees the job for the next acquirer immediately.
	ran, err = other.runExclusive(context.Background(), "held-job", time.Minute, func(context.Context) error {
		return nil
	})
	if err != nil {
		t.Fatalf("post-release runExclusive returned error: %v", err)
	}
	if !ran {
		t.Fatal("runExclusive skipped after the holder released, want ran=true")
	}
}

func TestJobLeaseGuardReturnsAcquireErrors(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	guard := newJobLeaseGuard(repo, discardLogger())

	_, err := guard.runExclusive(context.Background(), "", time.Minute, func(context.Context) error {
		return nil
	})
	if err == nil {
		t.Fatal("runExclusive with an empty job name returned nil error, want the validation error")
	}
}

func TestJobLeaseSessionReportsLostLeaseOnDatabaseFailure(t *testing.T) {
	d := dialect.NewSQLite()
	database, err := db.NewDBWithDialect(d, filepath.Join(t.TempDir(), "job-lease-closed.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	repo := db.NewJobLeaseRepository(database)
	if err := database.Close(); err != nil {
		t.Fatalf("Close(sqlite) returned error: %v", err)
	}

	guard := newJobLeaseGuard(repo, nil) // nil logger exercises the discard-logger default
	if guard.acquireJobLease(context.Background(), "closed-db-job", time.Minute) != nil {
		t.Fatal("acquireJobLease handed out a session against a closed store, want the lost-lease nil")
	}
	// A session acquired before the store went away must report the loss on
	// renew and give up releasing without panicking.
	session := &jobLeaseSession{guard: guard, jobName: "closed-db-job", ttl: time.Minute}
	if session.renew(context.Background()) {
		t.Fatal("renew against a closed store returned true, want the lost-lease verdict")
	}
	session.release(context.Background())
}

func TestJobLeaseSessionRenewReportsTheftWithoutError(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	holder := newJobLeaseGuard(repo, discardLogger())
	thief := newJobLeaseGuard(repo, discardLogger())

	ctx := context.Background()
	session := holder.acquireJobLease(ctx, "stolen-job", time.Nanosecond)
	if session == nil {
		t.Fatal("acquireJobLease returned nil on an uncontended lease, want a held session")
	}
	time.Sleep(20 * time.Millisecond) // let the nanosecond lease expire
	if !thief.acquireJobLease(ctx, "stolen-job", time.Minute).renew(ctx) {
		t.Fatal("the thief could not hold the expired lease it just acquired")
	}
	if session.renew(ctx) {
		t.Fatal("renew succeeded after another holder stole the expired lease, want false")
	}
	session.release(ctx)
}

func TestJobLeaseSessionLeaselessArmsAreNoOps(t *testing.T) {
	empty := &jobLeaseSession{}
	if !empty.renew(context.Background()) {
		t.Fatal("a leaseless session's renew returned false, want the always-renewed true")
	}
	empty.release(context.Background())

	var missing *jobLeaseSession
	if !missing.renew(context.Background()) {
		t.Fatal("a nil session's renew returned false, want true")
	}
	missing.release(context.Background())
}

func TestJobLeaseSessionLostLeaseReportsNil(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	holder := newJobLeaseGuard(repo, discardLogger())
	other := newJobLeaseGuard(repo, discardLogger())

	ctx := context.Background()
	session := holder.acquireJobLease(ctx, "session-job", time.Minute)
	if session == nil {
		t.Fatal("acquireJobLease returned nil on an uncontended lease, want a held session")
	}
	if other.acquireJobLease(ctx, "session-job", time.Minute) != nil {
		t.Fatal("acquireJobLease returned a session while another guard held the lease, want nil")
	}
	if !session.renew(ctx) {
		t.Fatal("renew on a held session returned false, want true")
	}
	session.release(ctx)
	if !holder.acquireJobLease(ctx, "session-job", time.Minute).renew(ctx) {
		t.Fatal("re-acquiring after release failed to hold the lease")
	}
}

func TestJobLeaseGuardWithoutRepositoryKeepsLeaselessBehavior(t *testing.T) {
	guard := newJobLeaseGuard(nil, discardLogger())

	if guard.acquireJobLease(context.Background(), "leaseless-job", time.Minute) == nil {
		t.Fatal("a leaseless guard refused to hand out a session, want the leaseless session")
	}
	ran, err := guard.runExclusive(context.Background(), "leaseless-job", time.Minute, func(context.Context) error {
		return errors.New("marker")
	})
	if !ran || err == nil {
		t.Fatalf("leaseless runExclusive = (%v, %v), want (true, marker error)", ran, err)
	}
}

func TestWithJobLeasesOptionWiresLeaseSetter(t *testing.T) {
	repo := newJobLeaseTestRepository(t)

	cleanup := NewIdentityCleanupService(nil, nil, nil, IdentityCleanupConfig{}, WithJobLeases(repo))
	if cleanup.leases == nil || cleanup.leases.leases == nil {
		t.Fatal("WithJobLeases did not wire the lease repository into the identity cleanup service")
	}

	sourceSched, err := NewSourceSchedulerService(nil, nil, nil, WithJobLeases(repo))
	if err == nil && sourceSched != nil {
		if sourceSched.leases == nil {
			t.Fatal("WithJobLeases did not wire the lease repository into the source scheduler service")
		}
	}
}

func TestJobLeaseActivitySlugIsStableAndClean(t *testing.T) {
	cases := map[string]string{
		"KOReader EPUB indexing": "koreader-epub-indexing",
		"EPUB cover indexing":    "epub-cover-indexing",
		"upload validation":      "upload-validation",
		"upload scan":            "upload-scan",
	}
	for activity, want := range cases {
		if got := jobLeaseActivitySlug(activity); got != want {
			t.Errorf("jobLeaseActivitySlug(%q) = %q, want %q", activity, got, want)
		}
	}
}
