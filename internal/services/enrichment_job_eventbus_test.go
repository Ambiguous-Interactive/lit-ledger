package services

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

func TestEnrichmentJobService_StartupRepairRecoveryInvalidatesJobs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		initialCommit bool
	}{
		{name: "repairs running orphan on retry"},
		{name: "confirms recovery after ambiguous commit", initialCommit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				bus := eventbus.New()
				defer bus.Close()
				enricher := &fakeBookEnricher{}
				svc, repo := newTestEnrichmentService(t, nil, enricher)
				svc.setBus(bus)
				ctx := t.Context()
				job := &models.EnrichmentJob{}
				if err := repo.CreateJob(ctx, job, []int64{1, 2}); err != nil {
					t.Fatal(err)
				}
				if err := repo.MarkRunning(ctx, job.ID); err != nil {
					t.Fatal(err)
				}
				if err := repo.MarkBookProcessed(ctx, job.ID, 1, models.EnrichmentJobBookStatusSucceeded, ""); err != nil {
					t.Fatal(err)
				}

				unavailable := errors.New("repair result unavailable")
				initialAttempt := true
				svc.repo = &enrichmentStartupRepairRepo{
					fakeEnrichmentRepo: repo,
					repair: func(ctx context.Context) (int, error) {
						if !initialAttempt {
							return repo.RepairOrphans(ctx)
						}
						initialAttempt = false
						if tc.initialCommit {
							if _, err := repo.RepairOrphans(ctx); err != nil {
								return 0, err
							}
						}
						return 0, unavailable
					},
				}
				if err := svc.Start(ctx); !errors.Is(err, unavailable) {
					t.Fatalf("Start error = %v, want %v", err, unavailable)
				}
				defer func() {
					if err := svc.Stop(ctx); err != nil {
						t.Errorf("Stop: %v", err)
					}
				}()
				_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
				defer unsubscribe()

				time.Sleep(2 * svc.pollInterval)
				synctest.Wait()
				got, err := repo.GetJob(ctx, job.ID)
				if err != nil || got.Status != models.EnrichmentJobStatusFailed || got.LastError == nil ||
					got.ProcessedBooks != 1 || got.SucceededBooks != 1 || enricher.callCount() != 0 {
					t.Errorf("repaired job = %+v, %v, want failed with one recorded outcome and no replay", got, err)
				}
				pending, err := repo.ListPendingBookIDs(ctx, job.ID)
				if err != nil || !reflect.DeepEqual(pending, []int64{2}) {
					t.Errorf("pending audit books = %v, %v, want unrecorded book 2", pending, err)
				}
				select {
				case evt := <-events:
					if evt.Topic != eventbus.TopicJobs || evt.Action != eventbus.ActionUpdated ||
						evt.Resource != nil || len(evt.Payload) != 0 ||
						!invalidateContains(evt.Invalidate, []string{"enrichment-jobs"}) ||
						!invalidateContains(evt.Invalidate, []string{"activity"}) {
						t.Errorf("recovery event = %+v, want only enrichment and activity invalidation", evt)
					}
				default:
					t.Error("no invalidation event after successful repair retry")
				}
				if publishes := bus.Stats().Publishes; publishes != 1 {
					t.Errorf("published events = %d, want one recovery invalidation", publishes)
				}
			})
		})
	}
}

// invalidateContains reports whether the given Invalidate list contains
// `target` as one of its [][]string entries. Sequence-equal compare via
// reflect.DeepEqual so the test does not depend on insertion order.
func invalidateContains(invalidate [][]string, target []string) bool {
	for _, key := range invalidate {
		if reflect.DeepEqual(key, target) {
			return true
		}
	}
	return false
}

// TestEnrichmentJobService_EmitsCreatedAndProgress verifies that
// Enqueue emits TopicJobs ActionCreated and that a successful
// per-book outcome emits ActionProgress on the bus.
func TestEnrichmentJobService_EmitsCreatedAndProgress(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, ch, cancel := bus.Subscribe([]string{eventbus.TopicJobs}, 16)
	defer cancel()

	enricher := &fakeBookEnricher{}
	svc, _ := newTestEnrichmentService(t, []int64{11, 22}, enricher)
	svc.setBus(bus)

	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, c := context.WithTimeout(context.Background(), 2*time.Second)
		defer c()
		_ = svc.Stop(stopCtx)
	})

	jobID, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if jobID == 0 {
		t.Fatalf("expected nonzero job id")
	}

	gotCreated := false
	gotProgress := false
	gotStatus := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !(gotCreated && gotProgress && gotStatus) {
		select {
		case evt, ok := <-ch:
			if !ok {
				t.Fatal("channel closed unexpectedly")
			}
			if evt.Topic != eventbus.TopicJobs {
				continue
			}
			switch evt.Action {
			case eventbus.ActionCreated:
				gotCreated = true
			case eventbus.ActionProgress:
				gotProgress = true
			case eventbus.ActionStatus:
				gotStatus = true
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !gotCreated {
		t.Errorf("missing ActionCreated frame")
	}
	if !gotProgress {
		t.Errorf("missing ActionProgress frame")
	}
	if !gotStatus {
		t.Errorf("missing ActionStatus frame")
	}
}

// TestPublishStatus_TerminalIncludesBooksKey pins CLAUDE.md rule 26:
// every terminal job-status frame MUST carry both `["books"]` and
// `["enrichment-jobs", "active"]` in its Invalidate list so the
// Library grid (and the active-job query) catch up after bulk runs
// whose per-row TopicBooks frames were shed under backpressure.
func TestPublishStatus_TerminalIncludesBooksKey(t *testing.T) {
	t.Parallel()
	terminalCases := []struct {
		name   string
		status models.EnrichmentJobStatus
	}{
		{"completed", models.EnrichmentJobStatusCompleted},
		{"failed", models.EnrichmentJobStatusFailed},
		{"cancelled", models.EnrichmentJobStatusCancelled},
	}
	for _, tc := range terminalCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bus := eventbus.New()
			t.Cleanup(bus.Close)
			_, ch, cancel := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
			defer cancel()

			svc := &EnrichmentJobService{}
			svc.setBus(bus)

			svc.publishStatus(int64(42), string(tc.status))

			evt, ok := drainTopic(t, ch, eventbus.TopicJobs, eventbus.ActionStatus, 2*time.Second)
			if !ok {
				t.Fatalf("no ActionStatus frame for status %q", tc.status)
			}
			if !invalidateContains(evt.Invalidate, []string{"books"}) {
				t.Errorf("Invalidate %v missing [\"books\"] for terminal status %q", evt.Invalidate, tc.status)
			}
			if !invalidateContains(evt.Invalidate, []string{"enrichment-jobs", "active"}) {
				t.Errorf("Invalidate %v missing [\"enrichment-jobs\",\"active\"] for terminal status %q", evt.Invalidate, tc.status)
			}
		})
	}
}

// TestPublishStatus_NonTerminalDoesNotIncludeBooksKey pins the
// inverse: a non-terminal status (queued, running) must NOT trigger a
// global books refetch. Re-fetching the entire Library while a job is
// mid-flight is expensive and pointless — the per-row TopicBooks
// frames cover the in-flight rewrites.
func TestPublishStatus_NonTerminalDoesNotIncludeBooksKey(t *testing.T) {
	t.Parallel()
	nonTerminalCases := []struct {
		name   string
		status models.EnrichmentJobStatus
	}{
		{"queued", models.EnrichmentJobStatusQueued},
		{"running", models.EnrichmentJobStatusRunning},
	}
	for _, tc := range nonTerminalCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bus := eventbus.New()
			t.Cleanup(bus.Close)
			_, ch, cancel := bus.Subscribe([]string{eventbus.TopicJobs}, 8)
			defer cancel()

			svc := &EnrichmentJobService{}
			svc.setBus(bus)

			svc.publishStatus(int64(73), string(tc.status))

			evt, ok := drainTopic(t, ch, eventbus.TopicJobs, eventbus.ActionStatus, 2*time.Second)
			if !ok {
				t.Fatalf("no ActionStatus frame for status %q", tc.status)
			}
			if invalidateContains(evt.Invalidate, []string{"books"}) {
				t.Errorf("Invalidate %v unexpectedly contains [\"books\"] for non-terminal status %q", evt.Invalidate, tc.status)
			}
		})
	}
}
