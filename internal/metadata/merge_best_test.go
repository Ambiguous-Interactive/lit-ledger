package metadata

import (
	"reflect"
	"testing"
)

func TestMergeBestCandidate_PicksHighestConfidenceAcrossProviders(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{
				{Metadata: BookMetadata{Title: "Foo"}, Confidence: 0.70},
			},
		},
		{
			Source: "providerB",
			Candidates: []Candidate{
				{Metadata: BookMetadata{Title: "Foo"}, Confidence: 0.65},
				{Metadata: BookMetadata{Title: "Foo: A Novel", ISBN13: "123"}, Confidence: 0.95},
			},
		},
	}
	merged, top, _, _ := mergeBestCandidate(sources)
	if merged.Title != "Foo: A Novel" {
		t.Errorf("Title = %q, want %q", merged.Title, "Foo: A Novel")
	}
	if merged.ISBN13 != "123" {
		t.Errorf("ISBN13 = %q, want %q", merged.ISBN13, "123")
	}
	if top != 0.95 {
		t.Errorf("topConfidence = %v, want 0.95", top)
	}
}

func TestMergeBestCandidate_SecondaryFillsBlankFields(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo: A Novel", ISBN13: "111"},
				Confidence: 0.95,
			}},
		},
		{
			Source: "providerB",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo: A Novel", ISBN13: "222", OCLC: "oc-42"},
				Confidence: 0.80,
			}},
		},
	}
	merged, _, _, _ := mergeBestCandidate(sources)
	if merged.OCLC != "oc-42" {
		t.Errorf("OCLC = %q, want %q (runner-up should fill the blank)", merged.OCLC, "oc-42")
	}
}

func TestMergeBestCandidate_DedupesByISBN13(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Same Book", ISBN13: "9780000000001"},
				Confidence: 0.70,
			}},
		},
		{
			Source: "providerB",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Same Book (Diff Edition)", ISBN13: "9780000000001"},
				Confidence: 0.90,
			}},
		},
	}
	merged, top, sources2, _ := mergeBestCandidate(sources)
	if merged.Title != "Same Book (Diff Edition)" {
		t.Errorf("Title = %q, want higher-confidence representative", merged.Title)
	}
	if top != 0.90 {
		t.Errorf("topConfidence = %v, want 0.90", top)
	}
	if len(sources2) != 1 {
		t.Errorf("contributingSources = %v, want exactly one (dedup collapsed both)", sources2)
	}
}

func TestMergeBestCandidate_ReturnsTopConfidence(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Test"},
				Confidence: 0.87,
			}},
		},
	}
	_, top, _, _ := mergeBestCandidate(sources)
	if top != 0.87 {
		t.Errorf("topConfidence = %v, want 0.87", top)
	}
}

func TestMergeBestCandidate_EmptyInput(t *testing.T) {
	t.Parallel()
	merged, top, sources, byField := mergeBestCandidate(nil)
	if !reflect.DeepEqual(merged, BookMetadata{}) {
		t.Errorf("merged = %+v, want zero value", merged)
	}
	if top != 0 {
		t.Errorf("topConfidence = %v, want 0", top)
	}
	if len(sources) != 0 {
		t.Errorf("contributingSources = %v, want empty", sources)
	}
	if len(byField) != 0 {
		t.Errorf("contributingByField = %v, want empty", byField)
	}
}

func TestMergeBestCandidate_TieBreakDeterministic(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "zulu",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Z book"},
				Confidence: 0.90,
			}},
		},
		{
			Source: "alpha",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "A book"},
				Confidence: 0.90,
			}},
		},
	}
	merged, _, contribs, _ := mergeBestCandidate(sources)
	// Two distinct dedup groups (different title-author keys); both
	// remain but the lexicographically-smaller source wins the top
	// slot, so the merged skeleton is "alpha"'s candidate.
	if merged.Title != "A book" {
		t.Errorf("Title = %q, want A book (alpha wins lexical tie-break)", merged.Title)
	}
	if len(contribs) == 0 || contribs[0] != "alpha" {
		t.Errorf("contributingSources[0] = %v, want alpha", contribs)
	}
}

// TestMergeBestCandidate_SliceReplacementUpdatesProvenance pins the
// fix for the M3 review finding: when a runner-up's longer Authors
// slice REPLACES the top winner's shorter slice, the per-field
// provenance map MUST be updated to reflect the runner-up's
// confidence (and the runner-up's source name MUST appear in
// contributingSources). Without this, a future
// `confident-overwrite` consumer of `contributingByField["authors"]`
// would gate on the top winner's score and unjustly overwrite
// curated data based on the wrong candidate's confidence.
func TestMergeBestCandidate_SliceReplacementUpdatesProvenance(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "alpha",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo", Authors: []string{"A"}},
				Confidence: 0.95,
			}},
		},
		{
			Source: "bravo",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo: Diff", Authors: []string{"A", "B", "C"}},
				Confidence: 0.70,
			}},
		},
	}
	merged, _, contribs, byField := mergeBestCandidate(sources)
	wantAuthors := []string{"A", "B", "C"}
	if !reflect.DeepEqual(merged.Authors, wantAuthors) {
		t.Errorf("Authors = %v, want %v (longer slice from runner-up)", merged.Authors, wantAuthors)
	}
	// Runner-up's confidence MUST be the new owner of the field.
	gotConf, ok := byField["authors"]
	if !ok {
		t.Fatalf("contributingByField[authors] missing, want runner-up confidence")
	}
	if gotConf != 0.70 {
		t.Errorf("contributingByField[authors] = %v, want 0.70 (runner-up's score)", gotConf)
	}
	// Runner-up's source name MUST appear in the contributing-sources
	// list (in addition to the top winner, which seeded the skeleton).
	foundBravo := false
	for _, s := range contribs {
		if s == "bravo" {
			foundBravo = true
			break
		}
	}
	if !foundBravo {
		t.Errorf("contributingSources = %v, want to include 'bravo' (runner-up that replaced slice)", contribs)
	}
}

func TestMergeBestCandidate_ContributingSources(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "alpha",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo", ISBN13: "111"},
				Confidence: 0.90,
			}},
		},
		{
			Source: "bravo",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Bar", ISBN13: "222", OCLC: "oc-42"},
				Confidence: 0.80,
			}},
		},
		{
			Source: "charlie",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Baz", ISBN13: "333", LCCN: "lc-99"},
				Confidence: 0.70,
			}},
		},
	}
	_, _, contribs, _ := mergeBestCandidate(sources)
	want := []string{"alpha", "bravo", "charlie"}
	if !reflect.DeepEqual(contribs, want) {
		t.Errorf("contributingSources = %v, want %v (first-appearance order)", contribs, want)
	}
}

// TestDedupKey_MirrorsFrontend pins the cross-language dedup contract:
// the backend [DedupKeyForCandidate] and the frontend
// `dedupKeyForCandidate` (web/src/lib/candidates.ts) MUST emit
// byte-identical outputs for the same input. The literal expected
// outputs in this table are duplicated in
// `web/src/lib/__tests__/candidates.test.ts`; updating one without the
// other surfaces as a parity drift the next test run catches.
func TestDedupKey_MirrorsFrontend(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		md       BookMetadata
		expected string
	}{
		{
			name:     "isbn13 wins precision",
			md:       BookMetadata{Title: "Foo", ISBN13: "9781234567897", ISBN10: "1234567890"},
			expected: "isbn13:9781234567897",
		},
		{
			name:     "isbn10 fallback",
			md:       BookMetadata{Title: "Foo", ISBN10: "1234567890"},
			expected: "isbn10:1234567890",
		},
		{
			name:     "title-author fallback",
			md:       BookMetadata{Title: "The Hobbit", Authors: []string{"J.R.R. Tolkien"}},
			expected: "tk:the hobbit|j r r tolkien",
		},
		{
			name:     "diacritics normalize",
			md:       BookMetadata{Title: "Café", Authors: []string{"Jürgen"}},
			expected: "tk:cafe|jurgen",
		},
		{
			name:     "no author",
			md:       BookMetadata{Title: "Solo"},
			expected: "tk:solo|",
		},
		{
			name:     "empty",
			md:       BookMetadata{},
			expected: "tk:|",
		},
		// Non-ASCII parity rows. The JS regex `/[^a-z0-9]+/g` strips
		// every non-ASCII letter, so Cyrillic / CJK / Greek titles
		// collapse to the empty string after normalization. The Go
		// dedup-key normalizer in `merge_best.go` mirrors that exact
		// behaviour (NOT querynorm.NormalizeForCompare, which keeps
		// non-ASCII letters for fuzzy scoring). The expected strings
		// below are duplicated VERBATIM in
		// `web/src/lib/__tests__/candidates.test.ts` — drift surfaces
		// as a literal-string mismatch in either suite.
		{
			name:     "ascii-only baseline",
			md:       BookMetadata{Title: "Foo Bar", Authors: []string{"Baz"}},
			expected: "tk:foo bar|baz",
		},
		{
			name:     "cyrillic drops to empty",
			md:       BookMetadata{Title: "Привет", Authors: []string{"Лев"}},
			expected: "tk:|",
		},
		{
			name:     "cjk drops to empty",
			md:       BookMetadata{Title: "日本の本", Authors: []string{"村上"}},
			expected: "tk:|",
		},
		{
			name:     "greek drops to empty",
			md:       BookMetadata{Title: "αβγ", Authors: []string{"Πλάτων"}},
			expected: "tk:|",
		},
		{
			name:     "emoji collapses to space, ascii survives",
			md:       BookMetadata{Title: "Hello 🚀", Authors: []string{"Bob"}},
			expected: "tk:hello|bob",
		},
		{
			name:     "mixed ascii + cjk keeps ascii",
			md:       BookMetadata{Title: "Foo 日本", Authors: []string{"Tom"}},
			expected: "tk:foo|tom",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := DedupKeyForCandidate(Candidate{Metadata: tc.md})
			if got != tc.expected {
				t.Errorf("DedupKeyForCandidate = %q, want %q", got, tc.expected)
			}
		})
	}
}
