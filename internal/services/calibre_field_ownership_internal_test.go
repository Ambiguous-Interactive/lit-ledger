package services

import (
	"errors"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
)

// Tags join Calibre field ownership through the same source-fields pipeline
// as the scalar fields: the observed set normalizes the way the import's tag
// links do, and a failed tags read marks the field unobserved for that sync
// instead of reading as an empty source set.
func TestCalibreSourceFieldsTagsOwnershipSemantics(t *testing.T) {
	svc := &CalibreSyncService{}
	svc.setLogger(discardLogger())
	cb := &calibre.CalibreBook{ID: 7, Description: "d", Language: "en"}

	t.Run("normalizes the observed set like the import links", func(t *testing.T) {
		observation := calibreImportObservation{
			authors: []calibre.CalibreAuthor{{Name: "Ada Lovelace", Sort: "Lovelace, Ada"}},
			tags:    []string{"  Sci-Fi ", "", "Sci-Fi", "Imported", "Imported"},
		}
		fields := svc.calibreSourceFields(cb, observation)
		if !fields.Observed {
			t.Fatal("an observed observation must mark the fields observed")
		}
		want := []string{"Sci-Fi", "Imported"}
		if !slices.Equal(fields.Tags, want) {
			t.Fatalf("tags = %v, want the trimmed deduplicated set %v", fields.Tags, want)
		}
	})

	t.Run("a failed tags read skips ownership instead of clearing", func(t *testing.T) {
		observation := calibreImportObservation{
			authors: []calibre.CalibreAuthor{{Name: "Ada Lovelace", Sort: "Lovelace, Ada"}},
			tagErr:  errors.New("sidecar stalled"),
		}
		fields := svc.calibreSourceFields(cb, observation)
		if fields.Tags != nil {
			t.Fatalf("tags = %v, want nil so the refresh skips tag ownership", fields.Tags)
		}
		if !fields.Observed {
			t.Fatal("the other fields stay observed when only the tags read fails")
		}
	})

	t.Run("an observed empty set stays an empty set", func(t *testing.T) {
		observation := calibreImportObservation{
			authors: []calibre.CalibreAuthor{{Name: "Ada Lovelace", Sort: "Lovelace, Ada"}},
			tags:    []string{"", "   "},
		}
		fields := svc.calibreSourceFields(cb, observation)
		if fields.Tags == nil || len(fields.Tags) != 0 {
			t.Fatalf("tags = %v, want an observed empty set that clears the links", fields.Tags)
		}
	})
}

// normalizeCalibreTagNames is the shared tag identity rule between the
// ownership baseline and the import's findOrCreateTags links.
func TestNormalizeCalibreTagNames(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "trims and drops empties", in: []string{" A ", "", "B"}, want: []string{"A", "B"}},
		{name: "collapses case-sensitive duplicates", in: []string{"SF", "sf", "SF"}, want: []string{"SF", "sf"}},
		{name: "keeps unicode spellings", in: []string{"科幻", "科幻"}, want: []string{"科幻"}},
		{name: "empty input stays empty", in: nil, want: []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeCalibreTagNames(tc.in)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("normalize(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
