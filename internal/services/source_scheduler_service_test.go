package services

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/sources/connector"
	ltapi "github.com/wallstop/lit-ledger/internal/sources/librarything/api"
)

func newTestDBForSourceSched(t *testing.T) *db.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "sched.db")
	d, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), d.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestSourceScheduler_LoadsAndFiresJob(t *testing.T) {
	t.Parallel()
	d := newTestDBForSourceSched(t)
	repo := db.NewSourceConfigRepository(d)
	libraryRepo := db.NewLibraryRepository(d)
	ctx := context.Background()

	library := &models.Library{Name: "Source Scheduler Library Scope"}
	if _, err := libraryRepo.Create(ctx, library); err != nil {
		t.Fatalf("Create(library): %v", err)
	}
	cfg := &models.SourceConfig{LibraryID: library.ID, SourceID: "librarything", Label: "S", Enabled: true}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "*/1 * * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	registry := connector.NewRegistry()
	var calls int32
	var seenLibraryID int64
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue:     []connector.Capability{connector.CapContinuousSync},
		SyncFunc: func(ctx context.Context, cfg connector.Config) (*connector.SyncReport, error) {
			atomic.AddInt32(&calls, 1)
			atomic.StoreInt64(&seenLibraryID, cfg.LibraryID)
			return &connector.SyncReport{Added: 1}, nil
		},
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("Register: %v", err)
	}

	sched, err := NewSourceSchedulerService(repo, registry, discardLogger())
	if err != nil {
		t.Fatalf("NewSourceSchedulerService: %v", err)
	}
	if err := sched.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sched.Stop()

	if sched.JobCount() != 1 {
		t.Fatalf("JobCount = %d, want 1", sched.JobCount())
	}
	if err := sched.RunJobNowForTest(cfg.ID); err != nil {
		t.Fatalf("RunJobNowForTest: %v", err)
	}
	// Give the tick goroutine a moment to finish the sync + writeback.
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&calls) == 0 {
		t.Error("expected Sync to be called")
	}
	if got := atomic.LoadInt64(&seenLibraryID); got != library.ID {
		t.Fatalf("scheduled sync libraryID = %d, want %d", got, library.ID)
	}
}

func TestSourceScheduler_RecoversPanic(t *testing.T) {
	t.Parallel()
	d := newTestDBForSourceSched(t)
	repo := db.NewSourceConfigRepository(d)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "P", Enabled: true}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "*/1 * * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	registry := connector.NewRegistry()
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue:     []connector.Capability{connector.CapContinuousSync},
		SyncFunc: func(ctx context.Context, cfg connector.Config) (*connector.SyncReport, error) {
			panic("boom")
		},
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("Register: %v", err)
	}

	sched, err := NewSourceSchedulerService(repo, registry, discardLogger())
	if err != nil {
		t.Fatalf("NewSourceSchedulerService: %v", err)
	}
	if err := sched.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sched.Stop()

	// Direct runTick invocation so we can catch the synchronous recovery.
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("runTick leaked panic: %v", r)
		}
	}()
	// Use RunJobNowForTest; if recovery works, no panic escapes.
	// RunNow may or may not propagate the panicked tick's error; we
	// deliberately ignore the result here -- the assertion is simply
	// that no panic escapes past the deferred recover() above.
	_ = sched.RunJobNowForTest(cfg.ID)
	time.Sleep(50 * time.Millisecond)
}

// TestSourceScheduler_HonorsRateLimited verifies that a tick returning
// ltapi.ErrRateLimited pushes a cooldown deadline into the scheduler and
// subsequent ticks inside that window short-circuit without calling Sync.
// Deterministic time is provided via SetNowForTest.
func TestSourceScheduler_HonorsRateLimited(t *testing.T) {
	t.Parallel()
	d := newTestDBForSourceSched(t)
	repo := db.NewSourceConfigRepository(d)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "RL", Enabled: true}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "*/1 * * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	registry := connector.NewRegistry()
	var calls int32
	retry := 30 * time.Second
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue:     []connector.Capability{connector.CapContinuousSync},
		SyncFunc: func(ctx context.Context, cfg connector.Config) (*connector.SyncReport, error) {
			atomic.AddInt32(&calls, 1)
			return &connector.SyncReport{RetryAfter: &retry},
				fmt.Errorf("wrap: %w", ltapi.ErrRateLimited)
		},
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("Register: %v", err)
	}

	sched, err := NewSourceSchedulerService(repo, registry, discardLogger())
	if err != nil {
		t.Fatalf("NewSourceSchedulerService: %v", err)
	}

	// Pin the clock so we can step past / before the cooldown deadline
	// without racing real time. clock is guarded by a mutex because it is
	// read from the scheduler's goroutine and written from the test
	// goroutine — the -race detector flags a plain variable here.
	base := time.Unix(1_700_000_000, 0).UTC()
	var clockMu sync.Mutex
	clock := base
	setClock := func(t time.Time) { clockMu.Lock(); clock = t; clockMu.Unlock() }
	sched.SetNowForTest(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	})

	if err := sched.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sched.Stop()

	// First tick: triggers Sync, which returns ErrRateLimited + RetryAfter.
	if err := sched.RunJobNowForTest(cfg.ID); err != nil {
		t.Fatalf("RunJobNowForTest: %v", err)
	}
	// Wait for Sync to have been observed once.
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&calls) < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("first tick: calls = %d, want 1", atomic.LoadInt32(&calls))
	}

	// Cooldown deadline must match the RetryAfter hint.
	until := sched.PausedUntilForTest(cfg.ID)
	if !until.Equal(base.Add(retry)) {
		t.Errorf("pausedUntil = %v, want %v", until, base.Add(retry))
	}

	// Second tick inside the cooldown window MUST NOT invoke Sync.
	setClock(base.Add(retry / 2))
	if err := sched.RunJobNowForTest(cfg.ID); err != nil {
		t.Fatalf("RunJobNowForTest 2: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("during cooldown: calls = %d, want 1 (skipped)", got)
	}

	// Advance past the cooldown and verify the next tick fires Sync again.
	setClock(base.Add(retry + time.Second))
	if err := sched.RunJobNowForTest(cfg.ID); err != nil {
		t.Fatalf("RunJobNowForTest 3: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Errorf("after cooldown: calls = %d, want 2", atomic.LoadInt32(&calls))
	}
}

func TestSourceScheduler_ReloadRemovesDeletedSchedules(t *testing.T) {
	t.Parallel()
	d := newTestDBForSourceSched(t)
	repo := db.NewSourceConfigRepository(d)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "R", Enabled: true}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "0 * * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	registry := connector.NewRegistry()
	if err := registry.Register(&connector.Fake{
		SourceIDValue: "librarything",
		CapsValue:     []connector.Capability{connector.CapContinuousSync},
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	sched, err := NewSourceSchedulerService(repo, registry, discardLogger())
	if err != nil {
		t.Fatalf("NewSourceSchedulerService: %v", err)
	}
	if err := sched.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sched.Stop()

	if sched.JobCount() != 1 {
		t.Fatalf("JobCount = %d, want 1", sched.JobCount())
	}
	if err := repo.ClearSchedule(ctx, cfg.ID); err != nil {
		t.Fatalf("ClearSchedule: %v", err)
	}
	if err := sched.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if sched.JobCount() != 0 {
		t.Errorf("JobCount after clear = %d, want 0", sched.JobCount())
	}
}
