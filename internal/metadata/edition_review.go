package metadata

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wallstop/lit-ledger/internal/metadata/querynorm"
)

var editionTitleSymbols = strings.NewReplacer("+", " ", "#", " ")

// BulkEditionNeedsReview reports contradictory evidence that would make the
// merged result unsafe to apply without a librarian selecting the edition.
func BulkEditionNeedsReview(result *EnrichmentResult, catalogTitle, catalogDate string) bool {
	merged := result.Merged
	title := editionReviewTitleKey(merged.Title)
	catalogKey := editionReviewTitleKey(catalogTitle)
	if conflictingTitleSymbols(title, catalogKey) {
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
			otherTitle := editionReviewTitleKey(md.Title)
			if matchingISBNs(isbn10, isbn13, other10, other13) {
				symbolConflict := conflictingTitleSymbols(title, otherTitle) ||
					conflictingTitleSymbols(catalogKey, otherTitle)
				if candidate.Reason == ReasonISBN {
					// A reused ISBN can point to an unrelated title regardless of publication date.
					if symbolConflict || materiallyDifferentTitles(merged.Title, md.Title, true) ||
						conflictingVerifiedWork(catalogTitle, md.Title, catalogYear, publicationYear(md.PublicationDate)) {
						return true
					}
					verifiedISBN = true
				} else {
					competingEdition = competingEdition || symbolConflict
				}
				continue
			}
			if title == "" || otherTitle != title || author == "" || len(md.Authors) == 0 || isOpenLibraryWork(md) {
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
			letter, size := utf8.DecodeRuneInString(titleWord)
			keepHash := size == len(titleWord) && unicode.IsLetter(letter)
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
