package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestSourceConfigRepository_CRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	cfg := &models.SourceConfig{
		SourceID: "librarything",
		Label:    "Primary",
		Settings: json.RawMessage(`{"username":"alice"}`),
		Enabled:  true,
	}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if cfg.ID == 0 {
		t.Fatal("expected non-zero ID after Create")
	}
	if cfg.CreatedAt.IsZero() || cfg.UpdatedAt.IsZero() {
		t.Errorf("timestamps not populated: created=%v updated=%v", cfg.CreatedAt, cfg.UpdatedAt)
	}

	got, err := repo.Get(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Label != "Primary" || got.SourceID != "librarything" {
		t.Errorf("Get mismatch: %+v", got)
	}
	if !got.Enabled {
		t.Errorf("Get enabled = false, want true")
	}

	cfg.Label = "Renamed"
	cfg.Enabled = false
	cfg.Settings = json.RawMessage(`{"username":"bob"}`)
	if err := repo.Update(ctx, cfg); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err = repo.Get(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("Get after Update: %v", err)
	}
	if got.Label != "Renamed" || got.Enabled {
		t.Errorf("Update not reflected: %+v", got)
	}

	listed, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listed) != 1 {
		t.Errorf("List len = %d, want 1", len(listed))
	}

	bySource, err := repo.ListBySource(ctx, "librarything")
	if err != nil {
		t.Fatalf("ListBySource: %v", err)
	}
	if len(bySource) != 1 {
		t.Errorf("ListBySource len = %d, want 1", len(bySource))
	}

	if err := repo.Delete(ctx, cfg.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.Get(ctx, cfg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete: got %v, want ErrNotFound", err)
	}
}

func TestSourceConfigRepository_UniqueConstraint(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "Same"}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	err := repo.Create(ctx, &models.SourceConfig{SourceID: "librarything", Label: "Same"})
	if err == nil {
		t.Fatal("duplicate Create should fail")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Errorf("expected UNIQUE constraint error, got %v", err)
	}
}

func TestSourceConfigRepository_ScheduleCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "WithSchedule"}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := repo.GetSchedule(ctx, cfg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSchedule(empty): got %v, want ErrNotFound", err)
	}

	if err := repo.SetSchedule(ctx, cfg.ID, "0 */6 * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	sched, err := repo.GetSchedule(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	if sched.Cron != "0 */6 * * *" {
		t.Errorf("cron = %q, want %q", sched.Cron, "0 */6 * * *")
	}

	// Update preserves LastRun/NextRun semantics by using UPSERT.
	if err := repo.UpdateScheduleRun(ctx, cfg.ID, time.Now().UTC(), nil); err != nil {
		t.Fatalf("UpdateScheduleRun: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "*/30 * * * *"); err != nil {
		t.Fatalf("SetSchedule (update): %v", err)
	}
	sched, err = repo.GetSchedule(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("GetSchedule (after update): %v", err)
	}
	if sched.Cron != "*/30 * * * *" {
		t.Errorf("updated cron = %q", sched.Cron)
	}
	if sched.LastRun == nil {
		t.Errorf("LastRun was clobbered by cron update")
	}

	if err := repo.ClearSchedule(ctx, cfg.ID); err != nil {
		t.Fatalf("ClearSchedule: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, cfg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSchedule after Clear: got %v, want ErrNotFound", err)
	}
}

// TestUpdateScheduleRunClampsClockSkew locks in H3: a tick arriving with
// a lastRun timestamp earlier than the row's current last_run (because
// the process wall clock went backwards or a test injected a stale
// clock) MUST NOT rewind the recorded value. Mirrors the Calibre
// scheduler's UpdateScheduleTick clamp semantics.
func TestUpdateScheduleRunClampsClockSkew(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "ClockSkew"}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "0 * * * *"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}

	// t=100 (relative to the Unix epoch) -- a known later point.
	t100 := time.Unix(100, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, cfg.ID, t100, nil); err != nil {
		t.Fatalf("UpdateScheduleRun @100: %v", err)
	}
	sched, err := repo.GetSchedule(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("GetSchedule @100: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(t100) {
		t.Fatalf("LastRun after first write = %v, want %v", sched.LastRun, t100)
	}

	// t=50 arrives (skewed-backwards) -- MUST be clamped to the existing
	// t=100 value, not replace it.
	t50 := time.Unix(50, 0).UTC()
	if err := repo.UpdateScheduleRun(ctx, cfg.ID, t50, nil); err != nil {
		t.Fatalf("UpdateScheduleRun @50: %v", err)
	}
	sched, err = repo.GetSchedule(ctx, cfg.ID)
	if err != nil {
		t.Fatalf("GetSchedule @50: %v", err)
	}
	if sched.LastRun == nil || !sched.LastRun.Equal(t100) {
		t.Errorf("LastRun after skewed write = %v, want %v (clamp failed)", sched.LastRun, t100)
	}
}

func TestSourceConfigRepository_ScheduleCascadeOnConfigDelete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	cfg := &models.SourceConfig{SourceID: "librarything", Label: "Cascade"}
	if err := repo.Create(ctx, cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.SetSchedule(ctx, cfg.ID, "@hourly"); err != nil {
		t.Fatalf("SetSchedule: %v", err)
	}
	if err := repo.Delete(ctx, cfg.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, cfg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSchedule after cascade: got %v, want ErrNotFound", err)
	}
}

func TestSourceConfigRepository_ListWithSchedules(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewSourceConfigRepository(database)
	ctx := context.Background()

	a := &models.SourceConfig{SourceID: "librarything", Label: "A", Enabled: true}
	b := &models.SourceConfig{SourceID: "librarything", Label: "B", Enabled: true}
	if err := repo.Create(ctx, a); err != nil {
		t.Fatalf("Create a: %v", err)
	}
	if err := repo.Create(ctx, b); err != nil {
		t.Fatalf("Create b: %v", err)
	}
	if err := repo.SetSchedule(ctx, a.ID, "@daily"); err != nil {
		t.Fatalf("SetSchedule a: %v", err)
	}

	pairs, err := repo.ListWithSchedules(ctx)
	if err != nil {
		t.Fatalf("ListWithSchedules: %v", err)
	}
	if len(pairs) != 2 {
		t.Fatalf("ListWithSchedules len = %d, want 2", len(pairs))
	}
	var scheduledCount int
	for _, p := range pairs {
		if p.Schedule != nil {
			scheduledCount++
		}
	}
	if scheduledCount != 1 {
		t.Errorf("scheduledCount = %d, want 1", scheduledCount)
	}
}
