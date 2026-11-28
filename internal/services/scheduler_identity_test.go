package services

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

func TestSchedulerTickRejectsReusedCalibreSchedule(t *testing.T) {
	t.Parallel()

	for _, phase := range []string{"before dispatch", "before sync admission", "after runner success"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			database := newSchedulerIdentityDB(t)
			repo := db.NewCalibreRepository(database)
			original := seedSchedulerIdentity(t, repo, "original")
			replace := func() {
				t.Helper()
				if err := repo.DeleteLibrary(ctx, original.LibraryID); err != nil {
					t.Fatal(err)
				}
				replacement := seedSchedulerIdentity(t, repo, "replacement")
				assertScheduleIDsReused(t, original, replacement)
			}

			fake := newFakeRunner()
			calls := 0
			fake.fn = func(context.Context, int64) error {
				calls++
				if phase == "after runner success" {
					replace()
				}
				return nil
			}
			var runner Runner = fake
			if phase == "before sync admission" {
				syncService := NewCalibreSyncService(repo, db.NewBookRepository(database),
					db.NewAuthorRepository(database), db.NewTagRepository(database),
					db.NewBookFormatRepository(database), calibre.NewHasher()).
					WithEditions(db.NewEditionsRepository(database))
				syncService.SetReaderOpenerForTest(func(string) (CalibreReaderForTest, error) {
					t.Error("retired timer opened the replacement's Calibre database")
					return nil, context.Canceled
				})
				runner = NewSyncRunner(syncService)
			}
			scheduler, err := NewSchedulerService(repo, runner, nil, testLogger())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = scheduler.Stop() })
			bus := eventbus.New()
			scheduler.setBus(bus)
			_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
			defer unsubscribe()

			if phase != "after runner success" {
				replace()
			}
			scheduler.runTick(original)
			if phase == "before dispatch" && calls != 0 {
				t.Errorf("stale tick started %d syncs for the replacement", calls)
			}
			if phase == "after runner success" && calls != 1 {
				t.Errorf("original runner calls = %d, want 1", calls)
			}
			if phase == "before sync admission" {
				_, count, err := repo.ListSyncLogs(ctx, original.LibraryID, 1, 0)
				if err != nil || count != 0 {
					t.Errorf("replacement sync logs = %d, err = %v, want no logs", count, err)
				}
			}
			replacement, err := repo.GetSchedule(ctx, original.ID)
			if err != nil {
				t.Fatal(err)
			}
			if replacement.LastRunAt != nil || replacement.LastStatus != nil ||
				replacement.LastError != nil || replacement.NextRunAt != nil {
				t.Errorf("stale tick changed the replacement schedule: %+v", replacement)
			}
			select {
			case event := <-events:
				t.Errorf("stale tick published a schedule event: %+v", event)
			default:
			}
		})
	}
}

func newSchedulerIdentityDB(t *testing.T) *db.DB {
	t.Helper()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "catalog.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(t.Context(), database.Writer()); err != nil {
		t.Fatal(err)
	}
	return database
}

func seedSchedulerIdentity(t *testing.T, repo *db.CalibreRepository, name string) models.CalibreSchedule {
	t.Helper()

	ctx := t.Context()
	libraryID, err := repo.CreateLibrary(ctx, &models.CalibreLibrary{
		Name: name, LibraryPath: filepath.Join(t.TempDir(), name), IsActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	interval := int64(60)
	schedule := models.CalibreSchedule{
		LibraryID: libraryID, Kind: models.ScheduleKindSync, Enabled: true,
		IntervalSeconds: &interval, CreatedAt: models.FromUnixMilli(1000),
	}
	if err := repo.CreateSchedule(ctx, &schedule); err != nil {
		t.Fatal(err)
	}
	return schedule
}

func assertScheduleIDsReused(t *testing.T, original, replacement models.CalibreSchedule) {
	t.Helper()

	if replacement.ID != original.ID || replacement.LibraryID != original.LibraryID {
		t.Fatalf("replacement IDs = %d/%d, want reuse of %d/%d", replacement.LibraryID,
			replacement.ID, original.LibraryID, original.ID)
	}
}

type scheduleIdentityRepo struct {
	scheduleRepo
	afterWrite  func()
	afterRead   func()
	afterUpdate func()
	listError   error
	readError   error
}

func (r *scheduleIdentityRepo) GetSchedule(ctx context.Context, id int64) (*models.CalibreSchedule, error) {
	if r.readError != nil {
		return nil, r.readError
	}
	schedule, err := r.scheduleRepo.GetSchedule(ctx, id)
	if err == nil && r.afterRead != nil {
		r.afterRead()
	}
	return schedule, err
}

func (r *scheduleIdentityRepo) UpdateSchedule(ctx context.Context, schedule *models.CalibreSchedule) error {
	if err := r.scheduleRepo.UpdateSchedule(ctx, schedule); err != nil {
		return err
	}
	if r.afterUpdate != nil {
		r.afterUpdate()
	}
	return nil
}

func (r *scheduleIdentityRepo) UpdateScheduleTick(ctx context.Context, id int64, generation string,
	at models.UnixTime, next *models.UnixTime, status string, lastError *string) error {
	if err := r.scheduleRepo.UpdateScheduleTick(ctx, id, generation, at, next, status, lastError); err != nil {
		return err
	}
	if r.afterWrite != nil {
		r.afterWrite()
	}
	return nil
}

func (r *scheduleIdentityRepo) ListEnabledSchedules(ctx context.Context) ([]models.CalibreSchedule, error) {
	if r.listError != nil {
		return nil, r.listError
	}
	return r.scheduleRepo.ListEnabledSchedules(ctx)
}

func TestSchedulerOrdersRunnerAdmissionBeforeDeletion(t *testing.T) {
	t.Parallel()

	for _, kind := range []models.ScheduleKind{models.ScheduleKindSync, models.ScheduleKindBackup} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			assertSchedulerOrdersRunnerAdmission(t, kind)
		})
	}
}

func assertSchedulerOrdersRunnerAdmission(t *testing.T, kind models.ScheduleKind) {
	t.Helper()

	ctx := t.Context()
	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	schedule := seedSchedulerIdentity(t, repo, "scheduled-source")
	bus := eventbus.New()
	var syncRunner, backupRunner Runner
	if kind == models.ScheduleKindBackup {
		schedule.Kind = kind
		if err := repo.CreateSchedule(ctx, &schedule); err != nil {
			t.Fatal(err)
		}
		service := NewMegaBackupService(db.NewMegaBackupRepository(database), backup.NewMegaLibraryEngine(), db.NewConfigRepository(database), WithBus(bus))
		if err := service.SaveConfig(ctx, &models.MegaBackupConfig{
			SourcePath: t.TempDir(), DestinationPath: t.TempDir(),
		}); err != nil {
			t.Fatal(err)
		}
		backupRunner = NewBackupRunner(service)
	} else {
		service := NewCalibreSyncService(repo, db.NewBookRepository(database),
			db.NewAuthorRepository(database), db.NewTagRepository(database),
			db.NewBookFormatRepository(database), calibre.NewHasher(), WithBus(bus)).
			WithEditions(db.NewEditionsRepository(database))
		service.SetReaderOpenerForTest(func(string) (CalibreReaderForTest, error) {
			return nil, context.Canceled
		})
		syncRunner = NewSyncRunner(service)
	}

	checked, start := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(start) })
	defer release()
	wrapped := &scheduleIdentityRepo{scheduleRepo: repo, afterRead: func() {
		close(checked)
		<-start
	}}
	scheduler, err := newSchedulerServiceInternal(wrapped, syncRunner, backupRunner, testLogger(), SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	scheduler.setBus(bus)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules, eventbus.TopicJobs}, 4)
	defer unsubscribe()

	tickDone := make(chan struct{})
	go func() {
		defer close(tickDone)
		scheduler.runTick(schedule)
	}()
	select {
	case <-checked:
	case <-tickDone:
		t.Fatal("tick stopped before checking the schedule")
	}

	// If the read is outside the lifecycle lock, finish deleting the
	// schedule before allowing the tick to create a job.
	earlyDeletion := scheduler.reloadMu.TryLock()
	if earlyDeletion {
		scheduler.reloadMu.Unlock()
	}
	deleted := make(chan error, 1)
	go func() { deleted <- scheduler.DeleteScheduleForLibrary(ctx, schedule.LibraryID, schedule.ID) }()
	if earlyDeletion {
		if err := <-deleted; err != nil {
			t.Fatal(err)
		}
	}
	release()
	<-tickDone
	if !earlyDeletion {
		if err := <-deleted; err != nil {
			t.Fatal(err)
		}
	}

	var jobStarted, scheduleDeleted uint64
	for len(events) > 0 {
		event := <-events
		switch {
		case event.Topic == eventbus.TopicJobs && event.Action == eventbus.ActionCreated:
			jobStarted = event.Sequence
		case event.Topic == eventbus.TopicSchedules && event.Action == eventbus.ActionDeleted:
			scheduleDeleted = event.Sequence
		}
	}
	if jobStarted == 0 || scheduleDeleted == 0 || jobStarted >= scheduleDeleted {
		t.Fatalf("job start sequence = %d, schedule deletion = %d; want start ordered before delete", jobStarted, scheduleDeleted)
	}

	scheduler.runTick(schedule)
	select {
	case event := <-events:
		t.Errorf("deleted schedule produced an event on its next tick: %+v", event)
	default:
	}
}

func TestSchedulerOrdersRunnerAdmissionBeforeDisable(t *testing.T) {
	t.Parallel()

	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	original := seedSchedulerIdentity(t, repo, "scheduled-source")

	checked, allowStart := make(chan struct{}), make(chan struct{})
	releaseStart := sync.OnceFunc(func() { close(allowStart) })
	defer releaseStart()
	scanning, allowFinish := make(chan struct{}), make(chan struct{})
	releaseFinish := sync.OnceFunc(func() { close(allowFinish) })
	defer releaseFinish()

	service := NewCalibreSyncService(repo, db.NewBookRepository(database),
		db.NewAuthorRepository(database), db.NewTagRepository(database),
		db.NewBookFormatRepository(database), calibre.NewHasher()).
		WithEditions(db.NewEditionsRepository(database))
	service.SetReaderOpenerForTest(func(string) (CalibreReaderForTest, error) {
		close(scanning)
		<-allowFinish
		return nil, context.Canceled
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	// Inspect the durable start at the exact point the schedule edit commits,
	// before the scheduler can reload or publish its update event.
	atCommit := make(chan error, 1)
	wrapped := &scheduleIdentityRepo{
		scheduleRepo: repo,
		afterRead: sync.OnceFunc(func() {
			close(checked)
			<-allowStart
		}),
		afterUpdate: func() {
			logs, _, err := repo.ListSyncLogs(ctx, original.LibraryID, 1, 0)
			if err == nil && (len(logs) != 1 || logs[0].Status != "running") {
				err = errors.New("disable committed before the tick's running sync log")
			}
			atCommit <- err
		},
	}
	scheduler, err := newSchedulerServiceInternal(wrapped, NewSyncRunner(service), nil, testLogger(), SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	tickDone := make(chan struct{})
	go func() {
		defer close(tickDone)
		scheduler.runTick(original)
	}()
	select {
	case <-checked:
	case <-tickDone:
		t.Fatal("tick stopped before checking the schedule")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	disabled := make(chan error, 1)
	disabling := make(chan struct{})
	go func() {
		schedule := original
		schedule.Enabled = false
		close(disabling)
		disabled <- scheduler.UpdateSchedule(ctx, &schedule)
	}()
	<-disabling
	select {
	case err := <-atCommit:
		t.Errorf("disable committed while admission was paused: %v", err)
	case <-time.After(250 * time.Millisecond):
		// The concurrent edit must wait until admission can create its log.
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	releaseStart()

	select {
	case <-scanning:
	case <-tickDone:
		t.Fatal("admitted tick did not reach its scan")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case err := <-disabled:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("disable could not finish while the sync scan was paused")
	}
	select {
	case err := <-atCommit:
		if err != nil {
			t.Error(err)
		}
	default:
		// An early commit was already reported above.
	}
	releaseFinish()
	select {
	case <-tickDone:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	scheduler.runTick(original)
	if _, count, err := repo.ListSyncLogs(ctx, original.LibraryID, 1, 0); err != nil || count != 1 {
		t.Errorf("disabled schedule sync logs = %d, err = %v; want only the admitted run", count, err)
	}
}

func TestSchedulerOrdersTickStatusBeforeDeletion(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"registration", "schedule", "scoped schedule"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			database := newSchedulerIdentityDB(t)
			repo := db.NewCalibreRepository(database)
			original := seedSchedulerIdentity(t, repo, "original")
			committed, publish := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(publish) })
			defer release()
			wrapped := &scheduleIdentityRepo{scheduleRepo: repo, afterWrite: func() {
				close(committed)
				<-publish
			}}
			scheduler, err := newSchedulerServiceInternal(wrapped, newFakeRunner(), nil, testLogger(), SchedulerConfig{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = scheduler.Stop() })
			syncService := NewCalibreSyncService(repo, db.NewBookRepository(database),
				db.NewAuthorRepository(database), db.NewTagRepository(database),
				db.NewBookFormatRepository(database), calibre.NewHasher()).
				WithScheduler(scheduler)
			bus := eventbus.New()
			scheduler.setBus(bus)
			syncService.setBus(bus)
			_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules, eventbus.TopicCalibreLibraries}, 2)
			defer unsubscribe()

			tickDone := make(chan struct{})
			go func() {
				defer close(tickDone)
				scheduler.runTick(original)
			}()
			select {
			case <-committed:
			case <-tickDone:
				t.Fatal("tick ended before committing its status")
			}

			// If writeback has released the lifecycle lock too early, force
			// the deletion into the exact interval before status publication.
			earlyDeletion := scheduler.reloadMu.TryLock()
			if earlyDeletion {
				scheduler.reloadMu.Unlock()
			}

			deleteDone := make(chan error, 1)
			go func() {
				switch target {
				case "registration":
					deleteDone <- syncService.DeleteLibrary(ctx, original.LibraryID)
				case "schedule":
					deleteDone <- scheduler.DeleteSchedule(ctx, original.ID)
				case "scoped schedule":
					deleteDone <- scheduler.DeleteScheduleForLibrary(ctx, original.LibraryID, original.ID)
				}
			}()

			if earlyDeletion {
				if err := <-deleteDone; err != nil {
					t.Fatal(err)
				}
			}
			release()
			<-tickDone
			if !earlyDeletion {
				if err := <-deleteDone; err != nil {
					t.Fatal(err)
				}
			}

			for _, want := range []string{eventbus.ActionStatus, eventbus.ActionDeleted} {
				select {
				case event := <-events:
					if event.Action != want {
						t.Errorf("event action = %q, want %q", event.Action, want)
					}
				default:
					t.Errorf("missing %q event", want)
				}
			}
		})
	}
}

func TestCalibreRegistrationRetiresTimersWithoutReload(t *testing.T) {
	t.Parallel()

	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	original := seedSchedulerIdentity(t, repo, "removed")
	unrelated := seedSchedulerIdentity(t, repo, "retained")
	wrapped := &scheduleIdentityRepo{scheduleRepo: repo}
	scheduler, err := newSchedulerServiceInternal(wrapped, newFakeRunner(), nil, testLogger(), SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	syncService := NewCalibreSyncService(repo, db.NewBookRepository(database),
		db.NewAuthorRepository(database), db.NewTagRepository(database),
		db.NewBookFormatRepository(database), calibre.NewHasher()).
		WithScheduler(scheduler)
	ctx := t.Context()
	if err := scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if scheduler.JobCount() != 2 {
		t.Fatalf("registered %d timers, want 2", scheduler.JobCount())
	}
	retained := scheduler.jobs[unrelated.ID].job.ID()
	wrapped.listError = errors.New("list schedules unavailable")
	if err := syncService.DeleteLibrary(ctx, original.LibraryID); err != nil {
		t.Fatal(err)
	}
	jobs := scheduler.scheduler.Jobs()
	if len(jobs) != 1 || jobs[0].ID() != retained {
		t.Errorf("active timers after registration removal = %v, want just %s", jobs, retained)
	}
}

func TestSchedulerUpdatePersistsWhenReloadFails(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := db.NewCalibreRepository(newSchedulerIdentityDB(t))
	schedule := seedSchedulerIdentity(t, repo, "update-reload")
	wrapped := &scheduleIdentityRepo{scheduleRepo: repo}
	scheduler := newTestScheduler(t, wrapped, newFakeRunner(), nil)
	if err := scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := scheduler.JobCount(); got != 1 {
		t.Fatalf("initial timers = %d, want 1", got)
	}
	bus := eventbus.New()
	scheduler.setBus(bus)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
	defer unsubscribe()

	schedule.Enabled = false
	listError := errors.New("list schedules unavailable")
	wrapped.listError = listError
	if err := scheduler.UpdateSchedule(ctx, &schedule); !errors.Is(err, listError) {
		t.Fatalf("update error = %v, want reload error %v", err, listError)
	}
	persisted, err := repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Enabled {
		t.Error("schedule stayed enabled in the database after the edit")
	}
	select {
	case event := <-events:
		t.Errorf("failed reload published an update event: %+v", event)
	default:
	}

	wrapped.listError = nil
	if err := scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := scheduler.JobCount(); got != 0 {
		t.Errorf("timers after recovery = %d, want 0", got)
	}
}

func TestSchedulerReloadReplacesTimerWithIdenticalCadence(t *testing.T) {
	t.Parallel()

	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	original := seedSchedulerIdentity(t, repo, "original")
	scheduler, err := NewSchedulerService(repo, newFakeRunner(), nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	ctx := t.Context()
	if err := scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	oldTimer := scheduler.jobs[original.ID].job.ID()

	if err := repo.DeleteLibrary(ctx, original.LibraryID); err != nil {
		t.Fatal(err)
	}
	replacement := seedSchedulerIdentity(t, repo, "replacement")
	assertScheduleIDsReused(t, original, replacement)
	if err := scheduler.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	jobs := scheduler.scheduler.Jobs()
	newTimer := scheduler.jobs[replacement.ID]
	if len(jobs) != 1 || jobs[0].ID() == oldTimer || jobs[0].ID() != newTimer.job.ID() ||
		newTimer.generation != replacement.Generation {
		t.Errorf("timers after replacement = %v, want exactly one new timer for the replacement generation", jobs)
	}
}

func TestSchedulerWritesOnlyAfterEligibilityCheckSucceeds(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	schedule := seedSchedulerIdentity(t, repo, "scheduled-source")
	disabled := schedule
	disabled.Enabled = false
	if err := repo.UpdateSchedule(ctx, &disabled); err != nil {
		t.Fatal(err)
	}

	wrapped := &scheduleIdentityRepo{scheduleRepo: repo, readError: context.DeadlineExceeded}
	runner := newFakeRunner()
	runner.fn = func(context.Context, int64) error { return context.DeadlineExceeded }
	scheduler, err := newSchedulerServiceInternal(wrapped, runner, nil, testLogger(), SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	bus := eventbus.New()
	scheduler.setBus(bus)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
	defer unsubscribe()

	scheduler.runTick(schedule)
	stored, err := repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastStatus != nil || stored.LastRunAt != nil || stored.LastError != nil || stored.NextRunAt != nil {
		t.Errorf("uncertain eligibility changed the schedule: %+v", stored)
	}
	select {
	case event := <-events:
		t.Errorf("uncertain eligibility emitted a status event: %+v", event)
	default:
	}

	// The same deadline error from the runner is recorded once eligibility
	// has been verified.
	if err := repo.UpdateSchedule(ctx, &schedule); err != nil {
		t.Fatal(err)
	}
	wrapped.readError = nil
	scheduler.runTick(schedule)
	stored, err = repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastStatus == nil || *stored.LastStatus != models.ScheduleStatusFailure ||
		stored.LastError == nil || *stored.LastError != context.DeadlineExceeded.Error() {
		t.Errorf("eligible schedule did not record its runner's deadline: %+v", stored)
	}
	select {
	case event := <-events:
		if event.Action != eventbus.ActionStatus {
			t.Errorf("eligible schedule event = %+v, want status", event)
		}
	default:
		t.Error("eligible schedule emitted no status event")
	}
}

func TestSchedulerSkipsDisabledBackupWithInvalidConfig(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	database := newSchedulerIdentityDB(t)
	repo := db.NewCalibreRepository(database)
	schedule := seedSchedulerIdentity(t, repo, "backup-source")
	schedule.Kind = models.ScheduleKindBackup
	if err := repo.CreateSchedule(ctx, &schedule); err != nil {
		t.Fatal(err)
	}
	disabled := schedule
	disabled.Enabled = false
	if err := repo.UpdateSchedule(ctx, &disabled); err != nil {
		t.Fatal(err)
	}

	service := NewMegaBackupService(db.NewMegaBackupRepository(database), backup.NewMegaLibraryEngine(), db.NewConfigRepository(database))
	scheduler, err := NewSchedulerService(repo, nil, NewBackupRunner(service), testLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })
	bus := eventbus.New()
	scheduler.setBus(bus)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
	defer unsubscribe()

	scheduler.runTick(schedule)
	stored, err := repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastStatus != nil || stored.LastRunAt != nil || stored.LastError != nil {
		t.Errorf("disabled schedule recorded an ineligible tick: %+v", stored)
	}
	select {
	case event := <-events:
		t.Errorf("disabled schedule emitted an ineligible status: %+v", event)
	default:
	}

	if err := repo.UpdateSchedule(ctx, &schedule); err != nil {
		t.Fatal(err)
	}
	scheduler.runTick(schedule)
	stored, err = repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastStatus == nil || *stored.LastStatus != models.ScheduleStatusFailure || stored.LastError == nil {
		t.Errorf("enabled schedule did not record its configuration failure: %+v", stored)
	}
}
