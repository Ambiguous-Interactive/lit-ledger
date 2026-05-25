package metadata

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// cacheEntryKind discriminates ISBN-result entries from title-search
// candidate-slice entries. Without it, calling Get on a key that was
// stored via SetCandidates returned (nil, "", true) — the caller saw
// a hit but got no metadata, which then masquerades as "this ISBN
// has no data" downstream. The kind tag closes that hole; cross-type
// retrieval returns ok=false (P1-5 fix).
type cacheEntryKind uint8

const (
	cacheKindMetadata cacheEntryKind = iota + 1
	cacheKindCandidates
)

// cacheEntry stores either a cached single-metadata (ISBN result) or a
// candidate slice (title-search result). Each cache key is keyed on
// "isbn" or "title" so callers always know which field is populated.
// The kind field disambiguates at lookup time so a Get against a
// candidate-shaped entry (or vice versa) returns ok=false.
type cacheEntry struct {
	kind       cacheEntryKind
	metadata   *BookMetadata
	candidates []Candidate
	rawJSON    string
	expiresAt  time.Time
}

// Cache provides a simple TTL-based in-memory cache for metadata lookups.
//
// The background cleanup goroutine launched by [Cache.StartCleanup] has a
// bounded lifecycle: it terminates when [Cache.Stop] is called. Callers
// that StartCleanup MUST Stop the cache (cmd/server defers it at the
// process boundary; tests register a t.Cleanup) so the goroutine is never
// leaked.
type Cache struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
	ttl     time.Duration
	logger  *slog.Logger

	// lifecycleMu guards the cleanup goroutine's start/stop state so a
	// double StartCleanup or a Stop-before-StartCleanup is a safe no-op.
	lifecycleMu sync.Mutex
	started     bool
	stopped     bool
	stopCh      chan struct{}
	doneCh      chan struct{}
}

// NewCache returns a new Cache with the given TTL for entries.
func NewCache(ttl time.Duration) *Cache {
	return &Cache{
		entries: make(map[string]*cacheEntry),
		ttl:     ttl,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (c *Cache) SetLogger(logger *slog.Logger) {
	if logger != nil {
		c.logger = logger
	}
}

// Get retrieves cached metadata by key. Returns the metadata, raw
// JSON, and whether the entry was found, not expired, AND of the
// metadata kind. A cross-type retrieval (Get against a key stored via
// SetCandidates) returns ok=false so the caller falls through to the
// upstream provider rather than silently treating an empty metadata
// as "no result".
//
// The returned *BookMetadata is a deep copy of the cached value; the
// caller may freely mutate it without poisoning the cache (P1-6).
func (c *Cache) Get(key string) (*BookMetadata, string, bool) {
	c.mu.RLock()
	entry, ok := c.entries[key]
	if !ok {
		c.mu.RUnlock()
		return nil, "", false
	}
	if time.Now().After(entry.expiresAt) {
		c.mu.RUnlock()
		c.mu.Lock()
		if e, ok := c.entries[key]; ok && time.Now().After(e.expiresAt) {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return nil, "", false
	}
	if entry.kind != cacheKindMetadata {
		c.mu.RUnlock()
		return nil, "", false
	}
	md := cloneMetadata(entry.metadata)
	raw := entry.rawJSON
	c.mu.RUnlock()
	return md, raw, true
}

// GetCandidates retrieves cached candidates by key for title-search
// results. Returns ok=false on a cross-type retrieval (key stored via
// Set rather than SetCandidates) — see Get's docstring.
//
// The returned slice and its Candidate.Metadata values are deep
// copies; mutations do not poison the cache (P1-6).
func (c *Cache) GetCandidates(key string) ([]Candidate, string, bool) {
	c.mu.RLock()
	entry, ok := c.entries[key]
	if !ok {
		c.mu.RUnlock()
		return nil, "", false
	}
	if time.Now().After(entry.expiresAt) {
		c.mu.RUnlock()
		c.mu.Lock()
		if e, ok := c.entries[key]; ok && time.Now().After(e.expiresAt) {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return nil, "", false
	}
	if entry.kind != cacheKindCandidates {
		c.mu.RUnlock()
		return nil, "", false
	}
	cands := cloneCandidates(entry.candidates)
	raw := entry.rawJSON
	c.mu.RUnlock()
	return cands, raw, true
}

// StartCleanup begins periodic removal of expired entries. The cleanup
// goroutine runs until [Cache.Stop] is called. Calling StartCleanup more
// than once is a no-op: only the first call launches the goroutine, so a
// caller cannot accidentally leak a second one. Callers MUST pair
// StartCleanup with Stop to release the goroutine.
func (c *Cache) StartCleanup(interval time.Duration) {
	c.lifecycleMu.Lock()
	if c.started || c.stopped {
		c.lifecycleMu.Unlock()
		return
	}
	c.started = true
	c.stopCh = make(chan struct{})
	c.doneCh = make(chan struct{})
	stopCh := c.stopCh
	doneCh := c.doneCh
	c.lifecycleMu.Unlock()

	go func() {
		defer close(doneCh)
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				c.logger.Error("metadata cache cleanup panic recovered",
					slog.Any("panic", r),
					slog.String("stack", string(stack)),
				)
			}
		}()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				c.mu.Lock()
				now := time.Now()
				for k, v := range c.entries {
					if now.After(v.expiresAt) {
						delete(c.entries, k)
					}
				}
				c.mu.Unlock()
			}
		}
	}()
}

// Stop terminates the cleanup goroutine started by [Cache.StartCleanup]
// and blocks until it has exited. Stop is idempotent and safe to call on
// a Cache that never had StartCleanup invoked (it is then a no-op). After
// Stop, a subsequent StartCleanup is also a no-op — the cache is single-
// lifecycle, matching how it is wired into a process or a single test.
func (c *Cache) Stop() {
	c.lifecycleMu.Lock()
	if c.stopped {
		c.lifecycleMu.Unlock()
		return
	}
	c.stopped = true
	if !c.started {
		// Stop before StartCleanup: nothing to terminate. The stopped flag
		// now bars any later StartCleanup from leaking a goroutine.
		c.lifecycleMu.Unlock()
		return
	}
	stopCh := c.stopCh
	doneCh := c.doneCh
	c.lifecycleMu.Unlock()

	close(stopCh)
	<-doneCh
}

// Set stores metadata in the cache with the configured TTL. The
// stored value is a deep copy of metadata, so a caller that mutates
// its local copy after Set does not poison the cached entry (P1-6).
func (c *Cache) Set(key string, metadata *BookMetadata, rawJSON string) {
	c.mu.Lock()
	c.entries[key] = &cacheEntry{
		kind:      cacheKindMetadata,
		metadata:  cloneMetadata(metadata),
		rawJSON:   rawJSON,
		expiresAt: time.Now().Add(c.ttl),
	}
	c.mu.Unlock()
}

// SetCandidates stores a candidate slice in the cache with the
// configured TTL. The stored slice and its Candidate.Metadata values
// are deep copies (P1-6).
func (c *Cache) SetCandidates(key string, candidates []Candidate, rawJSON string) {
	c.mu.Lock()
	c.entries[key] = &cacheEntry{
		kind:       cacheKindCandidates,
		candidates: cloneCandidates(candidates),
		rawJSON:    rawJSON,
		expiresAt:  time.Now().Add(c.ttl),
	}
	c.mu.Unlock()
}

// cloneMetadata returns a deep copy of md. The slice fields
// (Authors, Publishers, Categories) are duplicated so callers cannot
// mutate the cached entry by appending or reassigning elements
// in-place. Returns nil when md is nil so the cache layer can carry a
// "no result" sentinel without allocating.
func cloneMetadata(md *BookMetadata) *BookMetadata {
	if md == nil {
		return nil
	}
	out := *md
	if md.Authors != nil {
		out.Authors = append([]string(nil), md.Authors...)
	}
	if md.Publishers != nil {
		out.Publishers = append([]string(nil), md.Publishers...)
	}
	if md.Categories != nil {
		out.Categories = append([]string(nil), md.Categories...)
	}
	return &out
}

// cloneCandidates returns a deep copy of cs, including a deep copy of
// each Candidate's Metadata slice fields. Returns nil for a nil input
// so the cache layer round-trips empty cleanly. Field-by-field
// construction (P2-D) avoids the previous shallow-assign-then-
// overwrite waste of allocating the embedded Metadata twice.
func cloneCandidates(cs []Candidate) []Candidate {
	if cs == nil {
		return nil
	}
	out := make([]Candidate, len(cs))
	for i, c := range cs {
		out[i] = Candidate{
			Metadata:   *cloneMetadata(&c.Metadata),
			Confidence: c.Confidence,
			Reason:     c.Reason,
		}
	}
	return out
}

// CachedProvider wraps a Provider with an in-memory cache.
type CachedProvider struct {
	inner Provider
	cache *Cache
}

// NewCachedProvider returns a CachedProvider that caches results from the inner provider.
func NewCachedProvider(inner Provider, cache *Cache) *CachedProvider {
	return &CachedProvider{inner: inner, cache: cache}
}

// Name returns the underlying provider's identifier.
func (p *CachedProvider) Name() string {
	return p.inner.Name()
}

// SearchByISBN checks the cache first, then falls back to the inner provider.
func (p *CachedProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	key := isbnCacheKey(p.inner.Name(), isbn)

	if md, raw, ok := p.cache.Get(key); ok {
		return md, raw, nil
	}

	md, raw, err := p.inner.SearchByISBN(ctx, isbn)
	if err != nil {
		return nil, raw, err
	}

	p.cache.Set(key, md, raw)
	return md, raw, nil
}

// SearchByTitle checks the cache first, then falls back to the inner
// provider. The cached value is the full ranked candidate slice from
// the inner provider — calling this method MUST go through
// querynorm.Variants in the inner provider; the cache is just a memo.
//
// The body conforms to the structural delegation pattern enforced
// by [title_search_uses_querynorm_contract_test.go]: (a) inner.
// SearchByTitle's result is forwarded via the final return or via
// a tracked-and-unmutated assigned name, AND (b) the body does not
// reference net/http's request surface.
func (p *CachedProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	key := titleCacheKey(p.inner.Name(), title, author)
	if cands, raw, ok := p.cache.GetCandidates(key); ok {
		return cands, raw, nil
	}

	cands, raw, err := p.inner.SearchByTitle(ctx, title, author)
	if err != nil {
		return nil, raw, err
	}

	p.cache.SetCandidates(key, cands, raw)
	return cands, raw, nil
}

// titleCacheKey is the per-provider/title/author cache key. Length-
// prefixed (P1-10 mirror invariant) so embedded NUL bytes or rare
// unicode boundaries cannot collide two distinct (title, author)
// pairs into the same key.
func titleCacheKey(provider, title, author string) string {
	return fmt.Sprintf("%s|t|%d|%s|%d|%s", provider, len(title), title, len(author), author)
}

// isbnCacheKey is the per-provider/ISBN cache key. Length-prefixed
// for symmetry with titleCacheKey (P2-B): even though no current
// caller emits an ISBN containing a NUL byte or pipe, mirroring the
// title scheme keeps both shapes future-proof against any caller
// that ever passes a raw user-supplied identifier through the cache.
// The kind discriminator (`|i|`) keeps ISBN and title keyspaces
// disjoint without relying on raw NUL separators.
func isbnCacheKey(provider, isbn string) string {
	return fmt.Sprintf("%s|i|%d|%s", provider, len(isbn), isbn)
}
