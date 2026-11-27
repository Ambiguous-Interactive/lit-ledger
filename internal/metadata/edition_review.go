package metadata

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"github.com/wallstop/lit-ledger/internal/metadata/querynorm"
)

const comicIssueFractionGlyph = `[¼½¾⅐-⅞↉]`
const comicIssueSpace = `[\s\p{Zs}]*`
const comicIssueBoundary = `(?:$|[^\p{L}\p{N}\p{M}_])`

const markedComicIssuePattern = `#` + comicIssueSpace + `([-−]?)(?:[0-9]+(?:\.[0-9]+)*(?:(` +
	comicIssueSpace + `[/⁄]` + comicIssueSpace + `)[0-9]+)?|` + comicIssueFractionGlyph + `)([A-Za-z]*)`

var (
	editionTitleSymbols = strings.NewReplacer("+", " ", "#", " ")
	markedComicIssue    = regexp.MustCompile(markedComicIssuePattern)
	// An explicit second marker can carry any issue identifier. Bare
	// endpoints need tighter boundaries to distinguish title qualifiers.
	comicIssueRangeTail = regexp.MustCompile(`^` + comicIssueSpace + `[\p{Pd}−]` + comicIssueSpace +
		`(?:` + markedComicIssuePattern + comicIssueBoundary +
		`|(?:#` + comicIssueSpace + `)?\p{Nd}+` + comicIssueBoundary +
		`|` + comicIssueFractionGlyph + `[A-Za-z]*` + comicIssueSpace + `(?:$|[\p{Ps}\p{Pe}:,.;]))`)
)

// BulkEditionNeedsReview reports contradictory evidence that would make the
// merged result unsafe to apply without a librarian selecting the edition.
func BulkEditionNeedsReview(result *EnrichmentResult, catalogTitle, catalogDate string) bool {
	merged := result.Merged
	title := parseEditionReviewTitle(merged.Title)
	catalog := parseEditionReviewTitle(catalogTitle)
	if conflictingEditionTitles(title, catalog) {
		return true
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
						return true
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
			if otherAuthor != "" && (otherAuthor == author ||
				reorderedAuthor == "" && reorderedOtherAuthor == author ||
				reorderedOtherAuthor == "" && reorderedAuthor == otherAuthor) {
				otherYear := publicationYear(md.PublicationDate)
				competingEdition = competingEdition ||
					(isbn10 != "" || isbn13 != "") && (other10 != "" || other13 != "") ||
					mergedYear != 0 && otherYear != 0 && mergedYear != otherYear
			}
		}
	}
	return competingEdition && !verifiedISBN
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
	key       string
	seriesKey string
	issue     string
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
			suffix := strings.ToLower(title[suffixStart:issueEnd])
			ordinalSuffix := slices.Contains([]string{"st", "nd", "rd", "th"}, suffix)
			dottedOrdinal := suffix == "" && (strings.HasPrefix(tail, ".ª") || strings.HasPrefix(tail, ".º"))
			if tokenContinues || next == '_' || ordinalSuffix || dottedOrdinal {
				issueEnd = separatorStart
				tail = title[issueEnd:]
				tokenContinues = false
			}
		}
		// A collection range or an incomplete token cannot establish a
		// single issue. Leave it to the existing title checks.
		if tokenContinues || comicIssueRangeTail.MatchString(tail) {
			return parsed
		}

		// Only the first applicable marker identifies the issue. Later
		// numbers can belong to a subtitle, collection, or promotion.
		parsed.seriesKey = seriesKey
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

func conflictingEditionTitles(left, right editionReviewTitle) bool {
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
