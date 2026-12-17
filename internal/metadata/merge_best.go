package metadata

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// mergeBestCandidate ranks candidates by confidence, breaking ties by
// verified ISBN, source name, and provider order within that source.
// Only candidates matching the top candidate's identity can contribute.
// A verified lookup can draw fields only from other verified results.
func mergeBestCandidate(sources []SourceResult) (BookMetadata, float64, []string, map[string]float64, *Candidate) {
	type entry struct {
		candidate Candidate
		source    string
	}
	var ranked []entry
	for _, source := range sources {
		for _, candidate := range source.Candidates {
			ranked = append(ranked, entry{candidate, source.Source})
		}
	}
	if len(ranked) == 0 {
		return BookMetadata{}, 0, nil, nil, nil
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		left, right := ranked[i].candidate, ranked[j].candidate
		if left.Confidence != right.Confidence {
			return left.Confidence > right.Confidence
		}
		if (left.Reason == ReasonISBN) != (right.Reason == ReasonISBN) {
			return left.Reason == ReasonISBN
		}
		return ranked[i].source < ranked[j].source
	})

	top := ranked[0]
	key := DedupKeyForCandidate(top.candidate)
	merged := BookMetadata{}
	byField := make(map[string]float64)
	var contributingSources []string
	var coverCandidate *Candidate
	seen := make(map[string]bool)
	add := func(e entry, sameEdition bool) {
		md := e.candidate.Metadata
		// Placeholders and contradictory numbers never become catalog identifiers.
		md.ISBN10, md.ISBN13 = editionISBNs(md)
		if merged.CoverURL == "" && sameEdition && md.CoverURL != "" {
			coverCandidate = &e.candidate
		}
		if fillFrom(&merged, md, e.candidate.Confidence, byField, sameEdition) && !seen[e.source] {
			seen[e.source] = true
			contributingSources = append(contributingSources, e.source)
		}
	}

	topMetadata := top.candidate.Metadata
	topISBN10, topISBN13 := metadataISBNs(topMetadata)
	// Open Library search fields can summarize multiple editions. A
	// contradictory pair likewise cannot justify applying edition fields.
	add(top, !isOpenLibraryWork(topMetadata) && !contradictoryISBNs(topISBN10, topISBN13))
	if key != "" {
		for _, e := range ranked[1:] {
			if top.candidate.Reason == ReasonISBN && e.candidate.Reason != ReasonISBN {
				continue
			}
			isbn10, isbn13 := editionISBNs(e.candidate.Metadata)
			switch {
			case matchingISBNs(merged.ISBN10, merged.ISBN13, isbn10, isbn13):
				add(e, true)
			case strings.HasPrefix(key, "tk:") && DedupKeyForCandidate(e.candidate) == key:
				add(e, false)
			}
		}
	}
	return merged, top.candidate.Confidence, contributingSources, byField, coverCandidate
}

var (
	isbn10Pattern  = regexp.MustCompile(`^[0-9]{9}[0-9X]$`)
	isbn13Pattern  = regexp.MustCompile(`^97[89][0-9]{10}$`)
	isbnSeparators = strings.NewReplacer(" ", "", "-", "")
)

func normalizeISBN(raw string) (isbn10, isbn13 string) {
	isbn := strings.ToUpper(isbnSeparators.Replace(raw))
	switch {
	case isbn10Pattern.MatchString(isbn) && validISBN10Checksum(isbn):
		return isbn, ""
	case isbn13Pattern.MatchString(isbn) && validISBN13Checksum(isbn):
		return "", isbn
	default:
		return "", ""
	}
}

func validISBN10Checksum(isbn string) bool {
	sum := 0
	for i := 0; i < len(isbn); i++ {
		digit := int(isbn[i] - '0')
		if isbn[i] == 'X' {
			digit = 10
		}
		sum += (10 - i) * digit
	}
	return sum%11 == 0
}

func validISBN13Checksum(isbn string) bool {
	return isbn13CheckDigit(isbn[:12]) == isbn[12]
}

func isbn13CheckDigit(body string) byte {
	sum := 0
	for i := 0; i < len(body); i++ {
		sum += (1 + 2*(i%2)) * int(body[i]-'0')
	}
	return '0' + byte((10-sum%10)%10)
}

// ISBN-10s correspond to the 978 range only. The formats have different
// check digits, so compare the shared nine-digit body.
func equivalentISBNs(isbn10, isbn13 string) bool {
	return len(isbn10) == 10 && len(isbn13) == 13 && strings.HasPrefix(isbn13, "978") && isbn10[:9] == isbn13[3:12]
}

// CanonicalISBN13 returns a validated ISBN as thirteen digits.
func CanonicalISBN13(raw string) string {
	isbn10, isbn13 := normalizeISBN(raw)
	if isbn10 != "" {
		body := "978" + isbn10[:9]
		return body + string(isbn13CheckDigit(body))
	}
	return isbn13
}

func metadataISBNs(md BookMetadata) (isbn10, isbn13 string) {
	isbn10, _ = normalizeISBN(md.ISBN10)
	_, isbn13 = normalizeISBN(md.ISBN13)
	return isbn10, isbn13
}

func editionISBNs(md BookMetadata) (isbn10, isbn13 string) {
	isbn10, isbn13 = metadataISBNs(md)
	if isOpenLibraryWork(md) || contradictoryISBNs(isbn10, isbn13) {
		return "", ""
	}
	return isbn10, isbn13
}

func contradictoryISBNs(isbn10, isbn13 string) bool {
	return isbn10 != "" && isbn13 != "" && !equivalentISBNs(isbn10, isbn13)
}

func verifiesRequestedISBN(md BookMetadata, requested string) bool {
	isbn10, isbn13 := editionISBNs(md)
	query10, query13 := normalizeISBN(requested)
	return matchingISBNs(isbn10, isbn13, query10, query13)
}

func matchingISBNs(a10, a13, b10, b13 string) bool {
	if (a10 != "" && b10 != "" && a10 != b10) || (a13 != "" && b13 != "" && a13 != b13) {
		return false
	}
	return (a10 != "" && a10 == b10) ||
		(a13 != "" && a13 == b13) ||
		equivalentISBNs(a10, b13) ||
		equivalentISBNs(b10, a13)
}

// fillFrom fills empty scalars and prefers more complete lists, tracking the
// confidence of each value actually written. A title-author match can support
// work-level fields. It cannot establish the edition for publication details,
// cover art, descriptions, or external edition identifiers.
func fillFrom(dst *BookMetadata, src BookMetadata, confidence float64, byField map[string]float64, sameEdition bool) bool {
	contributed := false
	mark := func(field string) {
		byField[field] = confidence
		contributed = true
	}
	fillString := func(dst *string, src, field string) {
		if *dst == "" && src != "" {
			*dst = src
			mark(field)
		}
	}
	fillList := func(dst *[]string, src []string, field string) {
		if len(src) > len(*dst) {
			*dst = slices.Clone(src)
			mark(field)
		}
	}

	fillString(&dst.Title, src.Title, "title")
	fillList(&dst.Authors, src.Authors, "authors")
	fillList(&dst.Categories, src.Categories, "categories")
	if sameEdition {
		fillString(&dst.Subtitle, src.Subtitle, "subtitle")
		fillString(&dst.Description, src.Description, "description")
		fillString(&dst.PublicationDate, src.PublicationDate, "publicationDate")
		fillString(&dst.Language, src.Language, "language")
		fillString(&dst.CoverURL, src.CoverURL, "coverUrl")
		fillString(&dst.ISBN10, src.ISBN10, "isbn10")
		fillString(&dst.ISBN13, src.ISBN13, "isbn13")
		fillString(&dst.LCCN, src.LCCN, "lccn")
		fillString(&dst.OCLC, src.OCLC, "oclc")
		fillString(&dst.OpenLibraryID, src.OpenLibraryID, "openLibraryId")
		fillString(&dst.GoogleID, src.GoogleID, "googleId")
		fillList(&dst.Publishers, src.Publishers, "publishers")
		if dst.PageCount == 0 && src.PageCount > 0 {
			dst.PageCount = src.PageCount
			mark("pageCount")
		}
	}
	return contributed
}

// DedupKeyForCandidate returns the same identity key as the web candidate
// picker. An empty key means the candidate has insufficient identity evidence
// to group with another result.
func DedupKeyForCandidate(c Candidate) string {
	return dedupKeyForBookMetadata(c.Metadata)
}

func dedupKeyForBookMetadata(md BookMetadata) string {
	if !isOpenLibraryWork(md) {
		isbn10, isbn13 := metadataISBNs(md)
		switch {
		case contradictoryISBNs(isbn10, isbn13):
			return ""
		case isbn13 != "":
			return "isbn13:" + isbn13
		case isbn10 != "":
			return "isbn13:" + CanonicalISBN13(isbn10)
		}
	}
	if len(md.Authors) == 0 {
		return ""
	}
	fields := [5]string{md.Title, md.Authors[0], md.Language, md.PublicationDate, ""}
	if len(md.Publishers) > 0 {
		fields[4] = md.Publishers[0]
	}
	for i, field := range fields {
		normalized, ok := normalizeCandidateText(field)
		if !ok || (i < 2 && normalized == "") {
			return ""
		}
		fields[i] = normalized
	}
	if fields[2] != "" || fields[3] != "" || fields[4] != "" {
		return "tk:" + strings.Join(fields[:], "|")
	}
	return "tk:" + strings.Join(fields[:2], "|")
}

// Count both before decomposition and after expansion so equivalent
// spellings agree on whether a field can supply a key.
const maxCandidateIdentityRunes = 4096

const combiningGraphemeJoiner = '\u034f'

// Keep this in sync with web/src/lib/candidates.ts. Canonical normalization
// equates spellings that differ only in Unicode composition.
func normalizeCandidateText(s string) (string, bool) {
	var input strings.Builder
	count := 0
	for _, r := range s {
		if r == combiningGraphemeJoiner {
			continue
		}
		count++
		if count > maxCandidateIdentityRunes {
			return "", false
		}
		input.WriteRune(r)
	}
	count = 0
	insertedJoiner := false
	var normalized strings.Builder
	inWord, hasIdentity := false, false
	for _, r := range norm.NFD.String(input.String()) {
		if r == combiningGraphemeJoiner {
			insertedJoiner = true
			continue
		}
		count++
		if count > maxCandidateIdentityRunes {
			return "", false
		}
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r):
			r = unicode.ToLower(r)
			if r == 'ς' {
				r = 'σ'
			}
			normalized.WriteRune(r)
			inWord, hasIdentity = true, true
		case r == '+' || r == '#':
			normalized.WriteRune(r)
			inWord = true
		case unicode.IsMark(r):
			if inWord {
				normalized.WriteRune(r)
			}
		default:
			if inWord {
				normalized.WriteByte(' ')
				inWord = false
			}
		}
	}
	if !hasIdentity {
		return "", true
	}
	key := strings.TrimSuffix(normalized.String(), " ")
	if insertedJoiner {
		key = orderCandidateMarks(key)
	}
	return key, true
}

// Go's stream-safe decomposition orders marks on either side of an inserted
// joiner independently. Restore canonical order across those boundaries.
func orderCandidateMarks(s string) string {
	type mark struct {
		value rune
		class uint8
	}
	var ordered strings.Builder
	var marks []mark
	writeMarks := func() {
		slices.SortStableFunc(marks, func(a, b mark) int { return int(a.class) - int(b.class) })
		for _, m := range marks {
			ordered.WriteRune(m.value)
		}
		marks = marks[:0]
	}
	for _, r := range s {
		class := norm.NFD.PropertiesString(string(r)).CCC()
		if class == 0 {
			writeMarks()
			ordered.WriteRune(r)
		} else {
			marks = append(marks, mark{value: r, class: class})
		}
	}
	writeMarks()
	return ordered.String()
}
