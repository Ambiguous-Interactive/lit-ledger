package calibre

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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
		if result.Source != "calibre" {
			t.Errorf("result.Source = %q, want %q", result.Source, "calibre")
		}
	})

	t.Run("stamps calibre source even without cover or pubdate", func(t *testing.T) {
		t.Parallel()

		result := MapBook(&CalibreBook{ID: 99, Title: "bare"})
		if result == nil {
			t.Fatal("MapBook() returned nil, want non-nil")
		}
		if result.Source != "calibre" {
			t.Errorf("result.Source = %q, want %q", result.Source, "calibre")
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

// calibreMapBookAllowlist names every models.Book field that MapBook
// deliberately does NOT populate from a CalibreBook, along with the reason.
// TestMapBookFieldCoverage treats anything on this list as expected-empty
// and anything off it as a silent drop — the list is the contract between
// the Calibre mapper and the domain Book.
//
// When adding a new field to models.Book, either map it in MapBook or add
// it here with a one-line justification. The test will fail loudly until
// someone decides.
var calibreMapBookAllowlist = map[string]string{
	// Calibre has no subtitle column in its core schema. Users sometimes
	// stash a subtitle in a user-defined custom column, but surfacing those
	// is deferred; the core mapper always leaves Subtitle empty.
	"Subtitle": "Calibre has no subtitle column in its core schema",
	// Calibre's `comments` table stores a single long-form description;
	// there is no separate short-summary field. We route comments.text into
	// Description and leave Summary empty rather than duplicate the blob.
	"Summary": "Calibre has no short-summary column (only long-form comments)",
	// PageCount is stored only in user-configured custom columns in
	// Calibre, not in the core schema. Surfacing it is a Wave-N follow-up
	// once custom-column introspection lands.
	"PageCount": "Calibre stores page count only in user-defined custom columns (Wave-N follow-up)",
	// Remote cover URL is LibraryThing's shape. Calibre stores a local
	// cover file; CoverImagePath carries that. Populating CoverImageURL
	// would be misleading.
	"CoverImageURL": "Calibre stores covers as local files; CoverImagePath is used instead",
	// PublisherID / SeriesID / SeriesPosition are lit-ledger-side FK ids.
	// The mapper is pure and holds no repo — the sync service resolves
	// these via UpsertPublisher / UpsertSeries immediately before Create.
	"PublisherID":    "FK id resolved by sync service via UpsertPublisher, not at mapping time",
	"SeriesID":       "FK id resolved by sync service via UpsertSeries, not at mapping time",
	"SeriesPosition": "set by sync service alongside SeriesID using cb.SeriesIndex",
	// Library ownership comes from CalibreLibrary.OwnerLibraryID, not the
	// Calibre book row. CalibreSyncService stamps it after MapBook and before
	// BookRepository.Create.
	"LibraryID": "owner library id assigned by sync service from CalibreLibrary.OwnerLibraryID",
	// Persistence bookkeeping, not content:
	"ID":        "assigned by the books INSERT, not known at mapping time",
	"CreatedAt": "stamped to import time by the mapper (verified in a sibling test)",
	"UpdatedAt": "stamped to import time by the mapper (verified in a sibling test)",
	"Source":    "hard-coded to \"calibre\" by the mapper (verified in a sibling test)",
	// MediaType is derived by the Calibre sync service immediately before
	// the Create call via services.DeriveMediaType(formats, "calibre") —
	// MapBook is pure and has no access to the format set. Verified by
	// TestCalibreSyncService_PersistsFormats in the services package.
	"MediaType": "derived by sync service via services.DeriveMediaType, not at mapping time",
	// CoverGeneration is an additive cache-bust counter the enrichment
	// apply path bumps; new Calibre rows start at 0 (the column default)
	// and the BookRepository scan path reads it back automatically.
	// MapBook deliberately leaves it as the zero value.
	"CoverGeneration": "managed by ApplyMergedToBook; new rows default to 0 via the column DEFAULT",
	// Title is intentionally not in the allowlist: TestMapBookFieldCoverage
	// asserts it is populated.
}

// TestMapBookFieldCoverage is the invariant that forces every new field on
// models.Book to be consciously routed for Calibre ingest. It seeds a
// CalibreBook with realistic values in every input column and asserts that
// each field on the resulting *models.Book is either:
//
//  1. populated from the CalibreBook, OR
//  2. named in calibreMapBookAllowlist with a rationale.
//
// If someone adds a new field to models.Book, this test fails until they
// either extend MapBook or add the field to the allowlist — a deliberate
// speed bump to keep Calibre ingest from silently dropping metadata.
func TestMapBookFieldCoverage(t *testing.T) {
	t.Parallel()

	rating := 4.5
	cb := &CalibreBook{
		ID:          42,
		Title:       "Every Field Populated",
		Sort:        "Every Field Populated",
		AuthorSort:  "Doe, Jane",
		Path:        "Jane Doe/Every Field Populated (42)",
		HasCover:    true,
		SeriesIndex: 3.0,
		PubDate:     time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC),
		Description: "A comprehensive long-form description from Calibre's comments table.",
		Language:    "eng",
		Publisher:   "Addison-Wesley",
		Series:      &CalibreSeries{ID: 1, Name: "Test Series", Sort: "Test Series", SeriesIndex: 3.0},
		Rating:      &rating,
	}

	got := MapBook(cb)
	if got == nil {
		t.Fatal("MapBook returned nil")
	}

	// Fields populated directly from the CalibreBook input. A mismatch
	// here means MapBook stopped doing its job — noisy by design.
	populatedChecks := []struct {
		name     string
		populate func() bool
	}{
		{"Title", func() bool { return got.Title == cb.Title }},
		{"Description", func() bool { return got.Description == cb.Description }},
		{"PublicationDate", func() bool { return got.PublicationDate == "2020-06-01" }},
		{"CoverImagePath", func() bool { return got.CoverImagePath != "" }},
		{"Language", func() bool { return got.Language == "eng" }},
		{"Rating", func() bool { return got.Rating != nil && *got.Rating == 4.5 }},
	}
	for _, c := range populatedChecks {
		if !c.populate() {
			t.Errorf("MapBook populated-field check failed for %s: got %+v", c.name, got)
		}
	}

	// Sanity: fields documented in the allowlist must actually be empty
	// in the mapper output (catches drift where the field starts getting
	// populated but the allowlist comment lingers).
	if got.Subtitle != "" {
		t.Errorf("Subtitle was populated (%q); remove it from calibreMapBookAllowlist", got.Subtitle)
	}
	if got.Summary != "" {
		t.Errorf("Summary was populated (%q); remove it from calibreMapBookAllowlist", got.Summary)
	}
	if got.PageCount != 0 {
		t.Errorf("PageCount was populated (%d); remove it from calibreMapBookAllowlist", got.PageCount)
	}
	if got.CoverImageURL != "" {
		t.Errorf("CoverImageURL was populated (%q); remove it from calibreMapBookAllowlist", got.CoverImageURL)
	}
	if got.PublisherID != nil {
		t.Errorf("PublisherID was populated by MapBook; that is the sync service's job")
	}
	if got.SeriesID != nil {
		t.Errorf("SeriesID was populated by MapBook; that is the sync service's job")
	}
	if got.SeriesPosition != nil {
		t.Errorf("SeriesPosition was populated by MapBook; that is the sync service's job")
	}
	if got.LibraryID != 0 {
		t.Errorf("LibraryID was populated by MapBook; that is the sync service's job")
	}

	// Exhaustiveness guardrail: enumerate every field on models.Book via
	// reflection. Every field must appear in either populatedChecks above
	// or calibreMapBookAllowlist. Adding a new field to models.Book
	// therefore forces an explicit decision.
	allowed := calibreMapBookAllowlist
	populated := map[string]struct{}{
		"Title":           {},
		"Description":     {},
		"PublicationDate": {},
		"CoverImagePath":  {},
		"Language":        {},
		"Rating":          {},
	}
	bookType := reflect.TypeOf(models.Book{})
	for i := 0; i < bookType.NumField(); i++ {
		name := bookType.Field(i).Name
		if _, ok := populated[name]; ok {
			continue
		}
		if _, ok := allowed[name]; ok {
			continue
		}
		t.Errorf("models.Book field %q is neither mapped by MapBook nor listed in calibreMapBookAllowlist; decide where it comes from for Calibre and document it", name)
	}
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

	t.Run("ISBN-10 from calibre identifiers", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "0134190440"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

	t.Run("ISBN-13 from calibre identifiers", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

		result := MapIdentifiers(1, calibreIDs)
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
			{ID: 2, BookID: 1, Type: "isbn", Value: "9780134190440"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

		result := MapIdentifiers(1, calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Type != "google" {
			t.Errorf("result[0].Type = %q, want %q", result[0].Type, "google")
		}
	})

	t.Run("invalid calibre isbn identifier maps to custom", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "not-an-isbn"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

	t.Run("hyphenated and bare isbn values deduplicate to canonical isbn", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "9780134190440"},
			{ID: 2, BookID: 1, Type: "isbn", Value: "978-0-13-419044-0"},
		}

		result := MapIdentifiers(1, calibreIDs)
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
			{ID: 2, BookID: 1, Type: "isbn", Value: "080442957x"},
		}

		result := MapIdentifiers(1, calibreIDs)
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
			{ID: 2, BookID: 1, Type: "isbn", Value: "0-8044-2957-x"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

		result := MapIdentifiers(1, calibreIDs)
		if len(result) != 1 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 1", len(result))
		}
		if result[0].Value != "SJHvCgAAQBAJ" {
			t.Errorf("result[0].Value = %q, want %q", result[0].Value, "SJHvCgAAQBAJ")
		}
	})

	t.Run("whitespace-only isbn identifier is skipped", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "   "},
		}

		result := MapIdentifiers(1, calibreIDs)
		if len(result) != 0 {
			t.Fatalf("MapIdentifiers() returned %d identifiers, want 0", len(result))
		}
	})

	t.Run("leading-zero isbn10 is classified correctly", func(t *testing.T) {
		t.Parallel()

		calibreIDs := []CalibreIdentifier{
			{ID: 1, BookID: 1, Type: "isbn", Value: "0001234567"},
		}

		result := MapIdentifiers(1, calibreIDs)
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
			{ID: 2, BookID: 1, Type: "isbn", Value: "978-0-13-419044-0"},
			{ID: 3, BookID: 1, Type: "google", Value: "SJHvCgAAQBAJ"},
		}

		result := MapIdentifiers(1, calibreIDs)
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

func TestSafeRelativeLibraryPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantOK  bool
		wantAbs bool // if true, just check ok=false
	}{
		{name: "simple valid", input: "Author/Book (1)", want: "Author/Book (1)", wantOK: true},
		{name: "empty", input: "", wantOK: false},
		{name: "whitespace only", input: "   ", wantOK: false},
		{name: "dotdot root", input: "..", wantOK: false},
		{name: "dotdot segment", input: "Author/../../etc", wantOK: false},
		{name: "absolute unix", input: "/etc/passwd", wantOK: false},
		{name: "absolute windows drive", input: "C:/Windows/System32", wantOK: false},
		{name: "backslash separator normalized", input: "Author\\Book (1)", want: "Author/Book (1)", wantOK: true},
		{name: "leading slash rejected", input: "/leading/slash", wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := SafeRelativeLibraryPath(tc.input)
			if ok != tc.wantOK {
				t.Errorf("SafeRelativeLibraryPath(%q) ok = %v, want %v (got=%q)", tc.input, ok, tc.wantOK, got)
			}
			if tc.wantOK {
				// Compare after normalizing separators so the test passes on
				// both unix and windows.
				normalized := strings.ReplaceAll(got, "\\", "/")
				wantNormalized := strings.ReplaceAll(tc.want, "\\", "/")
				if normalized != wantNormalized {
					t.Errorf("SafeRelativeLibraryPath(%q) = %q, want %q", tc.input, got, tc.want)
				}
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

func TestSafeFilenameSegment(t *testing.T) {
	t.Parallel()

	// Each rejection case asserts the returned error wraps the package's
	// sentinel via errors.Is so log-line classifiers stay structural rather
	// than string-matching message bodies.
	rejectCases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "empty string", input: "", wantErr: errEmptyFilenameSegment},
		{name: "whitespace only", input: "   \t  ", wantErr: errEmptyFilenameSegment},
		{name: "contains NUL byte", input: "book\x00.epub", wantErr: errFilenameSegmentNUL},
		{name: "contains forward slash", input: "dir/book.epub", wantErr: errFilenameSegmentSeparator},
		{name: "contains backslash", input: "dir\\book.epub", wantErr: errFilenameSegmentSeparator},
		{name: "exact parent traversal", input: "..", wantErr: errFilenameSegmentParent},
		// Leading `/` is caught by the separator branch first; this asserts
		// that ordering so a future refactor that re-orders the checks
		// (e.g. consults filepath.IsAbs before separators) trips the test.
		{name: "absolute unix path", input: "/etc/passwd", wantErr: errFilenameSegmentSeparator},
		// Drive-prefix is the only shape that reaches the absolute-path
		// branch on Linux, since `filepath.IsAbs` only fires for `/`-rooted
		// inputs which the separator branch already rejected.
		{name: "windows drive prefix", input: "C:book.epub", wantErr: errFilenameSegmentAbsolute},
		{name: "reserved CON", input: "CON", wantErr: errFilenameSegmentReserved},
		{name: "reserved con lowercase", input: "con", wantErr: errFilenameSegmentReserved},
		{name: "reserved CON.epub", input: "CON.epub", wantErr: errFilenameSegmentReserved},
		{name: "reserved AUX", input: "AUX", wantErr: errFilenameSegmentReserved},
		{name: "reserved NUL", input: "NUL", wantErr: errFilenameSegmentReserved},
		{name: "reserved PRN", input: "PRN", wantErr: errFilenameSegmentReserved},
		{name: "reserved COM1", input: "COM1", wantErr: errFilenameSegmentReserved},
		{name: "reserved COM9.pdf", input: "COM9.pdf", wantErr: errFilenameSegmentReserved},
		{name: "reserved LPT1", input: "LPT1", wantErr: errFilenameSegmentReserved},
		{name: "reserved lpt9 mixed case", input: "Lpt9", wantErr: errFilenameSegmentReserved},
	}

	for _, tc := range rejectCases {
		tc := tc
		t.Run("reject/"+tc.name, func(t *testing.T) {
			t.Parallel()

			err := SafeFilenameSegment(tc.input)
			if err == nil {
				t.Fatalf("SafeFilenameSegment(%q) = nil, want error wrapping %v", tc.input, tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("SafeFilenameSegment(%q) = %v, want errors.Is == %v", tc.input, err, tc.wantErr)
			}
		})
	}

	acceptCases := []struct {
		name  string
		input string
	}{
		{name: "simple book.epub", input: "book.epub"},
		{name: "title with spaces and dash", input: "My Book - Author.pdf"},
		{name: "unicode filename", input: "unicode-name-📚.epub"},
	}

	for _, tc := range acceptCases {
		tc := tc
		t.Run("accept/"+tc.name, func(t *testing.T) {
			t.Parallel()

			if err := SafeFilenameSegment(tc.input); err != nil {
				t.Fatalf("SafeFilenameSegment(%q) = %v, want nil", tc.input, err)
			}
		})
	}
}
