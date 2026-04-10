package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// newTestDB creates a fresh SQLite database with all migrations applied for testing.
func newTestDB(t *testing.T) *db.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "import-test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}
	return database
}

// newTestImportService creates an ImportService backed by a fresh test database.
func newTestImportService(t *testing.T) (*ImportService, *db.DB) {
	t.Helper()
	database := newTestDB(t)

	importRepo := db.NewImportHistoryRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	categoryRepo := db.NewCategoryRepository(database)
	metadataRepo := db.NewMetadataRepository(database)

	svc := NewImportService(importRepo, bookRepo, authorRepo, tagRepo, categoryRepo, metadataRepo)
	return svc, database
}

func TestImportCSV(t *testing.T) {
	t.Parallel()

	t.Run("basic import", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		csvData := "Title,Author,ISBN,Description\nThe Great Gatsby,F. Scott Fitzgerald,9780743273565,A novel about the American Dream\nTo Kill a Mockingbird,Harper Lee,9780061120084,A novel about racial injustice\n"
		reader := strings.NewReader(csvData)

		mapping := map[string]string{
			"Title":       "title",
			"Author":      "author",
			"ISBN":        "isbn",
			"Description": "description",
		}

		record, err := svc.ImportCSV(ctx, "books.csv", reader, mapping)
		if err != nil {
			t.Fatalf("ImportCSV() returned unexpected error: %v", err)
		}
		if record.Status != "completed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "completed")
		}
		if record.RecordCount != 2 {
			t.Errorf("record.RecordCount = %d, want %d", record.RecordCount, 2)
		}
		if record.Source != "csv" {
			t.Errorf("record.Source = %q, want %q", record.Source, "csv")
		}

		// Verify books were created.
		bookRepo := db.NewBookRepository(database)
		books, total, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if total != 2 {
			t.Errorf("total books = %d, want %d", total, 2)
		}
		if len(books) != 2 {
			t.Errorf("books count = %d, want %d", len(books), 2)
		}
	})

	t.Run("with tags and categories", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		csvData := "Title,Tags,Categories\nTest Book,fiction; drama,novels; classics\n"

		mapping := map[string]string{
			"Title":      "title",
			"Tags":       "tags",
			"Categories": "categories",
		}

		// Note: tags and categories use comma as separator in the import logic,
		// so adjust the CSV data accordingly.
		csvData = "Title,Tags,Categories\nTest Book,\"fiction, drama\",\"novels, classics\"\n"
		reader := strings.NewReader(csvData)

		record, err := svc.ImportCSV(ctx, "tagged.csv", reader, mapping)
		if err != nil {
			t.Fatalf("ImportCSV() returned unexpected error: %v", err)
		}
		if record.Status != "completed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "completed")
		}
		if record.RecordCount != 1 {
			t.Errorf("record.RecordCount = %d, want %d", record.RecordCount, 1)
		}

		// Verify tags were created.
		tagRepo := db.NewTagRepository(database)
		tags, err := tagRepo.List(ctx)
		if err != nil {
			t.Fatalf("List tags returned unexpected error: %v", err)
		}
		if len(tags) != 2 {
			t.Errorf("tags count = %d, want %d", len(tags), 2)
		}
	})

	t.Run("nil mapping returns error", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		reader := strings.NewReader("Title\nTest\n")
		_, err := svc.ImportCSV(ctx, "test.csv", reader, nil)
		if err == nil {
			t.Fatal("ImportCSV() with nil mapping should return error")
		}
	})

	t.Run("empty file", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		reader := strings.NewReader("")
		mapping := map[string]string{"Title": "title"}

		record, err := svc.ImportCSV(ctx, "empty.csv", reader, mapping)
		if err != nil {
			t.Fatalf("ImportCSV() returned unexpected error: %v", err)
		}
		if record.Status != "failed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "failed")
		}
	})

	t.Run("missing title skips row", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		csvData := "Title,Author\n,Some Author\nReal Book,Real Author\n"
		reader := strings.NewReader(csvData)

		mapping := map[string]string{
			"Title":  "title",
			"Author": "author",
		}

		record, err := svc.ImportCSV(ctx, "partial.csv", reader, mapping)
		if err != nil {
			t.Fatalf("ImportCSV() returned unexpected error: %v", err)
		}
		if record.RecordCount != 1 {
			t.Errorf("record.RecordCount = %d, want %d (one row with missing title should fail)", record.RecordCount, 1)
		}
		if record.Errors == "" {
			t.Error("record.Errors should contain error for missing title row")
		}
	})

	t.Run("mapping_without_title_returns_error", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		csvData := "Author,ISBN\nTest Author,1234567890\n"
		mapping := map[string]string{"Author": "author", "ISBN": "isbn"}
		result, err := svc.ImportCSV(ctx, "test.csv", strings.NewReader(csvData), mapping)
		if result != nil {
			t.Fatal("expected nil result for mapping without title")
		}
		if err == nil {
			t.Fatal("expected error for mapping without title")
		}
		var valErr *ValidationError
		if !errors.As(err, &valErr) {
			t.Fatalf("expected ValidationError, got %T: %v", err, err)
		}
	})
}

func TestImportLibraryThingTSV(t *testing.T) {
	t.Parallel()

	t.Run("basic import", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		// Simulated LibraryThing TSV export.
		tsvData := "Book Id\tTitle\tAuthor (First, Last)\tAuthor (Last, First)\tDate\tISBNs\tPublication\tRating\tLanguage\tSummary\tTags\tReview\tCopies\tEncoding\n"
		tsvData += "1\tThe Great Gatsby\tF. Scott Fitzgerald\tFitzgerald, F. Scott\t2004\t[9780743273565]\tScribner\t4\tEnglish\tA novel about the American Dream\tfiction, classic\t\t1\tUTF-8\n"
		tsvData += "2\t1984\tGeorge Orwell\tOrwell, George\t1949\t[9780451524935, 0451524934]\tSecker & Warburg\t5\tEnglish\tA dystopian novel\tscifi, classic, dystopia\t\t1\tUTF-8\n"
		reader := strings.NewReader(tsvData)

		record, err := svc.ImportLibraryThingTSV(ctx, "LibraryThing_export.tsv", reader)
		if err != nil {
			t.Fatalf("ImportLibraryThingTSV() returned unexpected error: %v", err)
		}
		if record.Status != "completed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "completed")
		}
		if record.RecordCount != 2 {
			t.Errorf("record.RecordCount = %d, want %d", record.RecordCount, 2)
		}
		if record.Source != "librarything" {
			t.Errorf("record.Source = %q, want %q", record.Source, "librarything")
		}

		// Verify books were created.
		bookRepo := db.NewBookRepository(database)
		books, total, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if total != 2 {
			t.Errorf("total books = %d, want %d", total, 2)
		}

		// Verify authors were created (and deduplicated).
		authorRepo := db.NewAuthorRepository(database)
		authors, authTotal, err := authorRepo.List(ctx, 10, 0)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if authTotal != 2 {
			t.Errorf("total authors = %d, want %d", authTotal, 2)
		}
		_ = authors

		// Verify tags were created. The "classic" tag appears in both rows
		// and should only be created once.
		tagRepo := db.NewTagRepository(database)
		tags, err := tagRepo.List(ctx)
		if err != nil {
			t.Fatalf("List tags returned unexpected error: %v", err)
		}
		// Unique tags: fiction, classic, scifi, dystopia
		if len(tags) != 4 {
			t.Errorf("tags count = %d, want %d", len(tags), 4)
		}

		// Verify that "classic" tag is shared (no duplicates).
		classicCount := 0
		for _, tag := range tags {
			if tag.Name == "classic" {
				classicCount++
			}
		}
		if classicCount != 1 {
			t.Errorf("classic tag count = %d, want 1", classicCount)
		}

		// Verify identifiers were created.
		metadataRepo := db.NewMetadataRepository(database)
		for _, book := range books {
			idents, err := metadataRepo.GetIdentifiersByBookID(ctx, book.ID)
			if err != nil {
				t.Fatalf("GetIdentifiersByBookID(%d) returned unexpected error: %v", book.ID, err)
			}
			if len(idents) == 0 {
				t.Errorf("book %q has no identifiers", book.Title)
			}
		}
	})

	t.Run("empty TSV", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		reader := strings.NewReader("")
		record, err := svc.ImportLibraryThingTSV(ctx, "empty.tsv", reader)
		if err != nil {
			t.Fatalf("ImportLibraryThingTSV() returned unexpected error: %v", err)
		}
		if record.Status != "failed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "failed")
		}
	})
}

func TestImportJSON(t *testing.T) {
	t.Parallel()

	t.Run("basic import", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		data := map[string]any{
			"exportedAt": "2025-01-01T00:00:00Z",
			"books": []map[string]any{
				{
					"id":        1,
					"title":     "Test Book",
					"createdAt": "2025-01-01T00:00:00Z",
					"updatedAt": "2025-01-01T00:00:00Z",
					"authorIds": []int{1},
					"tagIds":    []int{1},
				},
			},
			"authors": []map[string]any{
				{"id": 1, "name": "Test Author"},
			},
			"tags": []map[string]any{
				{"id": 1, "name": "test-tag"},
			},
			"categories": []map[string]any{},
		}

		jsonBytes, err := json.Marshal(data)
		if err != nil {
			t.Fatalf("json.Marshal() returned unexpected error: %v", err)
		}

		record, err := svc.ImportJSON(ctx, "library.json", bytes.NewReader(jsonBytes))
		if err != nil {
			t.Fatalf("ImportJSON() returned unexpected error: %v", err)
		}
		if record.Status != "completed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "completed")
		}
		if record.RecordCount != 1 {
			t.Errorf("record.RecordCount = %d, want %d", record.RecordCount, 1)
		}

		// Verify book was created.
		bookRepo := db.NewBookRepository(database)
		books, total, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if total != 1 {
			t.Errorf("total books = %d, want %d", total, 1)
		}
		if len(books) > 0 && books[0].Title != "Test Book" {
			t.Errorf("book title = %q, want %q", books[0].Title, "Test Book")
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		reader := strings.NewReader("{invalid json")
		record, err := svc.ImportJSON(ctx, "bad.json", reader)
		if err != nil {
			t.Fatalf("ImportJSON() returned unexpected error: %v", err)
		}
		if record.Status != "failed" {
			t.Errorf("record.Status = %q, want %q", record.Status, "failed")
		}
	})
}

func TestExportJSON(t *testing.T) {
	t.Parallel()

	t.Run("empty library", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		var buf bytes.Buffer
		if err := svc.ExportJSON(ctx, &buf); err != nil {
			t.Fatalf("ExportJSON() returned unexpected error: %v", err)
		}

		var data map[string]json.RawMessage
		if err := json.Unmarshal(buf.Bytes(), &data); err != nil {
			t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
		}
		if _, ok := data["exportedAt"]; !ok {
			t.Error("export missing exportedAt field")
		}
		if _, ok := data["books"]; !ok {
			t.Error("export missing books field")
		}
		if _, ok := data["authors"]; !ok {
			t.Error("export missing authors field")
		}
		if _, ok := data["tags"]; !ok {
			t.Error("export missing tags field")
		}
		if _, ok := data["categories"]; !ok {
			t.Error("export missing categories field")
		}
	})

	t.Run("with data", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		// Create test data.
		bookRepo := db.NewBookRepository(database)
		authorRepo := db.NewAuthorRepository(database)
		tagRepo := db.NewTagRepository(database)

		author := &models.Author{Name: "Jane Austen"}
		authorID, err := authorRepo.Create(ctx, author)
		if err != nil {
			t.Fatalf("Create author returned unexpected error: %v", err)
		}

		tag := &models.Tag{Name: "romance"}
		tagID, err := tagRepo.Create(ctx, tag)
		if err != nil {
			t.Fatalf("Create tag returned unexpected error: %v", err)
		}

		book := &models.Book{Title: "Pride and Prejudice", Language: "English"}
		bookID, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create book returned unexpected error: %v", err)
		}
		if err := bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
			t.Fatalf("SetBookAuthors returned unexpected error: %v", err)
		}
		if err := bookRepo.SetBookTags(ctx, bookID, []int64{tagID}); err != nil {
			t.Fatalf("SetBookTags returned unexpected error: %v", err)
		}

		var buf bytes.Buffer
		if err := svc.ExportJSON(ctx, &buf); err != nil {
			t.Fatalf("ExportJSON() returned unexpected error: %v", err)
		}

		var data struct {
			Books   []json.RawMessage `json:"books"`
			Authors []json.RawMessage `json:"authors"`
			Tags    []json.RawMessage `json:"tags"`
		}
		if err := json.Unmarshal(buf.Bytes(), &data); err != nil {
			t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
		}
		if len(data.Books) != 1 {
			t.Errorf("exported books count = %d, want 1", len(data.Books))
		}
		if len(data.Authors) != 1 {
			t.Errorf("exported authors count = %d, want 1", len(data.Authors))
		}
		if len(data.Tags) != 1 {
			t.Errorf("exported tags count = %d, want 1", len(data.Tags))
		}
	})
}

func TestExportCSV(t *testing.T) {
	t.Parallel()

	t.Run("empty library", func(t *testing.T) {
		t.Parallel()

		svc, _ := newTestImportService(t)
		ctx := context.Background()

		var buf bytes.Buffer
		if err := svc.ExportCSV(ctx, &buf); err != nil {
			t.Fatalf("ExportCSV() returned unexpected error: %v", err)
		}

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != 1 {
			t.Errorf("CSV lines = %d, want 1 (header only)", len(lines))
		}
		if !strings.Contains(lines[0], "Title") {
			t.Error("CSV header missing 'Title' column")
		}
	})

	t.Run("with data", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()

		bookRepo := db.NewBookRepository(database)
		book := &models.Book{Title: "Test CSV Book", Language: "English", PageCount: 200}
		_, err := bookRepo.Create(ctx, book)
		if err != nil {
			t.Fatalf("Create book returned unexpected error: %v", err)
		}

		var buf bytes.Buffer
		if err := svc.ExportCSV(ctx, &buf); err != nil {
			t.Fatalf("ExportCSV() returned unexpected error: %v", err)
		}

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != 2 {
			t.Errorf("CSV lines = %d, want 2 (header + 1 row)", len(lines))
		}
		if len(lines) > 1 && !strings.Contains(lines[1], "Test CSV Book") {
			t.Error("CSV data row missing book title")
		}
	})
}

func TestJSONRoundTrip(t *testing.T) {
	t.Parallel()

	// Export from one database, import to another, verify data matches.
	svc1, database1 := newTestImportService(t)
	ctx := context.Background()

	// Create test data in first database.
	bookRepo := db.NewBookRepository(database1)
	authorRepo := db.NewAuthorRepository(database1)
	tagRepo := db.NewTagRepository(database1)
	categoryRepo := db.NewCategoryRepository(database1)
	metadataRepo := db.NewMetadataRepository(database1)

	author := &models.Author{Name: "George Orwell"}
	authorID, err := authorRepo.Create(ctx, author)
	if err != nil {
		t.Fatalf("Create author returned unexpected error: %v", err)
	}

	tag := &models.Tag{Name: "dystopia"}
	tagID, err := tagRepo.Create(ctx, tag)
	if err != nil {
		t.Fatalf("Create tag returned unexpected error: %v", err)
	}

	// Create categories with parent relationship.
	parentCat := &models.Category{Name: "Fiction", Slug: "fiction"}
	parentCatID, err := categoryRepo.Create(ctx, parentCat)
	if err != nil {
		t.Fatalf("Create parent category returned unexpected error: %v", err)
	}
	childCat := &models.Category{Name: "Dystopia", Slug: "dystopia", ParentID: &parentCatID}
	childCatID, err := categoryRepo.Create(ctx, childCat)
	if err != nil {
		t.Fatalf("Create child category returned unexpected error: %v", err)
	}

	book := &models.Book{Title: "1984", Description: "A dystopian novel", Language: "English"}
	bookID, err := bookRepo.Create(ctx, book)
	if err != nil {
		t.Fatalf("Create book returned unexpected error: %v", err)
	}
	if err := bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
		t.Fatalf("SetBookAuthors returned unexpected error: %v", err)
	}
	if err := bookRepo.SetBookTags(ctx, bookID, []int64{tagID}); err != nil {
		t.Fatalf("SetBookTags returned unexpected error: %v", err)
	}
	if err := bookRepo.SetBookCategories(ctx, bookID, []int64{childCatID}); err != nil {
		t.Fatalf("SetBookCategories returned unexpected error: %v", err)
	}

	// Create an ISBN identifier.
	ident := &models.Identifier{BookID: bookID, Type: "isbn13", Value: "9780451524935"}
	if _, err := metadataRepo.CreateIdentifier(ctx, ident); err != nil {
		t.Fatalf("CreateIdentifier returned unexpected error: %v", err)
	}

	// Export.
	var buf bytes.Buffer
	if err := svc1.ExportJSON(ctx, &buf); err != nil {
		t.Fatalf("ExportJSON() returned unexpected error: %v", err)
	}

	// Import into a fresh database.
	svc2, database2 := newTestImportService(t)
	record, err := svc2.ImportJSON(ctx, "export.json", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("ImportJSON() returned unexpected error: %v", err)
	}
	if record.Status != "completed" {
		t.Errorf("import status = %q, want %q; errors: %s", record.Status, "completed", record.Errors)
	}
	if record.RecordCount != 1 {
		t.Errorf("import record count = %d, want 1", record.RecordCount)
	}

	// Verify the book was imported.
	bookRepo2 := db.NewBookRepository(database2)
	books, total, err := bookRepo2.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if total != 1 {
		t.Errorf("total books = %d, want 1", total)
	}
	if len(books) > 0 && books[0].Title != "1984" {
		t.Errorf("book title = %q, want %q", books[0].Title, "1984")
	}

	// Verify author was imported.
	authorRepo2 := db.NewAuthorRepository(database2)
	authors, authTotal, err := authorRepo2.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("List authors returned unexpected error: %v", err)
	}
	if authTotal != 1 {
		t.Errorf("total authors = %d, want 1", authTotal)
	}
	if len(authors) > 0 && authors[0].Name != "George Orwell" {
		t.Errorf("author name = %q, want %q", authors[0].Name, "George Orwell")
	}

	// Verify tag was imported.
	tagRepo2 := db.NewTagRepository(database2)
	tags, err := tagRepo2.List(ctx)
	if err != nil {
		t.Fatalf("List tags returned unexpected error: %v", err)
	}
	if len(tags) != 1 {
		t.Errorf("tags count = %d, want 1", len(tags))
	}
	if len(tags) > 0 && tags[0].Name != "dystopia" {
		t.Errorf("tag name = %q, want %q", tags[0].Name, "dystopia")
	}

	// Verify categories were imported with parent relationship preserved.
	// The second database starts with 8 seed categories, plus the 10 exported
	// categories (8 seed + 2 test) are imported on top, giving 18 total.
	categoryRepo2 := db.NewCategoryRepository(database2)
	categories, err := categoryRepo2.List(ctx)
	if err != nil {
		t.Fatalf("List categories returned unexpected error: %v", err)
	}
	// Find the imported "Dystopia" category and verify its parent was remapped.
	var importedChild *models.Category
	for i, c := range categories {
		if c.Name == "Dystopia" {
			importedChild = &categories[i]
		}
	}
	if importedChild == nil {
		t.Fatal("child category 'Dystopia' not found after import")
	}
	if importedChild.ParentID == nil {
		t.Error("child category ParentID is nil, expected non-nil (parent remapping failed)")
	} else {
		// Verify the parent actually points to a "Fiction" category.
		parent, err := categoryRepo2.GetByID(ctx, *importedChild.ParentID)
		if err != nil {
			t.Fatalf("GetByID for parent returned unexpected error: %v", err)
		}
		if parent.Name != "Fiction" {
			t.Errorf("parent category name = %q, want %q", parent.Name, "Fiction")
		}
	}

	// Verify book-author relationship was preserved.
	if len(books) > 0 {
		bookAuthors, err := bookRepo2.GetBookAuthors(ctx, books[0].ID)
		if err != nil {
			t.Fatalf("GetBookAuthors returned unexpected error: %v", err)
		}
		if len(bookAuthors) != 1 {
			t.Errorf("book authors count = %d, want 1", len(bookAuthors))
		}
	}

	// Verify book-tag relationship was preserved.
	if len(books) > 0 {
		bookTagIDs, err := bookRepo2.GetBookTags(ctx, books[0].ID)
		if err != nil {
			t.Fatalf("GetBookTags returned unexpected error: %v", err)
		}
		if len(bookTagIDs) != 1 {
			t.Errorf("book tags count = %d, want 1", len(bookTagIDs))
		}
	}

	// Verify book-category relationship was preserved.
	if len(books) > 0 {
		bookCatIDs, err := bookRepo2.GetBookCategories(ctx, books[0].ID)
		if err != nil {
			t.Fatalf("GetBookCategories returned unexpected error: %v", err)
		}
		if len(bookCatIDs) != 1 {
			t.Errorf("book categories count = %d, want 1", len(bookCatIDs))
		}
	}

	// Verify identifiers were preserved.
	if len(books) > 0 {
		metadataRepo2 := db.NewMetadataRepository(database2)
		idents, err := metadataRepo2.GetIdentifiersByBookID(ctx, books[0].ID)
		if err != nil {
			t.Fatalf("GetIdentifiersByBookID returned unexpected error: %v", err)
		}
		if len(idents) != 1 {
			t.Errorf("identifiers count = %d, want 1", len(idents))
		}
		if len(idents) > 0 {
			if idents[0].Type != "isbn13" {
				t.Errorf("identifier type = %q, want %q", idents[0].Type, "isbn13")
			}
			if idents[0].Value != "9780451524935" {
				t.Errorf("identifier value = %q, want %q", idents[0].Value, "9780451524935")
			}
		}
	}
}

func TestImportHistoryTracking(t *testing.T) {
	t.Parallel()

	svc, _ := newTestImportService(t)
	ctx := context.Background()

	// Perform a CSV import.
	csvData := "Title\nBook One\nBook Two\n"
	mapping := map[string]string{"Title": "title"}
	_, err := svc.ImportCSV(ctx, "tracked.csv", strings.NewReader(csvData), mapping)
	if err != nil {
		t.Fatalf("ImportCSV() returned unexpected error: %v", err)
	}

	// Verify history was recorded.
	records, total, err := svc.ListImportHistory(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListImportHistory() returned unexpected error: %v", err)
	}
	if total != 1 {
		t.Errorf("import history total = %d, want 1", total)
	}
	if len(records) != 1 {
		t.Fatalf("import history records = %d, want 1", len(records))
	}
	if records[0].Filename != "tracked.csv" {
		t.Errorf("record.Filename = %q, want %q", records[0].Filename, "tracked.csv")
	}

	// Get by ID.
	got, err := svc.GetImportHistory(ctx, records[0].ID)
	if err != nil {
		t.Fatalf("GetImportHistory() returned unexpected error: %v", err)
	}
	if got.ID != records[0].ID {
		t.Errorf("got.ID = %d, want %d", got.ID, records[0].ID)
	}

	// Delete.
	if err := svc.DeleteImportHistory(ctx, records[0].ID); err != nil {
		t.Fatalf("DeleteImportHistory() returned unexpected error: %v", err)
	}

	_, total, _ = svc.ListImportHistory(ctx, 10, 0)
	if total != 0 {
		t.Errorf("import history total after delete = %d, want 0", total)
	}
}
