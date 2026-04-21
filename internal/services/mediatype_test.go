package services

import (
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

// TestDeriveMediaType is a table-driven exercise of every classification
// branch in DeriveMediaType. New media-type signals MUST grow the table
// rather than a parallel test so coverage stays visible.
func TestDeriveMediaType(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		formats []models.BookFormat
		source  string
		want    string
	}{
		{
			name:    "digital: calibre epub",
			formats: []models.BookFormat{{Format: "epub"}},
			source:  "calibre",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: mixed recognized formats",
			formats: []models.BookFormat{{Format: "pdf"}, {Format: "mobi"}},
			source:  "calibre",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: uppercase extension is normalized",
			formats: []models.BookFormat{{Format: "EPUB"}},
			source:  "calibre",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: whitespace-padded extension",
			formats: []models.BookFormat{{Format: "  azw3 "}},
			source:  "calibre",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: format beats physical source",
			formats: []models.BookFormat{{Format: "epub"}},
			source:  "librarything",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "physical: librarything with no formats",
			formats: nil,
			source:  "librarything",
			want:    models.MediaTypePhysical,
		},
		{
			name:    "physical: librarything with empty-string format",
			formats: []models.BookFormat{{Format: ""}},
			source:  "librarything",
			want:    models.MediaTypePhysical,
		},
		{
			name:    "physical: librarything with unknown format",
			formats: []models.BookFormat{{Format: "vinyl"}},
			source:  "librarything",
			want:    models.MediaTypePhysical,
		},
		{
			name:    "unknown: manual source, no formats",
			formats: nil,
			source:  "manual",
			want:    models.MediaTypeUnknown,
		},
		{
			name:    "unknown: csv import, no formats",
			formats: nil,
			source:  "csv",
			want:    models.MediaTypeUnknown,
		},
		{
			name:    "unknown: calibre with no formats",
			formats: nil,
			source:  "calibre",
			want:    models.MediaTypeUnknown,
		},
		{
			name:    "unknown: unrecognized format on non-physical source",
			formats: []models.BookFormat{{Format: "m4a"}},
			source:  "ebook_sync",
			want:    models.MediaTypeUnknown,
		},
		{
			name:    "unknown: empty source and formats",
			formats: nil,
			source:  "",
			want:    models.MediaTypeUnknown,
		},
		{
			name:    "digital: cbz graphic-novel archive",
			formats: []models.BookFormat{{Format: "cbz"}},
			source:  "calibre",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: djvu scanned doc",
			formats: []models.BookFormat{{Format: "djvu"}},
			source:  "manual",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: txt plain text",
			formats: []models.BookFormat{{Format: "txt"}},
			source:  "manual",
			want:    models.MediaTypeDigital,
		},
		{
			name:    "digital: rtf rich text",
			formats: []models.BookFormat{{Format: "rtf"}},
			source:  "manual",
			want:    models.MediaTypeDigital,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := DeriveMediaType(tc.formats, tc.source)
			if got != tc.want {
				t.Fatalf("DeriveMediaType(%#v, %q) = %q, want %q",
					tc.formats, tc.source, got, tc.want)
			}
		})
	}
}

// TestDeriveMediaType_NeverReturnsBoth is a defensive negative-assertion
// sweep: MediaTypeBoth is RESERVED for PR-4's edition-based derivation
// (where a single Book row aggregates a digital edition AND a physical
// edition of the same work). The pure format+source derivation in this
// file MUST NEVER return it — if a future change adds "both" logic
// here, this test fails and the reviewer is forced to reconcile it
// against the PR-4 editions plan in `.llm/skills/media-type-coverage.md`.
//
// The input matrix iterates every recognized digital format, every
// canonical sources.* id, and the relevant edge strings (empty, padded,
// uppercase, unknown extension) so a regression cannot hide behind an
// exotic input the main table missed.
func TestDeriveMediaType_NeverReturnsBoth(t *testing.T) {
	t.Parallel()

	digitalFormats := []string{
		"epub", "pdf", "mobi", "azw3", "cbz", "cbr", "djvu", "txt", "rtf",
		"EPUB", " pdf ", "", "m4a", "vinyl", "unknown-ext",
	}
	// Deliberately mix canonical source ids with off-registry strings so
	// we also cover the `source=""` and `source="notaregisteredsource"`
	// shapes that DeriveMediaType still has to classify.
	sourceInputs := []string{
		"calibre",
		"librarything",
		"csv",
		"json",
		"manual",
		"ebook_sync",
		"",
		"unregistered",
		"LIBRARYTHING",
	}

	for _, src := range sourceInputs {
		for _, ext := range digitalFormats {
			// Empty format slice case.
			if got := DeriveMediaType(nil, src); got == "both" {
				t.Fatalf("DeriveMediaType(nil, %q) returned %q — 'both' is reserved for PR-4 edition-based derivation and MUST NOT come from the pure ingest path",
					src, got)
			}
			// Single-format case.
			formats := []models.BookFormat{{Format: ext}}
			if got := DeriveMediaType(formats, src); got == "both" {
				t.Fatalf("DeriveMediaType(%+v, %q) returned %q — 'both' is reserved for PR-4 edition-based derivation",
					formats, src, got)
			}
			// Multi-format case (mixes digital + unknown extension).
			multi := []models.BookFormat{{Format: ext}, {Format: "unknown-ext"}}
			if got := DeriveMediaType(multi, src); got == "both" {
				t.Fatalf("DeriveMediaType(%+v, %q) returned %q — 'both' is reserved for PR-4 edition-based derivation",
					multi, src, got)
			}
		}
	}
}

// TestDeriveMediaTypeFromEditions is the PR-4 companion to TestDeriveMediaType.
// DeriveMediaTypeFromEditions is the ONLY path that can legitimately return
// MediaTypeBoth — the format-based DeriveMediaType cannot observe physical
// editions and intentionally refuses the value. Keep rows in the table
// exhaustive across IsPhysical combinations so a future regression in the
// decision shape trips a test rather than a user's dashboard.
func TestDeriveMediaTypeFromEditions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		editions []models.Edition
		want     string
	}{
		{
			name:     "empty: unknown",
			editions: nil,
			want:     models.MediaTypeUnknown,
		},
		{
			name:     "digital only",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}},
			want:     models.MediaTypeDigital,
		},
		{
			name:     "multiple digital",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}, {IsPhysical: false, Format: "pdf"}},
			want:     models.MediaTypeDigital,
		},
		{
			name:     "physical only",
			editions: []models.Edition{{IsPhysical: true, Format: "paperback"}},
			want:     models.MediaTypePhysical,
		},
		{
			name:     "multiple physical",
			editions: []models.Edition{{IsPhysical: true, Format: "paperback"}, {IsPhysical: true, Format: "hardcover"}},
			want:     models.MediaTypePhysical,
		},
		{
			name:     "both: digital then physical",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}, {IsPhysical: true, Format: "paperback"}},
			want:     models.MediaTypeBoth,
		},
		{
			name:     "both: physical then digital",
			editions: []models.Edition{{IsPhysical: true, Format: "hardcover"}, {IsPhysical: false, Format: "pdf"}},
			want:     models.MediaTypeBoth,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeriveMediaTypeFromEditions(tc.editions); got != tc.want {
				t.Errorf("DeriveMediaTypeFromEditions(%+v) = %q, want %q", tc.editions, got, tc.want)
			}
		})
	}
}
