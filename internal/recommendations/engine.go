package recommendations

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// Source identifies a built-in recommendation source. The Source enum
// predates the Provider interface and remains in place so the legacy
// /api/books/:id/discover?source= surface does not break.
type Source string

const (
	SourceTasteDive Source = "tastedive"
	SourceAwards    Source = "awards"
	SourceLLM       Source = "llm"
	SourceEmbedding Source = "embedding"
	SourceAll       Source = "all"
)

// AllProvidersID is the sentinel engine identifier that fans a Suggest
// request out to every registered provider and returns the merged results.
const AllProvidersID = "all"

// EngineResult represents a scored recommendation from the engine.
type EngineResult struct {
	Title  string  `json:"title"`
	Author string  `json:"author,omitempty"`
	Source string  `json:"source"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason,omitempty"`
}

// Engine orchestrates multiple recommendation sources and deduplicates
// results. It owns two parallel mechanisms:
//
//  1. The legacy Source-keyed pipeline (TasteDive, Awards, cache-backed
//     persistence, owned-titles dedup) which powers /api/books/:id/discover
//     and has been in production for a while.
//  2. The Provider registry, which lets newer engines (LLM today, Goodreads
//     / OpenLibrary tomorrow) register themselves without a code change to
//     this file. Suggest(engineID, req) dispatches through the registry and
//     AllProvidersID fans out over every registered Provider.
//
// The two surfaces are intentionally kept side-by-side: ripping the
// Source-based pipeline out would invalidate the existing cache schema and
// change the shape of the discover endpoints. The Provider registry is
// purely additive.
type Engine struct {
	tasteDive  *TasteDiveClient
	cacheRepo  *db.RecommendationCacheRepository
	bookRepo   *db.BookRepository
	authorRepo *db.AuthorRepository
	logger     *slog.Logger

	mu        sync.RWMutex
	providers map[string]Provider
}

// EngineOption configures optional Engine behavior.
type EngineOption func(*Engine)

// WithLogger wires a [*slog.Logger] into the Engine. Nil leaves the
// engine's default no-op logger in place.
func WithLogger(logger *slog.Logger) EngineOption {
	return func(e *Engine) {
		if logger != nil {
			e.logger = logger
		}
	}
}

// NewEngine creates a new recommendation engine.
func NewEngine(
	tasteDive *TasteDiveClient,
	cacheRepo *db.RecommendationCacheRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	opts ...EngineOption,
) *Engine {
	e := &Engine{
		tasteDive:  tasteDive,
		cacheRepo:  cacheRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		providers:  map[string]Provider{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// RegisterProvider adds p to the engine's registry, keyed by p.ID().
// Registration is idempotent-unfriendly: a second call with the same ID
// returns an error, matching the internal/sources/connector.Registry
// convention. Providers are automatically wrapped in an availability cache
// (see availabilityCache) so repeated Available() probes do not stampede
// the underlying resource.
func (e *Engine) RegisterProvider(p Provider) error {
	if p == nil {
		return fmt.Errorf("cannot register nil provider")
	}
	id := p.ID()
	if id == "" {
		return fmt.Errorf("provider has empty ID")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, dup := e.providers[id]; dup {
		return fmt.Errorf("provider %q already registered", id)
	}
	// Wrap the provider so Available() is TTL-cached.
	e.providers[id] = &availabilityCache{Provider: p}
	return nil
}

// GetProvider returns the provider registered for id, or (nil, false) if
// none is registered.
func (e *Engine) GetProvider(id string) (Provider, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	p, ok := e.providers[id]
	return p, ok
}

// ListProviders returns every registered provider, sorted by ID for
// deterministic iteration.
func (e *Engine) ListProviders() []Provider {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Provider, 0, len(e.providers))
	for _, p := range e.providers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID() < out[j].ID()
	})
	return out
}

// Providers returns ProviderInfo metadata for every registered provider.
// Used by the /api/recommendations/providers endpoint.
func (e *Engine) Providers(ctx context.Context) []ProviderInfo {
	providers := e.ListProviders()
	out := make([]ProviderInfo, 0, len(providers))
	for _, p := range providers {
		caps := p.Capabilities()
		capStrings := make([]string, 0, len(caps))
		for _, c := range caps {
			capStrings = append(capStrings, string(c))
		}
		out = append(out, ProviderInfo{
			ID:           p.ID(),
			DisplayName:  p.DisplayName(),
			Available:    p.Available(ctx),
			Capabilities: capStrings,
		})
	}
	return out
}

// InvalidateAvailability clears the cached Available() result for every
// registered provider, forcing the next probe to hit the underlying
// Provider implementation. Exposed for tests and for future wiring that
// needs to react to a config change (e.g. the Ollama URL moving).
func (e *Engine) InvalidateAvailability() {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, p := range e.providers {
		if ac, ok := p.(*availabilityCache); ok {
			ac.invalidate()
		}
	}
}

// Suggest dispatches req to the provider named engineID. Passing
// AllProvidersID (or the empty string) fans out to every registered
// provider and returns the merged, score-sorted union. Unknown engine IDs
// return an error.
//
// The returned slice is always truncated to req.Limit when req.Limit > 0
// so the limit contract holds even if a provider over-returns or the
// fan-out path assembles more than the caller asked for. Callers (and
// handler layers) can therefore rely on len(results) <= req.Limit without
// re-clamping, though defence-in-depth at the API boundary remains
// sensible.
func (e *Engine) Suggest(ctx context.Context, engineID string, req SuggestRequest) ([]Result, error) {
	if engineID == "" {
		engineID = AllProvidersID
	}
	var (
		results []Result
		err     error
	)
	if engineID == AllProvidersID {
		results, err = e.suggestAll(ctx, req)
	} else {
		p, ok := e.GetProvider(engineID)
		if !ok {
			return nil, fmt.Errorf("unknown recommendation engine: %q", engineID)
		}
		results, err = p.Suggest(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	return clampResults(results, req.Limit), nil
}

// clampResults enforces the req.Limit contract on any []Result the engine
// returns. A non-positive limit is treated as "unbounded" (matches existing
// Provider implementations that ignore a 0 limit). Returning the input
// slice unchanged when it already fits avoids an unnecessary copy on the
// hot path.
func clampResults(results []Result, limit int) []Result {
	if limit <= 0 || len(results) <= limit {
		return results
	}
	return results[:limit]
}

// suggestAll fans req out to every available provider and merges the
// results. Merge keys are (lowercased title, lowercased first author) or
// ExternalID if set; within a group we keep the highest-scored entry. A
// per-provider failure is logged and skipped rather than failing the whole
// request — matching how the legacy Source-based pipeline handles degraded
// sources.
//
// The returned slice is intentionally NOT clamped to req.Limit here:
// collapsing early before dedup/score-sort would lose higher-scoring
// entries from later providers. Callers of suggestAll that serve a
// user-facing boundary MUST truncate to req.Limit themselves. Today
// exactly two callers exist: Engine.Suggest (routes the AllProvidersID
// branch here and delegates truncation to clampResults), and
// fromAllProviders (internal adapter whose only caller is Recommend at
// line 314, which performs its own `results[:limit]` post-dedup). A new
// caller must either clamp at its boundary or route through
// Engine.Suggest to pick up clampResults automatically.
func (e *Engine) suggestAll(ctx context.Context, req SuggestRequest) ([]Result, error) {
	providers := e.ListProviders()
	var merged []Result
	for _, p := range providers {
		if !p.Available(ctx) {
			continue
		}
		results, err := p.Suggest(ctx, req)
		if err != nil {
			// ErrUnsupported is a normal opt-out; other errors are
			// degraded sources that should not block the rest.
			e.logger.Warn("recommendations: provider Suggest error",
				slog.String("provider", p.ID()),
				slog.Any("err", err),
			)
			continue
		}
		merged = append(merged, results...)
	}
	return DedupResults(merged), nil
}

// DedupResults collapses duplicate recommendations across providers,
// keeping the highest Score for each logical entry. Exported so tests and
// future callers can reuse the merge policy without reimplementing it.
//
// Sort is stable (sort.SliceStable) so tied scores preserve the original
// fan-out iteration order — TasteDive emits a literal 0.7 for every row
// and Awards emits 0.6, so fan-out output is heavily tie-prone. Without
// stability, the subsequent clampResults(:limit) would drop different
// tied entries on different runs, leaking non-determinism to the
// recommendations cache and the HTTP response.
func DedupResults(results []Result) []Result {
	type key struct{ k string }
	best := make(map[key]int)
	unique := make([]Result, 0, len(results))
	makeKey := func(r Result) key {
		if r.ExternalID != "" {
			return key{k: "eid:" + strings.ToLower(r.ExternalID)}
		}
		author := ""
		if len(r.Authors) > 0 {
			author = r.Authors[0]
		}
		return key{k: strings.ToLower(strings.TrimSpace(r.Title)) + "|" + strings.ToLower(strings.TrimSpace(author))}
	}
	for _, r := range results {
		k := makeKey(r)
		if idx, ok := best[k]; ok {
			if r.Score > unique[idx].Score {
				unique[idx] = r
			}
			continue
		}
		best[k] = len(unique)
		unique = append(unique, r)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		return unique[i].Score > unique[j].Score
	})
	return unique
}

// Recommend generates recommendations for a book from the specified source.
// If source is SourceAll, it queries all available providers.
func (e *Engine) Recommend(ctx context.Context, bookID int64, source Source, limit int) ([]EngineResult, error) {
	if limit <= 0 {
		limit = 20
	}

	// Build owned-titles set for dedup
	ownedTitles, err := e.getOwnedTitles(ctx)
	if err != nil {
		return nil, fmt.Errorf("building owned titles set: %w", err)
	}

	var results []EngineResult

	switch source {
	case SourceTasteDive:
		book, err := e.bookRepo.GetByID(ctx, bookID)
		if err != nil {
			return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
		}
		recs, err := e.fromTasteDive(ctx, book)
		if err != nil {
			return nil, err
		}
		results = recs
	case SourceAwards:
		results = e.fromAwards(ownedTitles, limit)
	case SourceLLM, SourceEmbedding:
		// Dispatch through the registered LLM provider so the legacy
		// source-keyed API keeps working on top of the new Provider
		// abstraction.
		recs, err := e.fromProvider(ctx, string(SourceLLM), bookID, limit)
		if err != nil {
			return nil, err
		}
		results = recs
	case SourceAll:
		book, err := e.bookRepo.GetByID(ctx, bookID)
		if err != nil {
			return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
		}
		// Query all sources, merge results.
		if recs, err := e.fromTasteDive(ctx, book); err == nil {
			results = append(results, recs...)
		} else {
			e.logger.Warn("recommendations: TasteDive error", slog.Any("err", err))
		}
		results = append(results, e.fromAwards(ownedTitles, limit)...)
		// Include registered providers (LLM, etc.) so the "all" surface
		// reflects every engine the Provider registry knows about.
		if recs, err := e.fromAllProviders(ctx, bookID, limit); err == nil {
			results = append(results, recs...)
		} else {
			e.logger.Warn("recommendations: provider fan-out error", slog.Any("err", err))
		}
		// Also include cached results from other sources.
		if cached, _, err := e.fromCache(ctx, bookID, limit, 0); err == nil {
			results = append(results, cached...)
		}
	default:
		return nil, fmt.Errorf("unknown source: %s", string(source))
	}

	// Deduplicate by normalized title
	results = dedup(results, ownedTitles)

	// Sort by score descending. Stable so tied scores (TasteDive=0.7,
	// Awards=0.6 are literal constants across all entries from those
	// sources) preserve fan-out iteration order and the subsequent
	// results[:limit] truncation is deterministic across runs.
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if len(results) > limit {
		results = results[:limit]
	}

	// Cache results
	for _, r := range results {
		entry := &models.RecommendationCacheEntry{
			BookID:            bookID,
			RecommendedTitle:  r.Title,
			RecommendedAuthor: r.Author,
			Source:            r.Source,
			Score:             r.Score,
			Reason:            r.Reason,
			FetchedAt:         models.Now(),
		}
		if err := e.cacheRepo.Upsert(ctx, entry); err != nil {
			e.logger.Warn("recommendations: caching", slog.Any("err", err))
		}
	}

	return results, nil
}

// GetCachedRecommendations returns previously cached recommendations for a book.
func (e *Engine) GetCachedRecommendations(ctx context.Context, bookID int64, limit, offset int) ([]EngineResult, int, error) {
	return e.fromCache(ctx, bookID, limit, offset)
}

// DiscoverFromAwards returns award-winning books not already in the library.
func (e *Engine) DiscoverFromAwards(ctx context.Context, limit int) ([]EngineResult, error) {
	ownedTitles, err := e.getOwnedTitles(ctx)
	if err != nil {
		return nil, err
	}
	return e.fromAwards(ownedTitles, limit), nil
}

func (e *Engine) fromTasteDive(ctx context.Context, book *models.Book) ([]EngineResult, error) {
	if e.tasteDive == nil {
		return nil, nil
	}

	tdResults, err := e.tasteDive.SimilarBooks(ctx, book.Title, 20)
	if err != nil {
		return nil, fmt.Errorf("TasteDive query: %w", err)
	}

	results := make([]EngineResult, 0, len(tdResults))
	for _, r := range tdResults {
		results = append(results, EngineResult{
			Title:  r.Name,
			Source: string(SourceTasteDive),
			Score:  0.7, // TasteDive doesn't provide scores; use a reasonable default
			Reason: fmt.Sprintf("Similar to \"%s\" (via TasteDive)", book.Title),
		})
	}
	return results, nil
}

func (e *Engine) fromAwards(ownedTitles map[string]bool, limit int) []EngineResult {
	matches := AwardRecommendations(ownedTitles, limit)
	results := make([]EngineResult, 0, len(matches))
	for _, m := range matches {
		results = append(results, EngineResult{
			Title:  m.Book.Title,
			Author: m.Book.Author,
			Source: string(SourceAwards),
			Score:  0.6,
			Reason: fmt.Sprintf("%s winner (%d)", m.AwardName, m.Book.Year),
		})
	}
	return results
}

func (e *Engine) fromCache(ctx context.Context, bookID int64, limit, offset int) ([]EngineResult, int, error) {
	entries, total, err := e.cacheRepo.ListByBookID(ctx, bookID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	results := make([]EngineResult, 0, len(entries))
	for _, entry := range entries {
		results = append(results, EngineResult{
			Title:  entry.RecommendedTitle,
			Author: entry.RecommendedAuthor,
			Source: entry.Source,
			Score:  entry.Score,
			Reason: entry.Reason,
		})
	}
	return results, total, nil
}

// fromProvider dispatches to a single registered Provider and adapts the
// Result slice back to EngineResult so the legacy Source-keyed API can
// return a uniform shape.
func (e *Engine) fromProvider(ctx context.Context, engineID string, bookID int64, limit int) ([]EngineResult, error) {
	p, ok := e.GetProvider(engineID)
	if !ok {
		return nil, nil
	}
	if !p.Available(ctx) {
		return nil, nil
	}
	results, err := p.Suggest(ctx, SuggestRequest{BookID: bookID, Limit: limit})
	if err != nil {
		return nil, err
	}
	return resultsToEngineResults(results, engineID), nil
}

// fromAllProviders dispatches to every registered Provider and flattens the
// merged results into EngineResult form. Applies clampResults at the
// boundary so the helper obeys the Engine-wide "len(results) <= limit"
// contract on its own, independent of whether downstream callers
// (Recommend currently) also truncate.
func (e *Engine) fromAllProviders(ctx context.Context, bookID int64, limit int) ([]EngineResult, error) {
	merged, err := e.suggestAll(ctx, SuggestRequest{BookID: bookID, Limit: limit})
	if err != nil {
		return nil, err
	}
	merged = clampResults(merged, limit)
	return resultsToEngineResults(merged, ""), nil
}

// resultsToEngineResults converts Provider-level Results into the Engine's
// wire shape. When overrideSource is non-empty it overrides the Source
// field; otherwise the per-result Source is preserved so fan-out results
// keep their originating provider.
func resultsToEngineResults(results []Result, overrideSource string) []EngineResult {
	out := make([]EngineResult, 0, len(results))
	for _, r := range results {
		author := ""
		if len(r.Authors) > 0 {
			author = strings.Join(r.Authors, ", ")
		}
		src := r.Source
		if overrideSource != "" {
			src = overrideSource
		}
		out = append(out, EngineResult{
			Title:  r.Title,
			Author: author,
			Source: src,
			Score:  r.Score,
			Reason: r.Reason,
		})
	}
	return out
}

func (e *Engine) getOwnedTitles(ctx context.Context) (map[string]bool, error) {
	const pageSize = 1000
	titles := make(map[string]bool)
	for offset := 0; ; offset += pageSize {
		books, _, err := e.bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return nil, err
		}
		for _, b := range books {
			titles[strings.ToLower(b.Title)] = true
		}
		if len(books) < pageSize {
			break
		}
	}
	return titles, nil
}

// dedup removes duplicate recommendations by title, keeping the entry with
// the highest score, and excludes already-owned books.
func dedup(results []EngineResult, ownedTitles map[string]bool) []EngineResult {
	best := make(map[string]int) // key -> index in unique
	unique := make([]EngineResult, 0, len(results))
	for _, r := range results {
		key := strings.ToLower(r.Title)
		if ownedTitles[key] {
			continue
		}
		if idx, exists := best[key]; exists {
			if r.Score > unique[idx].Score {
				unique[idx] = r
			}
			continue
		}
		best[key] = len(unique)
		unique = append(unique, r)
	}
	return unique
}
