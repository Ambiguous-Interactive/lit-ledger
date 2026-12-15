package recommendations

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/llm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// fakeProvider is an in-memory Provider used by the Engine fan-out tests.
// It lets each test configure the id, capability set, availability, return
// value, and (optionally) a synthetic error so the merge / dedup / error
// paths can be exercised without a live backend.
type fakeProvider struct {
	id        string
	display   string
	caps      []Capability
	available bool
	results   []Result
	err       error
}

func (f *fakeProvider) ID() string                         { return f.id }
func (f *fakeProvider) DisplayName() string                { return f.display }
func (f *fakeProvider) Capabilities() []Capability         { return f.caps }
func (f *fakeProvider) Available(ctx context.Context) bool { return f.available }
func (f *fakeProvider) Suggest(ctx context.Context, req SuggestRequest) ([]Result, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.results, nil
}

// TestEngine_FanOut_MergeKeepsHigherScore registers two providers returning
// overlapping titles at different scores, then asserts the fan-out merge
// collapses them into a single entry keyed by title+author and keeps the
// higher score.
func TestEngine_FanOut_MergeKeepsHigherScore(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	low := &fakeProvider{
		id:        "low",
		display:   "Low",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "Dune", Authors: []string{"Frank Herbert"}, Score: 0.4, Source: "low"},
			{Title: "Unique Low", Score: 0.3, Source: "low"},
		},
	}
	high := &fakeProvider{
		id:        "high",
		display:   "High",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "dune", Authors: []string{"frank herbert"}, Score: 0.9, Source: "high"},
			{Title: "Unique High", Score: 0.7, Source: "high"},
		},
	}

	if err := e.RegisterProvider(low); err != nil {
		t.Fatalf("RegisterProvider(low): %v", err)
	}
	if err := e.RegisterProvider(high); err != nil {
		t.Fatalf("RegisterProvider(high): %v", err)
	}

	results, err := e.Suggest(context.Background(), AllProvidersID, SuggestRequest{BookID: 1, Limit: 10})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if got, want := len(results), 3; got != want {
		t.Fatalf("Suggest returned %d results, want %d: %+v", got, want, results)
	}

	// Find the Dune entry and confirm we kept the higher score + its source.
	var dune *Result
	for i := range results {
		if results[i].Title == "Dune" || results[i].Title == "dune" {
			dune = &results[i]
			break
		}
	}
	if dune == nil {
		t.Fatalf("Dune entry missing from merged results: %+v", results)
	}
	if dune != nil && dune.Score != 0.9 {
		t.Fatalf("merged Dune score = %v, want 0.9", dune.Score)
	}
	if dune != nil && dune.Source != "high" {
		t.Fatalf("merged Dune source = %q, want %q", dune.Source, "high")
	}

	// Results are sorted score-desc.
	for i := 1; i < len(results); i++ {
		if results[i-1].Score < results[i].Score {
			t.Fatalf("results are not sorted score-desc: %+v", results)
		}
	}
}

// TestEngine_FanOut_ErrorInOneProvider_PartialResults confirms that an
// erroring provider is logged and skipped rather than failing the whole
// fan-out, and that successful providers still surface their results.
func TestEngine_FanOut_ErrorInOneProvider_PartialResults(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	bad := &fakeProvider{
		id:        "bad",
		display:   "Bad",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		err:       errors.New("provider blew up"),
	}
	good := &fakeProvider{
		id:        "good",
		display:   "Good",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "Still Here", Score: 0.8, Source: "good"},
		},
	}
	if err := e.RegisterProvider(bad); err != nil {
		t.Fatalf("RegisterProvider(bad): %v", err)
	}
	if err := e.RegisterProvider(good); err != nil {
		t.Fatalf("RegisterProvider(good): %v", err)
	}

	results, err := e.Suggest(context.Background(), AllProvidersID, SuggestRequest{BookID: 1, Limit: 10})
	if err != nil {
		t.Fatalf("Suggest should swallow per-provider errors, got: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("Suggest returned %d results, want 1 (only 'good' succeeded): %+v", len(results), results)
	}
	if results[0].Title != "Still Here" {
		t.Fatalf("expected 'Still Here' from good provider, got %q", results[0].Title)
	}
}

// TestEngine_FanOut_SkipsUnavailable confirms a provider reporting
// Available()==false is excluded from the fan-out.
func TestEngine_FanOut_SkipsUnavailable(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	offline := &fakeProvider{
		id:        "offline",
		display:   "Offline",
		caps:      []Capability{CapSimilarToBook},
		available: false,
		results:   []Result{{Title: "Should Not Appear", Score: 1.0, Source: "offline"}},
	}
	online := &fakeProvider{
		id:        "online",
		display:   "Online",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results:   []Result{{Title: "Visible", Score: 0.5, Source: "online"}},
	}
	_ = e.RegisterProvider(offline)
	_ = e.RegisterProvider(online)

	results, err := e.Suggest(context.Background(), AllProvidersID, SuggestRequest{BookID: 1, Limit: 10})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(results) != 1 || results[0].Title != "Visible" {
		t.Fatalf("unavailable provider should be skipped; got %+v", results)
	}
}

// TestEngine_Suggest_UnknownEngineErrors confirms routing to an unknown
// engine ID returns an error instead of silently falling back to "all".
func TestEngine_Suggest_UnknownEngineErrors(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)
	_, err := e.Suggest(context.Background(), "does-not-exist", SuggestRequest{BookID: 1, Limit: 5})
	if err == nil {
		t.Fatalf("expected error for unknown engine, got nil")
	}
}

// TestEngine_Suggest_ClampsOverReturningProvider pins the req.Limit
// contract the /api/books/:id/recommendations?engine=<id> handler relies
// on. A provider that ignores Limit (or one under active development
// that over-returns by accident) must not let the handler ship
// Meta.Limit<len(Data). The engine is the single chokepoint that
// enforces this invariant for every caller — handler, future CLI, future
// internal consumers — so defects fail here rather than surfacing as a
// wire-contract violation. The handler additionally re-clamps as
// defence-in-depth; this test covers the engine half of that pair.
func TestEngine_Suggest_ClampsOverReturningProvider(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	over := &fakeProvider{
		id:        "over",
		display:   "Over-returning",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "A", Score: 0.9, Source: "over"},
			{Title: "B", Score: 0.8, Source: "over"},
			{Title: "C", Score: 0.7, Source: "over"},
			{Title: "D", Score: 0.6, Source: "over"},
			{Title: "E", Score: 0.5, Source: "over"},
		},
	}
	if err := e.RegisterProvider(over); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}

	results, err := e.Suggest(context.Background(), "over", SuggestRequest{BookID: 1, Limit: 2})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("Suggest returned %d results, want 2 (clamped): %+v", len(results), results)
	}
}

// TestEngine_Suggest_ClampsFanOut ensures the same clamp is enforced on
// the AllProvidersID path — i.e. N providers × oversize returns get
// truncated to req.Limit after dedup/merge. Without this, a future third
// provider wired into the registry could push the combined slice past
// the handler's advertised Meta.Limit with no code change at the handler.
func TestEngine_Suggest_ClampsFanOut(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	a := &fakeProvider{
		id:        "a",
		display:   "A",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "A1", Score: 0.95, Source: "a"},
			{Title: "A2", Score: 0.85, Source: "a"},
			{Title: "A3", Score: 0.75, Source: "a"},
		},
	}
	b := &fakeProvider{
		id:        "b",
		display:   "B",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "B1", Score: 0.90, Source: "b"},
			{Title: "B2", Score: 0.80, Source: "b"},
			{Title: "B3", Score: 0.70, Source: "b"},
		},
	}
	if err := e.RegisterProvider(a); err != nil {
		t.Fatalf("RegisterProvider(a): %v", err)
	}
	if err := e.RegisterProvider(b); err != nil {
		t.Fatalf("RegisterProvider(b): %v", err)
	}

	results, err := e.Suggest(context.Background(), AllProvidersID, SuggestRequest{BookID: 1, Limit: 3})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("Suggest returned %d results, want 3 (clamped after fan-out dedup): %+v", len(results), results)
	}
	// Score-desc ordering must survive the truncation so the top-N are
	// the highest-scored entries, not an arbitrary prefix.
	want := []string{"A1", "B1", "A2"}
	for i, r := range results {
		if r.Title != want[i] {
			t.Fatalf("results[%d].Title = %q, want %q (full slice: %+v)", i, r.Title, want[i], results)
		}
	}
}

// TestEngine_Suggest_ClampsTiedScoresDeterministic protects against a
// subtle variant of the limit-trust bug: when the fan-out output has
// many tied Score values (TasteDive literal 0.7, Awards literal 0.6 —
// the production mix produces long ties) and clampResults takes
// results[:limit], a non-stable sort would make the dropped tail vary
// run-to-run, leaking non-determinism to the HTTP wire and the
// recommendation cache. This test registers three providers emitting
// identical scores and asserts the clamped top-N is the same across
// repeated calls and matches the documented "preserve fan-out iteration
// order for ties" contract of DedupResults.
func TestEngine_Suggest_ClampsTiedScoresDeterministic(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	tied := func(id string, titles ...string) *fakeProvider {
		results := make([]Result, len(titles))
		for i, title := range titles {
			results[i] = Result{Title: title, Score: 0.5, Source: id}
		}
		return &fakeProvider{
			id:        id,
			display:   id,
			caps:      []Capability{CapSimilarToBook},
			available: true,
			results:   results,
		}
	}

	// Register in a deterministic ID order — ListProviders sorts by ID
	// so iteration order is "alpha", "beta", "gamma".
	if err := e.RegisterProvider(tied("alpha", "A1", "A2")); err != nil {
		t.Fatalf("RegisterProvider(alpha): %v", err)
	}
	if err := e.RegisterProvider(tied("beta", "B1", "B2")); err != nil {
		t.Fatalf("RegisterProvider(beta): %v", err)
	}
	if err := e.RegisterProvider(tied("gamma", "G1", "G2")); err != nil {
		t.Fatalf("RegisterProvider(gamma): %v", err)
	}

	const runs = 20
	var first []string
	for run := 0; run < runs; run++ {
		results, err := e.Suggest(context.Background(), AllProvidersID, SuggestRequest{BookID: 1, Limit: 3})
		if err != nil {
			t.Fatalf("Suggest run %d: %v", run, err)
		}
		if len(results) != 3 {
			t.Fatalf("Suggest run %d: len=%d, want 3", run, len(results))
		}
		titles := make([]string, len(results))
		for i, r := range results {
			titles[i] = r.Title
		}
		if run == 0 {
			first = titles
			continue
		}
		for i := range titles {
			if titles[i] != first[i] {
				t.Fatalf("non-deterministic clamp output across runs: run0=%v, run%d=%v", first, run, titles)
			}
		}
	}
	// Alpha registered first, so its entries occupy the front of the
	// stable-sorted tied window: the top-3 clamp keeps "A1", "A2", "B1".
	want := []string{"A1", "A2", "B1"}
	for i, got := range first {
		if got != want[i] {
			t.Fatalf("stable-sort order regressed at index %d: got=%q want=%q (full=%v)", i, got, want[i], first)
		}
	}
}

// TestEngine_Suggest_NonPositiveLimitUnbounded documents that Limit<=0
// is treated as "unbounded" — the provider contract matches this (a 0
// limit typically disables the clamp) and the engine must not reinterpret
// a caller's "no limit" as "zero results". Otherwise a caller passing
// Limit=0 would receive an empty slice instead of everything.
func TestEngine_Suggest_NonPositiveLimitUnbounded(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)

	p := &fakeProvider{
		id:        "open",
		display:   "Open",
		caps:      []Capability{CapSimilarToBook},
		available: true,
		results: []Result{
			{Title: "A", Score: 0.9},
			{Title: "B", Score: 0.8},
			{Title: "C", Score: 0.7},
		},
	}
	if err := e.RegisterProvider(p); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}

	for _, limit := range []int{0, -1} {
		results, err := e.Suggest(context.Background(), "open", SuggestRequest{BookID: 1, Limit: limit})
		if err != nil {
			t.Fatalf("Suggest(limit=%d): %v", limit, err)
		}
		if len(results) != 3 {
			t.Fatalf("Suggest(limit=%d) clamped to %d results, want 3 (unbounded)", limit, len(results))
		}
	}
}

// TestEngine_RegisterProvider_Validation exercises the guard rails on
// RegisterProvider: nil, empty ID, duplicate ID.
func TestEngine_RegisterProvider_Validation(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)
	if err := e.RegisterProvider(nil); err == nil {
		t.Fatalf("nil provider should error")
	}
	if err := e.RegisterProvider(&fakeProvider{id: ""}); err == nil {
		t.Fatalf("empty-ID provider should error")
	}
	p := &fakeProvider{id: "dup"}
	if err := e.RegisterProvider(p); err != nil {
		t.Fatalf("first Register: %v", err)
	}
	if err := e.RegisterProvider(p); err == nil {
		t.Fatalf("duplicate Register should error")
	}
}

// TestEngine_ListProviders_SortedByID asserts deterministic iteration
// order so the engine switcher tabs render stably.
func TestEngine_ListProviders_SortedByID(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)
	for _, id := range []string{"zebra", "llm", "apple"} {
		if err := e.RegisterProvider(&fakeProvider{id: id, caps: []Capability{CapSimilarToBook}}); err != nil {
			t.Fatalf("Register %q: %v", id, err)
		}
	}
	list := e.ListProviders()
	want := []string{"apple", "llm", "zebra"}
	if len(list) != len(want) {
		t.Fatalf("ListProviders len=%d want %d", len(list), len(want))
	}
	for i, p := range list {
		if p.ID() != want[i] {
			t.Fatalf("ListProviders[%d]=%q want %q", i, p.ID(), want[i])
		}
	}
}

// availabilityCountingProvider is a fakeProvider that tracks how often
// Available() has been called. Used by the TTL cache test.
type availabilityCountingProvider struct {
	fakeProvider
	calls int
}

func (a *availabilityCountingProvider) Available(ctx context.Context) bool {
	a.calls++
	return a.fakeProvider.available
}

// TestEngine_Availability_TTLCache confirms the Engine memoises a
// Provider's Available() result so repeated Providers() calls do not
// stampede the underlying health probe.
func TestEngine_Availability_TTLCache(t *testing.T) {
	t.Parallel()
	e := NewEngine(nil, nil, nil, nil)
	p := &availabilityCountingProvider{
		fakeProvider: fakeProvider{
			id:        "counting",
			display:   "Counting",
			caps:      []Capability{CapSimilarToBook},
			available: true,
		},
	}
	if err := e.RegisterProvider(p); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		_ = e.Providers(ctx)
	}
	// Exactly one probe should have reached the underlying provider;
	// the subsequent four Providers() calls must be served from cache.
	if p.calls != 1 {
		t.Fatalf("underlying Available() called %d times, want 1 (TTL cache should absorb repeats)", p.calls)
	}

	// After InvalidateAvailability the next probe should hit the provider
	// again.
	e.InvalidateAvailability()
	_ = e.Providers(ctx)
	if p.calls != 2 {
		t.Fatalf("after InvalidateAvailability, underlying Available() called %d times, want 2", p.calls)
	}
}

// TestLLMProvider_Suggest_HappyPath exercises the LLMProvider against a
// real in-memory SQLite database + stub embeddings. Ollama itself is not
// contacted: Suggest only reads back embeddings already in the DB, computes
// cosine similarities locally, and returns sorted Results.
//
// The test seeds three books — two near-clones of the target, one far from
// it — and asserts Suggest ranks the nearer neighbour first.
func TestLLMProvider_Suggest_HappyPath(t *testing.T) {
	t.Parallel()
	database := newEngineTestDB(t)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	embRepo := db.NewEmbeddingRepository(database)

	const embedModel = "test-embed"
	client := llm.NewClient("http://127.0.0.1:0", "gen-model", embedModel)
	p := NewLLMProvider(embRepo, bookRepo, authorRepo, tagRepo, client)

	ctx := context.Background()
	mustCreateBook := func(title string) int64 {
		b := &models.Book{Title: title}
		id, err := bookRepo.Create(ctx, b)
		if err != nil {
			t.Fatalf("Create book %q: %v", title, err)
		}
		return id
	}
	targetID := mustCreateBook("Target")
	nearID := mustCreateBook("Near")
	farID := mustCreateBook("Far")

	mustUpsertEmb := func(bookID int64, vec []float64) {
		encoded, err := llm.EncodeEmbedding(vec)
		if err != nil {
			t.Fatalf("EncodeEmbedding: %v", err)
		}
		now := models.Now()
		if _, err := embRepo.Upsert(ctx, &models.BookEmbedding{
			BookID:    bookID,
			Model:     embedModel,
			Embedding: encoded,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			t.Fatalf("Upsert embedding for book %d: %v", bookID, err)
		}
	}
	// Target faces +x. Near is almost identical; Far is orthogonal.
	mustUpsertEmb(targetID, []float64{1.0, 0.0, 0.0})
	mustUpsertEmb(nearID, []float64{0.99, 0.14, 0.0})
	mustUpsertEmb(farID, []float64{0.0, 1.0, 0.0})

	results, err := p.Suggest(ctx, SuggestRequest{BookID: targetID, Limit: 5})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("Suggest returned %d results, want 2: %+v", len(results), results)
	}
	// Higher-similarity result must come first.
	if results[0].Score < results[1].Score {
		t.Fatalf("Suggest results are not sorted by score: %+v", results)
	}
	if results[0].Title != "Near" {
		t.Fatalf("top match = %q, want %q", results[0].Title, "Near")
	}
	if results[1].Title != "Far" {
		t.Fatalf("second match = %q, want %q", results[1].Title, "Far")
	}
	// Source tag propagates.
	if results[0].Source != "embedding" {
		t.Fatalf("result source = %q, want %q", results[0].Source, "embedding")
	}
}

// newEngineTestDB creates a fresh SQLite database with all migrations
// applied. Kept small and local so the recommendations package does not
// need to import internal/services' test helpers.
func newEngineTestDB(t *testing.T) *db.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "rec-test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	return database
}
