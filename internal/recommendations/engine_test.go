package recommendations

import (
	"testing"
)

func TestDedupRemovesDuplicates(t *testing.T) {
	t.Parallel()
	results := []EngineResult{
		{Title: "Book One", Source: "tastedive", Score: 0.8},
		{Title: "book one", Source: "awards", Score: 0.6},
		{Title: "Book Two", Source: "tastedive", Score: 0.7},
	}

	deduped := dedup(results, map[string]bool{})
	if len(deduped) != 2 {
		t.Errorf("dedup returned %d results, want 2", len(deduped))
	}
}

func TestDedupExcludesOwned(t *testing.T) {
	t.Parallel()
	results := []EngineResult{
		{Title: "Owned Book", Source: "tastedive", Score: 0.8},
		{Title: "New Book", Source: "awards", Score: 0.6},
	}

	owned := map[string]bool{"owned book": true}
	deduped := dedup(results, owned)
	if len(deduped) != 1 {
		t.Errorf("dedup returned %d results, want 1", len(deduped))
	}
	if deduped[0].Title != "New Book" {
		t.Errorf("expected 'New Book', got %q", deduped[0].Title)
	}
}
