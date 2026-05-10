package services

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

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
