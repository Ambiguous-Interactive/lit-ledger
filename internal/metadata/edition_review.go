package metadata

import (
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
)

const comicIssueFractionGlyph = `[¼½¾⅐-⅞↉]`
const comicIssueSpace = `[\s\p{Zs}]*`
const comicIssueRequiredSpace = `[\s\p{Zs}]+`
const comicIssueDash = `[\p{Pd}−]`
const comicIssueBoundary = `(?:$|[^\p{L}\p{N}\p{M}_])`
const comicIssueCollectionBoundary = comicIssueSpace + `(?:$|[\p{Ps}\p{Pe}:,.;])`
const comicIssueRangeSeparator = comicIssueSpace + comicIssueDash + comicIssueSpace
const comicIssueListSeparator = `(?:` + comicIssueSpace + `[,/&+⁄]` + comicIssueSpace +
	`|` + comicIssueRequiredSpace + `(?i:and)` + comicIssueRequiredSpace + `)`
const comicIssueCollectionDescriptor = comicIssueRequiredSpace +
	`(?i:collected` + comicIssueRequiredSpace + `edition)` + comicIssueSpace + `$`

const markedComicIssuePattern = `#` + comicIssueSpace + `([-−]?)(?:[0-9]+(?:\.[0-9]+)*(?:(` +
	comicIssueSpace + `[/⁄]` + comicIssueSpace + `)[0-9]+)?|` + comicIssueFractionGlyph + `)([A-Za-z]*)`

const comicSeriesYear = `(?:19|20)[0-9]{2}`
const comicSeriesVolume = `(?i:vol(?:\.` + comicIssueSpace + `|(?:ume)?[\s\p{Zs}]+))(0*[1-9][0-9]*)`

var (
	comicSeriesQualifier = regexp.MustCompile(`\(` + comicIssueSpace +
		`(?:(` + comicSeriesYear + `)(?:` + comicIssueSpace + `[\p{Pd}−]` + comicIssueSpace + `(?:` + comicSeriesYear + `)?)?` +
		`|(?:[^(),]+,` + comicIssueSpace + `)?(` + comicSeriesYear + `)[\s\p{Zs}]+(?i:series)` +
		`|` + comicSeriesVolume + `)` + comicIssueSpace + `\)` + comicIssueSpace +
		`$|[\s\p{Zs}]+` + comicSeriesVolume + comicIssueSpace + `$`)
	editionTitleSymbols = strings.NewReplacer("+", " ", "#", " ")
	markedComicIssue    = regexp.MustCompile(markedComicIssuePattern)
	// A marked list must end at a collection boundary so a badge like
	// “, #1 New York Times Bestseller” does not hide the first issue.
	comicIssueCollectionTail = regexp.MustCompile(`^(?:` + comicIssueRangeSeparator +
		`(?:` + markedComicIssuePattern + comicIssueBoundary +
		`|(?:#` + comicIssueSpace + `)?\p{Nd}+` + comicIssueBoundary +
		`|` + comicIssueFractionGlyph + `[A-Za-z]*` + comicIssueCollectionBoundary + `)` +
		`|` + comicIssueListSeparator + markedComicIssuePattern +
		`(?:(?:` + comicIssueListSeparator + `|` + comicIssueRangeSeparator + `)` + markedComicIssuePattern + `)*` +
		`(?:` + comicIssueCollectionBoundary + `|` + comicIssueCollectionDescriptor +
		`|` + comicIssueRequiredSpace + comicIssueDash + comicIssueRequiredSpace + `))`)
	comicIssueSuffixedRangeTail = regexp.MustCompile(`^` + comicIssueRangeSeparator +
		`\p{Nd}+([A-Za-z]+)` + comicIssueCollectionBoundary)
)

// BulkEditionNeedsReview reports contradictory evidence that would make the
// merged result unsafe to apply without a librarian selecting the edition.
// When soleCatalogAuthor is provided, it is called only if a sole author
// could establish a credit conflict.
func BulkEditionNeedsReview(result *EnrichmentResult, catalogTitle, catalogDate string, soleCatalogAuthor func() (string, error)) (bool, error) {
	merged := result.Merged
	title := parseEditionReviewTitle(merged.Title)
	catalog := parseEditionReviewTitle(catalogTitle)
	if conflictingEditionTitles(title, catalog) {
		return true, nil
	}

	var author, reorderedAuthor string
	if len(merged.Authors) > 0 {
		author, reorderedAuthor = editionAuthorKeys(merged.Authors[0])
	}
	isbn10, isbn13 := editionISBNs(merged)
	catalogYear, mergedYear := publicationYear(catalogDate), publicationYear(merged.PublicationDate)
	competingEdition := catalogYear != 0 && mergedYear != 0 && catalogYear != mergedYear
	verifiedISBN := false

	// The apply floor describes the winning metadata's quality. Evidence of
	// another edition can still be useful without a cover or an ISBN.
	for _, source := range result.Sources {
		for _, candidate := range source.Candidates {
			md := candidate.Metadata
			other10, other13 := editionISBNs(md)
			otherTitle := parseEditionReviewTitle(md.Title)
			if matchingISBNs(isbn10, isbn13, other10, other13) {
				titleConflict := conflictingEditionTitles(title, otherTitle) ||
					conflictingEditionTitles(catalog, otherTitle)
				if candidate.Reason == ReasonISBN {
					// A reused ISBN can point to an unrelated title regardless of publication date.
					if titleConflict || materiallyDifferentTitles(merged.Title, md.Title, true) ||
						conflictingVerifiedWork(catalogTitle, md.Title, catalogYear, publicationYear(md.PublicationDate)) {
						return true, nil
					}
					verifiedISBN = true
				} else {
					competingEdition = competingEdition || titleConflict
				}
				continue
			}
			if title.key == "" || otherTitle.key != title.key || conflictingEditionTitles(title, otherTitle) ||
				author == "" || len(md.Authors) == 0 || isOpenLibraryWork(md) {
				continue
			}
			otherAuthor, reorderedOtherAuthor := editionAuthorKeys(md.Authors[0])
			if sameEditionAuthor(author, reorderedAuthor, otherAuthor, reorderedOtherAuthor) {
				otherYear := publicationYear(md.PublicationDate)
				competingEdition = competingEdition ||
					(isbn10 != "" || isbn13 != "") && (other10 != "" || other13 != "") ||
					mergedYear != 0 && otherYear != 0 && mergedYear != otherYear
			}
		}
	}
	if verifiedISBN {
		return false, nil
	}
	if competingEdition {
		return true, nil
	}
	// A later adaptation can share the original's title and author. An
	// additional credit is reason to review an undated, single-author record
	// before accepting an edition found by title.
	if soleCatalogAuthor == nil || isbn10 == "" && isbn13 == "" || strings.TrimSpace(catalogDate) != "" ||
		title.key == "" || title.key != catalog.key || !hasDistinctEditionAuthors(merged.Authors) {
		return false, nil
	}
	catalogAuthor, err := soleCatalogAuthor()
	if err != nil {
		return false, err
	}
	return hasAdditionalEditionAuthor(catalogAuthor, merged.Authors), nil
}

func hasDistinctEditionAuthors(authors []string) bool {
	if len(authors) < 2 {
		return false
	}
	var first, reorderedFirst string
	for _, name := range authors {
		ordered, reordered := editionAuthorKeys(name)
		if ordered == "" {
			continue
		}
		if first == "" {
			first, reorderedFirst = ordered, reordered
		} else if !sameEditionAuthor(first, reorderedFirst, ordered, reordered) {
			return true
		}
	}
	return false
}

func hasAdditionalEditionAuthor(catalogAuthor string, authors []string) bool {
	ordered, reordered := editionAuthorKeys(catalogAuthor)
	if ordered == "" {
		return false
	}
	var matched, additional bool
	for _, name := range authors {
		other, reorderedOther := editionAuthorKeys(name)
		if sameEditionAuthor(ordered, reordered, other, reorderedOther) {
			matched = true
		} else if other != "" {
			additional = true
		}
	}
	return matched && additional
}

func sameEditionAuthor(left, reorderedLeft, right, reorderedRight string) bool {
	return right != "" && (left == right ||
		reorderedLeft == "" && reorderedRight == left ||
		reorderedRight == "" && reorderedLeft == right)
}

func conflictingVerifiedWork(catalogTitle, providerTitle string, catalogYear, providerYear int) bool {
	yearDifference := catalogYear - providerYear
	// A shared prefix can be a subtitle or a sequel. Require stronger date
	// evidence in that case, even though unrelated titles alone are enough.
	checkTitleExtension := catalogYear != 0 && providerYear != 0 && (yearDifference <= -2 || yearDifference >= 2)
	return materiallyDifferentTitles(catalogTitle, providerTitle, checkTitleExtension)
}

func materiallyDifferentTitles(left, right string, checkTitleExtension bool) bool {
	leftWords := querynorm.NormalizeForCompare(editionReviewTitleKey(left))
	rightWords := querynorm.NormalizeForCompare(editionReviewTitleKey(right))
	if len(leftWords) == 0 || len(rightWords) == 0 || slices.Equal(leftWords, rightWords) {
		return false
	}
	if len(leftWords) > len(rightWords) {
		leftWords, rightWords, right = rightWords, leftWords, left
	}
	if slices.Equal(leftWords, rightWords[:len(leftWords)]) {
		if !checkTitleExtension {
			return false
		}
		// A delimiter identifies an extended title. A bare prefix can
		// also be the name of a different work in the same series.
		start, wordsBeforeDelimiter := 0, 0
		for offset, r := range right {
			if r != ':' && r != ',' {
				continue
			}
			// Count only the new segment. The normalized words before
			// this boundary already match the prefix checked above.
			wordsBeforeDelimiter += len(querynorm.NormalizeForCompare(editionReviewTitleKey(right[start:offset])))
			if wordsBeforeDelimiter == len(leftWords) {
				return false
			}
			if wordsBeforeDelimiter > len(leftWords) {
				break
			}
			start = offset + 1
		}
		return true
	}
	return jaccardTokens(leftWords, rightWords) < 0.2
}

func editionAuthorKeys(name string) (ordered, reordered string) {
	ordered, _ = normalizeCandidateText(name)
	// Library of Congress headings can use "family, given" order. A single
	// comma permits that comparison while preserving order for other names.
	family, given, hasComma := strings.Cut(name, ",")
	if !hasComma || strings.ContainsRune(given, ',') {
		return ordered, ""
	}
	familyKey, _ := normalizeCandidateText(family)
	givenKey, _ := normalizeCandidateText(given)
	if familyKey == "" || givenKey == "" {
		return ordered, ""
	}
	return ordered, givenKey + " " + familyKey
}

type editionReviewTitle struct {
	key        string
	seriesKey  string
	seriesBase string
	runYear    string
	runVolume  string
	issue      string
}

func parseEditionReviewTitle(title string) editionReviewTitle {
	parsed := editionReviewTitle{key: width.Fold.String(editionReviewTitleKey(title))}
	if parsed.key == "" || !strings.ContainsAny(title, "#＃") {
		return parsed
	}

	// Keep punctuation within issue identifiers before title normalization
	// splits them into words. Width folding handles fullwidth markers and digits.
	title = width.Fold.String(title)
	for _, match := range markedComicIssue.FindAllStringSubmatchIndex(title, -1) {
		prefix := title[:match[0]]
		seriesKey, _ := normalizeCandidateText(prefix)
		lastRune, _ := utf8.DecodeLastRuneInString(prefix)
		lastWord := seriesKey[strings.LastIndexByte(seriesKey, ' ')+1:]
		if seriesKey == "" || (unicode.IsLetter(lastRune) && singleLetterTitleWord(lastWord)) {
			continue
		}
		// The captures mark the sign, slash separator, and letter suffix.
		issueStart, digitsStart, issueEnd := match[2], match[3], match[1]
		separatorStart, separatorEnd, suffixStart := match[4], match[5], match[6]
		tail := title[issueEnd:]
		next, _ := utf8.DecodeRuneInString(tail)
		tokenContinues := unicode.IsLetter(next) || unicode.IsNumber(next) || unicode.IsMark(next)
		// A spaced slash can introduce an ordinal qualifier such as
		// "/ 2nd Printing" or "/ 2.ª impresión".
		if separatorStart >= 0 && strings.IndexFunc(title[separatorStart:separatorEnd], unicode.IsSpace) >= 0 {
			suffix := title[suffixStart:issueEnd]
			ordinalSuffix := isEnglishOrdinalSuffix(suffix)
			dottedOrdinal := suffix == "" && (strings.HasPrefix(tail, ".ª") || strings.HasPrefix(tail, ".º"))
			if tokenContinues || next == '_' || ordinalSuffix || dottedOrdinal {
				issueEnd = separatorStart
				tail = title[issueEnd:]
				tokenContinues = false
			}
		}
		// A collection range or an incomplete token cannot establish a
		// single issue. Leave it to the existing title checks.
		if tokenContinues || isComicIssueCollectionTail(tail) {
			return parsed
		}

		// Only the first applicable marker identifies the issue. Later
		// numbers can belong to a subtitle, collection, or promotion.
		parsed.seriesKey = seriesKey
		parsed.seriesBase = seriesKey
		parsed.readComicSeriesQualifiers(prefix)
		rawNumber := title[digitsStart:issueEnd]
		number := strings.Map(func(r rune) rune {
			switch {
			case unicode.IsSpace(r):
				return -1
			case r == '⁄':
				return '/'
			default:
				return r
			}
		}, norm.NFKC.String(rawNumber))
		parsed.issue = strings.TrimLeft(strings.ToLower(number), "0")
		if issueStart != digitsStart {
			parsed.issue = "-" + parsed.issue
		}
		parsed.key = editionReviewTitleKey(prefix + " " + title[issueStart:digitsStart] + number + tail)
		return parsed
	}
	return parsed
}

func isComicIssueCollectionTail(tail string) bool {
	if comicIssueCollectionTail.MatchString(tail) {
		return true
	}
	// In a subtitle such as “— 21st: A New Century”, the ordinal
	// can be followed by the same punctuation as an issue endpoint.
	suffixed := comicIssueSuffixedRangeTail.FindStringSubmatch(tail)
	return suffixed != nil && !isEnglishOrdinalSuffix(suffixed[1])
}

func isEnglishOrdinalSuffix(suffix string) bool {
	return slices.Contains([]string{"st", "nd", "rd", "th"}, strings.ToLower(suffix))
}

func (parsed *editionReviewTitle) readComicSeriesQualifiers(prefix string) {
	// A catalog can supply both a series start year and a volume number.
	// Keep looking only while the title has at most one of each kind.
	for range 2 {
		qualifier := comicSeriesQualifier.FindStringSubmatch(prefix)
		if qualifier == nil {
			return
		}
		year := qualifier[1] + qualifier[2]
		volume := strings.TrimLeft(qualifier[3]+qualifier[4], "0")
		if (year != "" && parsed.runYear != "") || (volume != "" && parsed.runVolume != "") {
			return
		}
		prefix = strings.TrimSuffix(prefix, qualifier[0])
		base, _ := normalizeCandidateText(prefix)
		if base == "" {
			return
		}
		parsed.seriesBase = base
		parsed.runYear += year
		parsed.runVolume += volume
	}
}

func conflictingEditionTitles(left, right editionReviewTitle) bool {
	if left.seriesBase != "" && left.seriesBase == right.seriesBase {
		// Missing qualifiers or qualifiers of different kinds cannot
		// establish different runs, but issue numbers still compare.
		if left.issue != right.issue ||
			(left.runYear != "" && right.runYear != "" && left.runYear != right.runYear) ||
			(left.runVolume != "" && right.runVolume != "" && left.runVolume != right.runVolume) {
			return true
		}
	}
	return (left.seriesKey != "" && left.seriesKey == right.seriesKey && left.issue != right.issue) ||
		conflictingTitleSymbols(left.key, right.key)
}

func singleLetterTitleWord(word string) bool {
	letter, size := utf8.DecodeRuneInString(word)
	return size == len(word) && unicode.IsLetter(letter)
}

func editionReviewTitleKey(title string) string {
	key, _ := normalizeCandidateText(title)
	if !strings.ContainsRune(key, '#') {
		return key
	}
	words := strings.Fields(key)
	normalized := make([]string, 0, len(words))
	for i, word := range words {
		if titleWord, number, hasMarker := strings.Cut(word, "#"); hasMarker {
			// A single letter with an attached hash can be a language name.
			keepHash := singleLetterTitleWord(titleWord)
			switch {
			case isIssueNumber(number):
				if keepHash {
					titleWord += "#"
				}
				if titleWord != "" {
					normalized = append(normalized, titleWord)
				}
				word = number
			case !keepHash && number == "" && i+1 < len(words) && isIssueNumber(words[i+1]):
				// The issue number can be separated from its marker by a space.
				word = titleWord
			}
		}
		if word != "" {
			normalized = append(normalized, word)
		}
	}
	return strings.Join(normalized, " ")
}

func isIssueNumber(value string) bool {
	return value != "" && strings.IndexFunc(value, func(r rune) bool { return !unicode.IsDigit(r) }) == -1
}

func conflictingTitleSymbols(left, right string) bool {
	// Symbol differences only count when the rest of the title has the same
	// words. Treat symbols as delimiters so A+B cannot compare equal to AB.
	return left != "" && right != "" && left != right &&
		slices.Equal(strings.Fields(editionTitleSymbols.Replace(left)), strings.Fields(editionTitleSymbols.Replace(right)))
}

func publicationYear(date string) int {
	date = strings.TrimSpace(date)
	var layout string
	switch len(date) {
	case len("2006"):
		layout = "2006"
	case len("2006-01"):
		layout = "2006-01"
	case len(time.DateOnly):
		layout = time.DateOnly
	default:
		return 0
	}
	parsed, err := time.Parse(layout, date)
	if err != nil {
		return 0
	}
	return parsed.Year()
}

// BulkCoverNeedsReview checks whether another plausible result leaves the
// winning cover without enough edition evidence for unattended application.
// It loads catalog credits only when they can distinguish a competing work.
func BulkCoverNeedsReview(result *EnrichmentResult, catalogTitle string, lookupCatalogAuthors func() ([]string, error)) (bool, error) {
	selected := result.Merged
	if result.coverCandidate != nil && result.coverCandidate.Metadata.CoverURL == selected.CoverURL {
		if result.coverCandidate.Reason == ReasonISBN {
			return false, nil
		}
		selected = result.coverCandidate.Metadata
	}
	cover := coverReviewReference(selected.CoverURL)
	title := parseCoverReviewTitle(selected.Title)
	catalog := parseCoverReviewTitle(catalogTitle)
	if cover == "" || !sameCoverReviewTitle(title, catalog) || len(selected.Authors) == 0 {
		return false, nil
	}

	isbn10, isbn13 := editionISBNs(selected)
	hasISBN := isbn10 != "" || isbn13 != ""
	selectedAuthors := coverAuthorSet(selected.Authors)
	var catalogAuthors map[string]struct{}
	ambiguous := false
	for _, source := range result.Sources {
		for _, candidate := range source.Candidates {
			md := candidate.Metadata
			other10, other13 := editionISBNs(md)
			if matchingISBNs(isbn10, isbn13, other10, other13) {
				if candidate.Reason == ReasonISBN {
					return false, nil
				}
				continue
			}
			otherTitle := parseCoverReviewTitle(md.Title)
			otherCover := coverReviewReference(md.CoverURL)
			if otherCover == cover || !sameCoverReviewTitle(title, otherTitle) ||
				!sameCoverReviewTitle(catalog, otherTitle) {
				continue
			}
			isSparseRival := hasISBN && other10 == "" && other13 == ""
			if otherCover == "" && !isSparseRival {
				continue
			}
			rivalAuthors := coverAuthorSet(md.Authors)
			matchingCredits := maps.Equal(selectedAuthors, rivalAuthors)
			if lookupCatalogAuthors != nil && len(rivalAuthors) > 1 && !matchingCredits {
				if catalogAuthors == nil {
					authors, err := lookupCatalogAuthors()
					if err != nil {
						return false, err
					}
					catalogAuthors = coverAuthorSet(authors)
				}
				if maps.Equal(catalogAuthors, rivalAuthors) {
					ambiguous = true
					continue
				}
				if len(selectedAuthors) > 1 && maps.Equal(catalogAuthors, selectedAuthors) &&
					conflictingCoverCredits(selectedAuthors, rivalAuthors) {
					continue
				}
			}
			ambiguous = ambiguous || len(rivalAuthors) > 1 && matchingCredits || samePrimaryCoverAuthor(selected.Authors, md.Authors)
		}
	}
	return ambiguous, nil
}

type coverReviewTitle struct {
	editionReviewTitle
	baseKey string
}

func parseCoverReviewTitle(title string) coverReviewTitle {
	parsed := parseEditionReviewTitle(title)
	baseKey := parsed.key
	base, decorations := querynorm.StripDecoration(width.Fold.String(title))
	if len(decorations) > 0 {
		parts := []string{base}
		// StripDecoration peels labels from the end. Keep the remaining
		// clauses in their original order so they still distinguish works.
		for i := len(decorations) - 1; i >= 0; i-- {
			if kept := coverDecorationWithoutEdition(decorations[i]); kept != "" {
				parts = append(parts, kept)
			}
		}
		baseKey = parseEditionReviewTitle(strings.Join(parts, " ")).key
	}
	baseKey = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, baseKey)
	return coverReviewTitle{editionReviewTitle: parsed, baseKey: baseKey}
}

func coverDecorationWithoutEdition(decoration string) string {
	label := decoration[1 : len(decoration)-1]
	clauses := strings.FieldsFunc(label, func(r rune) bool { return r == ',' || r == ';' })
	kept := slices.DeleteFunc(clauses, querynorm.IsEditionLabel)
	if len(kept) == len(clauses) {
		return decoration
	}
	if len(kept) == 0 {
		return ""
	}
	for i := range kept {
		kept[i] = strings.TrimSpace(kept[i])
	}
	return "(" + strings.Join(kept, ", ") + ")"
}

func sameCoverReviewTitle(left, right coverReviewTitle) bool {
	if left.baseKey == "" || right.baseKey == "" ||
		conflictingEditionTitles(left.editionReviewTitle, right.editionReviewTitle) ||
		conflictingTitleSymbols(left.baseKey, right.baseKey) {
		return false
	}
	if left.baseKey == right.baseKey {
		return true
	}
	leftWords := querynorm.NormalizeForCompare(left.baseKey)
	return len(leftWords) > 0 && slices.Equal(leftWords, querynorm.NormalizeForCompare(right.baseKey))
}

func conflictingCoverCredits(selected, rival map[string]struct{}) bool {
	return !coverCreditsInclude(selected, rival) && !coverCreditsInclude(rival, selected)
}

func coverCreditsInclude(full, partial map[string]struct{}) bool {
	for name := range partial {
		if _, present := full[name]; !present {
			return false
		}
	}
	return true
}

func samePrimaryCoverAuthor(left, right []string) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	first, reorderedFirst := editionAuthorKeys(left[0])
	other, reorderedOther := editionAuthorKeys(right[0])
	if sameEditionAuthor(first, reorderedFirst, other, reorderedOther) {
		return true
	}
	primary := normalizedCoverAuthor(first, reorderedFirst)
	return primary != "" && primary == normalizedCoverAuthor(other, reorderedOther)
}

func coverAuthorSet(authors []string) map[string]struct{} {
	set := make(map[string]struct{}, len(authors))
	for _, author := range authors {
		key := normalizedCoverAuthor(editionAuthorKeys(author))
		if key != "" {
			set[key] = struct{}{}
		}
	}
	return set
}

func normalizedCoverAuthor(ordered, reordered string) string {
	if reordered != "" {
		ordered = reordered
	}
	return strings.Join(querynorm.NormalizeForCompare(ordered), " ")
}

func coverReviewReference(value string) string {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	// Cover routing rejects embedded credentials. They cannot supply a rival cover.
	if parsed.User != nil {
		return ""
	}
	if parsed.Hostname() == "" || parsed.Opaque != "" {
		return value
	}
	switch parsed.Scheme {
	case "http":
		parsed.Host = strings.TrimSuffix(parsed.Host, ":80")
	case "https":
		parsed.Host = strings.TrimSuffix(parsed.Host, ":443")
	default:
		return value
	}
	if !strings.HasPrefix(parsed.Host, "[") {
		parsed.Host = strings.ToLower(parsed.Host)
	}
	// Named anchors do not select a raster image region. Keep parameters
	// such as xywh and preserve fragments on SVG and unknown formats.
	switch strings.ToLower(path.Ext(parsed.Path)) {
	case ".avif", ".bmp", ".gif", ".ico", ".jpeg", ".jpg", ".png", ".tif", ".tiff", ".webp":
		if !strings.Contains(parsed.Fragment, "=") {
			parsed.Fragment, parsed.RawFragment = "", ""
		}
	}
	return parsed.String()
}
