package metadata

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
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
				{Metadata: BookMetadata{Title: "Foo: A Novel", ISBN13: "9780441172719"}, Confidence: 0.95},
			},
		},
	}
	merged, top, _, _, _ := mergeBestCandidate(sources)
	if merged.Title != "Foo: A Novel" {
		t.Errorf("Title = %q, want %q", merged.Title, "Foo: A Novel")
	}
	if merged.ISBN13 != "9780441172719" {
		t.Errorf("ISBN13 = %q, want %q", merged.ISBN13, "9780441172719")
	}
	if top != 0.95 {
		t.Errorf("topConfidence = %v, want 0.95", top)
	}
}

func TestMergeBestCandidate_RejectsOtherEditionFields(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo: A Novel", ISBN13: "9780441172719"},
				Confidence: 0.95,
			}},
		},
		{
			Source: "providerB",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo: A Novel", ISBN13: "9780593099322", OCLC: "oc-42"},
				Confidence: 0.80,
			}},
		},
	}
	merged, _, _, _, _ := mergeBestCandidate(sources)
	if merged.OCLC != "" {
		t.Errorf("OCLC = %q, want empty because the runner-up has a different ISBN", merged.OCLC)
	}
}

func TestMergeBestCandidate_DedupesByISBN13(t *testing.T) {
	t.Parallel()
	sources := []SourceResult{
		{
			Source: "providerA",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Same Book", ISBN13: "9780441172719"},
				Confidence: 0.70,
			}},
		},
		{
			Source: "providerB",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Same Book (Diff Edition)", ISBN13: "9780441172719"},
				Confidence: 0.90,
			}},
		},
	}
	merged, top, sources2, _, _ := mergeBestCandidate(sources)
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
	_, top, _, _, _ := mergeBestCandidate(sources)
	if top != 0.87 {
		t.Errorf("topConfidence = %v, want 0.87", top)
	}
}

func TestMergeBestCandidate_EmptyInput(t *testing.T) {
	t.Parallel()
	merged, top, sources, byField, _ := mergeBestCandidate(nil)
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
	merged, _, contribs, _, _ := mergeBestCandidate(sources)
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
				Metadata:   BookMetadata{Title: "Foo!", Authors: []string{"A", "B", "C"}},
				Confidence: 0.70,
			}},
		},
	}
	merged, _, contribs, byField, _ := mergeBestCandidate(sources)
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
				Metadata:   BookMetadata{Title: "Foo", ISBN13: "9780441172719"},
				Confidence: 0.90,
			}},
		},
		{
			Source: "bravo",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo", ISBN13: "9780441172719", OCLC: "oc-42"},
				Confidence: 0.80,
			}},
		},
		{
			Source: "charlie",
			Candidates: []Candidate{{
				Metadata:   BookMetadata{Title: "Foo", ISBN13: "9780441172719", LCCN: "lc-99"},
				Confidence: 0.70,
			}},
		},
	}
	merged, _, contribs, fields, _ := mergeBestCandidate(sources)
	if merged.OCLC != "oc-42" || merged.LCCN != "lc-99" || fields["oclc"] != 0.80 || fields["lccn"] != 0.70 {
		t.Errorf("compatible editions should contribute identifiers with their own confidence, got %+v (%v)", merged, fields)
	}
	want := []string{"alpha", "bravo", "charlie"}
	if !reflect.DeepEqual(contribs, want) {
		t.Errorf("contributingSources = %v, want %v (first-appearance order)", contribs, want)
	}
}

func TestMergeBestCandidate_RequiresEvidenceForEditionFields(t *testing.T) {
	t.Parallel()
	const (
		isbn13 = "9780441172719"
		isbn10 = "0441172717"
	)
	for _, tc := range []struct {
		name                      string
		winner, runnerUp          BookMetadata
		wantCategory, wantEdition bool
	}{
		{
			name:     "unrelated books",
			winner:   BookMetadata{Title: "雪国", Authors: []string{"川端康成"}},
			runnerUp: BookMetadata{Title: "三体", Authors: []string{"刘慈欣"}},
		},
		{
			name:     "insufficient evidence",
			winner:   BookMetadata{Title: "Home"},
			runnerUp: BookMetadata{Title: "Home"},
		},
		{
			name:         "same title and author without an ISBN",
			winner:       BookMetadata{Title: "Dune", Authors: []string{"Frank Herbert"}},
			runnerUp:     BookMetadata{Title: "Dune!", Authors: []string{"Frank Herbert"}},
			wantCategory: true,
		},
		{
			name:         "same ISBN can fill missing fields",
			winner:       BookMetadata{Title: "Dune", ISBN13: isbn13},
			runnerUp:     BookMetadata{Title: "Dune!", ISBN13: isbn13, ISBN10: isbn10},
			wantCategory: true,
			wantEdition:  true,
		},
		{
			name:     "conflicting secondary ISBN",
			winner:   BookMetadata{Title: "Dune", ISBN13: isbn13},
			runnerUp: BookMetadata{Title: "Dune!", ISBN13: isbn13, ISBN10: "059309932X"},
		},
		{
			name:         "equivalent ISBN formats can fill missing fields",
			winner:       BookMetadata{Title: "Dune", ISBN13: isbn13},
			runnerUp:     BookMetadata{Title: "Dune!", ISBN10: isbn10},
			wantCategory: true,
			wantEdition:  true,
		},
		{
			name:     "an Open Library work cannot donate edition fields",
			winner:   BookMetadata{Title: "Dune", ISBN13: isbn13},
			runnerUp: BookMetadata{Title: "Dune!", ISBN13: isbn13, OpenLibraryID: "/works/OL893415W"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runnerUp := tc.runnerUp
			runnerUp.Categories = []string{"Fiction"}
			runnerUp.CoverURL = "https://example.com/cover.jpg"
			runnerUp.PageCount = 400
			if runnerUp.OpenLibraryID == "" {
				runnerUp.OpenLibraryID = "OL123M"
			}
			merged, confidence, _, fields, _ := mergeBestCandidate([]SourceResult{
				{Source: "winner", Candidates: []Candidate{{Metadata: tc.winner, Confidence: 0.95}}},
				{Source: "runner-up", Candidates: []Candidate{{Metadata: runnerUp, Confidence: 0.90}}},
			})
			if merged.Title != tc.winner.Title || confidence != 0.95 {
				t.Errorf("winner and score changed: %q at %v", merged.Title, confidence)
			}
			if got := len(merged.Categories) > 0; got != tc.wantCategory {
				t.Errorf("category contribution = %v, want %v", got, tc.wantCategory)
			}
			for field, populated := range map[string]bool{
				"coverUrl":      merged.CoverURL != "",
				"pageCount":     merged.PageCount > 0,
				"openLibraryId": merged.OpenLibraryID != "",
			} {
				score, recorded := fields[field]
				if populated != tc.wantEdition || recorded != tc.wantEdition || (recorded && score != 0.90) {
					t.Errorf("%s populated = %v, recorded = %v at %v, want contribution %v", field, populated, recorded, score, tc.wantEdition)
				}
			}
		})
	}
}

func TestMergeBestCandidate_WinningUnsupportedEditionFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, isbn10, openLibraryID string
	}{
		{name: "internally inconsistent ISBNs", isbn10: "059309932X"},
		{name: "Open Library work aggregates editions", openLibraryID: "/works/OL893415W"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			merged, score, _, fields, _ := mergeBestCandidate([]SourceResult{{
				Source: "source",
				Candidates: []Candidate{{
					Metadata: BookMetadata{
						Title: "Dune", Authors: []string{"Frank Herbert"},
						ISBN13: "9780441172719", ISBN10: tc.isbn10, OpenLibraryID: tc.openLibraryID,
						PageCount: 420, CoverURL: "https://example.com/cover.jpg",
					},
					Confidence: 0.95,
				}},
			}})
			if merged.Title != "Dune" || score != 0.95 {
				t.Fatalf("work title and score should remain, got %+v at %v", merged, score)
			}
			if merged.ISBN13 != "" || merged.ISBN10 != "" || merged.PageCount != 0 || merged.CoverURL != "" || merged.OpenLibraryID != "" {
				t.Errorf("found unsupported edition fields: %+v", merged)
			}
			if _, ok := fields["pageCount"]; ok {
				t.Errorf("unsupported page count has provenance: %v", fields)
			}
		})
	}
}

func TestDedupKey_MirrorsFrontend(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../testdata/metadata-candidate-identity.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name        string
		Left, Right BookMetadata
		Keys        [2]string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			got := [2]string{
				DedupKeyForCandidate(Candidate{Metadata: tc.Left}),
				DedupKeyForCandidate(Candidate{Metadata: tc.Right}),
			}
			if got != tc.Keys {
				t.Errorf("candidate keys = %q, want %q", got, tc.Keys)
			}
		})
	}
}

func TestDedupKey_BoundsDecomposedIdentityText(t *testing.T) {
	t.Parallel()
	prefix := strings.Repeat("\U00010428", 4094)
	authors := []string{"Luna West"}
	for _, tc := range []struct {
		name string
		md   BookMetadata
		want string
	}{
		{"fits after decomposition", BookMetadata{Title: prefix + "é", Authors: authors}, "tk:" + prefix + "e\u0301|luna west"},
		{"exceeds after decomposition", BookMetadata{Title: prefix + "ế", Authors: authors}, ""},
		{"exceeds before decomposition", BookMetadata{Title: prefix + "e\u0302\u0301", Authors: authors}, ""},
		{"oversized edition hint", BookMetadata{Title: "Atlas", Authors: authors, Publishers: []string{prefix + "ế"}}, ""},
		{"verified identifier", BookMetadata{Title: prefix + "ế", Authors: authors, ISBN13: "9780441172719"}, "isbn13:9780441172719"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DedupKeyForCandidate(Candidate{Metadata: tc.md}); got != tc.want {
				t.Errorf("candidate key matches = false (got %d bytes, want %d)", len(got), len(tc.want))
			}
		})
	}
}
