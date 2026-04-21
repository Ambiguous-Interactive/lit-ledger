// Package sources is the single source of truth for registered media sources.
// Every book row carries a Source ID drawn from this registry; the same
// registry is surfaced in filters, dashboards, badges, and the books.source
// CHECK constraint.
//
// RouteSlug convention: RouteSlug MUST equal strings.ReplaceAll(ID, "_", "-").
// The transform is enforced by TestRouteSlugMatchesTransform so adding a new
// entry automatically surfaces a deep link without manual lookup.
package sources

import (
	"sort"
	"strings"
	"sync"
)

// Source describes a registered media source that contributes books.
type Source struct {
	// ID is the stable machine identifier persisted on every book row.
	ID string `json:"id"`
	// DisplayName is the human-readable label for UIs.
	DisplayName string `json:"displayName"`
	// Icon is the lucide-react icon identifier frontends should render.
	Icon string `json:"icon"`
	// RouteSlug is the URL fragment used for deep links (e.g. "calibre").
	// Derived from ID via strings.ReplaceAll(ID, "_", "-").
	RouteSlug string `json:"routeSlug"`
	// Surfaced declares whether downstream UI (Library filter, Dashboard
	// stat strip, BookCard badge, nav affordances) should render this
	// source as a first-class option. Sources that are still persisted but
	// have no navigable UI future (bulk-import sources like csv/json whose
	// rows are indistinguishable from other library entries by design)
	// should set this to false. All sources — regardless of Surfaced —
	// continue to appear in the registry endpoint response so clients that
	// need an exhaustive list can still get one.
	Surfaced bool `json:"surfaced"`
}

// ordered registry. Insertion order here is the canonical display order
// returned by All(); clients rely on a stable ordering for Dashboard strips
// and filter panels.
var registry = []Source{
	{ID: "calibre", DisplayName: "Calibre", Icon: "book-open", RouteSlug: "calibre", Surfaced: true},
	{ID: "librarything", DisplayName: "LibraryThing", Icon: "library", RouteSlug: "librarything", Surfaced: true},
	{ID: "csv", DisplayName: "CSV Import", Icon: "file-text", RouteSlug: "csv", Surfaced: false},
	{ID: "json", DisplayName: "JSON Import", Icon: "file-json", RouteSlug: "json", Surfaced: false},
	{ID: "manual", DisplayName: "Manual", Icon: "pencil", RouteSlug: "manual", Surfaced: true},
	{ID: "ebook_sync", DisplayName: "Ebook Sync", Icon: "refresh-cw", RouteSlug: "ebook-sync", Surfaced: true},
}

// Canonical source id constants. Prefer these over string literals in
// callers that need to reference a specific connector by id (ingestion
// paths stamping books.source, tests asserting presence, etc.) so that
// renaming a source is a compiler-guided refactor rather than a grep.
const (
	// CalibreID is the registry id of the Calibre connector.
	CalibreID = "calibre"
	// LibraryThingID is the registry id of the LibraryThing connector.
	LibraryThingID = "librarything"
	// CSVID is the registry id of the CSV bulk-import pseudo-source.
	CSVID = "csv"
	// JSONID is the registry id of the JSON bulk-import pseudo-source.
	JSONID = "json"
	// ManualID is the registry id of the manual-entry pseudo-source.
	ManualID = "manual"
	// EbookSyncID is the registry id of the filesystem ebook-sync connector.
	EbookSyncID = "ebook_sync"
)

// DefaultID is the fallback source assigned when no explicit source is provided.
const DefaultID = ManualID

// indexByID lazily builds an ID-keyed lookup for O(1) Valid/Get. The
// registry is read-only after package init, so computing this once is safe.
var indexByID = sync.OnceValue(func() map[string]Source {
	m := make(map[string]Source, len(registry))
	for _, s := range registry {
		m[s.ID] = s
	}
	return m
})

// All returns a copy of the registered sources in canonical display order.
// The returned slice is safe for callers to mutate without affecting the registry.
func All() []Source {
	out := make([]Source, len(registry))
	copy(out, registry)
	return out
}

// IDs returns the set of registered source IDs in canonical display order.
func IDs() []string {
	out := make([]string, len(registry))
	for i, s := range registry {
		out[i] = s.ID
	}
	return out
}

// Valid reports whether id matches a registered source ID.
func Valid(id string) bool {
	_, ok := indexByID()[id]
	return ok
}

// Get returns the Source with the given ID and whether it was found.
func Get(id string) (Source, bool) {
	s, ok := indexByID()[id]
	return s, ok
}

// SortedIDs returns a lexicographically sorted copy of IDs() — useful for
// producing deterministic output in tests and generated CHECK constraints.
func SortedIDs() []string {
	ids := IDs()
	sort.Strings(ids)
	return ids
}

// CheckConstraintList returns a comma-separated SQL literal list of all
// registered IDs wrapped in single quotes, e.g. "'calibre','manual'".
// Used by the migration test to assert drift against the books.source
// CHECK constraint.
func CheckConstraintList() string {
	ids := SortedIDs()
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('\'')
		b.WriteString(id)
		b.WriteByte('\'')
	}
	return b.String()
}
