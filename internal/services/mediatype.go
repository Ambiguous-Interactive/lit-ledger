// Package services — mediatype.go derives the `Book.MediaType` value at
// ingest time from the per-book format set and the connector's source id.
//
// Pure function by design: callers (calibre_sync_service, import_service)
// assemble their inputs and stamp the returned value on the Book before
// persisting. No DB handle, no logger, no config — anything that depends
// on external state belongs in the service that calls this.
package services

import (
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/sources"
)

// digitalFormatSet is the canonical set of format identifiers (lowercase,
// extension-only) that count as "digital" for media-type classification.
// Sourced from Calibre's observed format universe plus common text formats
// future connectors are likely to surface. Adding a new extension here is
// a deliberate change: the format must be a *self-contained digital file*
// of the book (not a companion asset like an audiobook cuesheet) and
// adding it must keep `TestDeriveMediaType` passing.
var digitalFormatSet = map[string]struct{}{
	"epub": {},
	"pdf":  {},
	"mobi": {},
	"azw3": {},
	"cbz":  {},
	"cbr":  {},
	"djvu": {},
	"txt":  {},
	"rtf":  {},
}

// physicalSourceSet enumerates connector source ids whose ingest shape is
// physical-only by contract. LibraryThing is the first (TSV + RSS both
// carry catalog metadata for physical copies, never ebook files). Future
// entries (e.g., "goodreads" if it lands as physical-shelf-only, or a
// paper-import CSV) belong here.
//
// A source id appearing here does NOT mean every book from that source is
// always physical — the derivation still prefers the format-driven signal,
// so a hypothetical LibraryThing row that somehow carried a format row
// (not the real shape today) would still classify as digital.
//
// The ids reference the canonical `sources.*ID` constants rather than
// raw string literals so a rename of a registry id is a compiler-guided
// refactor.
var physicalSourceSet = map[string]struct{}{
	sources.LibraryThingID: {},
}

// DeriveMediaType returns the MediaType* constant that best describes a
// book given its observed format set and its ingesting source id.
//
// Decision order:
//  1. If the formats slice contains at least one recognized digital
//     extension, return MediaTypeDigital. This is source-agnostic: a
//     Calibre-sourced book with an epub, a future Hardcover connector
//     that surfaces a digital edition, and a manually-uploaded pdf all
//     land here consistently.
//  2. If the source id is in `physicalSourceSet`, return
//     MediaTypePhysical. Evaluated after the format pass so a physical-
//     source row that unexpectedly carries a format still classifies
//     correctly.
//  3. Otherwise return MediaTypeUnknown. The function never returns
//     MediaTypeBoth — `both` requires edition-level evidence that a
//     single work has both a digital file AND a physical copy, which
//     lives on PR-4's editions table. Until then the ingest path cannot
//     derive it; callers that know better (e.g., a future dedupe path)
//     may stamp it directly.
//
// Empty / unrecognized format strings are ignored. Matching is
// case-insensitive on the extension — Calibre stores formats lowercased
// already, but defensive normalization means a future connector that
// emits "EPUB" will still classify as digital.
func DeriveMediaType(formats []models.BookFormat, source string) string {
	for i := range formats {
		ext := strings.ToLower(strings.TrimSpace(formats[i].Format))
		if ext == "" {
			continue
		}
		if _, ok := digitalFormatSet[ext]; ok {
			return models.MediaTypeDigital
		}
	}
	src := strings.ToLower(strings.TrimSpace(source))
	if _, ok := physicalSourceSet[src]; ok {
		return models.MediaTypePhysical
	}
	return models.MediaTypeUnknown
}

// DeriveMediaTypeFromEditions classifies a book from its full edition set.
// This is the authoritative derivation once PR-4 Workstream 4c has attached
// at least one edition row to the book — it is the only path that can
// legitimately return MediaTypeBoth.
//
// Decision table:
//
//	any physical AND any digital → MediaTypeBoth
//	any physical only            → MediaTypePhysical
//	any digital only             → MediaTypeDigital
//	no editions                  → MediaTypeUnknown (defensive; in practice
//	                                  callers will stamp media_type via
//	                                  DeriveMediaType on the Create path
//	                                  BEFORE the first edition row exists)
//
// "digital" here means any edition with is_physical=false, independent of
// its format field. "physical" means is_physical=true. The field is the
// forcing function: a future edition format that lives outside the
// digitalFormatSet (e.g., a streaming audiobook) classifies correctly as
// long as its is_physical boolean is honest.
func DeriveMediaTypeFromEditions(editions []models.Edition) string {
	hasPhysical := false
	hasDigital := false
	for i := range editions {
		if editions[i].IsPhysical {
			hasPhysical = true
		} else {
			hasDigital = true
		}
		if hasPhysical && hasDigital {
			return models.MediaTypeBoth
		}
	}
	switch {
	case hasPhysical && hasDigital:
		return models.MediaTypeBoth
	case hasPhysical:
		return models.MediaTypePhysical
	case hasDigital:
		return models.MediaTypeDigital
	default:
		return models.MediaTypeUnknown
	}
}
