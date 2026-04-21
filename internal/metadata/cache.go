package metadata

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"
)

// cacheEntry stores a cached metadata result with an expiration time.
type cacheEntry struct {
	metadata  *BookMetadata
	rawJSON   string
	expiresAt time.Time
}

// Cache provides a simple TTL-based in-memory cache for metadata lookups.
type Cache struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
	ttl     time.Duration
}

// NewCache returns a new Cache with the given TTL for entries.
func NewCache(ttl time.Duration) *Cache {
	return &Cache{
		entries: make(map[string]*cacheEntry),
		ttl:     ttl,
	}
}

// Get retrieves cached metadata by key. Returns the metadata, raw JSON, and
// whether the entry was found and not expired.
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
		// Re-check: entry may have been refreshed by another goroutine
		if e, ok := c.entries[key]; ok && time.Now().After(e.expiresAt) {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return nil, "", false
	}
	md := entry.metadata
	raw := entry.rawJSON
	c.mu.RUnlock()
	return md, raw, true
}

// StartCleanup begins periodic removal of expired entries.
func (c *Cache) StartCleanup(interval time.Duration) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				log.Print("metadata cache cleanup panic recovered: ", r, "\n", string(stack))
			}
		}()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			c.mu.Lock()
			now := time.Now()
			for k, v := range c.entries {
				if now.After(v.expiresAt) {
					delete(c.entries, k)
				}
			}
			c.mu.Unlock()
		}
	}()
}

// Set stores metadata in the cache with the configured TTL.
func (c *Cache) Set(key string, metadata *BookMetadata, rawJSON string) {
	c.mu.Lock()
	c.entries[key] = &cacheEntry{
		metadata:  metadata,
		rawJSON:   rawJSON,
		expiresAt: time.Now().Add(c.ttl),
	}
	c.mu.Unlock()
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
	key := fmt.Sprintf("%s\x00isbn\x00%s", p.inner.Name(), isbn)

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

// SearchByTitle checks the cache first, then falls back to the inner provider.
func (p *CachedProvider) SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error) {
	key := fmt.Sprintf("%s\x00title\x00%s\x00%s", p.inner.Name(), title, author)

	if md, raw, ok := p.cache.Get(key); ok {
		return md, raw, nil
	}

	md, raw, err := p.inner.SearchByTitle(ctx, title, author)
	if err != nil {
		return nil, raw, err
	}

	p.cache.Set(key, md, raw)
	return md, raw, nil
}
