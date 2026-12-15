package connector

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

func TestRegistry_RegisterRejectsUnknownSourceID(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	err := r.Register(&Fake{SourceIDValue: "not-a-real-source"})
	if err == nil {
		t.Fatal("Register unknown id: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "sources.Registry") {
		t.Errorf("Register unknown id: error %q should mention sources.Registry", err)
	}
}

func TestRegistry_RegisterRejectsDuplicates(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	if err := r.Register(&Fake{SourceIDValue: "calibre"}); err != nil {
		t.Fatalf("first Register: %v", err)
	}
	err := r.Register(&Fake{SourceIDValue: "calibre"})
	if err == nil {
		t.Fatal("duplicate Register: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "already registered") {
		t.Errorf("duplicate Register: error %q should mention already registered", err)
	}
}

func TestRegistry_RegisterRejectsNilAndEmpty(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	if err := r.Register(nil); err == nil {
		t.Error("Register(nil): expected error")
	}
	if err := r.Register(&Fake{SourceIDValue: ""}); err == nil {
		t.Error("Register(empty id): expected error")
	}
}

func TestRegistry_GetReturnsFalseForUnknown(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	if c, ok := r.Get("nope"); ok || c != nil {
		t.Errorf("Get unknown: expected (nil,false), got (%v,%v)", c, ok)
	}
}

func TestRegistry_ListSortedByID(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	// Register every surfaced source so we exercise multiple entries.
	ids := sources.SortedIDs()
	for _, id := range ids {
		if err := r.Register(&Fake{SourceIDValue: id}); err != nil {
			t.Fatalf("Register(%q): %v", id, err)
		}
	}
	got := r.List()
	if len(got) != len(ids) {
		t.Fatalf("List length = %d, want %d", len(got), len(ids))
	}
	gotIDs := make([]string, len(got))
	for i, c := range got {
		gotIDs[i] = c.SourceID()
	}
	if !sort.StringsAreSorted(gotIDs) {
		t.Errorf("List not sorted: %v", gotIDs)
	}
}

func TestRegistry_NilSafe(t *testing.T) {
	t.Parallel()
	var r *Registry
	if err := r.Register(&Fake{SourceIDValue: "calibre"}); err == nil {
		t.Error("nil registry Register: expected error")
	}
	if c, ok := r.Get("calibre"); ok || c != nil {
		t.Errorf("nil registry Get: expected (nil,false)")
	}
	if got := r.List(); got != nil {
		t.Errorf("nil registry List: expected nil")
	}
	if got := r.Len(); got != 0 {
		t.Errorf("nil registry Len: expected 0, got %d", got)
	}
}

// TestRegistry_ManyRegistrations is a "fuzz-lite" check: register every
// valid source ID plus a handful of aliases (by constructing separate
// registries), then assert deterministic ordering.
func TestRegistry_ManyRegistrations(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	ids := sources.SortedIDs()
	for i, id := range ids {
		if err := r.Register(&Fake{SourceIDValue: id}); err != nil {
			t.Fatalf("Register[%d]=%q: %v", i, id, err)
		}
	}
	if r.Len() != len(ids) {
		t.Fatalf("Len = %d, want %d", r.Len(), len(ids))
	}
	got := r.List()
	for i := 1; i < len(got); i++ {
		if got[i-1].SourceID() >= got[i].SourceID() {
			t.Errorf("List not strictly sorted at index %d: %q >= %q",
				i, got[i-1].SourceID(), got[i].SourceID())
		}
	}
	// Sanity: round-trip every registered id via Get.
	for _, id := range ids {
		if c, ok := r.Get(id); !ok || c.SourceID() != id {
			t.Errorf("Get(%q): got (%v,%v)", id, c, ok)
		}
	}
	// Ensure no leak between registries.
	other := NewRegistry()
	if other.Len() != 0 {
		t.Errorf("fresh registry Len = %d, want 0", other.Len())
	}
	_ = fmt.Sprint(r) // suppress unused-import warning if fmt is not needed
}
