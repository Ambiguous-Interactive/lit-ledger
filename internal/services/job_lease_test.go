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
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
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

func TestEnrichmentJobServiceLeaseLossLeavesJobForSuccessor(t *testing.T) {
	// Table over the two ways an apply can end when the lease dies: cut off
	// by the cancelled context, or completing its write anyway after the
	// context was cancelled. Both must leave the row pending — recording
	// either outcome would race the successor, which re-selects the same
	// still-pending book.
	for _, tc := range []struct {
		name            string
		outcomeOnCancel error
	}{
		{name: "apply cut off by the cancelled context", outcomeOnCancel: context.Canceled},
		{name: "apply write completes despite the cancellation", outcomeOnCancel: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enricher := &leaseLossEnricher{outcomeOnCancel: tc.outcomeOnCancel}
			runLeaseLossScenario(t, enricher)

			repo := enricher.repo
			repo.mu.Lock()
			defer repo.mu.Unlock()
			job := repo.jobs[1]
			if job == nil {
				t.Fatal("the job row vanished")
			}
			if job.Status != models.EnrichmentJobStatusRunning {
				t.Fatalf("job status = %q, want running: a lost lease must not write a terminal status", job.Status)
			}
			for bookID, book := range repo.books[1] {
				if book.Status != models.EnrichmentJobBookStatusPending {
					t.Errorf("book %d status = %q, want pending: a lost lease must not record outcomes or skips", bookID, book.Status)
				}
			}
			if len(repo.books[1]) != 3 {
				t.Fatalf("job has %d book rows, want 3", len(repo.books[1]))
			}
		})
	}
}

// runLeaseLossScenario parks every admitted apply mid-flight, kills the
// lease store, waits for the loss to cancel the applies, releases them, and
// waits for the worker to settle. The enricher keeps the repo handle so the
// caller can assert on the job and book rows.
func runLeaseLossScenario(t *testing.T, enricher *leaseLossEnricher) {
	t.Helper()
	svc, repo := newTestEnrichmentServiceWithEnricher(t, []int64{1, 2, 3}, enricher)
	enricher.repo = repo

	d := dialect.NewSQLite()
	leaseStore, err := db.NewDBWithDialect(d, filepath.Join(t.TempDir(), "lease-loss.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := leaseStore.Close(); err != nil {
			t.Errorf("Close(lease store) returned error: %v", err)
		}
	})
	if err := db.RunMigrationsWithDialect(context.Background(), leaseStore.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
	}
	svc.setJobLeases(db.NewJobLeaseRepository(leaseStore))

	if _, _, err := svc.Enqueue(context.Background(), EnqueueRequest{}); err != nil {
		t.Fatalf("Enqueue returned error: %v", err)
	}
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	waitFor(t, 2*time.Second, func() bool { return enricher.admitted() >= 1 })

	// Kill the lease store, then wait until the admitted books' apply
	// context has actually been cancelled — that is the observable moment
	// the run's renewal failed and the loss flag is set.
	if err := leaseStore.Close(); err != nil {
		t.Fatalf("closing the lease store returned error: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool {
		ctx, ok := enricher.applyContext()
		return ok && ctx.Err() != nil
	})
	enricher.releaseAll()
	waitFor(t, 2*time.Second, func() bool { return enricher.settled() >= enricher.admitted() && enricher.admitted() >= 1 })
}

// leaseLossEnricher is an enrichmentBookEnricher whose applies park until
// the test releases them, then answer with their apply context's state so
// the run exercises exactly the lease-loss recording skip. outcomeOnCancel
// selects what the apply reports after the context was cancelled: a
// context error (apply cut off) or nil (the write completed anyway).
type leaseLossEnricher struct {
	mu              sync.Mutex
	admits          int
	applyCtx        context.Context
	release         chan struct{}
	settledN        int
	outcomeOnCancel error
	repo            *fakeEnrichmentRepo
}

func (e *leaseLossEnricher) EnrichAndApplyBook(ctx context.Context, _ int64, _ BulkApplyPolicy) (any, error) {
	e.mu.Lock()
	e.admits++
	if e.applyCtx == nil {
		e.applyCtx = ctx
	}
	e.mu.Unlock()
	<-e.releaseChan()
	e.mu.Lock()
	e.settledN++
	e.mu.Unlock()
	if ctx.Err() != nil {
		return nil, e.outcomeOnCancel
	}
	return nil, nil
}

func (e *leaseLossEnricher) ResolveBulkApplyPolicy(context.Context) BulkApplyPolicy {
	return BulkApplyPolicy{}
}

func (e *leaseLossEnricher) releaseChan() <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.release == nil {
		e.release = make(chan struct{})
	}
	return e.release
}

func (e *leaseLossEnricher) releaseAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.release == nil {
		e.release = make(chan struct{})
	}
	close(e.release)
}

func (e *leaseLossEnricher) admitted() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.admits
}

func (e *leaseLossEnricher) applyContext() (context.Context, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.applyCtx, e.applyCtx != nil
}

func (e *leaseLossEnricher) settled() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.settledN
}

// newTestEnrichmentServiceWithEnricher is newTestEnrichmentService with an
// arbitrary enricher, so lease-loss tests can drive EnrichAndApplyBook with
// a context-aware fake.
func newTestEnrichmentServiceWithEnricher(t *testing.T, books []int64, enricher enrichmentBookEnricher) (*EnrichmentJobService, *fakeEnrichmentRepo) {
	t.Helper()
	repo := newFakeEnrichmentRepo()
	known := map[int64]bool{}
	for _, id := range books {
		known[id] = true
	}
	booksRepo := &fakeBookFilterRepo{ids: books, known: known}
	svc := newEnrichmentJobServiceInternal(
		repo, enricher, booksRepo, discardLogger(),
		EnrichmentJobConfig{
			WorkerLimit:               2,
			PollInterval:              50 * time.Millisecond,
			CancellationCheckInterval: 10 * time.Millisecond,
		},
	)
	return svc, repo
}

// waitFor polls condition until it holds or the timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition did not hold within the timeout")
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
	thiefSession := thief.acquireJobLease(ctx, "stolen-job", time.Minute)
	if thiefSession == nil {
		t.Fatal("the thief failed to hold the expired lease it raced for, want a held session")
	}
	if !thiefSession.renew(ctx) {
		t.Fatal("the thief could not hold the expired lease it just acquired")
	}
	if session.renew(ctx) {
		t.Fatal("renew succeeded after another holder stole the expired lease, want false")
	}
	session.release(ctx)
}

// TestJobLeaseRepositoryRenewExtendsExpiry pins the renew contract the
// exclusivity gate cannot distinguish: a renewed lease must survive past
// the ORIGINAL deadline, not just keep the same expiry value.
func TestJobLeaseRepositoryRenewExtendsExpiry(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	holder := newJobLeaseGuard(repo, discardLogger())
	contender := newJobLeaseGuard(repo, discardLogger())

	ctx := context.Background()
	session := holder.acquireJobLease(ctx, "renew-window-job", 2*time.Second)
	if session == nil {
		t.Fatal("acquireJobLease returned nil on an uncontended lease, want a held session")
	}
	time.Sleep(1200 * time.Millisecond) // still before the original 2s deadline
	if !session.renew(ctx) {
		t.Fatal("renew before the original deadline returned false, want the lease extended to renew+2s")
	}
	// Past the ORIGINAL deadline (2s) but before the renewed one (~3.2s):
	// a renew implementation that left expires_at unchanged loses here.
	stolen := contender.acquireJobLease(ctx, "renew-window-job", 2*time.Second)
	if stolen != nil {
		t.Fatal("acquire succeeded after the original deadline on a renewed lease, want the renewal to have extended the expiry")
	}
	time.Sleep(2200 * time.Millisecond) // past the renewed deadline (~3.2s)
	reacquired := contender.acquireJobLease(ctx, "renew-window-job", 2*time.Second)
	if reacquired == nil {
		t.Fatal("acquire failed even after the renewed lease expired, want the steal")
	}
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
	thiefSession := other.acquireJobLease(ctx, "session-job", time.Minute)
	if thiefSession != nil {
		t.Fatal("acquireJobLease returned a session while another guard held the lease, want nil")
	}
	if !session.renew(ctx) {
		t.Fatal("renew on a held session returned false, want true")
	}
	session.release(ctx)
	reacquired := holder.acquireJobLease(ctx, "session-job", time.Minute)
	if reacquired == nil {
		t.Fatal("re-acquiring after release failed, want a held session")
	}
	if !reacquired.renew(ctx) {
		t.Fatal("renew on the re-acquired session returned false, want true")
	}
}

func TestJobLeaseGuardRenewingKeepsLeasePastOriginalTTL(t *testing.T) {
	repo := newJobLeaseTestRepository(t)
	holder := newJobLeaseGuard(repo, discardLogger())
	other := newJobLeaseGuard(repo, discardLogger())

	started := make(chan struct{})
	type verdict struct {
		ran bool
		err error
	}
	holderDone := make(chan verdict, 1)
	go func() {
		ran, err := holder.runExclusiveRenewing(context.Background(), "long-pass", 100*time.Millisecond, func(ctx context.Context) error {
			close(started)
			// Hold well past the original TTL: the renewal ticker (~ttl/3)
			// must keep the lease alive for the whole pass.
			timer := time.NewTimer(400 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		holderDone <- verdict{ran: ran, err: err}
	}()
	<-started

	// A mid-run contender must skip: the renewal keeps the original holder
	// exclusive even after the TTL would have expired without it.
	ran, err := other.runExclusiveRenewing(context.Background(), "long-pass", 100*time.Millisecond, func(context.Context) error {
		t.Error("a contender ran the pass while a renewing holder kept its lease")
		return nil
	})
	if err != nil {
		t.Fatalf("contender runExclusiveRenewing returned error: %v", err)
	}
	if ran {
		t.Fatal("contender ran the pass mid-run, want the renewing holder to stay exclusive")
	}

	v := <-holderDone
	if v.err != nil {
		t.Fatalf("holder runExclusiveRenewing returned error: %v", v.err)
	}
	if !v.ran {
		t.Fatal("holder runExclusiveRenewing skipped its own work, want ran=true")
	}

	// After the holder released, the contender runs normally.
	ran, err = other.runExclusiveRenewing(context.Background(), "long-pass", 100*time.Millisecond, func(context.Context) error {
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("post-release contender runExclusiveRenewing = (%v, %v), want (true, nil)", ran, err)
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
	if cleanup.leases == nil || cleanup.leases.leases != repo {
		t.Fatal("WithJobLeases did not wire the lease repository into the identity cleanup service")
	}

	// The source scheduler constructor validates its dependencies before
	// applying options, so the wiring test uses a real repository and an
	// empty registry; a nil-deps call fails before WithJobLeases runs and
	// would silently skip the assertion.
	d := dialect.NewSQLite()
	store, err := db.NewDBWithDialect(d, filepath.Join(t.TempDir(), "source-scheduler-wiring.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close(sqlite) returned error: %v", err)
		}
	})
	if err := db.RunMigrationsWithDialect(context.Background(), store.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
	}
	sourceSched, err := NewSourceSchedulerService(
		db.NewSourceConfigRepository(store),
		connector.NewRegistry(),
		nil,
		WithJobLeases(repo),
	)
	if err != nil {
		t.Fatalf("NewSourceSchedulerService returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := sourceSched.Stop(); err != nil {
			t.Errorf("source scheduler Stop returned error: %v", err)
		}
	})
	if sourceSched.leases == nil || sourceSched.leases.leases != repo {
		t.Fatal("WithJobLeases did not wire the lease repository into the source scheduler service")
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
