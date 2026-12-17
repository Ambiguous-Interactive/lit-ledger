package db

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedScheduleTestLibrary inserts a library row for schedule repo fixtures.
func seedScheduleTestLibrary(t *testing.T, ctx context.Context, repo *CalibreRepository, name string) int64 {
	t.Helper()
	id, err := repo.CreateLibrary(ctx, &models.CalibreLibrary{
		Name:        name,
		LibraryPath: "/tmp/" + name,
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("seed library %s: %v", name, err)
	}
	return id
}

// intervalPtr returns &v for use in *int64 fields.
func intervalPtr(v int64) *int64 { return &v }

func TestCreateScheduleInserts(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-insert")

	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(300),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule insert: %v", err)
	}
	if s.ID <= 0 {
		t.Fatalf("expected assigned ID, got %d", s.ID)
	}
	got, err := repo.GetSchedule(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if got.Kind != models.ScheduleKindSync || !got.Enabled || got.IntervalSeconds == nil || *got.IntervalSeconds != 300 {
		t.Fatalf("unexpected schedule after insert: %+v", got)
	}
}

func TestUpdateScheduleReplacesCadence(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-update")

	first := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(300),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, first); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	// Flip to cron + disabled.
	cron := "0 */5 * * *"
	second := &models.CalibreSchedule{
		LibraryID:  libID,
		Kind:       models.ScheduleKindSync,
		Cron:       &cron,
		Generation: first.Generation,
	}
	if err := repo.UpdateSchedule(ctx, second); err != nil {
		t.Fatalf("update schedule: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected update to retain id: first=%d second=%d", first.ID, second.ID)
	}

	got, err := repo.GetSchedule(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if got.Cron == nil || *got.Cron != cron {
		t.Fatalf("expected cron %q, got %+v", cron, got.Cron)
	}
	if got.IntervalSeconds != nil {
		t.Fatalf("expected interval cleared, got %+v", got.IntervalSeconds)
	}
	if got.Enabled {
		t.Fatalf("expected enabled=false after update")
	}
}

func TestUpdateScheduleErrors(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-invalid")

	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(60),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	t.Run("nil schedule", func(t *testing.T) {
		if err := repo.UpdateSchedule(ctx, nil); err == nil || !strings.Contains(err.Error(), "nil schedule") {
			t.Fatalf("UpdateSchedule(nil) error = %v, want nil schedule error", err)
		}
	})
	t.Run("invalid interval", func(t *testing.T) {
		invalid := *s
		invalid.IntervalSeconds = intervalPtr(-1)
		if err := repo.UpdateSchedule(ctx, &invalid); err == nil || !strings.Contains(err.Error(), "intervalSeconds -1 is below 60s floor") {
			t.Fatalf("UpdateSchedule(invalid interval) error = %v, want interval validation error", err)
		}
	})
	t.Run("canceled context", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		update := *s
		update.IntervalSeconds = intervalPtr(120)
		if err := repo.UpdateSchedule(canceled, &update); !errors.Is(err, context.Canceled) {
			t.Fatalf("UpdateSchedule with canceled context error = %v, want context.Canceled", err)
		}
	})
}

func TestListEnabledSchedulesFiltersDisabled(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedScheduleTestLibrary(t, ctx, repo, "sched-list-a")
	libB := seedScheduleTestLibrary(t, ctx, repo, "sched-list-b")

	enabled := &models.CalibreSchedule{
		LibraryID:       libA,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(120),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, enabled); err != nil {
		t.Fatalf("create enabled schedule: %v", err)
	}
	disabled := &models.CalibreSchedule{
		LibraryID:       libB,
		Kind:            models.ScheduleKindBackup,
		IntervalSeconds: intervalPtr(180),
		Enabled:         false,
	}
	if err := repo.CreateSchedule(ctx, disabled); err != nil {
		t.Fatalf("create disabled schedule: %v", err)
	}

	got, err := repo.ListEnabledSchedules(ctx)
	if err != nil {
		t.Fatalf("ListEnabledSchedules: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 enabled schedule, got %d", len(got))
	}
	if got[0].LibraryID != libA {
		t.Fatalf("expected libraryID=%d, got %d", libA, got[0].LibraryID)
	}
}

func TestUpdateScheduleTickHappyPath(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-tick-ok")
	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(60),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	lastRun := models.Now()
	nextRun := models.FromUnixMilli(lastRun.Time.Add(time.Minute).UnixMilli())
	if err := repo.UpdateScheduleTick(
		ctx, s.ID, s.Generation, lastRun, &nextRun, string(models.ScheduleStatusSuccess), nil,
	); err != nil {
		t.Fatalf("UpdateScheduleTick: %v", err)
	}

	got, err := repo.GetSchedule(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if got.LastRunAt == nil || got.LastRunAt.Time.UnixMilli() < got.CreatedAt.Time.UnixMilli() {
		t.Fatalf("last_run_at must be >= created_at: last=%+v created=%+v", got.LastRunAt, got.CreatedAt)
	}
	if got.LastStatus == nil || *got.LastStatus != models.ScheduleStatusSuccess {
		t.Fatalf("expected status=success, got %+v", got.LastStatus)
	}
}

func TestUpdateScheduleTickClampsClockSkew(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-tick-skew")
	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(60),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	// Simulate NTP backward step: caller passes a lastRunAt before
	// created_at. The repo must clamp to created_at so the DB CHECK
	// (last_run_at >= created_at) does not fire.
	skewed := models.FromUnixMilli(s.CreatedAt.Time.Add(-5 * time.Minute).UnixMilli())
	errStr := "clock skew is fine"
	if err := repo.UpdateScheduleTick(
		ctx, s.ID, s.Generation, skewed, nil, string(models.ScheduleStatusFailure), &errStr,
	); err != nil {
		t.Fatalf("UpdateScheduleTick under clock skew: %v", err)
	}

	got, err := repo.GetSchedule(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if got.LastRunAt == nil {
		t.Fatalf("expected last_run_at populated after clamp, got nil")
	}
	if got.LastRunAt.Time.UnixMilli() != got.CreatedAt.Time.UnixMilli() {
		t.Fatalf("expected clamp to created_at=%d, got %d",
			got.CreatedAt.Time.UnixMilli(), got.LastRunAt.Time.UnixMilli())
	}
}

// TestUpdateScheduleTickClampsFutureTimestamp exercises the D14 clamp:
// a caller that hands in a timestamp from the future (e.g. due to a clock
// that briefly drifted forward) should not be allowed to write "the next
// tick" into last_run_at. The repo clamps to "now" on the Go side.
func TestUpdateScheduleTickClampsFutureTimestamp(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-tick-future")
	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(60),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	before := time.Now().UTC()
	future := models.FromUnixMilli(before.Add(1 * time.Hour).UnixMilli())
	if err := repo.UpdateScheduleTick(
		ctx, s.ID, s.Generation, future, nil, string(models.ScheduleStatusSuccess), nil,
	); err != nil {
		t.Fatalf("UpdateScheduleTick with future timestamp: %v", err)
	}
	after := time.Now().UTC()

	got, err := repo.GetSchedule(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if got.LastRunAt == nil {
		t.Fatalf("expected last_run_at populated, got nil")
	}
	lastRun := got.LastRunAt.Time
	// lastRunAt should be clamped to "now" -- somewhere between before and
	// after the write. Allow a small tolerance for writeback latency.
	if lastRun.After(after.Add(1 * time.Second)) {
		t.Fatalf("future timestamp not clamped: got %v, expected <= %v",
			lastRun, after)
	}
	if lastRun.Before(before.Add(-1 * time.Second)) {
		t.Fatalf("clamp went too far: got %v, expected >= %v", lastRun, before)
	}
}

// TestCreateScheduleDuplicateReturnsErrDuplicate is the repo-level integration
// test that locks in the modernc.org/sqlite error-classification behavior used
// by CreateSchedule. The second INSERT for the same (library_id, kind) pair
// collides with the UNIQUE index on calibre_schedules, and IsUniqueConstraintErr
// must classify the driver's error as a unique violation so the repo returns
// ErrDuplicate rather than a generic wrapped error. If modernc ever reworks its
// error surface (message text or typed error shape), this test breaks loudly
// rather than silently regressing production 500s.
func TestCreateScheduleDuplicateReturnsErrDuplicate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-create-dup")

	first := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(120),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, first); err != nil {
		t.Fatalf("first CreateSchedule: %v", err)
	}
	if first.ID == 0 {
		t.Fatal("first CreateSchedule did not populate ID")
	}

	second := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(300),
		Enabled:         true,
	}
	err := repo.CreateSchedule(ctx, second)
	if err == nil {
		t.Fatal("second CreateSchedule succeeded, want ErrDuplicate")
	}
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second CreateSchedule err = %v, want errors.Is(..., ErrDuplicate)", err)
	}
}

// TestCreateScheduleIsRaceFree is the companion repo-level proof that the
// atomic INSERT path in CreateSchedule maps the UNIQUE-violation through the
// error pipeline under real concurrent load. N goroutines wait on a shared
// start gate and then race to insert the same (library_id, kind) pair; the
// UNIQUE index guarantees exactly one winner, and IsUniqueConstraintErr must
// classify each loser so the repo returns ErrDuplicate rather than an
// unclassified wrapped error. The handler-level TestCalibreScheduleCreateIsRaceFree
// asserts the same property through HTTP; this test isolates the DB layer so
// a regression in error classification does not hide behind the 409 fallback.
func TestCreateScheduleIsRaceFree(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-race")

	const concurrency = 20
	start := make(chan struct{})
	errs := make([]error, concurrency)
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		i := i
		go func() {
			defer wg.Done()
			<-start
			s := &models.CalibreSchedule{
				LibraryID:       libID,
				Kind:            models.ScheduleKindSync,
				IntervalSeconds: intervalPtr(120),
				Enabled:         true,
			}
			errs[i] = repo.CreateSchedule(ctx, s)
		}()
	}
	close(start)
	wg.Wait()

	winners, duplicates, other := 0, 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, ErrDuplicate):
			duplicates++
		default:
			other++
			t.Errorf("unexpected CreateSchedule error: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("nil errors = %d, want exactly 1", winners)
	}
	if duplicates != concurrency-1 {
		t.Fatalf("ErrDuplicate errors = %d, want %d", duplicates, concurrency-1)
	}
	if other != 0 {
		t.Fatalf("unexpected non-nil non-ErrDuplicate errors = %d", other)
	}
}

func TestDeleteScheduleHappyPath(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libID := seedScheduleTestLibrary(t, ctx, repo, "sched-delete")
	s := &models.CalibreSchedule{
		LibraryID:       libID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: intervalPtr(60),
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, s); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}
	if err := repo.DeleteSchedule(ctx, s.ID); err != nil {
		t.Fatalf("DeleteSchedule: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, s.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if err := repo.DeleteSchedule(ctx, s.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for idempotent delete, got %v", err)
	}
}
