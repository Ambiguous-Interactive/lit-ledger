package services

import (
	"net/url"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CoverFieldUpdate is the small subset of book-cover columns the routing
// helper inspects/mutates. The bulk-apply path builds an instance from
// an EnrichmentResult merge; the API Update handler builds one from the
// `updateBookRequest` JSON. Both flow through RouteCoverFields below.
//
// Pointer semantics mirror the JSON-merge contract: a `nil` pointer
// means "the caller did not touch this column" — an empty-string Deref
// means "explicit clear". Without the nil-vs-empty distinction the
// reroute logic cannot tell a coverless legacy row from an "I'm
// clearing the URL" intent.
type CoverFieldUpdate struct {
	CoverImageURL  *string
	CoverImagePath *string
}

// RouteCoverFields applies the URL-vs-path routing rule to the book
// row. It is the canonical, package-shared mirror of the frontend
// `routeCoverValue` helper (`web/src/lib/cover-routing.ts`); the
// invariant it enforces is "URL-shaped never lives on the
// coverImagePath column".
//
// The Update HTTP handler delegates here via `internal/api/books.go`'s
// `routeCoverFieldsForUpdate`, and the bulk-apply path
// (EnrichmentService.ApplyMergedToBook) reuses the same logic so a
// bulk-applied URL cover lands on the URL column even though the
// request never goes through the API handler.
//
// Validity criteria (scheme http/https, non-empty host, no Opaque)
// are pinned to the Cover handler's URL gate so the routing decision
// is consistent with what the cover endpoint will later accept as a
// redirect target. Drift would let a URL pass into coverImageUrl that
// the cover endpoint subsequently refuses, producing the same 404 the
// original bug caused.
//
// Behaviour matrix (full doc in `internal/api/books.go`'s
// `routeCoverFieldsForUpdate` comment, kept here in shorter form):
//
//   - URL set explicitly → URL column wins; if path column also
//     received a URL-shaped value via field-merge, scrub it. A
//     legitimate path is trimmed in place.
//   - URL nil or set-to-"" + path column is URL-shaped → promote
//     path to URL, clear path. (Empty-URL clear behaves identically
//     to absent so the empty-URL caller cannot orphan a URL on the
//     path column.)
//   - URL nil or set-to-"" + path column is plain path → trim path.
//   - Neither column touched → no-op.
func RouteCoverFields(book *models.Book, update CoverFieldUpdate) {
	if book == nil {
		return
	}

	urlSetExplicit := update.CoverImageURL != nil && strings.TrimSpace(*update.CoverImageURL) != ""

	if urlSetExplicit {
		if hasEmbeddedCredentials(*update.CoverImageURL) {
			book.CoverImageURL = ""
		}
		// Honour the explicit URL set; defend the path column against
		// a URL-shaped value the field-merge wrote into it in the
		// same request. A legitimate path is trimmed in place.
		if pathTrimmed := strings.TrimSpace(book.CoverImagePath); pathTrimmed != "" {
			if isURLShapedForCover(pathTrimmed) {
				book.CoverImagePath = ""
			} else {
				book.CoverImagePath = pathTrimmed
			}
		}
		return
	}

	if update.CoverImagePath == nil && update.CoverImageURL == nil {
		// Neither column touched — nothing to reroute.
		return
	}

	pathTrimmed := strings.TrimSpace(book.CoverImagePath)
	if pathTrimmed == "" {
		book.CoverImagePath = ""
		return
	}

	if hasEmbeddedCredentials(pathTrimmed) {
		book.CoverImagePath = ""
		return
	}

	if isURLShapedForCover(pathTrimmed) {
		// URL-shaped: route to URL column, clear path column. This
		// honours the caller's "clear URL" intent in the empty-URL
		// branch by replacing the empty string with the path-derived
		// URL — the alternative (silently leaving a URL on the path
		// column) is exactly the bug the routing exists to prevent.
		book.CoverImageURL = pathTrimmed
		book.CoverImagePath = ""
		return
	}

	book.CoverImagePath = pathTrimmed
}

// isURLShapedForCover applies the same URL-validity rule as the Cover
// handler's URL gate: parses cleanly, scheme is http/https, non-empty
// host, no Opaque component. Pinned to the cover handler so the
// routing decision is consistent with what the cover endpoint will
// later accept as a redirect target.
func isURLShapedForCover(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u == nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" || u.Opaque != "" {
		return false
	}
	if u.User != nil {
		return false
	}
	return true
}

func hasEmbeddedCredentials(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u != nil && u.User != nil
}
