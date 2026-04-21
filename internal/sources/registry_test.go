package sources

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestAll_ReturnsCanonicalOrder(t *testing.T) {
	t.Parallel()

	want := []string{"calibre", "librarything", "csv", "json", "manual", "ebook_sync"}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("All() length = %d, want %d", len(got), len(want))
	}
	for i, s := range got {
		if s.ID != want[i] {
			t.Errorf("All()[%d].ID = %q, want %q", i, s.ID, want[i])
		}
	}
}

func TestAll_ReturnsDefensiveCopy(t *testing.T) {
	t.Parallel()

	first := All()
	if len(first) == 0 {
		t.Fatal("All() returned empty slice")
	}
	first[0].DisplayName = "Mutated"

	second := All()
	if second[0].DisplayName == "Mutated" {
		t.Errorf("All() leaked registry mutation: second[0].DisplayName = %q", second[0].DisplayName)
	}
}

func TestIDs_MatchesAll(t *testing.T) {
	t.Parallel()

	all := All()
	ids := IDs()
	if len(all) != len(ids) {
		t.Fatalf("IDs() length = %d, want %d", len(ids), len(all))
	}
	for i, s := range all {
		if ids[i] != s.ID {
			t.Errorf("IDs()[%d] = %q, want %q", i, ids[i], s.ID)
		}
	}
}

func TestValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
		want bool
	}{
		{name: "known calibre", id: "calibre", want: true},
		{name: "known manual", id: "manual", want: true},
		{name: "known ebook_sync", id: "ebook_sync", want: true},
		{name: "unknown value", id: "goodreads", want: false},
		{name: "empty", id: "", want: false},
		{name: "whitespace only", id: "   ", want: false},
		{name: "wrong case", id: "Calibre", want: false},
		{name: "leading space", id: " calibre", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Valid(tc.id); got != tc.want {
				t.Errorf("Valid(%q) = %v, want %v", tc.id, got, tc.want)
			}
		})
	}
}

func TestGet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		id        string
		wantFound bool
		wantName  string
	}{
		{name: "found calibre", id: "calibre", wantFound: true, wantName: "Calibre"},
		{name: "found manual", id: "manual", wantFound: true, wantName: "Manual"},
		{name: "unknown", id: "nope", wantFound: false},
		{name: "empty", id: "", wantFound: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Get(tc.id)
			if ok != tc.wantFound {
				t.Fatalf("Get(%q) found = %v, want %v", tc.id, ok, tc.wantFound)
			}
			if tc.wantFound && got.DisplayName != tc.wantName {
				t.Errorf("Get(%q).DisplayName = %q, want %q", tc.id, got.DisplayName, tc.wantName)
			}
		})
	}
}

func TestAllSourcesHaveRequiredFields(t *testing.T) {
	t.Parallel()

	for _, s := range All() {
		s := s
		t.Run(s.ID, func(t *testing.T) {
			t.Parallel()
			if strings.TrimSpace(s.ID) == "" {
				t.Error("Source.ID is empty")
			}
			if strings.TrimSpace(s.DisplayName) == "" {
				t.Errorf("Source(%s).DisplayName is empty", s.ID)
			}
			if strings.TrimSpace(s.Icon) == "" {
				t.Errorf("Source(%s).Icon is empty", s.ID)
			}
			if strings.TrimSpace(s.RouteSlug) == "" {
				t.Errorf("Source(%s).RouteSlug is empty", s.ID)
			}
		})
	}
}

func TestIDsAreUnique(t *testing.T) {
	t.Parallel()

	seen := make(map[string]struct{})
	for _, s := range All() {
		if _, ok := seen[s.ID]; ok {
			t.Errorf("duplicate Source.ID %q", s.ID)
		}
		seen[s.ID] = struct{}{}
	}
}

func TestSortedIDs(t *testing.T) {
	t.Parallel()

	got := SortedIDs()
	if !sort.StringsAreSorted(got) {
		t.Errorf("SortedIDs() is not sorted: %v", got)
	}
	if len(got) != len(All()) {
		t.Errorf("SortedIDs() length = %d, want %d", len(got), len(All()))
	}
	want := []string{"calibre", "csv", "ebook_sync", "json", "librarything", "manual"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SortedIDs() = %v, want %v", got, want)
	}
}

// TestSortedIDs_DefensiveCopy asserts mutating the slice returned by
// SortedIDs() does not affect subsequent calls — i.e. the registry cannot be
// poisoned by a caller.
func TestSortedIDs_DefensiveCopy(t *testing.T) {
	t.Parallel()

	first := SortedIDs()
	if len(first) == 0 {
		t.Fatal("SortedIDs() returned empty slice")
	}
	original := first[0]
	first[0] = "mutated"

	second := SortedIDs()
	if second[0] != original {
		t.Errorf("SortedIDs() leaked mutation: second[0] = %q, want %q", second[0], original)
	}
}

// TestRouteSlugMatchesTransform asserts every entry's RouteSlug is produced by
// the canonical transform (ID with underscores replaced by hyphens). This is a
// drift guard: adding a new source without the correct slug fails the test.
func TestRouteSlugMatchesTransform(t *testing.T) {
	t.Parallel()

	for _, s := range All() {
		s := s
		t.Run(s.ID, func(t *testing.T) {
			t.Parallel()
			want := strings.ReplaceAll(s.ID, "_", "-")
			if s.RouteSlug != want {
				t.Errorf("Source(%q).RouteSlug = %q, want %q", s.ID, s.RouteSlug, want)
			}
		})
	}
}

// TestSurfacedFlag documents the Surfaced contract: csv/json are not surfaced
// in navigable UI, everything else is. This test pins the expected values so
// accidental UI regressions surface early.
func TestSurfacedFlag(t *testing.T) {
	t.Parallel()

	want := map[string]bool{
		"calibre":      true,
		"librarything": true,
		"csv":          false,
		"json":         false,
		"manual":       true,
		"ebook_sync":   true,
	}
	for _, s := range All() {
		w, ok := want[s.ID]
		if !ok {
			t.Errorf("unexpected registry id %q; update TestSurfacedFlag", s.ID)
			continue
		}
		if s.Surfaced != w {
			t.Errorf("Source(%q).Surfaced = %v, want %v", s.ID, s.Surfaced, w)
		}
	}
}

func TestCheckConstraintList_ContainsAllIDs(t *testing.T) {
	t.Parallel()

	list := CheckConstraintList()
	for _, id := range IDs() {
		quoted := "'" + id + "'"
		if !strings.Contains(list, quoted) {
			t.Errorf("CheckConstraintList() = %q, missing %q", list, quoted)
		}
	}
}

func TestCheckConstraintList_Deterministic(t *testing.T) {
	t.Parallel()

	first := CheckConstraintList()
	second := CheckConstraintList()
	if first != second {
		t.Errorf("CheckConstraintList() not stable: %q vs %q", first, second)
	}
}

func TestDefaultIDIsValid(t *testing.T) {
	t.Parallel()
	if !Valid(DefaultID) {
		t.Errorf("DefaultID %q is not a registered source", DefaultID)
	}
}
