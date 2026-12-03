// Package querynorm provides pure helpers that turn a single
// (title, author) query into an ordered list of candidate variants for
// title-based metadata search providers. The cascade exists because
// upstream APIs reject decorated titles like
// "The Horse and His Boy (The Chronicles of Narnia, No. 5)" — stripping
// the trailing parenthetical lets the next variant match.
package querynorm

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// QueryVariant is one (title, author) pair to attempt against a provider.
type QueryVariant struct {
	Title  string
	Author string
	// Label is a human-readable identifier for diagnostics: one of
	// LabelOriginal, LabelStrippedDecoration, LabelStrippedSubtitle,
	// LabelNoAuthor. Mirrors the metadata.Reason* constants —
	// keep these tokens byte-for-byte in sync with that enum;
	// `internal/metadata` has a contract test that fails on drift.
	Label string
}

// Label* enumerate every Variants label this package emits. Mirrored
// against metadata.Reason* — the metadata package's
// TestReasonValues_Closed test fails if either side drifts.
const (
	LabelOriginal           = "original"
	LabelStrippedDecoration = "stripped-decoration"
	LabelStrippedSubtitle   = "stripped-subtitle"
	LabelNoAuthor           = "no-author"
)

// trailingDecorationPatterns is the closed set of regexes that recognise
// trailing series/edition decoration on a title. They are anchored to
// the end of the string so a parenthetical in the middle of a title
// (e.g. "Dr. Strangelove (or: How I Learned ...)") survives unless it
// matches one of the patterns AND is the last token. Compiled once at
// package init: no allocator pressure per request.
var trailingDecorationPatterns []*regexp.Regexp

// innerDecorationPatterns is the set of regexes evaluated against the
// inner substring of a trailing parenthetical/bracket. A trailing pair
// is stripped when ANY of these patterns matches the *inner* content.
// Built once at init().
//
// The patterns are deliberately split so each one carries its own
// "needs a digit" rule:
//   - The series-volume keywords (book, vol, volume, no, part) require
//     an adjacent digit so "(a book by author)" / "(no good)" survive.
//   - Bare `#` requires a digit (`#5`).
//   - The "series-vocabulary" keywords (series, chronicles, saga,
//     trilogy, cycle) match without a digit ("(Saga)" is itself a
//     decoration even with no number).
//   - The numeric "5 of 7" / "5/7" pattern has its own regex.
//   - Edition vocabulary (annotated, illustrated, …) matches without
//     a digit.
var innerDecorationPatterns []*regexp.Regexp

const editionVocabulary = `annotated|illustrated|unabridged|abridged|revised|deluxe|special|anniversary`
const editionOrdinal = `\d+(?:st|nd|rd|th)?|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth`
const editionFormat = `pocket|reader['’]s|collector['’]s|hardcover|hardback|paperback|large[ -]print|mass[ -]market(?: paperback)?|e-?book`
const editionModifier = `(?:` + editionVocabulary + `|` + editionOrdinal + `|` + editionFormat + `)`

var editionLabel = regexp.MustCompile(`(?i)^(?:(?:` + editionVocabulary + `)(?: (?:` + editionVocabulary + `))*` +
	`|(?:` + editionModifier + ` )*edition(?: \d+)?|(?:` + editionModifier + ` )+ed\.?)$`)

// IsEditionLabel reports whether a whole clause contains only edition wording.
func IsEditionLabel(clause string) bool {
	return editionLabel.MatchString(strings.Join(strings.Fields(clause), " "))
}

// subtitleSplitMinPrefix is the minimum length of the prefix for
// SubtitleStrip to keep — shorter prefixes are almost certainly noise
// (a single word like "1:" or "Re:") and stripping them produces
// useless variants.
const subtitleSplitMinPrefix = 3

func init() {
	// Inner-content patterns: a trailing paren is stripped if its
	// inner substring matches ANY of these. Each pattern is its own
	// rule so deleting any one of them is a CI-visible regression.
	innerDecorationPatterns = []*regexp.Regexp{
		// "Book 1", "Vol 2", "Volume 3", "No. 5", "Part 4", "# 7".
		// Requires a number after the keyword so "(a book by …)" /
		// "(the cat is no good)" don't fire.
		regexp.MustCompile(`(?i)\b(?:book|vol(?:ume)?|no|part)\.?\s*#?\s*\d+`),
		// "Number 5", "Number 12". Spelled-out variant of `# 5` /
		// `No. 5`. Requires an adjacent digit so "(a book number)"
		// without a count doesn't fire.
		regexp.MustCompile(`(?i)\bnumber\s*\d+\b`),
		// Bare `#` must be followed by digits — `#5`, `# 12`. Without
		// a digit the symbol could appear in a Twitter handle or
		// trademark notation.
		regexp.MustCompile(`(?i)#\s*\d+`),
		// Series-vocabulary words. Decoration-meaningful even without
		// a number: "(Saga)" / "(Trilogy)" / "(The Chronicles of …)"
		// are all bookkeeping tags the upstream API rejects.
		regexp.MustCompile(`(?i)\b(?:series|chronicles?|saga|trilogy|cycle)\b`),
		// "5 of 7" / "5/7" — explicit numeric position.
		regexp.MustCompile(`(?i)\b\d+\s*(?:of|/)\s*\d+\b`),
		// Edition vocabulary — "Annotated", "10th Anniversary
		// Edition", "Illustrated", "Deluxe", etc.
		regexp.MustCompile(`(?i)\b(?:` + editionVocabulary + `)\b`),
		// Bare "Edition" — "(Edition 3)", "(2nd Edition)",
		// "(Anniversary Edition)". Unlike the volume keywords this
		// does NOT require a digit because trailing parentheticals
		// containing the word "Edition" are reliably bookkeeping
		// tags ("(Reader's Edition)", "(Pocket Edition)") that
		// upstream APIs reject. Mid-string occurrences are protected
		// by the trailing-anchor on the OUTER regex pair, so a title
		// like "How to Multiply Edition Numbers" (no trailing paren)
		// is untouched.
		regexp.MustCompile(`(?i)\bedition\b`),
	}

	// Outer wrappers: ( … ) and [ … ]. We compile a regex that
	// matches a trailing pair of either flavor, anchored at $, then
	// re-test the captured inner substring against
	// innerDecorationPatterns. Two-step so the inner rules above own
	// the "matches a decoration?" decision and the outer regex only
	// has to care about delimiter matching + end-anchoring.
	trailingDecorationPatterns = []*regexp.Regexp{
		// Trailing (...). Captures the inner substring in group 1.
		regexp.MustCompile(`\(([^)]*)\)\s*$`),
		// Trailing [...].
		regexp.MustCompile(`\[([^\]]*)\]\s*$`),
	}
}

// StripDecoration peels trailing parenthetical or bracketed suffixes that
// look like series or edition decoration. It returns the cleaned title and
// the removed substrings. Mid-string parentheticals and the whitespace of
// a title without decoration stay intact.
//
// The detection is a two-step: an outer regex isolates the trailing
// (...) or [...] pair (and its inner substring), then the inner is
// matched against the closed set of innerDecorationPatterns. This keeps
// each "is this decoration?" rule small, named, and individually
// testable — deleting any one inner pattern fails CI on the
// per-keyword positive tests in querynorm_test.go.
func StripDecoration(title string) (cleaned string, removed []string) {
	current := title
	for {
		stripped, took := stripOneDecoration(current)
		if took == "" {
			break
		}
		removed = append(removed, took)
		current = stripped
	}
	return current, removed
}

// stripOneDecoration removes at most one trailing decoration and returns
// the cleaned head plus the literal decoration that was stripped (or "").
// Looping in StripDecoration is what gives that function its idempotence
// invariant: "Foo (Book 1) (2nd ed)" strips both pairs in one call so a
// second call has nothing left to strip.
func stripOneDecoration(title string) (cleaned string, decoration string) {
	trimmed := strings.TrimRight(title, " \t")
	for _, outer := range trailingDecorationPatterns {
		match := outer.FindStringSubmatchIndex(trimmed)
		if match == nil {
			continue
		}
		fullStart, fullEnd := match[0], match[1]
		innerStart, innerEnd := match[2], match[3]
		inner := trimmed[innerStart:innerEnd]

		if !innerLooksLikeDecoration(inner) {
			continue
		}

		full := trimmed[fullStart:fullEnd]
		head := strings.TrimRight(trimmed[:fullStart], " \t")
		if head == "" {
			continue
		}
		return head, full
	}
	return title, ""
}

// innerLooksLikeDecoration reports whether the substring inside a
// trailing (…) / […] matches any of the innerDecorationPatterns. A
// helper so callers (StripDecoration and tests) share one definition
// of "looks like decoration".
func innerLooksLikeDecoration(inner string) bool {
	for _, re := range innerDecorationPatterns {
		if re.MatchString(inner) {
			return true
		}
	}
	for clause := range strings.FieldsFuncSeq(inner, func(r rune) bool { return r == ',' || r == ';' }) {
		if IsEditionLabel(clause) {
			return true
		}
	}
	return false
}

// SubtitleStrip splits on the first ":" and returns the prefix when the
// prefix is non-trivial (>= subtitleSplitMinPrefix chars after trim).
// Otherwise returns title unchanged. Only the first colon is honored —
// "Dune: Book 1: The Sandworms" becomes "Dune".
func SubtitleStrip(title string) string {
	idx := strings.IndexByte(title, ':')
	if idx < 0 {
		return title
	}
	prefix := strings.TrimSpace(title[:idx])
	if len([]rune(prefix)) < subtitleSplitMinPrefix {
		return title
	}
	return prefix
}

// Variants returns an ordered, de-duplicated list of (title, author)
// attempts a provider should try in order. The cascade is:
//
//  1. original                                          (label: "original")
//  2. (StripDecoration(title), author)                  (label: "stripped-decoration") — only if different from #1
//  3. (SubtitleStrip(StripDecoration(title)), author)   (label: "stripped-subtitle")    — only if different from #1/#2
//  4. (StripDecoration(title), "")                      (label: "no-author")            — only emitted when author is
//     non-empty AND either (a) decoration was stripped or (b) subtitle
//     was stripped, since dropping the author on an already-precise
//     query adds noise.
//
// In particular: a clean title with an author present (e.g.
// `Variants("Foundation", "Isaac Asimov")`) returns a single
// `original` variant — emitting `no-author` would re-issue the same
// title without the author, which is weaker than the verbatim
// variant and dilutes the candidate pool.
//
// De-duplication keys on (Title, Author) after trim+lowercase. The
// key encodes the title length so embedded NUL bytes or rare unicode
// boundaries cannot collide two distinct (title, author) pairs into
// one key (the previous "\x00"-separator scheme had this hole). An
// already-clean input returns a single-variant slice so callers do not
// fan out unnecessary requests. Always returns a non-nil slice so
// callers can safely iterate without a nil-check; the slice is empty
// (length 0) when the input title is empty.
//
// Reason / Label values are the package-level Reason* constants in
// internal/metadata/scoring.go — an `enricher_reason_enum_test.go`
// invariant enforces that no other label string ever ships.
func Variants(title, author string) []QueryVariant {
	out := make([]QueryVariant, 0, 4)
	seen := make(map[string]struct{}, 4)

	add := func(t, a, label string) bool {
		t = strings.TrimSpace(t)
		a = strings.TrimSpace(a)
		if t == "" {
			return false
		}
		// Length-prefixed key: avoids the false-dedup hole where two
		// distinct (title, author) pairs collide because their
		// concatenation around a fixed separator (NUL, |, …) lines up
		// the same way after lowercasing. The length prefix is a
		// cheap unambiguous boundary.
		lt := strings.ToLower(t)
		la := strings.ToLower(a)
		// fmt.Sprintf would be a hot allocation here; the manual
		// concat with strconv-style itoa via strings.Builder costs
		// less and is just as collision-proof.
		var b strings.Builder
		b.Grow(len(lt) + len(la) + 16)
		// Itoa via strconv is fine — keep the import set minimal by
		// inlining a tiny base-10 writer. (len(t) is bounded by
		// MaxRequestSize; never exceeds an int.)
		writeBase10(&b, len(lt))
		b.WriteByte('|')
		b.WriteString(lt)
		b.WriteByte('|')
		b.WriteString(la)
		key := b.String()
		if _, ok := seen[key]; ok {
			return false
		}
		seen[key] = struct{}{}
		out = append(out, QueryVariant{Title: t, Author: a, Label: label})
		return true
	}

	add(title, author, LabelOriginal)

	stripped, removed := StripDecoration(title)
	decorationStripped := stripped != title
	if decorationStripped {
		add(stripped, author, LabelStrippedDecoration)
	}

	subtitleStripped := false
	if sub := SubtitleStrip(stripped); sub != stripped {
		if add(sub, author, LabelStrippedSubtitle) {
			subtitleStripped = true
		}
	}

	// Emit `no-author` only when author is non-empty AND either
	// decoration was stripped or subtitle was stripped. The non-empty
	// author gate avoids re-issuing a (title, "") request that would
	// duplicate the original; the decoration/subtitle gate avoids
	// dropping the author on a query that was already precise.
	//
	// In the trivial "Foundation" + "Isaac Asimov" case, neither
	// strip occurred (stripped == title, no subtitle), so we skip the
	// no-author variant — the original was already as precise as we
	// can get.
	if author != "" && (decorationStripped || subtitleStripped) {
		add(stripped, "", LabelNoAuthor)
	}
	// Silence unused-warning on `removed` so we keep the explicit
	// receiver — future logging hooks can read it.
	_ = removed

	return out
}

// writeBase10 writes the unsigned decimal representation of n into b.
// Used by Variants' dedup key to avoid pulling fmt into the package's
// hot path. Handles the n < 0 case as -<abs(n)> for symmetry, but in
// practice Variants only passes string lengths.
func writeBase10(b *strings.Builder, n int) {
	if n == 0 {
		b.WriteByte('0')
		return
	}
	if n < 0 {
		b.WriteByte('-')
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	b.Write(buf[i:])
}

// NormalizeForCompare returns the lowercase, NFKD-decomposed,
// punctuation-stripped, whitespace-collapsed token list of s. Used by
// the scoring layer; exported for test coverage of the underlying
// normalization rules.
//
// Empty input returns nil so callers can use len(...)==0 to detect the
// "nothing to compare" branch without an extra check.
func NormalizeForCompare(s string) []string {
	if s == "" {
		return nil
	}

	decomposed := norm.NFKD.String(s)
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		switch {
		case unicode.Is(unicode.Mn, r):
			// Mn = nonspacing marks (combining diacritics). Drop after
			// NFKD decomposition so "café" → "cafe".
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			// Punctuation, spaces, symbols collapse to a single space.
			b.WriteByte(' ')
		}
	}

	return strings.Fields(b.String())
}
