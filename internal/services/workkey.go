// Package services — workkey.go derives a stable cross-source dedupe key
// for a book. The key is the forcing function behind PR-4 Workstream 4c:
// the same work arriving from two connectors (Calibre ebook + LibraryThing
// paperback) produces the same WorkKey, which lets the ingest path fold
// them into a single Book row with two Editions.
//
// Precedence:
//  1. ISBN-13 (normalized: digits only) — the most stable identifier.
//  2. ISBN-10 lifted to ISBN-13 via the 978-prefix algorithm.
//  3. Normalized title + "|" + normalized primary author. NFKD decomposes
//     accented characters, lowercase + punctuation-stripping collapses
//     formatting variance.
//
// The empty string is a legitimate return value (the book has no ISBN and
// no recognizable title/author). Callers MUST treat "" as "cannot dedupe"
// and fall back to creating a new Book — aggregating every unkeyable book
// into one row would corrupt the library.
package services

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"golang.org/x/text/unicode/norm"
)

// isbnDigitStripRe strips everything that is not a digit or an uppercase
// X (for the ISBN-10 check digit).
var isbnDigitStripRe = regexp.MustCompile(`[^0-9Xx]`)

// titleAuthorPunctRe removes Unicode-classified punctuation. Applied after
// NFKD decomposition so accent marks (which decompose into combining
// characters) are dropped via the separate pass in NormalizeTitleAuthor.
var titleAuthorPunctRe = regexp.MustCompile(`[[:punct:]]`)

// whitespaceCollapseRe collapses runs of whitespace into a single space.
var whitespaceCollapseRe = regexp.MustCompile(`\s+`)

// NormalizeISBN13 canonicalizes an ISBN string to a 13-digit sequence.
// Accepts input with arbitrary dashes, spaces, or mixed-case X check digits.
// If the input is exactly 10 digits (ISBN-10 shape), it is converted to
// ISBN-13 via the 978-prefix algorithm. Returns "" when the input does
// not resolve to a valid 13-digit or 10-digit sequence.
func NormalizeISBN13(raw string) string {
	stripped := isbnDigitStripRe.ReplaceAllString(strings.ToUpper(raw), "")
	switch len(stripped) {
	case 13:
		return stripped
	case 10:
		return isbn10To13(stripped)
	default:
		return ""
	}
}

// isbn10To13 converts a 10-character ISBN (ending in digit or X) to a
// 13-digit ISBN-13 with the 978 prefix. Returns "" on invalid input.
func isbn10To13(isbn10 string) string {
	if len(isbn10) != 10 {
		return ""
	}
	// The first 9 chars of ISBN-10 must be digits; the 10th is the check
	// digit (0-9 or X). We discard the old check digit and compute a new
	// one for 978 + first9.
	for i := 0; i < 9; i++ {
		if isbn10[i] < '0' || isbn10[i] > '9' {
			return ""
		}
	}
	last := isbn10[9]
	if !((last >= '0' && last <= '9') || last == 'X') {
		return ""
	}

	prefix := "978" + isbn10[:9]
	// ISBN-13 check digit: sum of digits weighted 1,3,1,3,... mod 10, then
	// (10 - mod) mod 10.
	sum := 0
	for i, c := range prefix {
		d := int(c - '0')
		if i%2 == 0 {
			sum += d
		} else {
			sum += d * 3
		}
	}
	check := (10 - (sum % 10)) % 10
	return prefix + string(rune('0'+check))
}

// NormalizeTitleAuthor produces a stable string by NFKD-decomposing both
// title and author, lowercasing, stripping punctuation, and collapsing
// whitespace. Joins the two components with "|" so an empty title or an
// empty author produces a key like "|author" / "title|" that still has
// enough shape to diagnose but cannot collide with a legitimate pair.
//
// Returns "" only when both inputs are empty after normalization.
func NormalizeTitleAuthor(title, primaryAuthor string) string {
	nt := normalizeTextForKey(title)
	na := normalizeTextForKey(primaryAuthor)
	if nt == "" && na == "" {
		return ""
	}
	return nt + "|" + na
}

// normalizeTextForKey NFKD-normalizes, lowercases, strips combining marks,
// strips punctuation, and collapses whitespace.
func normalizeTextForKey(s string) string {
	if s == "" {
		return ""
	}
	// NFKD decomposes accented characters into base + combining mark.
	decomposed := norm.NFKD.String(s)
	// Drop combining marks (accents). unicode.Mn covers nonspacing marks;
	// unicode.Mc and Me are rare but excluded for completeness.
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.ToLower(b.String())
	out = titleAuthorPunctRe.ReplaceAllString(out, " ")
	out = whitespaceCollapseRe.ReplaceAllString(out, " ")
	return strings.TrimSpace(out)
}

// WorkKey computes the canonical dedupe key for a book. It evaluates the
// ISBN precedence list (isbn13, then isbn10-to-13) before falling back to
// the title+author shape. `book` is accepted for forward compatibility
// even though the current implementation does not read from it — future
// extensions (e.g. pulling an `OpenLibrary work ID` out of book metadata)
// will fit the same signature.
//
// Returns "" when no ISBN is usable and both title and primaryAuthor are
// empty/unparseable.
func WorkKey(_ models.Book, isbn13, isbn10, title, primaryAuthor string) string {
	if key := NormalizeISBN13(isbn13); key != "" {
		return "isbn:" + key
	}
	if key := NormalizeISBN13(isbn10); key != "" {
		return "isbn:" + key
	}
	if ta := NormalizeTitleAuthor(title, primaryAuthor); ta != "" {
		return "ta:" + ta
	}
	return ""
}
