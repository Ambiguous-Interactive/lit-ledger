package metadata

import (
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// mergeBestCandidate flattens every Candidate from every provider into a
// single confidence-ranked list, deduplicates by [DedupKeyForCandidate]
// (ISBN-13 → ISBN-10 → normalized title|author key), keeps the highest-
// confidence representative per dedup group (ties broken by source name
// lexicographically for deterministic test output), and merges them: the
// top-confidence candidate is the skeleton, lower-confidence candidates
// fill blank scalar fields and replace shorter-than-theirs slice fields.
//
// The function returns the merged result along with three pieces of
// provenance:
//
//   - merged BookMetadata is the assembled best-of-the-best blend.
//   - topConfidence is the winning candidate's [Candidate.Confidence],
//     or 0 when the input has no candidates.
//   - contributingSources is the unique-by-first-appearance ordered list
//     of source names whose values appear in merged.
//   - contributingByField maps the JSON tag of a [BookMetadata] field
//     ("title", "isbn13", "coverUrl", etc.) to the confidence of the
//     candidate whose value landed there. The bulk-apply path uses this
//     to decide whether a high-confidence contributor may overwrite a
//     curated value under `confident-overwrite` strategy.
//
// Matches the dedup rules implemented by the frontend candidate picker
// at web/src/lib/candidates.ts so the two surfaces never disagree on
// which two candidates are "the same book". Pure function: deterministic
// for the same input, no I/O.
func mergeBestCandidate(sources []SourceResult) (BookMetadata, float64, []string, map[string]float64) {
	type entry struct {
		md         BookMetadata
		confidence float64
		source     string
	}

	var flat []entry
	for _, sr := range sources {
		for _, c := range sr.Candidates {
			flat = append(flat, entry{
				md:         c.Metadata,
				confidence: c.Confidence,
				source:     sr.Source,
			})
		}
	}
	if len(flat) == 0 {
		return BookMetadata{}, 0, nil, nil
	}

	// Bucket by dedup key, keeping the highest-confidence representative.
	// Tie-break by source name lexicographically for deterministic output.
	type bucket struct {
		entry      entry
		firstOrder int // insertion order so we can stable-sort when confidences tie
	}
	buckets := make(map[string]*bucket, len(flat))
	order := 0
	for _, e := range flat {
		key := dedupKeyForBookMetadata(e.md)
		existing, ok := buckets[key]
		if !ok {
			buckets[key] = &bucket{entry: e, firstOrder: order}
			order++
			continue
		}
		switch {
		case e.confidence > existing.entry.confidence:
			existing.entry = e
		case e.confidence == existing.entry.confidence && e.source < existing.entry.source:
			existing.entry = e
		}
	}

	winners := make([]entry, 0, len(buckets))
	winnerOrder := make(map[string]int, len(buckets))
	for k, b := range buckets {
		winners = append(winners, b.entry)
		winnerOrder[k] = b.firstOrder
	}
	sort.SliceStable(winners, func(i, j int) bool {
		if winners[i].confidence != winners[j].confidence {
			return winners[i].confidence > winners[j].confidence
		}
		// Confidence tie: lexicographic source name keeps the order
		// deterministic across runs and is independent of map iteration
		// order. Falls back to insertion order when the source names
		// also tie (same provider returned both — exotic but possible).
		if winners[i].source != winners[j].source {
			return winners[i].source < winners[j].source
		}
		return winnerOrder[dedupKeyForBookMetadata(winners[i].md)] <
			winnerOrder[dedupKeyForBookMetadata(winners[j].md)]
	})

	top := winners[0]
	merged := top.md
	contributingByField := map[string]float64{}
	contributingSources := []string{}
	seenSource := map[string]bool{}

	recordSource := func(src string) {
		if seenSource[src] {
			return
		}
		seenSource[src] = true
		contributingSources = append(contributingSources, src)
	}

	// Seed provenance from the top candidate. fillFrom mutates merged in
	// place and records (field → confidence) the first time a value lands
	// in a previously-empty field. The top candidate gets first crack at
	// every field.
	fillFrom(&merged, top.md, top.confidence, top.source, contributingByField, recordSource, true /*seedAll*/)
	for _, w := range winners[1:] {
		fillFrom(&merged, w.md, w.confidence, w.source, contributingByField, recordSource, false)
	}

	return merged, top.confidence, contributingSources, contributingByField
}

// fillFrom copies values from src into dst when dst's field is empty.
// When seedAll is true, every non-empty value on src is recorded in
// contributingByField and src's source is appended to contributing
// sources — used for the top winner so the skeleton's fields are
// attributed to it. When seedAll is false, only fields that dst
// previously had blank are recorded (the standard fill-in behavior).
//
// Slice fields are replaced when src's slice is longer than dst's; this
// matches the legacy [merge] behavior for provider-flavored arrays
// (Authors, Publishers, Categories) where the longer slice is the more
// complete record.
func fillFrom(
	dst *BookMetadata,
	src BookMetadata,
	confidence float64,
	source string,
	contributingByField map[string]float64,
	recordSource func(string),
	seedAll bool,
) {
	contributed := false
	// mark records this candidate as the provenance owner of fieldTag
	// the FIRST time the field is seen. Subsequent calls are no-ops so
	// the per-field confidence reflects the candidate whose value
	// actually landed in the merged skeleton (the top winner under
	// seedAll, the first-fill candidate otherwise). Used for scalar
	// fields and PageCount where the "blank-wins" rule means the
	// landed value cannot change after the first non-empty fill.
	mark := func(fieldTag string) {
		if _, set := contributingByField[fieldTag]; !set {
			contributingByField[fieldTag] = confidence
			contributed = true
		}
	}
	// markSliceReplaced is the slice-field analogue: it ALWAYS writes
	// the contributing confidence and source for fieldTag, even when a
	// previous candidate already provenance-owned it. The bulk-apply
	// path's confident-overwrite gate consults
	// `contributingByField[fieldTag]` to decide whether to replace a
	// curated value, so a runner-up that REPLACES a top winner's
	// shorter slice MUST become the new provenance owner — otherwise
	// the gate sees the top winner's higher confidence and overwrites
	// based on the wrong candidate's score. Without this distinction,
	// `confident-overwrite` for slice fields (a future contract on
	// this gate) would silently use stale provenance.
	markSliceReplaced := func(fieldTag string) {
		contributingByField[fieldTag] = confidence
		contributed = true
	}

	type stringField struct {
		dstPtr *string
		srcVal string
		tag    string
	}
	stringFields := []stringField{
		{&dst.Title, src.Title, "title"},
		{&dst.Subtitle, src.Subtitle, "subtitle"},
		{&dst.Description, src.Description, "description"},
		{&dst.PublicationDate, src.PublicationDate, "publicationDate"},
		{&dst.Language, src.Language, "language"},
		{&dst.CoverURL, src.CoverURL, "coverUrl"},
		{&dst.ISBN10, src.ISBN10, "isbn10"},
		{&dst.ISBN13, src.ISBN13, "isbn13"},
		{&dst.LCCN, src.LCCN, "lccn"},
		{&dst.OCLC, src.OCLC, "oclc"},
		{&dst.OpenLibraryID, src.OpenLibraryID, "openLibraryId"},
		{&dst.GoogleID, src.GoogleID, "googleId"},
	}
	for _, f := range stringFields {
		if seedAll {
			if f.srcVal != "" {
				if *f.dstPtr == "" {
					*f.dstPtr = f.srcVal
				}
				mark(f.tag)
			}
			continue
		}
		if *f.dstPtr == "" && f.srcVal != "" {
			*f.dstPtr = f.srcVal
			mark(f.tag)
		}
	}

	// PageCount is the only int field. Treat 0 as empty so a candidate
	// with PageCount=0 cannot overwrite a non-zero existing value.
	if seedAll {
		if src.PageCount > 0 {
			if dst.PageCount == 0 {
				dst.PageCount = src.PageCount
			}
			mark("pageCount")
		}
	} else if dst.PageCount == 0 && src.PageCount > 0 {
		dst.PageCount = src.PageCount
		mark("pageCount")
	}

	type sliceField struct {
		dstPtr *[]string
		srcVal []string
		tag    string
	}
	sliceFields := []sliceField{
		{&dst.Authors, src.Authors, "authors"},
		{&dst.Publishers, src.Publishers, "publishers"},
		{&dst.Categories, src.Categories, "categories"},
	}
	for _, f := range sliceFields {
		if seedAll {
			if len(f.srcVal) > 0 {
				if len(*f.dstPtr) == 0 {
					*f.dstPtr = append((*f.dstPtr)[:0], f.srcVal...)
				}
				mark(f.tag)
			}
			continue
		}
		if len(f.srcVal) > len(*f.dstPtr) {
			*f.dstPtr = append((*f.dstPtr)[:0], f.srcVal...)
			// Slice REPLACEMENT path: this candidate's longer slice
			// is now the landed value, so it MUST become the new
			// provenance owner — `mark` would no-op when the top
			// winner already wrote the slot, leaving stale (and
			// incorrect) confidence for the gating check downstream.
			markSliceReplaced(f.tag)
		}
	}

	if contributed {
		recordSource(source)
	}
}

// DedupKeyForCandidate returns the cross-provider dedup key for c.
// Mirrors web/src/lib/candidates.ts::dedupKeyForCandidate so the
// frontend picker and the backend merger never disagree on which
// candidates collapse into one group.
//
// Order: ISBN-13 (precise) → ISBN-10 → normalized title|author. The
// `tk:` prefix is the third-tier shape (matches the JS); the `isbn13:`
// / `isbn10:` prefixes namespace the precise keys so a title that
// happens to look like an ISBN cannot collide with the precise lookup.
func DedupKeyForCandidate(c Candidate) string {
	return dedupKeyForBookMetadata(c.Metadata)
}

func dedupKeyForBookMetadata(md BookMetadata) string {
	if md.ISBN13 != "" {
		return "isbn13:" + md.ISBN13
	}
	if md.ISBN10 != "" {
		return "isbn10:" + md.ISBN10
	}
	var firstAuthor string
	if len(md.Authors) > 0 {
		firstAuthor = md.Authors[0]
	}
	return "tk:" + normalizeTitleAuthorKey(md.Title, firstAuthor)
}

// normalizeTitleAuthorKey produces the backend mirror of
// `web/src/lib/candidates.ts::normalizeTitleAuthorKey`. The two surfaces
// MUST agree byte-for-byte so a candidate the frontend renders as one
// row is the same group the backend merger collapses to one entry.
//
// The transform is: NFKD-decompose, drop combining marks, lowercase,
// replace any non-ASCII-alphanumeric run with a single space, trim,
// then join title and first author with a literal `|`. Matches the JS
// regex `/[^a-z0-9]+/g` literally — i.e. ONLY ASCII a-z and 0-9 are
// kept; non-ASCII letters (Cyrillic, CJK, Greek, emoji, etc.) collapse
// to spaces and ultimately drop out of the key. This is a deliberate
// ASCII-strict mirror of the JS character class — using
// `unicode.IsLetter` / `unicode.IsDigit` here would diverge from the JS
// path on non-ASCII input and break the cross-language dedup contract.
//
// We deliberately do NOT delegate to [querynorm.NormalizeForCompare],
// which keeps non-ASCII letters (the scoring layer wants those for
// fuzzy match quality). The dedup-key parity contract is local to this
// file so a future scoring-layer change cannot silently break it.
func normalizeTitleAuthorKey(title, author string) string {
	return dedupKeyNormalizeASCII(title) + "|" + dedupKeyNormalizeASCII(author)
}

// dedupKeyNormalizeASCII is the strict-ASCII normalizer that backs
// [normalizeTitleAuthorKey]. It mirrors the JS pipeline in
// `web/src/lib/candidates.ts::normalizeTitleAuthorKey` byte-for-byte:
//
//  1. NFKD-decompose so accented letters split into base + combining mark.
//  2. Drop combining marks (Unicode category Mn) so "café" → "cafe".
//  3. Lowercase ASCII letters (other code points are not lowercased
//     because they are about to be dropped — JS's `toLowerCase()`
//     similarly does not affect characters that get filtered by the
//     subsequent `[^a-z0-9]+` regex).
//  4. Keep only ASCII a-z and 0-9; everything else becomes a single
//     space (runs of non-alphanumeric collapse via [strings.Fields]).
//  5. Trim and rejoin with single spaces.
//
// Returns "" for input that contains no ASCII alphanumeric characters
// after normalization (e.g. "日本", "🚀", "αβγ"). This empty-string
// outcome is the contract the JS regex produces and the parity tests
// pin in both languages.
func dedupKeyNormalizeASCII(s string) string {
	if s == "" {
		return ""
	}
	decomposed := norm.NFKD.String(s)
	var b strings.Builder
	b.Grow(len(decomposed))
	prevSpace := false
	for _, r := range decomposed {
		// Drop combining marks (the diacritics dropped by NFKD).
		// `unicode.Is(unicode.Mn, r)` is the same predicate the
		// querynorm scoring path uses; we keep the local copy so the
		// dedup-key contract is fully self-contained.
		if r >= 0x0300 && r <= 0x036F {
			continue
		}
		var keep byte
		switch {
		case r >= 'a' && r <= 'z':
			keep = byte(r)
		case r >= 'A' && r <= 'Z':
			keep = byte(r - 'A' + 'a')
		case r >= '0' && r <= '9':
			keep = byte(r)
		default:
			// Anything else (non-ASCII letter, punctuation, whitespace,
			// emoji, ...) becomes the separator. Adjacent runs collapse
			// to one space via the prevSpace guard so the output is
			// already normalized and the subsequent strings.Fields trim
			// is purely a leading/trailing whitespace cleanup.
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		b.WriteByte(keep)
		prevSpace = false
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
