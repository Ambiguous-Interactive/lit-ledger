package services

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
)

var storyGraphColumns = []string{
	"Book Id", "Title", "Author", "Author l-f", "Additional Authors", "ISBN",
	"ISBN13", "My Rating", "Average Rating", "Publisher", "Binding",
	"Number of Pages", "Year Published", "Original Publication Year",
	"Date Read", "Date Added", "Bookshelves", "Bookshelves with positions",
	"Exclusive Shelf", "My Review", "Spoiler", "Private Notes", "Read Count", "Owned Copies",
}

var storyGraphShelf = map[string]string{
	"want_to_read": "to-read",
	"reading":      "currently-reading",
	"read":         "read",
	"abandoned":    "did-not-finish",
}

// ExportStoryGraph writes the caller's reading history in StoryGraph's
// supported Goodreads CSV format.
func (s *ProfileService) ExportStoryGraph(ctx context.Context, writer io.Writer, userID int64) error {
	history, err := s.readingStatusRepo.ExportHistory(ctx, userID)
	if err != nil {
		return err
	}
	// Go's CRLF writer drops standalone carriage returns in field content.
	output := csv.NewWriter(writer)
	if err := output.Write(storyGraphColumns); err != nil {
		return fmt.Errorf("writing reading history header: %w", err)
	}
	const dateFormat = "2006/01/02"
	for _, item := range history {
		shelf := storyGraphShelf[item.Status]
		author := item.Author
		if strings.TrimSpace(author) == "" {
			author = "Unknown author"
		}
		dateAdded := item.StartedAt
		if dateAdded.Time.IsZero() {
			dateAdded = item.UpdatedAt
		}
		readCount, dateRead := "0", ""
		rating := 0
		if shelf == "read" {
			readCount = "1"
			rating = item.Rating
			if !item.FinishedAt.Time.IsZero() {
				dateRead = item.FinishedAt.Time.Format(dateFormat)
			}
		}
		record := []string{
			"", safeReadingHistoryCell(item.Title), safeReadingHistoryCell(author),
			"", "", "", storyGraphISBN13(item.ISBNs), strconv.Itoa(rating), "", "", "", "", "", "",
			dateRead, dateAdded.Time.Format(dateFormat), "", "", shelf, safeReadingHistoryCell(item.Review),
			"", "", readCount, "",
		}
		if err := output.Write(record); err != nil {
			return fmt.Errorf("writing reading history row: %w", err)
		}
	}
	output.Flush()
	if err := output.Error(); err != nil {
		return fmt.Errorf("flushing reading history CSV: %w", err)
	}
	return nil
}

func storyGraphISBN13(values []string) string {
	var isbn13 string
	for _, value := range values {
		candidate := metadata.CanonicalISBN13(value)
		if candidate == "" {
			continue
		}
		if isbn13 != "" && isbn13 != candidate {
			return ""
		}
		isbn13 = candidate
	}
	return isbn13
}

func safeReadingHistoryCell(value string) string {
	trimmed := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	// Some readers open the transfer file in a spreadsheet to check it first.
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
