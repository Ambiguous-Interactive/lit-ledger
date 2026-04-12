package calibre

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMapBook(t *testing.T) {
	t.Parallel()

	t.Run("nil input", func(t *testing.T) {
		t.Parallel()

		result := MapBook(nil)
		if result != nil {
			t.Errorf("MapBook(nil) = %v, want nil", result)
		}
	})

	t.Run("valid input with cover", func(t *testing.T) {
		t.Parallel()

		cb := &CalibreBook{
			ID:          1,
			Title:       "The Go Programming Language",
			HasCover:    true,
			Path:        "Alan A.A. Donovan/The Go Programming Language (1)",
			PubDate:     time.Date(2015, 10, 26, 0, 0, 0, 0, time.UTC),
			Description: "A comprehensive guide to Go.",
		}

		result := MapBook(cb)
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.Title != "The Go Programming Language" {
			t.Errorf("result.Title = %q, want %q", result.Title, "The Go Programming Language")
		}
		if result.Description != "A comprehensive guide to Go." {
			t.Errorf("result.Description = %q, want %q", result.Description, "A comprehensive guide to Go.")
		}
		if result.PublicationDate != "2015-10-26" {
			t.Errorf("result.PublicationDate = %q, want %q", result.PublicationDate, "2015-10-26")
		}
		wantCoverPath := filepath.Join("Alan A.A. Donovan", "The Go Programming Language (1)", "cover.jpg")
		if result.CoverImagePath != wantCoverPath {
			t.Errorf("result.CoverImagePath = %q, want %q", result.CoverImagePath, wantCoverPath)
		}
		if result.CreatedAt.Time.IsZero() {
			t.Error("result.CreatedAt is zero, want non-zero")
		}
		if result.UpdatedAt.Time.IsZero() {
			t.Error("result.UpdatedAt is zero, want non-zero")
		}
	})

	t.Run("valid input without cover", func(t *testing.T) {
		t.Parallel()

		cb := &CalibreBook{
			ID:       2,
			Title:    "Effective Java",
			HasCover: false,
			Path:     "Joshua Bloch/Effective Java (2)",
			PubDate:  time.Date(2018, 1, 6, 0, 0, 0, 0, time.UTC),
		}

		result := MapBook(cb)
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.CoverImagePath != "" {
			t.Errorf("result.CoverImagePath = %q, want empty string", result.CoverImagePath)
		}
	})

	t.Run("empty pubdate", func(t *testing.T) {
		t.Parallel()

		cb := &CalibreBook{
			ID:    3,
			Title: "Unknown Date Book",
		}

		result := MapBook(cb)
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.PublicationDate != "" {
			t.Errorf("result.PublicationDate = %q, want empty string", result.PublicationDate)
		}
	})

	t.Run("cover path rejects absolute path", func(t *testing.T) {
		t.Parallel()

		cb := &CalibreBook{
			ID:       4,
			Title:    "Unsafe Absolute Path",
			HasCover: true,
			Path:     "/tmp/../etc",
		}

		result := MapBook(cb)
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.CoverImagePath != "" {
			t.Errorf("result.CoverImagePath = %q, want empty string", result.CoverImagePath)
		}
	})

	t.Run("cover path rejects traversal", func(t *testing.T) {
		t.Parallel()

		cb := &CalibreBook{
			ID:       5,
			Title:    "Unsafe Relative Path",
			HasCover: true,
			Path:     "../../etc",
		}

		result := MapBook(cb)
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.CoverImagePath != "" {
			t.Errorf("result.CoverImagePath = %q, want empty string", result.CoverImagePath)
		}
	})
}

func TestMapAuthor(t *testing.T) {
	t.Parallel()

	t.Run("nil input", func(t *testing.T) {
		t.Parallel()

		result := MapAuthor(nil)
		if result != nil {
			t.Errorf("MapAuthor(nil) = %v, want nil", result)
		}
	})

	t.Run("valid input", func(t *testing.T) {
		t.Parallel()

		ca := &CalibreAuthor{
			ID:   1,
			Name: "Alan A.A. Donovan",
			Sort: "Donovan, Alan A.A.",
		}

		result := MapAuthor(ca)
		if result == nil {
			t.Fatal("MapAuthor() returned nil, want non-nil")
		}
		if result.Name != "Alan A.A. Donovan" {
			t.Errorf("result.Name = %q, want %q", result.Name, "Alan A.A. Donovan")
		}
		if result.SortName != "Donovan, Alan A.A." {
			t.Errorf("result.SortName = %q, want %q", result.SortName, "Donovan, Alan A.A.")
		}
	})
}

func TestMapIdentifiers(t *testing.T) {
	t.Parallel()

	t.Run("ISBN-10 from book field", func(t *testing.T) {
		t.Parallel()

		result := MapIdentifiers(1, "0134190440", nil)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "isbn10" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn10")
		}
		if result[0].Value != "0134190440" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "0134190440")
		}
		if result[0].BookID != 1 {
			t.Errorf("result[0].BookID = %d, want 1", result[0].BookID)
		}
	})

	t.Run("ISBN-13 from book field", func(t *testing.T) {
		t.Parallel()

		result := MapIdentifiers(1, "9780134190440", nil)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "isbn13" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn13")
		}
	})

	t.Run("mixed identifiers", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
			{ID: 2, BookID: 1, Type: "google", Value: "SJHvCgAAQBAJ"},
			{ID: 3, BookID: 1, Type: "amazon", Value: "B0184DJHAK"},
		}

		result := MapIdentifiers(1, "", calibreIDs)
		if len(result) != 3 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 3", len(result))
		}

		typeMap := make(map[string]string)
		for _, id := range result {
			typeMap[id.Type] = id.Value
		}
		if typeMap["isbn13"] != "9780134190440" {
			t.Errorf("missing or wrong isbn13 identifier: %v", typeMap)
		}
		if typeMap["google"] != "SJHvCgAAQBAJ" {
			t.Errorf("missing or wrong google identifier: %v", typeMap)
		}
		if typeMap["asin"] != "B0184DJHAK" {
			t.Errorf("missing or wrong asin identifier: %v", typeMap)
		}
	})

	t.Run("deduplication", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
		}

		result := MapIdentifiers(1, "9780134190440", calibreIDs)
		if len(result) != 1 {
			t.Errorf("MapIdentifiers() returned %d identifiers, want 1 (deduplicated)", len(result))
		}
	})

	t.Run("empty values skipped", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: ""},
			{ID: 2, BookID: 1, Type: "google", Value: "SJHvCgAAQBAJ"},
		}

		result := MapIdentifiers(1, "", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "google" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "google")
		}
	})

	t.Run("invalid isbn is treated as custom", func(t *testing.T) {
		t.Parallel()

		result := MapIdentifiers(1, "not-an-isbn", nil)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "custom" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "custom")
		}
	})

	t.Run("invalid calibre isbn identifier maps to custom", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "not-an-isbn"},
		}

		result := MapIdentifiers(1, "", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "custom" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "custom")
		}
		if result[0].Value != "not-an-isbn" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "not-an-isbn")
		}
	})

	t.Run("standalone isbn is trimmed and deduplicates with identifier rows", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
		}

		result := MapIdentifiers(1, "  9780134190440  ", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1 (deduplicated)", len(result))
		}
		if result[0].Value != "9780134190440" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "9780134190440")
		}
		if result[0].Type != "isbn13" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn13")
		}
	})

	t.Run("hyphenated and bare isbn values deduplicate to canonical isbn", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
		}

		result := MapIdentifiers(1, "978-0-13-419044-0", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1 (deduplicated)", len(result))
		}
		if result[0].Value != "9780134190440" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "9780134190440")
		}
		if result[0].Type != "isbn13" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn13")
		}
	})

	t.Run("isbn10 x and X variants deduplicate", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "080442957X"},
		}

		result := MapIdentifiers(1, "080442957x", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1 (deduplicated)", len(result))
		}
		if result[0].Value != "080442957X" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "080442957X")
		}
		if result[0].Type != "isbn10" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn10")
		}
	})

	t.Run("hyphenated isbn10 x variant deduplicates with canonical row", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "080442957X"},
		}

		result := MapIdentifiers(1, "0-8044-2957-x", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1 (deduplicated)", len(result))
		}
		if result[0].Value != "080442957X" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "080442957X")
		}
		if result[0].Type != "isbn10" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn10")
		}
	})

	t.Run("identifier values are trimmed", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "google", Value: "  SJHvCgAAQBAJ  "},
		}

		result := MapIdentifiers(1, "", calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Value != "SJHvCgAAQBAJ" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "SJHvCgAAQBAJ")
		}
	})

	t.Run("whitespace-only standalone isbn is skipped", func(t *testing.T) {
		t.Parallel()

		result := MapIdentifiers(1, "   ", nil)
		if len(result) != 0 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 0", len(result))
		}
	})

	t.Run("leading-zero isbn10 is classified correctly", func(t *testing.T) {
		t.Parallel()

		result := MapIdentifiers(1, "0001234567", nil)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "isbn10" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "isbn10")
		}
		if result[0].Value != "0001234567" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "0001234567")
		}
	})

	t.Run("mixed identifier sources preserve distinct types while deduplicating isbn", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
			{ID: 2, BookID: 1, Type: "google", Value: "SJHvCgAAQBAJ"},
		}

		result := MapIdentifiers(1, "978-0-13-419044-0", calibreIDs)
		if len(result) != 2 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 2", len(result))
		}

		typeMap := make(map[string]string)
		for _, id := range result {
			typeMap[id.Type] = id.Value
		}

		if typeMap["isbn13"] != "9780134190440" {
			t.Errorf("missing or wrong isbn13 identifier: %v", typeMap)
		}
		if typeMap["google"] != "SJHvCgAAQBAJ" {
			t.Errorf("missing or wrong google identifier: %v", typeMap)
		}
	})
}

func TestMapCalibreFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input *CalibreFormat
		want  string
	}{
		{
			name:  "nil input",
			input: nil,
			want:  "",
		},
		{
			name:  "EPUB format",
			input: &CalibreFormat{Format: "EPUB"},
			want:  "epub",
		},
		{
			name:  "PDF format",
			input: &CalibreFormat{Format: "PDF"},
			want:  "pdf",
		},
		{
			name:  "MOBI format",
			input: &CalibreFormat{Format: "MOBI"},
			want:  "mobi",
		},
		{
			name:  "lowercase input",
			input: &CalibreFormat{Format: "epub"},
			want:  "epub",
		},
		{
			name:  "format with whitespace",
			input: &CalibreFormat{Format: "  PDF  "},
			want:  "pdf",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := MapCalibreFormat(tc.input)
			if got != tc.want {
				t.Errorf("MapCalibreFormat() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNormalizePubDate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "full ISO with timezone",
			input: "2023-01-15T00:00:00+00:00",
			want:  "2023-01-15",
		},
		{
			name:  "ISO without timezone",
			input: "2023-01-15T00:00:00",
			want:  "2023-01-15",
		},
		{
			name:  "date only",
			input: "2023-01-15",
			want:  "2023-01-15",
		},
		{
			name:  "ISO with Z suffix",
			input: "2023-01-15T00:00:00Z",
			want:  "2023-01-15",
		},
		{
			name:  "space-separated datetime",
			input: "2023-01-15 10:30:00+00:00",
			want:  "2023-01-15",
		},
		{
			name:  "space-separated datetime without tz",
			input: "2023-01-15 10:30:00",
			want:  "2023-01-15",
		},
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		{
			name:  "whitespace only",
			input: "   ",
			want:  "",
		},
		{
			name:  "invalid string",
			input: "not-a-date",
			want:  "",
		},
		{
			name:  "negative timezone offset",
			input: "2023-01-15T00:00:00-05:00",
			want:  "2023-01-15",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := NormalizePubDate(tc.input)
			if got != tc.want {
				t.Errorf("NormalizePubDate(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestIsValidISBN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{
			name:  "valid ISBN-10",
			input: "0134190440",
			want:  true,
		},
		{
			name:  "valid ISBN-10 with X check digit",
			input: "080442957X",
			want:  true,
		},
		{
			name:  "valid ISBN-10 with lowercase x",
			input: "080442957x",
			want:  true,
		},
		{
			name:  "valid ISBN-13",
			input: "9780134190440",
			want:  true,
		},
		{
			name:  "valid ISBN-13 with hyphens",
			input: "978-0-13-419044-0",
			want:  true,
		},
		{
			name:  "valid ISBN-10 with hyphens",
			input: "0-13-419044-0",
			want:  true,
		},
		{
			name:  "empty string",
			input: "",
			want:  false,
		},
		{
			name:  "too short",
			input: "123456789",
			want:  false,
		},
		{
			name:  "too long",
			input: "12345678901234",
			want:  false,
		},
		{
			name:  "letters in ISBN-13",
			input: "978013419044A",
			want:  false,
		},
		{
			name:  "letters in middle of ISBN-10",
			input: "01341904A0",
			want:  false,
		},
		{
			name:  "all hyphens",
			input: "----------",
			want:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := IsValidISBN(tc.input)
			if got != tc.want {
				t.Errorf("IsValidISBN(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestClassifyISBN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "isbn10", input: "0134190440", want: "isbn10"},
		{name: "isbn13", input: "9780134190440", want: "isbn13"},
		{name: "isbn10 hyphenated", input: "0-13-419044-0", want: "isbn10"},
		{name: "invalid defaults to isbn13", input: "invalid", want: "isbn13"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := classifyISBN(tc.input); got != tc.want {
				t.Errorf("classifyISBN(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestMapIdentifierType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		calibreType string
		value       string
		want        string
	}{
		{name: "isbn10", calibreType: "isbn", value: "0134190440", want: "isbn10"},
		{name: "isbn13", calibreType: "isbn", value: "9780134190440", want: "isbn13"},
		{name: "invalid isbn becomes custom", calibreType: "isbn", value: "not-an-isbn", want: "custom"},
		{name: "google", calibreType: "google", value: "abc", want: "google"},
		{name: "amazon", calibreType: "amazon", value: "abc", want: "asin"},
		{name: "unknown", calibreType: "other", value: "abc", want: "custom"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := mapIdentifierType(tc.calibreType, tc.value); got != tc.want {
				t.Errorf("mapIdentifierType(%q, %q) = %q, want %q", tc.calibreType, tc.value, got, tc.want)
			}
		})
	}
}

func TestNormalizeIdentifierValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		idType string
		value  string
		want   string
	}{
		{name: "isbn13 strips hyphens", idType: "isbn13", value: "978-0-13-419044-0", want: "9780134190440"},
		{name: "isbn10 uppercases check digit", idType: "isbn10", value: "080442957x", want: "080442957X"},
		{name: "custom trims only", idType: "custom", value: "  custom-id  ", want: "custom-id"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := normalizeIdentifierValue(tc.idType, tc.value); got != tc.want {
				t.Errorf("normalizeIdentifierValue(%q, %q) = %q, want %q", tc.idType, tc.value, got, tc.want)
			}
		})
	}
}

func TestNormalizeRelativeCalibrePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		want   string
		wantOK bool
	}{
		{
			name:   "normal relative path",
			input:  "Author/Book (1)",
			want:   filepath.Join("Author", "Book (1)"),
			wantOK: true,
		},
		{
			name:   "windows separators normalize",
			input:  `Author\\Book (1)`,
			want:   filepath.Join("Author", "Book (1)"),
			wantOK: true,
		},
		{
			name:   "dot segments normalize",
			input:  "Author/./Book (1)",
			want:   filepath.Join("Author", "Book (1)"),
			wantOK: true,
		},
		{
			name:   "trim surrounding whitespace",
			input:  "  Author/Book (1)  ",
			want:   filepath.Join("Author", "Book (1)"),
			wantOK: true,
		},
		{
			name:   "reject empty",
			input:  "   ",
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject absolute unix path",
			input:  "/tmp/library",
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject windows drive absolute path",
			input:  `C:\\library\\book`,
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject windows drive relative path",
			input:  "C:library/book",
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject rooted windows path without drive",
			input:  `\\library\\book`,
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject parent traversal",
			input:  "../etc/passwd",
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject parent traversal using windows separators",
			input:  `..\\..\\etc\\passwd`,
			want:   "",
			wantOK: false,
		},
		{
			name:   "reject embedded windows traversal",
			input:  `Author\\..\\Book (1)`,
			want:   "",
			wantOK: false,
		},
		{
			name:   "normalize mixed separators",
			input:  `Author\\Series/Book (1)`,
			want:   filepath.Join("Author", "Series", "Book (1)"),
			wantOK: true,
		},
		{
			name:   "reject only dot path",
			input:  "././.",
			want:   "",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := normalizeRelativeCalibrePath(tc.input)
			if ok != tc.wantOK {
				t.Fatalf("normalizeRelativeCalibrePath(%q) ok = %v, want %v", tc.input, ok, tc.wantOK)
			}
			if got != tc.want {
				t.Fatalf("normalizeRelativeCalibrePath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
