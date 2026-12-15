package recommendations

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ErrUnsupported indicates the requested operation is not supported by the
// provider (e.g. a provider without CapSimilarToBook was asked to suggest
// books similar to a given book).
var ErrUnsupported = errors.New("operation unsupported by provider")

// Capability enumerates what a provider can do. The orchestrator uses this
// to decide whether a given request can be routed to the provider.
type Capability string

const (
	// CapSimilarToBook declares the provider can suggest books similar to
	// a given book (Suggest with a non-zero BookID).
	CapSimilarToBook Capability = "similar_to_book"
	// CapSimilarToUser declares the provider can suggest books based on a
	// user's overall library. Reserved for future providers.
	CapSimilarToUser Capability = "similar_to_user"
	// CapNeedsAPIKey declares the provider requires a configured API key
	// to be Available. Purely informational; the provider itself reports
	// availability via Available.
	CapNeedsAPIKey Capability = "needs_api_key"
)

// SuggestRequest bundles inputs for Provider.Suggest. A zero BookID means
// the request is not anchored to a specific book (Suggest-to-user style).
type SuggestRequest struct {
	BookID int64
	Limit  int
}

// Result is the Provider-level recommendation shape. It intentionally
// parallels models.Recommendation (the persisted form) but keeps
// provider-specific bookkeeping — ExternalID for cross-provider references,
// Score normalised to 0..1 — separate so different providers can populate
// what they know without overloading the DB model.
//
// Newly-added fields (CoverURL, Description, Year, Identifiers) are
// populated on a best-effort basis: providers that do not know the value
// leave them zero. Keeping them on the Result shape now — while we only
// have one provider — means future providers (TasteDive, Goodreads,
// OpenLibrary) do not force a wire-format bump just to surface data they
// already have.
type Result struct {
	BookID      int64             `json:"bookId"`
	ExternalID  string            `json:"externalId,omitempty"`
	Title       string            `json:"title"`
	Authors     []string          `json:"authors,omitempty"`
	Score       float64           `json:"score"`
	Reason      string            `json:"reason,omitempty"`
	Source      string            `json:"source"`
	CoverURL    string            `json:"coverUrl,omitempty"`
	Description string            `json:"description,omitempty"`
	Year        int               `json:"year,omitempty"`
	Identifiers map[string]string `json:"identifiers,omitempty"`
}

// ResultFromRecommendation adapts a persisted models.Recommendation into a
// Provider-level Result so that the service orchestrator can return a
// uniform type regardless of the underlying provider.
func ResultFromRecommendation(rec models.Recommendation) Result {
	authors := []string(nil)
	if rec.Author != "" {
		authors = []string{rec.Author}
	}
	return Result{
		BookID:  rec.BookID,
		Title:   rec.Title,
		Authors: authors,
		Score:   rec.Confidence,
		Reason:  rec.Reason,
		Source:  rec.Source,
	}
}

// Provider is the contract every recommendation engine implements. The
// registry only ever holds implementations; the interface intentionally
// stays narrow (one verb, Suggest) to keep new providers cheap to add.
type Provider interface {
	// ID is the stable short identifier used on the wire and in the
	// Registry ("llm", "tastedive", ...). It must be non-empty and unique
	// within a Registry.
	ID() string
	// DisplayName is the user-facing label for the provider tab.
	DisplayName() string
	// Capabilities enumerates the verbs the provider supports. Suggest
	// with a capability the provider did not declare must return
	// ErrUnsupported.
	Capabilities() []Capability
	// Available reports whether the provider is currently ready to serve
	// requests (API key configured, remote host reachable, etc.).
	// Available is best-effort and may perform a lightweight health check;
	// callers should treat a false result as "skip this provider for now"
	// rather than a hard error.
	Available(ctx context.Context) bool
	// Suggest returns provider-scored recommendations for req. Providers
	// that do not implement a particular capability must return
	// ErrUnsupported rather than an empty slice so callers can distinguish
	// "provider opted out" from "no matches found".
	Suggest(ctx context.Context, req SuggestRequest) ([]Result, error)
}

// HasCapability reports whether p declares cap in its Capabilities slice.
func HasCapability(p Provider, cap Capability) bool {
	for _, c := range p.Capabilities() {
		if c == cap {
			return true
		}
	}
	return false
}

// ProviderInfo is the wire representation of a registered Provider, used by
// the /api/recommendations/providers endpoint so the frontend can render
// the engine switcher.
type ProviderInfo struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"displayName"`
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
}

// availabilityTTL is how long we trust a cached Available() result before
// probing again. Keep this short enough that a user-visible "provider
// available" flip-flops reasonably quickly when Ollama restarts, but long
// enough that a page of list requests does not fan out to N health checks.
const availabilityTTL = 30 * time.Second

// availabilityCache wraps a Provider and memoises its Available() result
// with a short TTL. Health probes (e.g. LLMProvider.Available hitting the
// Ollama /api/tags endpoint) are cheap individually but hot — listing
// providers on every Recommendations page load used to fire one probe per
// provider per request. With the cache each probe runs at most once per
// availabilityTTL window per process.
//
// The cache is transparent: every other Provider method delegates
// unmodified.
type availabilityCache struct {
	Provider
	mu       sync.Mutex
	lastTime time.Time
	lastVal  bool
	valid    bool
}

// Available returns a cached availability result when the cache is fresh,
// otherwise probes the underlying Provider.
func (a *availabilityCache) Available(ctx context.Context) bool {
	a.mu.Lock()
	if a.valid && time.Since(a.lastTime) < availabilityTTL {
		val := a.lastVal
		a.mu.Unlock()
		return val
	}
	a.mu.Unlock()

	// Probe outside the lock so a slow health check does not serialise
	// concurrent availability reads.
	val := a.Provider.Available(ctx)

	a.mu.Lock()
	a.lastVal = val
	a.lastTime = time.Now()
	a.valid = true
	a.mu.Unlock()
	return val
}

// invalidate clears the cache so the next Available call forces a fresh
// probe. Used by tests and by any future event (e.g. "Ollama URL changed")
// that should expire the memoised value immediately.
func (a *availabilityCache) invalidate() {
	a.mu.Lock()
	a.valid = false
	a.mu.Unlock()
}
