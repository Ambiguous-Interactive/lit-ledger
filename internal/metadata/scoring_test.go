package metadata

import (
	"math"
	"testing"
)

func TestScoreCandidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		origTitle  string
		origAuthor string
		md         *BookMetadata
		want       func(float64) bool
		desc       string
	}{
		{
			name:       "identical_title_and_author_high_score",
			origTitle:  "The Horse and His Boy",
			origAuthor: "C. S. Lewis",
			md: &BookMetadata{
				Title:    "The Horse and His Boy",
				Authors:  []string{"C. S. Lewis"},
				ISBN13:   "9780064471053",
				CoverURL: "https://example.com/cover.jpg",
			},
			want: func(s float64) bool { return s >= 0.9 && s <= 1.0 },
			desc: ">= 0.9",
		},
		{
			name:       "identical_title_only_no_author_query",
			origTitle:  "Foundation",
			origAuthor: "",
			md: &BookMetadata{
				Title:    "Foundation",
				ISBN13:   "9780553293357",
				CoverURL: "https://example.com/cover.jpg",
			},
			// 0.55*1.0 + 0.25*1.0 + 0.10 + 0.10 = 1.0
			want: func(s float64) bool { return math.Abs(s-1.0) < 1e-9 },
			desc: "1.0",
		},
		{
			name:       "completely_different_title_isbn_cover_only",
			origTitle:  "Foo Bar",
			origAuthor: "",
			md: &BookMetadata{
				Title:    "Quux Baz",
				ISBN13:   "9780000000000",
				CoverURL: "https://example.com/cover.jpg",
			},
			// title=0, author=1.0, isbn=0.10, cover=0.10
			// total = 0.55*0 + 0.25*1.0 + 0.10 + 0.10 = 0.45
			want: func(s float64) bool { return math.Abs(s-0.45) < 1e-9 },
			desc: "0.45",
		},
		{
			name:       "completely_different_title_no_cover_no_isbn",
			origTitle:  "Foo Bar",
			origAuthor: "Anyone",
			md:         &BookMetadata{Title: "Quux Baz", Authors: []string{"Other"}},
			want:       func(s float64) bool { return math.Abs(s) < 1e-9 },
			desc:       "0",
		},
		{
			name:       "isbn_only_presence_boost",
			origTitle:  "Foo",
			origAuthor: "Bar",
			md:         &BookMetadata{Title: "Quux", Authors: []string{"Baz"}, ISBN13: "9780000000000"},
			// 0 + 0 + 0.10 + 0 = 0.10
			want: func(s float64) bool { return math.Abs(s-0.10) < 1e-9 },
			desc: "0.10",
		},
		{
			name:       "cover_only_presence_boost",
			origTitle:  "Foo",
			origAuthor: "Bar",
			md:         &BookMetadata{Title: "Quux", Authors: []string{"Baz"}, CoverURL: "https://x"},
			// 0 + 0 + 0 + 0.10 = 0.10
			want: func(s float64) bool { return math.Abs(s-0.10) < 1e-9 },
			desc: "0.10",
		},
		{
			name:       "isbn_and_cover_no_overlap",
			origTitle:  "Foo",
			origAuthor: "",
			md:         &BookMetadata{Title: "Quux", ISBN10: "0000000000", CoverURL: "https://x"},
			// 0 + 0.25 + 0.10 + 0.10 = 0.45
			want: func(s float64) bool { return math.Abs(s-0.45) < 1e-9 },
			desc: "0.45",
		},
		{
			name:       "partial_title_overlap",
			origTitle:  "Foundation Empire",
			origAuthor: "",
			md:         &BookMetadata{Title: "Foundation"},
			// Jaccard: {foundation, empire} ∩ {foundation} = 1, union = 2 → 0.5
			// 0.55 * 0.5 + 0.25 * 1.0 + 0 + 0 = 0.525
			want: func(s float64) bool { return math.Abs(s-0.525) < 1e-9 },
			desc: "0.525",
		},
		{
			name:       "nil_metadata_is_zero",
			origTitle:  "Foo",
			origAuthor: "",
			md:         nil,
			want:       func(s float64) bool { return s == 0 },
			desc:       "0",
		},
		{
			name:       "empty_query_title_yields_zero_title_term",
			origTitle:  "",
			origAuthor: "",
			md:         &BookMetadata{Title: "Anything"},
			// title term = 0 because query has no tokens
			// author term = 1.0 because query has no author
			// 0.55*0 + 0.25*1.0 = 0.25
			want: func(s float64) bool { return math.Abs(s-0.25) < 1e-9 },
			desc: "0.25",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ScoreCandidate(tc.origTitle, tc.origAuthor, tc.md)
			if got < 0 || got > 1 {
				t.Fatalf("ScoreCandidate out of [0,1]: got %v", got)
			}
			if !tc.want(got) {
				t.Errorf("ScoreCandidate(%q,%q,%+v) = %v, want %s", tc.origTitle, tc.origAuthor, tc.md, got, tc.desc)
			}
		})
	}
}

// TestScoreCandidate_WeightsSumToOne pins the invariant that the
// scoring weights add up to exactly 1.0 (within float epsilon). A
// well-meaning maintainer who tweaks one weight without the others
// would silently cap the maximum achievable score below 1.0 — with
// invisible downstream effects on the candidate-picker UI's "≥ 0.85"
// confidence threshold. Reference the Weight* exports by name so a
// rename is also caught at compile time.
func TestScoreCandidate_WeightsSumToOne(t *testing.T) {
	t.Parallel()

	sum := WeightTitle + WeightAuthor + WeightISBNPresence + WeightCoverPresence
	if math.Abs(sum-1.0) > 1e-9 {
		t.Fatalf("scoring weights must sum to 1.0; got %v (title=%v author=%v isbn=%v cover=%v)",
			sum, WeightTitle, WeightAuthor, WeightISBNPresence, WeightCoverPresence)
	}
}

// TestScoreCandidate_MaxAchievable verifies that a perfect-match
// candidate (identical title, identical author, ISBN present, cover
// present) achieves a score of exactly 1.0 to nine decimal places.
// Pairs with WeightsSumToOne so a future weight tweak can't quietly
// shift the ceiling.
func TestScoreCandidate_MaxAchievable(t *testing.T) {
	t.Parallel()

	got := ScoreCandidate("Foundation", "Isaac Asimov", &BookMetadata{
		Title:    "Foundation",
		Authors:  []string{"Isaac Asimov"},
		ISBN13:   "9780553293357",
		CoverURL: "https://example.com/cover.jpg",
	})
	if math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("max-achievable score = %v, want 1.0", got)
	}
}

// TestReasonValues_Closed asserts that ReasonValues lists every
// Reason* constant declared in the package. A new Reason* value added
// without updating ReasonValues silently escapes the closure
// guarantee — the per-Candidate Reason invariant in the wire payload
// then becomes "any string". Use reflection-free literal comparison
// so a typo in either declaration site fails this test.
func TestReasonValues_Closed(t *testing.T) {
	t.Parallel()

	want := []string{
		ReasonOriginal,
		ReasonStrippedDecoration,
		ReasonStrippedSubtitle,
		ReasonNoAuthor,
		ReasonISBN,
	}
	if len(ReasonValues) != len(want) {
		t.Fatalf("ReasonValues length drift: got %d, want %d", len(ReasonValues), len(want))
	}
	for i, v := range want {
		if ReasonValues[i] != v {
			t.Errorf("ReasonValues[%d] = %q, want %q", i, ReasonValues[i], v)
		}
	}
}

// TestMaxCandidates_StableAtFive locks the cap at 5. The value is documented in
// the source-query-resilience skill and the CHANGELOG; if a future tuning pass
// changes it, those callouts must be updated too — this test forces that
// coordination instead of letting docs silently drift.
func TestMaxCandidates_StableAtFive(t *testing.T) {
	if MaxCandidates != 5 {
		t.Fatalf("MaxCandidates changed: got %d, want 5; if this is intentional, update .llm/skills/source-query-resilience/SKILL.md and CHANGELOG.md as well", MaxCandidates)
	}
}

func TestScoreCandidate_Determinism(t *testing.T) {
	t.Parallel()

	md := &BookMetadata{
		Title:    "Foundation",
		Authors:  []string{"Isaac Asimov"},
		ISBN13:   "9780553293357",
		CoverURL: "https://example.com/cover.jpg",
	}
	first := ScoreCandidate("Foundation", "Isaac Asimov", md)
	for i := 0; i < 100; i++ {
		got := ScoreCandidate("Foundation", "Isaac Asimov", md)
		if got != first {
			t.Fatalf("non-deterministic at i=%d: got %v want %v", i, got, first)
		}
	}
}
