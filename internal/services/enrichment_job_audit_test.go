package services

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

type failingEnrichmentAuditRepo struct {
	*db.EnrichmentJobsRepository
	writeErrors      int
	commitFirst      bool
	attempts         int
	completionErr    error
	finalizeErrors   int
	finalizeAttempts int
	finalizeCommits  bool
	sweepErr         error
	sweepAttempts    int
	statusAtSweep    models.EnrichmentJobStatus
}

func (r *failingEnrichmentAuditRepo) MarkJobCompleted(ctx context.Context, jobID int64, status models.EnrichmentJobStatus, lastErr *string) error {
	if err := r.EnrichmentJobsRepository.MarkJobCompleted(ctx, jobID, status, lastErr); err != nil {
		return err
	}
	return r.completionErr
}

func (r *failingEnrichmentAuditRepo) MarkBookProcessed(ctx context.Context, jobID, bookID int64, status models.EnrichmentJobBookStatus, reason string) error {
	r.attempts++
	if r.attempts > r.writeErrors || r.commitFirst {
		if err := r.EnrichmentJobsRepository.MarkBookProcessed(ctx, jobID, bookID, status, reason); err != nil {
			return err
		}
	}
	if r.attempts <= r.writeErrors {
		return errors.New("injected audit write error")
	}
	return nil
}

func TestEnrichmentJobService_CompletionCommitResponseLost(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo := &failingEnrichmentAuditRepo{
		EnrichmentJobsRepository: db.NewEnrichmentJobsRepository(newTestDB(t)),
		completionErr:            errors.New("injected lost completion response"),
	}
	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{1}); err != nil {
		t.Fatal(err)
	}
	enricher := &fakeBookEnricher{}
	svc, _ := newTestEnrichmentService(t, nil, enricher)
	svc.repo = repo
	svc.rootCtx = ctx
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	svc.setBus(bus)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
	defer unsubscribe()

	if err := svc.runOnePending(); err != nil {
		t.Errorf("run pending: %v", err)
	}
	if calls := enricher.callCount(); calls != 1 {
		t.Errorf("enrichment calls = %d, want 1", calls)
	}
	got, err := repo.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.EnrichmentJobStatusCompleted || got.ProcessedBooks != 1 || got.SucceededBooks != 1 {
		t.Errorf("job = %+v, want completed with one success", got)
	}
	wantStatuses := []models.EnrichmentJobStatus{models.EnrichmentJobStatusRunning, models.EnrichmentJobStatusCompleted}
	if statuses := publishedEnrichmentStatuses(t, events); !slices.Equal(statuses, wantStatuses) {
		t.Errorf("advertised statuses = %v, want %v", statuses, wantStatuses)
	}
}

func (r *failingEnrichmentAuditRepo) MarkJobAuditIncomplete(ctx context.Context, jobID int64, cancelled bool, reason string) (models.EnrichmentJobStatus, error) {
	r.finalizeAttempts++
	if r.finalizeAttempts <= r.finalizeErrors {
		if r.finalizeCommits {
			if _, err := r.EnrichmentJobsRepository.MarkJobAuditIncomplete(ctx, jobID, cancelled, reason); err != nil {
				return "", err
			}
		}
		return "", errors.New("injected finalization error")
	}
	return r.EnrichmentJobsRepository.MarkJobAuditIncomplete(ctx, jobID, cancelled, reason)
}

func (r *failingEnrichmentAuditRepo) MarkRemainingSkipped(ctx context.Context, jobID int64) (int, error) {
	r.sweepAttempts++
	job, err := r.GetJob(ctx, jobID)
	if err != nil {
		return 0, err
	}
	r.statusAtSweep = job.Status
	if r.sweepErr != nil {
		return 0, r.sweepErr
	}
	return r.EnrichmentJobsRepository.MarkRemainingSkipped(ctx, jobID)
}

func TestEnrichmentJobService_AuditWriteRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		writeErrors    int
		commitFirst    bool
		cancel         bool
		persistent     bool
		finalizeErrors int
		outcome        models.EnrichmentJobBookStatus
		reason         error
	}{
		{name: "transient review outcome", writeErrors: 1, outcome: models.EnrichmentJobBookStatusSkipped, reason: ErrConflictingEdition},
		{name: "ambiguous commit after cancellation", writeErrors: 1, commitFirst: true, cancel: true, outcome: models.EnrichmentJobBookStatusFailed, reason: errors.New("provider error")},
		{name: "persistent with temporarily unavailable finalization", writeErrors: 99, persistent: true, finalizeErrors: 1, outcome: models.EnrichmentJobBookStatusPending},
		{name: "persistent after cancellation", writeErrors: 99, cancel: true, persistent: true, outcome: models.EnrichmentJobBookStatusPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			database := newTestDB(t)
			repo := &failingEnrichmentAuditRepo{
				EnrichmentJobsRepository: db.NewEnrichmentJobsRepository(database),
				writeErrors:              tc.writeErrors,
				commitFirst:              tc.commitFirst,
				finalizeErrors:           tc.finalizeErrors,
			}
			job := &models.EnrichmentJob{}
			if err := repo.CreateJob(ctx, job, []int64{1}); err != nil {
				t.Fatal(err)
			}

			enricher := &fakeBookEnricher{}
			svc, _ := newTestEnrichmentService(t, nil, enricher)
			svc.repo = repo
			svc.rootCtx = ctx
			svc.cancelCheck = time.Hour
			enricher.fn = func(int64) error {
				if tc.cancel {
					if err := svc.Cancel(ctx, job.ID); err != nil {
						t.Error(err)
					}
				}
				return tc.reason
			}
			bus := eventbus.New()
			t.Cleanup(bus.Close)
			svc.setBus(bus)
			_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
			defer unsubscribe()
			if err := svc.runOnePending(); err != nil {
				t.Fatal(err)
			}
			if calls := enricher.callCount(); calls != 1 {
				t.Errorf("enrichment calls = %d, want 1", calls)
			}
			if repo.attempts < 2 || repo.attempts > 3 {
				t.Errorf("audit attempts = %d, want 2 or 3", repo.attempts)
			}

			got, err := repo.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := models.EnrichmentJobStatusCompleted
			if tc.cancel {
				wantStatus = models.EnrichmentJobStatusCancelled
			} else if tc.persistent {
				wantStatus = models.EnrichmentJobStatusFailed
			}
			if got.Status != wantStatus || got.FinishedAt == nil {
				t.Errorf("terminal job = %+v, want %s with a finish time", got, wantStatus)
			}
			statuses := publishedEnrichmentStatuses(t, events)
			if len(statuses) == 0 || statuses[len(statuses)-1] != wantStatus {
				t.Errorf("advertised statuses = %v, want final status %s", statuses, wantStatus)
			}
			rows, _, err := repo.ListJobBooks(ctx, job.ID, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Status != tc.outcome {
				t.Fatalf("audit rows = %+v, want one %s", rows, tc.outcome)
			}
			if tc.persistent {
				if repo.finalizeAttempts != tc.finalizeErrors+1 {
					t.Errorf("finalization attempts = %d, want %d", repo.finalizeAttempts, tc.finalizeErrors+1)
				}
				if got.ProcessedBooks != 0 || got.LastError == nil ||
					!strings.Contains(*got.LastError, "unknown outcomes") || !strings.Contains(*got.LastError, "retry") {
					t.Errorf("incomplete audit job = %+v, want pending rows and retry guidance", got)
				}
				return
			}
			wantFailed := 0
			if tc.outcome == models.EnrichmentJobBookStatusFailed {
				wantFailed = 1
			}
			if got.ProcessedBooks != 1 || got.FailedBooks != wantFailed || got.SucceededBooks != 0 || got.LastError != nil {
				t.Errorf("recovered audit counters or error = %+v, want one processed and %d failed", got, wantFailed)
			}
			if rows[0].Error == nil || *rows[0].Error != tc.reason.Error() {
				t.Errorf("audit reason = %+v, want %s", rows[0], tc.reason)
			}
		})
	}
}

func TestEnrichmentRestartAfterUnrecordedApplyServiceDBContract(t *testing.T) {
	t.Parallel()

	runServiceDBContract(t, "enrichment_restart_audit", testEnrichmentRestartAfterUnrecordedApply)
}

func testEnrichmentRestartAfterUnrecordedApply(t *testing.T, database *db.DB) {
	t.Helper()

	ctx := t.Context()
	books := db.NewBookRepository(database)
	bookID, err := books.Create(ctx, &models.Book{Title: "Original title"})
	if err != nil {
		t.Fatal(err)
	}
	repo := db.NewEnrichmentJobsRepository(database)
	job := &models.EnrichmentJob{}
	if err := repo.CreateJob(ctx, job, []int64{bookID}); err != nil {
		t.Fatal(err)
	}

	workerCtx, shutdown := context.WithCancel(ctx)
	defer shutdown()
	const appliedTitle = "Enriched title"
	enricher := &fakeBookEnricher{fn: func(id int64) error {
		defer shutdown()
		book, err := books.GetByID(ctx, id)
		if err != nil {
			return err
		}
		book.Title = appliedTitle
		return books.UpdateMetadata(ctx, book)
	}}
	worker, _ := newTestEnrichmentService(t, nil, enricher)
	worker.rootCtx = workerCtx
	worker.repo = &failingEnrichmentAuditRepo{
		EnrichmentJobsRepository: repo,
		writeErrors:              3,
		finalizeErrors:           1,
	}
	if err := worker.runOnePending(); err == nil {
		t.Fatal("run pending succeeded despite audit and finalization write failures")
	}
	before, err := repo.GetJob(ctx, job.ID)
	if err != nil || before.Status != models.EnrichmentJobStatusRunning {
		t.Fatalf("job before restart = %+v, %v, want running", before, err)
	}
	book, err := books.GetByID(ctx, bookID)
	if err != nil || book.Title != appliedTitle {
		t.Fatalf("book before restart = %+v, %v, want applied title", book, err)
	}

	restarted, _ := newTestEnrichmentService(t, nil, enricher)
	restarted.repo = repo
	if err := restarted.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stopCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	defer func() {
		if err := restarted.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	}()
	if err := restarted.runOnePending(); err != nil {
		t.Fatal(err)
	}
	if calls := enricher.callCount(); calls != 1 {
		t.Errorf("enrichment calls before and after restart = %d, want 1", calls)
	}
	after, err := restarted.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != models.EnrichmentJobStatusFailed || after.StartedAt == nil || after.ProcessedBooks != 0 ||
		after.SucceededBooks != 0 || after.FailedBooks != 0 || after.LastError == nil ||
		!strings.Contains(*after.LastError, "before retrying") {
		t.Errorf("restarted job = %+v, want failed with unknown outcome and retry guidance", after)
	}
	book, err = books.GetByID(ctx, bookID)
	if err != nil || book.Title != appliedTitle {
		t.Errorf("book after restart = %+v, %v, want the applied title preserved", book, err)
	}
	rows, _, err := restarted.ListJobBooks(ctx, job.ID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != models.EnrichmentJobBookStatusPending || rows[0].ProcessedAt != nil {
		t.Errorf("restarted audit = %+v, want one unrecorded outcome", rows)
	}
}

func TestEnrichmentJobService_CancelledAuditSweepFailure(t *testing.T) {
	t.Parallel()
	sweepErr := errors.New("injected cancellation sweep failure")
	for _, tc := range []struct {
		name            string
		apiCancel       bool
		finalizeErrors  int
		finalizeCommits bool
	}{
		{name: "API cancellation", apiCancel: true},
		{name: "service shutdown"},
		{name: "API cancellation still publishes on failed diagnostic", apiCancel: true, finalizeErrors: 1},
		{name: "shutdown remains eligible for restart repair on failed diagnostic", finalizeErrors: 1},
		{name: "shutdown diagnostic commit response lost", finalizeErrors: 1, finalizeCommits: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			repo := &failingEnrichmentAuditRepo{
				EnrichmentJobsRepository: db.NewEnrichmentJobsRepository(newTestDB(t)),
				finalizeErrors:           tc.finalizeErrors,
				finalizeCommits:          tc.finalizeCommits,
				sweepErr:                 sweepErr,
			}
			bookIDs := []int64{1}
			if !tc.apiCancel {
				bookIDs = append(bookIDs, 2)
			}
			job := &models.EnrichmentJob{}
			if err := repo.CreateJob(ctx, job, bookIDs); err != nil {
				t.Fatal(err)
			}

			enricher := &fakeBookEnricher{}
			svc, _ := newTestEnrichmentService(t, nil, enricher)
			svc.repo = repo
			svc.rootCtx = ctx
			svc.cancelCheck = time.Hour
			svc.workerLimit = 1
			svc.stopCh = make(chan struct{})
			enricher.fn = func(bookID int64) error {
				if bookID == 1 {
					if tc.apiCancel {
						if err := svc.Cancel(ctx, job.ID); err != nil {
							t.Error(err)
						}
					} else {
						close(svc.stopCh)
					}
				}
				return nil
			}
			bus := eventbus.New()
			t.Cleanup(bus.Close)
			svc.setBus(bus)
			_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
			defer unsubscribe()

			if err := svc.runOnePending(); !errors.Is(err, sweepErr) {
				t.Errorf("run pending error = %v, want %v", err, sweepErr)
			}
			if repo.sweepAttempts != 1 || repo.finalizeAttempts != 1 || enricher.callCount() != 1 {
				t.Errorf("sweep, diagnostic, and enrichment calls = %d, %d, %d, want 1 each", repo.sweepAttempts, repo.finalizeAttempts, enricher.callCount())
			}
			wantSweepStatus := models.EnrichmentJobStatusRunning
			if tc.apiCancel {
				wantSweepStatus = models.EnrichmentJobStatusCancelled
			}
			if repo.statusAtSweep != wantSweepStatus {
				t.Errorf("status at cancellation sweep = %s, want %s", repo.statusAtSweep, wantSweepStatus)
			}
			got, err := repo.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := models.EnrichmentJobStatusCancelled
			wantDiagnostic := tc.finalizeErrors == 0 || tc.finalizeCommits
			if !tc.apiCancel && !wantDiagnostic {
				wantStatus = models.EnrichmentJobStatusRunning
			}
			if got.Status != wantStatus || got.ProcessedBooks != 1 {
				t.Errorf("job status and processed count = %s and %d, want %s and 1", got.Status, got.ProcessedBooks, wantStatus)
			}
			if wantDiagnostic {
				if got.LastError == nil || !strings.Contains(*got.LastError, "unknown outcomes") || !strings.Contains(*got.LastError, "retry") {
					t.Errorf("job diagnostic = %v, want unknown outcome and retry guidance", got.LastError)
				}
			} else if got.LastError != nil {
				t.Errorf("job diagnostic unexpectedly persisted: %s", *got.LastError)
			}
			if !tc.apiCancel {
				rows, _, err := repo.ListJobBooks(ctx, job.ID, 10, 0)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 2 || rows[1].Status != models.EnrichmentJobBookStatusPending {
					t.Errorf("audit rows = %+v, want second book pending", rows)
				}
			}
			wantStatuses := []models.EnrichmentJobStatus{models.EnrichmentJobStatusRunning}
			if wantStatus.IsTerminal() {
				wantStatuses = append(wantStatuses, wantStatus)
			}
			if tc.apiCancel {
				wantStatuses = append(wantStatuses, models.EnrichmentJobStatusCancelled)
			}
			if statuses := publishedEnrichmentStatuses(t, events); !slices.Equal(statuses, wantStatuses) {
				t.Errorf("advertised statuses = %v, want %v", statuses, wantStatuses)
			}
			if wantStatus == models.EnrichmentJobStatusRunning {
				repaired, err := repo.RepairOrphans(ctx)
				if err != nil || repaired != 1 {
					t.Fatalf("restart repaired %d jobs, error = %v, want one repaired job", repaired, err)
				}
				rows, _, err := repo.ListJobBooks(ctx, job.ID, 10, 0)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 2 || rows[0].Status != models.EnrichmentJobBookStatusSucceeded || rows[1].Status != models.EnrichmentJobBookStatusPending {
					t.Errorf("audit rows after restart repair = %+v, want first book succeeded and second unrecorded", rows)
				}
			}
		})
	}
}

func publishedEnrichmentStatuses(t *testing.T, events <-chan eventbus.Event) []models.EnrichmentJobStatus {
	t.Helper()
	var statuses []models.EnrichmentJobStatus
	for len(events) > 0 {
		event := <-events
		if event.Action != eventbus.ActionStatus {
			continue
		}
		var payload struct {
			Status models.EnrichmentJobStatus `json:"status"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, payload.Status)
	}
	return statuses
}
