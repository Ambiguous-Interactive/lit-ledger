// Package services enrichment_apply_activity_attrs_test.go pins the
// activity-correlation invariant for the bulk enrichment pipeline:
// every per-book EnrichAndApplyBook call MUST receive a ctx wrapped by
// [WithActivity] so downstream log/span emissions land on the
// `/activity/enrichment_job/<jobID>` drill-down route.
//
// Test strategy: stub the per-book enricher with a recorder that
// captures the ctx of every invocation. Run a small bulk job through
// the production EnrichmentJobService. Assert every captured ctx
// resolves an activity ref whose Kind==enrichment_job and whose ID
// matches the job ID.
package services

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// activityRecordingEnricher captures the ctx of every EnrichAndApplyBook
// call so a test can assert the per-book ctx carries the canonical
// activity correlation ref.
type activityRecordingEnricher struct {
	mu    sync.Mutex
	refs  []ActivityRef
	calls int
}

func (r *activityRecordingEnricher) EnrichAndApplyBook(ctx context.Context, _ int64, _ BulkApplyPolicy) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if ref, ok := ActivityFromContext(ctx); ok {
		r.refs = append(r.refs, ref)
	} else {
		// Stamp a sentinel zero-ref so the assertion can distinguish
		// "ctx had no activity" from "no calls at all".
		r.refs = append(r.refs, ActivityRef{})
	}
	return nil, nil
}

func (r *activityRecordingEnricher) ResolveBulkApplyPolicy(_ context.Context) BulkApplyPolicy {
	return BulkApplyPolicy{}
}

func (r *activityRecordingEnricher) snapshot() []ActivityRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ActivityRef, len(r.refs))
	copy(out, r.refs)
	return out
}

// TestEnrichmentJob_PerBookCtxCarriesActivityRef pins the runJob ➜
// processOne ➜ EnrichAndApplyBook ctx-propagation contract: every
// per-book call MUST see the activity ref so downstream emissions
// (slog records inside the enricher, ApplyMergedToBook spans) reach
// the activity drill-down filter.
func TestEnrichmentJob_PerBookCtxCarriesActivityRef(t *testing.T) {
	t.Parallel()

	rec := &activityRecordingEnricher{}
	bookIDs := []int64{101, 202, 303}
	repo := newFakeEnrichmentRepo()
	known := map[int64]bool{}
	for _, id := range bookIDs {
		known[id] = true
	}
	booksRepo := &fakeBookFilterRepo{ids: bookIDs, known: known}
	svc := newEnrichmentJobServiceInternal(
		repo, rec, booksRepo, discardLogger(),
		EnrichmentJobConfig{
			WorkerLimit:               2,
			PollInterval:              50 * time.Millisecond,
			CancellationCheckInterval: 10 * time.Millisecond,
		},
	)
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Stop(stopCtx)
	})

	jobID, _, err := svc.Enqueue(context.Background(), EnqueueRequest{Filter: models.EnrichmentFilter{}})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Wait for the worker to drain.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := repo.GetJob(context.Background(), jobID)
		if j != nil && j.Status == models.EnrichmentJobStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	refs := rec.snapshot()
	if len(refs) != len(bookIDs) {
		t.Fatalf("captured %d per-book ctxs, want %d", len(refs), len(bookIDs))
	}
	wantID := strconv.FormatInt(jobID, 10)
	for i, r := range refs {
		if r.Kind != "enrichment_job" {
			t.Fatalf("call %d: ctx ref kind = %q, want enrichment_job", i, r.Kind)
		}
		if r.ID != wantID {
			t.Fatalf("call %d: ctx ref id = %q, want %q", i, r.ID, wantID)
		}
	}
}
