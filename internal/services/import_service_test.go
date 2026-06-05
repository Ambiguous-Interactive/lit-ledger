package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	ltapi "github.com/wallstop/lit-ledger/internal/sources/librarything/api"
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

		mapping := map[string]string{
			"Title":      "title",
			"Tags":       "tags",
			"Categories": "categories",
		}

		// Note: tags and categories use comma as separator in the import logic,
		// so adjust the CSV data accordingly.
		csvData := "Title,Tags,Categories\nTest Book,\"fiction, drama\",\"novels, classics\"\n"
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

func TestFindOrCreateCategoryUsesCache(t *testing.T) {
	t.Parallel()

	t.Run("created category", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()
		cache := make(map[string]int64)

		id, err := svc.findOrCreateCategory(ctx, "CSV Cache Created Category", cache)
		if err != nil {
			t.Fatalf("findOrCreateCategory(create) returned unexpected error: %v", err)
		}
		if got := cache["csv-cache-created-category"]; got != id {
			t.Fatalf("cache entry after create = %d, want %d", got, id)
		}
		if err := database.Close(); err != nil {
			t.Fatalf("Close() returned unexpected error: %v", err)
		}

		gotID, err := svc.findOrCreateCategory(ctx, " csv cache created category ", cache)
		if err != nil {
			t.Fatalf("findOrCreateCategory(cache hit after close) returned unexpected error: %v", err)
		}
		if gotID != id {
			t.Fatalf("cached category ID = %d, want %d", gotID, id)
		}
	})

	t.Run("existing category", func(t *testing.T) {
		t.Parallel()

		svc, database := newTestImportService(t)
		ctx := context.Background()
		categoryRepo := db.NewCategoryRepository(database)
		id, err := categoryRepo.Create(ctx, &models.Category{
			Name: "CSV Cache Existing Category",
			Slug: "csv-cache-existing-category",
		})
		if err != nil {
			t.Fatalf("Create(category) returned unexpected error: %v", err)
		}
		cache := make(map[string]int64)

		gotID, err := svc.findOrCreateCategory(ctx, "csv cache existing category", cache)
		if err != nil {
			t.Fatalf("findOrCreateCategory(lookup) returned unexpected error: %v", err)
		}
		if gotID != id {
			t.Fatalf("existing category ID = %d, want %d", gotID, id)
		}
		if got := cache["csv-cache-existing-category"]; got != id {
			t.Fatalf("cache entry after lookup = %d, want %d", got, id)
		}
		if err := database.Close(); err != nil {
			t.Fatalf("Close() returned unexpected error: %v", err)
		}

		gotID, err = svc.findOrCreateCategory(ctx, " CSV Cache Existing Category ", cache)
		if err != nil {
			t.Fatalf("findOrCreateCategory(cache hit after close) returned unexpected error: %v", err)
		}
		if gotID != id {
			t.Fatalf("cached existing category ID = %d, want %d", gotID, id)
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

func TestExportForPrincipalScopesBooksAndRelations(t *testing.T) {
	t.Parallel()

	svc, database := newTestImportService(t)
	ctx := context.Background()

	libraryRepo := db.NewLibraryRepository(database)
	userRepo := db.NewUserRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	categoryRepo := db.NewCategoryRepository(database)

	visibleLibrary := &models.Library{Name: "Visible Export Library"}
	if _, err := libraryRepo.Create(ctx, visibleLibrary); err != nil {
		t.Fatalf("creating visible library: %v", err)
	}
	hiddenLibrary := &models.Library{Name: "Hidden Export Library"}
	if _, err := libraryRepo.Create(ctx, hiddenLibrary); err != nil {
		t.Fatalf("creating hidden library: %v", err)
	}
	user := &models.User{DisplayName: "Export Member", Email: "export-member@example.test"}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("creating export member: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: visibleLibrary.ID,
		UserID:    user.ID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("granting visible export membership: %v", err)
	}

	visibleAuthor := &models.Author{Name: "Visible Author"}
	visibleAuthorID, err := authorRepo.Create(ctx, visibleAuthor)
	if err != nil {
		t.Fatalf("creating visible author: %v", err)
	}
	hiddenAuthor := &models.Author{Name: "Hidden Author"}
	hiddenAuthorID, err := authorRepo.Create(ctx, hiddenAuthor)
	if err != nil {
		t.Fatalf("creating hidden author: %v", err)
	}
	visibleTag := &models.Tag{Name: "visible-export-tag"}
	visibleTagID, err := tagRepo.Create(ctx, visibleTag)
	if err != nil {
		t.Fatalf("creating visible tag: %v", err)
	}
	hiddenTag := &models.Tag{Name: "hidden-export-tag"}
	hiddenTagID, err := tagRepo.Create(ctx, hiddenTag)
	if err != nil {
		t.Fatalf("creating hidden tag: %v", err)
	}
	visibleCategory := &models.Category{Name: "Visible Export Category", Slug: "visible-export-category"}
	visibleCategoryID, err := categoryRepo.Create(ctx, visibleCategory)
	if err != nil {
		t.Fatalf("creating visible category: %v", err)
	}
	hiddenCategory := &models.Category{Name: "Hidden Export Category", Slug: "hidden-export-category"}
	hiddenCategoryID, err := categoryRepo.Create(ctx, hiddenCategory)
	if err != nil {
		t.Fatalf("creating hidden category: %v", err)
	}

	visibleBook := &models.Book{LibraryID: visibleLibrary.ID, Title: "Visible Export Book"}
	visibleBookID, err := bookRepo.Create(ctx, visibleBook)
	if err != nil {
		t.Fatalf("creating visible book: %v", err)
	}
	if err := bookRepo.SetBookRelationships(ctx, visibleBookID, []int64{visibleAuthorID}, []int64{visibleCategoryID}, []int64{visibleTagID}); err != nil {
		t.Fatalf("setting visible book relationships: %v", err)
	}
	hiddenBook := &models.Book{LibraryID: hiddenLibrary.ID, Title: "Hidden Export Book"}
	hiddenBookID, err := bookRepo.Create(ctx, hiddenBook)
	if err != nil {
		t.Fatalf("creating hidden book: %v", err)
	}
	if err := bookRepo.SetBookRelationships(ctx, hiddenBookID, []int64{hiddenAuthorID}, []int64{hiddenCategoryID}, []int64{hiddenTagID}); err != nil {
		t.Fatalf("setting hidden book relationships: %v", err)
	}

	principal := &AuthPrincipal{User: UserView{ID: user.ID}}
	var jsonBuf bytes.Buffer
	if err := svc.ExportJSONForPrincipal(ctx, principal, &jsonBuf); err != nil {
		t.Fatalf("ExportJSONForPrincipal(member) returned error: %v", err)
	}
	var export struct {
		Books      []models.Book     `json:"books"`
		Authors    []models.Author   `json:"authors"`
		Tags       []models.Tag      `json:"tags"`
		Categories []models.Category `json:"categories"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &export); err != nil {
		t.Fatalf("unmarshalling principal export: %v", err)
	}
	if len(export.Books) != 1 || export.Books[0].ID != visibleBookID {
		t.Fatalf("principal export books = %+v, want only visible book %d", export.Books, visibleBookID)
	}
	if len(export.Authors) != 1 || export.Authors[0].ID != visibleAuthorID {
		t.Fatalf("principal export authors = %+v, want only visible author %d", export.Authors, visibleAuthorID)
	}
	if len(export.Tags) != 1 || export.Tags[0].ID != visibleTagID {
		t.Fatalf("principal export tags = %+v, want only visible tag %d", export.Tags, visibleTagID)
	}
	if len(export.Categories) != 1 || export.Categories[0].ID != visibleCategoryID {
		t.Fatalf("principal export categories = %+v, want only visible category %d", export.Categories, visibleCategoryID)
	}

	var csvBuf bytes.Buffer
	if err := svc.ExportCSVForPrincipal(ctx, principal, &csvBuf); err != nil {
		t.Fatalf("ExportCSVForPrincipal(member) returned error: %v", err)
	}
	csvText := csvBuf.String()
	if !strings.Contains(csvText, "Visible Export Book") {
		t.Fatalf("principal CSV export missing visible book: %s", csvText)
	}
	if strings.Contains(csvText, "Hidden Export Book") || strings.Contains(csvText, "Hidden Author") || strings.Contains(csvText, "hidden-export-tag") {
		t.Fatalf("principal CSV export leaked hidden library data: %s", csvText)
	}

	var adminBuf bytes.Buffer
	if err := svc.ExportJSONForPrincipal(ctx, &AuthPrincipal{User: UserView{ID: user.ID}, InstanceAdmin: true}, &adminBuf); err != nil {
		t.Fatalf("ExportJSONForPrincipal(instance admin) returned error: %v", err)
	}
	var adminExport struct {
		Books []models.Book `json:"books"`
	}
	if err := json.Unmarshal(adminBuf.Bytes(), &adminExport); err != nil {
		t.Fatalf("unmarshalling admin export: %v", err)
	}
	if len(adminExport.Books) != 2 {
		t.Fatalf("instance admin export books = %+v, want both visible and hidden", adminExport.Books)
	}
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
	if importedChild != nil && importedChild.ParentID == nil {
		t.Error("child category ParentID is nil, expected non-nil (parent remapping failed)")
	} else if importedChild != nil {
		// Verify the parent actually points to a "Fiction" category.
		parent, err := categoryRepo2.GetByID(ctx, *importedChild.ParentID)
		if err != nil {
			t.Fatalf("GetByID for parent returned unexpected error: %v", err)
		}
		if parent != nil && parent.Name != "Fiction" {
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

func TestImportHistoryForPrincipalScopesAdministration(t *testing.T) {
	t.Parallel()

	svc, database := newTestImportService(t)
	ctx := context.Background()

	libraryRepo := db.NewLibraryRepository(database)
	userRepo := db.NewUserRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	importRepo := db.NewImportHistoryRepository(database)

	libraryA := &models.Library{Name: "Import History Visible Library"}
	if _, err := libraryRepo.Create(ctx, libraryA); err != nil {
		t.Fatalf("creating visible library: %v", err)
	}
	libraryB := &models.Library{Name: "Import History Hidden Library"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating hidden library: %v", err)
	}
	user := &models.User{DisplayName: "History Admin", Email: "history-admin@example.test"}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("creating history admin: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryA.ID,
		UserID:    user.ID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("granting history admin membership: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryB.ID,
		UserID:    user.ID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("granting reader-only hidden history membership: %v", err)
	}

	historyA := &models.ImportHistory{LibraryID: libraryA.ID, Source: "csv", Filename: "visible.csv", Status: "completed", ImportedAt: models.FromUnixMilli(1_700_000_001_000)}
	if _, err := importRepo.Create(ctx, historyA); err != nil {
		t.Fatalf("creating visible history: %v", err)
	}
	historyB := &models.ImportHistory{LibraryID: libraryB.ID, Source: "json", Filename: "hidden.json", Status: "completed", ImportedAt: models.FromUnixMilli(1_700_000_002_000)}
	if _, err := importRepo.Create(ctx, historyB); err != nil {
		t.Fatalf("creating hidden history: %v", err)
	}

	principal := &AuthPrincipal{User: UserView{ID: user.ID}}
	got, err := svc.GetImportHistoryForPrincipal(ctx, principal, historyA.ID)
	if err != nil {
		t.Fatalf("GetImportHistoryForPrincipal(visible) returned error: %v", err)
	}
	if got.ID != historyA.ID {
		t.Fatalf("GetImportHistoryForPrincipal(visible) ID = %d, want %d", got.ID, historyA.ID)
	}
	if got, err := svc.GetImportHistoryForPrincipal(ctx, principal, historyB.ID); !errors.Is(err, db.ErrNotFound) || got != nil {
		t.Fatalf("GetImportHistoryForPrincipal(hidden) = (%+v, %v), want nil ErrNotFound", got, err)
	}

	records, total, err := svc.ListImportHistoryForPrincipal(ctx, principal, 10, 0)
	if err != nil {
		t.Fatalf("ListImportHistoryForPrincipal(admin) returned error: %v", err)
	}
	if total != 1 || len(records) != 1 || records[0].ID != historyA.ID {
		t.Fatalf("ListImportHistoryForPrincipal(admin) = total %d records %+v, want only administrable history %d", total, records, historyA.ID)
	}

	adminRecords, adminTotal, err := svc.ListImportHistoryForPrincipal(ctx, &AuthPrincipal{User: UserView{ID: user.ID}, InstanceAdmin: true}, 10, 0)
	if err != nil {
		t.Fatalf("ListImportHistoryForPrincipal(admin) returned error: %v", err)
	}
	if adminTotal != 2 || len(adminRecords) != 2 {
		t.Fatalf("ListImportHistoryForPrincipal(admin) = total %d records %+v, want both histories", adminTotal, adminRecords)
	}

	if err := svc.DeleteImportHistoryForPrincipal(ctx, nil, historyA.ID); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("DeleteImportHistoryForPrincipal(nil) err = %v, want ErrUnauthenticated", err)
	}
	if err := svc.DeleteImportHistoryForPrincipal(ctx, principal, historyB.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("DeleteImportHistoryForPrincipal(hidden) err = %v, want ErrNotFound", err)
	}
	if _, err := svc.GetImportHistory(ctx, historyB.ID); err != nil {
		t.Fatalf("hidden history was deleted by forbidden principal: %v", err)
	}
	if err := svc.DeleteImportHistoryForPrincipal(ctx, principal, historyA.ID); err != nil {
		t.Fatalf("DeleteImportHistoryForPrincipal(visible) returned error: %v", err)
	}
	if _, err := svc.GetImportHistory(ctx, historyA.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("GetImportHistory(deleted visible) err = %v, want ErrNotFound", err)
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

// TestImport_StampsCorrectSource verifies that books ingested through each
// import surface carry the expected `source` value — the invariant the
// Library filter, Dashboard counts, and BookCard badge depend on.
func TestImport_StampsCorrectSource(t *testing.T) {
	t.Parallel()

	t.Run("csv stamps source=csv", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestImportService(t)
		ctx := context.Background()

		csvData := "Title,Author\nBook A,Author A\n"
		mapping := map[string]string{"Title": "title", "Author": "author"}
		if _, err := svc.ImportCSV(ctx, "a.csv", strings.NewReader(csvData), mapping); err != nil {
			t.Fatalf("ImportCSV: %v", err)
		}

		assertSingleBookSource(t, database, "csv")
	})

	t.Run("librarything stamps source=librarything", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestImportService(t)
		ctx := context.Background()

		// Two rows so we can assert CountBySource reflects exactly how many
		// books the importer processed (protects the Dashboard stat strip).
		tsv := "Title\tAuthor\tSummary\nBook B\tAuthor B\tSummary B\nBook C\tAuthor C\tSummary C\n"
		record, err := svc.ImportLibraryThingTSV(ctx, "lt.tsv", strings.NewReader(tsv))
		if err != nil {
			t.Fatalf("ImportLibraryThingTSV: %v", err)
		}
		if record.RecordCount != 2 {
			t.Fatalf("record.RecordCount = %d, want 2", record.RecordCount)
		}

		bookRepo := db.NewBookRepository(database)
		books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(books) != 2 {
			t.Fatalf("len(books) = %d, want 2", len(books))
		}
		for _, b := range books {
			if b.Source != "librarything" {
				t.Errorf("book %q Source = %q, want %q", b.Title, b.Source, "librarything")
			}
		}

		counts, err := bookRepo.CountBySource(ctx)
		if err != nil {
			t.Fatalf("CountBySource: %v", err)
		}
		if got := counts["librarything"]; got != record.RecordCount {
			t.Errorf("counts[librarything] = %d, want %d", got, record.RecordCount)
		}
		// Negative assertion: nothing should have leaked into 'manual'.
		if got := counts["manual"]; got != 0 {
			t.Errorf("counts[manual] = %d, want 0", got)
		}
	})

	t.Run("json stamps source=json", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestImportService(t)
		ctx := context.Background()

		payload := exportData{
			Books: []exportBook{{Book: models.Book{Title: "Book C"}}},
		}
		buf, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if _, err := svc.ImportJSON(ctx, "c.json", bytes.NewReader(buf)); err != nil {
			t.Fatalf("ImportJSON: %v", err)
		}

		assertSingleBookSource(t, database, "json")
	})
}

// TestImport_StampsCorrectMediaType asserts PR-3's ingest-time media_type
// derivation lands the right value on each persisted book. CSV/JSON
// paths fall through to MediaTypeUnknown (no format and no physical
// source); LibraryThing stamps MediaTypePhysical per the DeriveMediaType
// physical-source table.
func TestImport_StampsCorrectMediaType(t *testing.T) {
	t.Parallel()

	t.Run("librarything TSV stamps physical", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestImportService(t)
		ctx := context.Background()

		tsv := "Title\tAuthor\tSummary\nBook A\tAuthor A\tSummary A\n"
		if _, err := svc.ImportLibraryThingTSV(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
			t.Fatalf("ImportLibraryThingTSV: %v", err)
		}
		bookRepo := db.NewBookRepository(database)
		books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(books) != 1 {
			t.Fatalf("len(books) = %d, want 1", len(books))
		}
		if got := books[0].MediaType; got != "physical" {
			t.Errorf("MediaType = %q, want %q", got, "physical")
		}
	})

	t.Run("csv import defaults to unknown", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestImportService(t)
		ctx := context.Background()

		csvData := "Title,Author\nBook A,Author A\n"
		mapping := map[string]string{"Title": "title", "Author": "author"}
		if _, err := svc.ImportCSV(ctx, "a.csv", strings.NewReader(csvData), mapping); err != nil {
			t.Fatalf("ImportCSV: %v", err)
		}
		bookRepo := db.NewBookRepository(database)
		books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(books) != 1 {
			t.Fatalf("len(books) = %d, want 1", len(books))
		}
		if got := books[0].MediaType; got != "unknown" {
			t.Errorf("MediaType = %q, want %q", got, "unknown")
		}
	})
}

// assertSingleBookSource requires exactly one book row and asserts its source.
func assertSingleBookSource(t *testing.T, database *db.DB, wantSource string) {
	t.Helper()
	bookRepo := db.NewBookRepository(database)
	books, _, err := bookRepo.List(context.Background(), 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("len(books) = %d, want 1", len(books))
	}
	if books[0].Source != wantSource {
		t.Errorf("book.Source = %q, want %q", books[0].Source, wantSource)
	}
}

// TestImportLibraryThing_AuthorFallbackColumns verifies the LT author parser
// accepts "Author", "Primary author", and "Authors" fallback columns when the
// structured "Author (First, Last)" / "Author (Last, First)" pair is empty,
// deduplicates across columns, and links a synthetic "Unknown Author" when no
// column supplies a name. Every row in this table MUST produce a book with at
// least one author edge — that invariant protects the Total Authors count and
// author-based library discovery.
func TestImportLibraryThing_AuthorFallbackColumns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		headers     string
		row         string
		wantAuthors []string // expected author names, in order
	}{
		{
			name:        "all structured columns empty falls back to Unknown Author",
			headers:     "Title\tAuthor (First, Last)\tAuthor (Last, First)",
			row:         "Book A\t\t",
			wantAuthors: []string{"Unknown Author"},
		},
		{
			name:        "plain Author column populated",
			headers:     "Title\tAuthor",
			row:         "Book B\tJane Doe",
			wantAuthors: []string{"Jane Doe"},
		},
		{
			name:        "Primary author column normalized from Last, First",
			headers:     "Title\tPrimary author",
			row:         "Book C\tSmith, John",
			wantAuthors: []string{"John Smith"},
		},
		{
			name:        "dedupe across columns",
			headers:     "Title\tAuthor (First, Last)\tAuthor\tPrimary author",
			row:         "Book D\tJane Doe\tJane Doe\tDoe, Jane",
			wantAuthors: []string{"Jane Doe"},
		},
		{
			name:        "plural Authors split on semicolon",
			headers:     "Title\tAuthors",
			row:         "Book E\tJane Doe;John Smith;Alice Roe",
			wantAuthors: []string{"Jane Doe", "John Smith", "Alice Roe"},
		},
		{
			name:        "plural Authors trimmed whitespace",
			headers:     "Title\tAuthors",
			row:         "Book F\tJane Doe ; John Smith ",
			wantAuthors: []string{"Jane Doe", "John Smith"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, database := newTestImportService(t)
			ctx := context.Background()

			tsv := tc.headers + "\n" + tc.row + "\n"
			if _, err := svc.ImportLibraryThingTSV(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
				t.Fatalf("ImportLibraryThingTSV: %v", err)
			}

			bookRepo := db.NewBookRepository(database)
			books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if len(books) != 1 {
				t.Fatalf("len(books) = %d, want 1", len(books))
			}

			authorLinks, err := bookRepo.GetBookAuthors(ctx, books[0].ID)
			if err != nil {
				t.Fatalf("GetBookAuthors: %v", err)
			}
			// Positive assertion: every book must have at least one author.
			if len(authorLinks) == 0 {
				t.Fatalf("book %q has zero author links; synthetic 'Unknown Author' fallback should have fired", books[0].Title)
			}
			if len(authorLinks) != len(tc.wantAuthors) {
				t.Fatalf("len(authorLinks) = %d, want %d", len(authorLinks), len(tc.wantAuthors))
			}

			authorRepo := db.NewAuthorRepository(database)
			gotNames := make([]string, 0, len(authorLinks))
			for _, link := range authorLinks {
				a, err := authorRepo.GetByID(ctx, link.AuthorID)
				if err != nil {
					t.Fatalf("GetByID(%d): %v", link.AuthorID, err)
				}
				gotNames = append(gotNames, a.Name)
			}

			// Order-independent comparison (author link order depends on
			// role/author_id, not input order). Use a multiset match.
			wantCounts := make(map[string]int, len(tc.wantAuthors))
			for _, n := range tc.wantAuthors {
				wantCounts[n]++
			}
			gotCounts := make(map[string]int, len(gotNames))
			for _, n := range gotNames {
				gotCounts[n]++
			}
			for n, c := range wantCounts {
				if gotCounts[n] != c {
					t.Errorf("author %q count = %d, want %d (got %v)", n, gotCounts[n], c, gotNames)
				}
			}
			// Negative assertion: no extra authors we did not expect.
			for n := range gotCounts {
				if _, ok := wantCounts[n]; !ok {
					t.Errorf("unexpected author %q in linked set %v", n, gotNames)
				}
			}
		})
	}
}

// TestCollectLibraryThingAuthorNames_Unit exercises the column parser in
// isolation so we can cover edge cases without spinning up a DB per row.
func TestCollectLibraryThingAuthorNames_Unit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		fields map[string]string
		want   []string
	}{
		{
			name:   "empty input returns nil",
			fields: map[string]string{},
			want:   nil,
		},
		{
			name: "dedupes First Last vs Last, First vs Author",
			fields: map[string]string{
				"Author (First, Last)": "Jane Doe",
				"Author":               "Jane Doe",
				"Primary author":       "Doe, Jane",
			},
			want: []string{"Jane Doe"},
		},
		{
			name: "structured column preferred over plain",
			fields: map[string]string{
				"Author (First, Last)": "Jane Doe",
				"Author":               "J. Doe",
			},
			want: []string{"Jane Doe", "J. Doe"},
		},
		{
			name: "Authors plural split on semicolon with trim",
			fields: map[string]string{
				"Authors": " Jane Doe ; John Smith ;Alice Roe",
			},
			want: []string{"Jane Doe", "John Smith", "Alice Roe"},
		},
		{
			name: "Authors plural Last-First single entry is not split on comma",
			fields: map[string]string{
				"Authors": "Smith, John",
			},
			want: []string{"John Smith"},
		},
		{
			name: "Authors plural single First-Last name",
			fields: map[string]string{
				"Authors": "Jane Doe",
			},
			want: []string{"Jane Doe"},
		},
		{
			name: "Authors plural semicolon separated First-Last pair",
			fields: map[string]string{
				"Authors": "Jane Doe;John Smith",
			},
			want: []string{"Jane Doe", "John Smith"},
		},
		{
			name: "Authors plural semicolon separated Last-First pair each normalized",
			fields: map[string]string{
				"Authors": "Smith, John; Doe, Jane",
			},
			want: []string{"John Smith", "Jane Doe"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			getField := func(k string) string {
				return strings.TrimSpace(tc.fields[k])
			}
			got := collectLibraryThingAuthorNames(getField)
			if len(got) != len(tc.want) {
				t.Fatalf("len(got) = %d (%v), want %d (%v)", len(got), got, len(tc.want), tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("got[%d] = %q, want %q (full got=%v)", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

// --- B4 dedupe regression tests -----------------------------------------

// countBooks is a small helper around BookRepository.List used by the
// dedupe tests so each assertion reads naturally.
func countBooks(t *testing.T, database *db.DB) int {
	t.Helper()
	_, total, err := db.NewBookRepository(database).List(context.Background(), 100, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("List books: %v", err)
	}
	return total
}

// TestImportLibraryThing_DedupesByISBN locks in B4: re-importing a TSV
// whose rows carry an ISBN MUST NOT duplicate books.
func TestImportLibraryThing_DedupesByISBN(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)
	ctx := context.Background()

	tsv := "Book Id\tTitle\tAuthor\tISBNs\n" +
		"1\tThe Great Gatsby\tF. Scott Fitzgerald\t[9780743273565]\n"

	res1, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv))
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if res1.History.RecordCount != 1 || res1.Skipped != 0 {
		t.Fatalf("first import counts: recordCount=%d skipped=%d, want 1/0", res1.History.RecordCount, res1.Skipped)
	}
	if n := countBooks(t, database); n != 1 {
		t.Fatalf("after first import, books = %d, want 1", n)
	}

	res2, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv))
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if res2.History.RecordCount != 0 || res2.Skipped != 1 {
		t.Errorf("second import counts: recordCount=%d skipped=%d, want 0/1", res2.History.RecordCount, res2.Skipped)
	}
	if n := countBooks(t, database); n != 1 {
		t.Errorf("after second import, books = %d, want 1 (duplicate created!)", n)
	}
}

// TestImportLibraryThing_DedupesByTitleAndAuthor covers the fallback
// path for B4 when the row has no ISBN: normalized title + primary
// author name must match.
func TestImportLibraryThing_DedupesByTitleAndAuthor(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)
	ctx := context.Background()

	tsv := "Book Id\tTitle\tAuthor\n" +
		"1\tSome Title\tJane Doe\n"

	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if n := countBooks(t, database); n != 1 {
		t.Fatalf("after first import, books = %d, want 1", n)
	}

	// Re-import: different whitespace / case must still collapse.
	reTsv := "Book Id\tTitle\tAuthor\n" +
		"1\tsome  title\tJANE DOE\n"
	res, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(reTsv))
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if res.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", res.Skipped)
	}
	if n := countBooks(t, database); n != 1 {
		t.Errorf("after re-import, books = %d, want 1", n)
	}
}

// TestImportLibraryThing_DedupesNewBookAdded re-imports with one new
// row and asserts the count goes up by exactly 1.
func TestImportLibraryThing_DedupesNewBookAdded(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)
	ctx := context.Background()

	tsv1 := "Book Id\tTitle\tAuthor\tISBNs\n" +
		"1\tA\tAuthor One\t[9780000000001]\n" +
		"2\tB\tAuthor Two\t[9780000000002]\n"
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt1.tsv", strings.NewReader(tsv1)); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if n := countBooks(t, database); n != 2 {
		t.Fatalf("after first import, books = %d, want 2", n)
	}

	// Re-import with one novel row added at the end.
	tsv2 := "Book Id\tTitle\tAuthor\tISBNs\n" +
		"1\tA\tAuthor One\t[9780000000001]\n" +
		"2\tB\tAuthor Two\t[9780000000002]\n" +
		"3\tC\tAuthor Three\t[9780000000003]\n"
	res, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt2.tsv", strings.NewReader(tsv2))
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if res.History.RecordCount != 1 || res.Skipped != 2 {
		t.Errorf("second import counts: recordCount=%d skipped=%d, want 1/2", res.History.RecordCount, res.Skipped)
	}
	if n := countBooks(t, database); n != 3 {
		t.Errorf("after second import, books = %d, want 3", n)
	}
}

// TestImportLibraryThing_DedupesISBNFormattingVariants verifies
// normalization collapses "978-0-306-40615-7" and "9780306406157" to
// the same book (B4's fourth case).
func TestImportLibraryThing_DedupesISBNFormattingVariants(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)
	ctx := context.Background()

	tsv := "Book Id\tTitle\tAuthor\tISBNs\n" +
		"1\tIntro to Abstract Algebra\tSomeone\t[978-0-306-40615-7]\n" +
		"2\tIntro to Abstract Algebra (dup)\tSomeone Else\t[9780306406157]\n"

	res, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.History.RecordCount != 1 || res.Skipped != 1 {
		t.Errorf("counts: recordCount=%d skipped=%d, want 1/1", res.History.RecordCount, res.Skipped)
	}
	if n := countBooks(t, database); n != 1 {
		t.Errorf("books = %d, want 1 (ISBN formatting variants must collapse)", n)
	}
}

// TestLibraryThingTagParser_RejectsNumericWorkIds is the focused unit test
// for the tag-leak fix in Wave-3 Slice-C. LibraryThing's "BCID" / "Work ID"
// columns are 6+ digit integers that previously leaked into the tag list
// on some export profiles (symptom: a `1586826` tag appearing on an
// imported book). The collector must:
//
//   - consume ONLY the Tags / Private Tags columns;
//   - drop any 6+-digit numeric-only token even if one somehow appears in
//     Tags (belt-and-braces for future export schema drift);
//   - keep short numeric tokens like "1984" (a legitimate year tag);
//   - drop empty / whitespace-only entries.
func TestLibraryThingTagParser_RejectsNumericWorkIds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		fields map[string]string
		want   []string
	}{
		{
			name: "BCID / Work ID columns never feed tags",
			fields: map[string]string{
				"Tags":    "fiction, classic",
				"BCID":    "1586826",
				"Work ID": "1586826",
			},
			want: []string{"fiction", "classic"},
		},
		{
			name: "numeric 6+ digit tag dropped even from Tags column",
			fields: map[string]string{
				"Tags": "fiction, 1586826, classic",
			},
			want: []string{"fiction", "classic"},
		},
		{
			name: "short numeric tag like year is preserved",
			fields: map[string]string{
				"Tags": "1984, classic",
			},
			want: []string{"1984", "classic"},
		},
		{
			name: "empty / whitespace-only tags dropped",
			fields: map[string]string{
				"Tags": "fiction, , , classic,  ",
			},
			want: []string{"fiction", "classic"},
		},
		{
			name: "private tags merged and deduped",
			fields: map[string]string{
				"Tags":         "fiction, classic",
				"Private Tags": "classic, personal-favorite",
			},
			want: []string{"fiction", "classic", "personal-favorite"},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			getField := func(name string) string { return tc.fields[name] }
			got := collectLibraryThingTagNames(getField)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i, w := range tc.want {
				if got[i] != w {
					t.Errorf("index %d: got %q, want %q (full got=%v)", i, got[i], w, got)
				}
			}
		})
	}
}

// TestLibraryThingTSVFieldCoverage is the golden-file-style test for Wave-3
// Slice-C. It imports a representative TSV fixture (one row, every field
// populated) and asserts every persisted field on the resulting book and
// its relationships. The fixture intentionally contains:
//
//   - a 6+-digit BCID / Work ID (to exercise the numeric-tag-rejection
//     guard — the imported tag list must NOT contain `1586826`);
//   - a "Dimensions" cell with "6.9 x 4.1 x 0.5 inches" (to exercise the
//     wrong-field-routing fix — the imported Description must NOT equal
//     the dimensions string);
//   - "Summary" / "Review" as separate cells so the short-blurb vs
//     long-description routing can be asserted independently.
//
// Each assertion is a sub-test so failures point directly at the broken
// field rather than dumping a single giant struct diff.
func TestLibraryThingTSVFieldCoverage(t *testing.T) {
	t.Parallel()

	svc, database := newTestImportService(t)
	ctx := context.Background()

	fixturePath := filepath.Join("testdata", "librarything_sample.tsv")
	fixture, err := readFixture(fixturePath)
	if err != nil {
		t.Fatalf("reading fixture %s: %v", fixturePath, err)
	}

	rec, err := svc.ImportLibraryThingTSV(ctx, filepath.Base(fixturePath), bytes.NewReader(fixture))
	if err != nil {
		t.Fatalf("ImportLibraryThingTSV: %v", err)
	}
	if rec.RecordCount != 1 {
		t.Fatalf("RecordCount = %d, want 1", rec.RecordCount)
	}

	bookRepo := db.NewBookRepository(database)
	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("bookRepo.List: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("got %d books, want 1", len(books))
	}
	book := books[0]

	t.Run("Title", func(t *testing.T) {
		if book.Title != "The Magician's Nephew" {
			t.Errorf("Title = %q, want %q", book.Title, "The Magician's Nephew")
		}
	})
	t.Run("Summary routed from LT Summary column", func(t *testing.T) {
		if book.Summary != "A short editorial blurb for the book." {
			t.Errorf("Summary = %q, want short blurb", book.Summary)
		}
	})
	t.Run("Description routed from LT Review column", func(t *testing.T) {
		if !strings.Contains(book.Description, "long-form user review") {
			t.Errorf("Description = %q, want long-form review text", book.Description)
		}
	})
	t.Run("Description does NOT equal Dimensions (wrong-field-bug regression)", func(t *testing.T) {
		if book.Description == "6.9 x 4.1 x 0.5 inches" {
			t.Errorf("Description equals Dimensions column; wrong-field-bug regressed")
		}
		if strings.Contains(book.Description, "6.9 x 4.1 x 0.5 inches") {
			t.Errorf("Description contains Dimensions content; wrong-field-bug regressed: %q", book.Description)
		}
	})
	t.Run("Language", func(t *testing.T) {
		if book.Language != "eng" {
			t.Errorf("Language = %q, want %q", book.Language, "eng")
		}
	})
	t.Run("PublicationDate parsed", func(t *testing.T) {
		if book.PublicationDate != "1955-05-02" {
			t.Errorf("PublicationDate = %q, want %q", book.PublicationDate, "1955-05-02")
		}
	})
	t.Run("CoverImageURL", func(t *testing.T) {
		if book.CoverImageURL != "https://example.com/covers/nephew.jpg" {
			t.Errorf("CoverImageURL = %q, want https://example.com/covers/nephew.jpg", book.CoverImageURL)
		}
	})
	t.Run("PageCount", func(t *testing.T) {
		if book.PageCount != 221 {
			t.Errorf("PageCount = %d, want 221", book.PageCount)
		}
	})
	t.Run("Rating", func(t *testing.T) {
		if book.Rating == nil || *book.Rating != 4.5 {
			var got any = book.Rating
			if book.Rating != nil {
				got = *book.Rating
			}
			t.Errorf("Rating = %v, want 4.5", got)
		}
	})
	t.Run("Publisher FK populated", func(t *testing.T) {
		if book.PublisherID == nil {
			t.Fatal("PublisherID is nil, want populated")
		}
		pub, err := bookRepo.GetPublisherByID(ctx, *book.PublisherID)
		if err != nil {
			t.Fatalf("GetPublisherByID: %v", err)
		}
		if pub.Name != "HarperCollins" {
			t.Errorf("publisher name = %q, want HarperCollins", pub.Name)
		}
	})
	t.Run("Series FK populated with position", func(t *testing.T) {
		if book.SeriesID == nil {
			t.Fatal("SeriesID is nil, want populated")
		}
		s, err := bookRepo.GetSeriesByID(ctx, *book.SeriesID)
		if err != nil {
			t.Fatalf("GetSeriesByID: %v", err)
		}
		if s.Name != "Chronicles of Narnia" {
			t.Errorf("series name = %q, want %q", s.Name, "Chronicles of Narnia")
		}
		if book.SeriesPosition == nil || *book.SeriesPosition != 6.0 {
			var got any = book.SeriesPosition
			if book.SeriesPosition != nil {
				got = *book.SeriesPosition
			}
			t.Errorf("SeriesPosition = %v, want 6.0", got)
		}
	})
	t.Run("Authors linked with role=author", func(t *testing.T) {
		bas, err := bookRepo.GetBookAuthors(ctx, book.ID)
		if err != nil {
			t.Fatalf("GetBookAuthors: %v", err)
		}
		if len(bas) != 1 {
			t.Fatalf("got %d author links, want 1", len(bas))
		}
		if bas[0].Role != "author" {
			t.Errorf("role = %q, want %q", bas[0].Role, "author")
		}
		authorRepo := db.NewAuthorRepository(database)
		a, err := authorRepo.GetByID(ctx, bas[0].AuthorID)
		if err != nil {
			t.Fatalf("authorRepo.GetByID: %v", err)
		}
		if a.Name != "C. S. Lewis" {
			t.Errorf("author name = %q, want %q", a.Name, "C. S. Lewis")
		}
	})
	t.Run("ISBN persisted", func(t *testing.T) {
		metadataRepo := db.NewMetadataRepository(database)
		idents, err := metadataRepo.GetIdentifiersByBookID(ctx, book.ID)
		if err != nil {
			t.Fatalf("GetIdentifiersByBookID: %v", err)
		}
		found := false
		for _, i := range idents {
			if i.Type == "isbn13" && i.Value == "9780064405058" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("ISBN 9780064405058 missing; got %+v", idents)
		}
	})
	t.Run("Tags do NOT contain 1586826 (tag-leak-bug regression)", func(t *testing.T) {
		tagIDs, err := bookRepo.GetBookTags(ctx, book.ID)
		if err != nil {
			t.Fatalf("GetBookTags: %v", err)
		}
		tagRepo := db.NewTagRepository(database)
		var gotNames []string
		for _, id := range tagIDs {
			tg, err := tagRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatalf("tagRepo.GetByID(%d): %v", id, err)
			}
			gotNames = append(gotNames, tg.Name)
			if tg.Name == "1586826" {
				t.Errorf("tag %q leaked from BCID/Work ID column", tg.Name)
			}
		}
		// Also sanity-check the legitimate tags landed (fantasy, classic, personal-favorite)
		wantTags := map[string]bool{"fantasy": false, "classic": false, "personal-favorite": false}
		for _, n := range gotNames {
			if _, ok := wantTags[n]; ok {
				wantTags[n] = true
			}
		}
		for n, saw := range wantTags {
			if !saw {
				t.Errorf("expected tag %q missing; got %v", n, gotNames)
			}
		}
	})
}

// readFixture reads a file under internal/services/testdata with the
// supplied relative path. Small wrapper around os.ReadFile so the fixture
// path lives next to the assertions, not inline.
func readFixture(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// TestParseLibraryThingRating locks in the Wave-3 hardening of the rating
// parser: strconv.ParseFloat happily accepts "NaN" / "+Inf" / "-Inf" /
// "+3" / "3e0" / "3." / ".5", none of which should be persisted as a
// rating. The guard tightens the accepted format to bare decimals and
// explicitly filters non-finite values.
func TestParseLibraryThingRating(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want *float64
	}{
		{"empty", "", nil},
		{"whitespace only", "   ", nil},
		{"NaN literal is rejected", "NaN", nil},
		{"+Inf literal is rejected", "+Inf", nil},
		{"-Inf literal is rejected", "-Inf", nil},
		{"leading plus sign is rejected", "+3", nil},
		{"scientific notation is rejected", "3e0", nil},
		{"trailing dot is rejected", "3.", nil},
		{"leading dot is rejected", ".5", nil},
		{"non-numeric is rejected", "abc", nil},
		{"negative is out of range", "-1", nil},
		{"above five is out of range", "6", nil},
		{"zero is accepted", "0", float64Ptr(0)},
		{"decimal rating is accepted", "4.5", float64Ptr(4.5)},
		{"integer rating is accepted", "4", float64Ptr(4)},
		{"upper bound accepted", "5", float64Ptr(5)},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := parseLibraryThingRating(tc.in)
			switch {
			case tc.want == nil && got == nil:
				// pass
			case tc.want == nil && got != nil:
				t.Fatalf("parseLibraryThingRating(%q) = %v, want nil", tc.in, *got)
			case tc.want != nil && got == nil:
				t.Fatalf("parseLibraryThingRating(%q) = nil, want %v", tc.in, *tc.want)
			case *tc.want != *got:
				t.Fatalf("parseLibraryThingRating(%q) = %v, want %v", tc.in, *got, *tc.want)
			}
		})
	}
}

// TestParseLibraryThingSeries exercises every Series-cell shape the Wave-3
// importer now supports: paren-wrapped with #, paren-wrapped bare,
// comma-separated, bare-hash, "Book N" / "Volume N" / "Vol. N" labels
// (case-insensitive), and the no-position bare-name fallback.
func TestParseLibraryThingSeries(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		in      string
		wantNm  string
		wantPos *float64
	}{
		{"paren with hash", "Foundation (#2)", "Foundation", float64Ptr(2)},
		{"paren bare number", "Foundation (2)", "Foundation", float64Ptr(2)},
		{"bare hash", "Foundation #2", "Foundation", float64Ptr(2)},
		{"comma separator", "Foundation, 2", "Foundation", float64Ptr(2)},
		{"Book label", "Foundation Book 2", "Foundation", float64Ptr(2)},
		{"Volume label", "Foundation Volume 2", "Foundation", float64Ptr(2)},
		{"Vol. label", "Foundation Vol. 2", "Foundation", float64Ptr(2)},
		{"Vol label no period", "Foundation Vol 2", "Foundation", float64Ptr(2)},
		{"no position", "Foundation", "Foundation", nil},
		{"chronicles paren-hash", "Chronicles of Narnia (#6)", "Chronicles of Narnia", float64Ptr(6)},
		{"decimal position", "Foundation #1.5", "Foundation", float64Ptr(1.5)},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotNm, gotPos := parseLibraryThingSeries(tc.in)
			if gotNm != tc.wantNm {
				t.Errorf("name = %q, want %q", gotNm, tc.wantNm)
			}
			switch {
			case tc.wantPos == nil && gotPos == nil:
				// pass
			case tc.wantPos == nil && gotPos != nil:
				t.Errorf("position = %v, want nil", *gotPos)
			case tc.wantPos != nil && gotPos == nil:
				t.Errorf("position = nil, want %v", *tc.wantPos)
			case *tc.wantPos != *gotPos:
				t.Errorf("position = %v, want %v", *gotPos, *tc.wantPos)
			}
		})
	}
}

// TestParseLibraryThingISBNs covers the n2 dedupe fix: the same ISBN
// expressed with and without dashes must collapse to one value.
func TestParseLibraryThingISBNs(t *testing.T) {
	t.Parallel()

	t.Run("dedupes equivalent ISBNs across dash/no-dash", func(t *testing.T) {
		t.Parallel()
		got := parseLibraryThingISBNs("[9780134190440, 978-0-13-419044-0]")
		if len(got) != 1 {
			t.Fatalf("got %d ISBNs, want 1 (after dedupe): %v", len(got), got)
		}
		if got[0] != "9780134190440" {
			t.Errorf("got %q, want %q", got[0], "9780134190440")
		}
	})

	t.Run("preserves distinct ISBNs", func(t *testing.T) {
		t.Parallel()
		got := parseLibraryThingISBNs("[9780306406157, 0451524934]")
		if len(got) != 2 {
			t.Fatalf("got %d ISBNs, want 2: %v", len(got), got)
		}
	})

	t.Run("drops invalid lengths", func(t *testing.T) {
		t.Parallel()
		got := parseLibraryThingISBNs("123, 9780306406157")
		if len(got) != 1 || got[0] != "9780306406157" {
			t.Errorf("got %v, want [9780306406157]", got)
		}
	})

	t.Run("empty field", func(t *testing.T) {
		t.Parallel()
		if got := parseLibraryThingISBNs(""); got != nil {
			t.Errorf("got %v, want nil", got)
		}
	})
}

// float64Ptr returns &v; test-scoped helper so the cases tables stay
// readable.
func float64Ptr(v float64) *float64 { return &v }

// TestLibraryThingTSVFieldCoverage_IgnoresPublisherNameInPublicationColumn
// is the M2 regression test: a LibraryThing row whose "Publication" cell
// holds a publisher name (the common real-world case) and whose
// "Publication date" / "Date" columns are empty MUST land with
// PublicationDate empty — not with "HarperCollins" persisted as a date.
func TestLibraryThingTSVFieldCoverage_IgnoresPublisherNameInPublicationColumn(t *testing.T) {
	t.Parallel()

	svc, database := newTestImportService(t)
	ctx := context.Background()

	// Build a fixture in-memory so the main golden fixture (which does have
	// a parseable "Publication date") stays untouched. Only the columns
	// required by the importer are populated; the rest are blank.
	tsv := strings.Join([]string{
		// Header row.
		strings.Join([]string{
			"Title", "Author", "ISBNs", "Publication", "Publication date", "Date",
		}, "\t"),
		// Data row: Publication holds publisher name; date columns empty.
		strings.Join([]string{
			"Book Without A Date",
			"Some Author",
			"[9780306406157]",
			"HarperCollins",
			"",
			"",
		}, "\t"),
	}, "\n") + "\n"

	rec, err := svc.ImportLibraryThingTSV(ctx, "no-date.tsv", bytes.NewReader([]byte(tsv)))
	if err != nil {
		t.Fatalf("ImportLibraryThingTSV: %v", err)
	}
	if rec.RecordCount != 1 {
		t.Fatalf("RecordCount = %d, want 1", rec.RecordCount)
	}

	bookRepo := db.NewBookRepository(database)
	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("bookRepo.List: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("got %d books, want 1", len(books))
	}
	book := books[0]
	if book.PublicationDate != "" {
		t.Errorf("PublicationDate = %q, want empty (publisher-name-as-date must not poison the column)", book.PublicationDate)
	}
}

// TestImportLibraryThingRSSItems exercises the RSS-based ingest path the
// LibraryThing SourceConnector invokes on Sync. It seeds three items
// (one with ISBN, one with title+author only, one duplicate of the first
// by ISBN after re-run) and asserts the shared dedupe / persist
// semantics match the TSV surface.
func TestImportLibraryThingRSSItems(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)
	ctx := context.Background()

	items := []ltapi.RSSItem{
		{Title: "Foundation", Author: "Asimov, Isaac", ISBN: "9780553293357", Description: "Foundation trilogy opener.", PubDate: "2022-01-01"},
		{Title: "Dune", Author: "Frank Herbert"},
		{Title: ""}, // malformed — should be recorded as an error
	}
	res, err := svc.ImportLibraryThingRSSItems(ctx, items)
	if err != nil {
		t.Fatalf("ImportLibraryThingRSSItems: %v", err)
	}
	if res.History == nil {
		t.Fatal("History is nil")
	}
	if res.History.RecordCount != 2 {
		t.Errorf("RecordCount = %d, want 2 (2 valid rows)", res.History.RecordCount)
	}
	if n := countBooks(t, database); n != 2 {
		t.Errorf("books in DB = %d, want 2", n)
	}
	if res.History.Errors == "" {
		t.Error("expected errors JSON for the malformed empty-title item")
	}

	bookRepo := db.NewBookRepository(database)
	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("bookRepo.List: %v", err)
	}
	sawFoundation := false
	for _, b := range books {
		if b.Source != "librarything" {
			t.Errorf("book %q source = %q, want librarything", b.Title, b.Source)
		}
		if b.Title == "Foundation" {
			sawFoundation = true
			if b.PublicationDate == "" {
				t.Error("Foundation PublicationDate empty; expected parsed 2022-01-01")
			}
			if b.Description == "" {
				t.Error("Foundation description should carry RSS description")
			}
		}
	}
	if !sawFoundation {
		t.Error("Foundation not persisted")
	}

	// Second invocation must skip the ISBN-matched and title+author-matched
	// rows rather than duplicate them.
	res2, err := svc.ImportLibraryThingRSSItems(ctx, items)
	if err != nil {
		t.Fatalf("second ImportLibraryThingRSSItems: %v", err)
	}
	if res2.Skipped != 2 {
		t.Errorf("second Skipped = %d, want 2", res2.Skipped)
	}
	if res2.History.RecordCount != 0 {
		t.Errorf("second RecordCount = %d, want 0", res2.History.RecordCount)
	}
	if n := countBooks(t, database); n != 2 {
		t.Errorf("books in DB after re-run = %d, want 2 (dedupe failed)", n)
	}
}

// TestImportLibraryThingRSSItems_CancelMidBatch locks in the observable
// invariant that ImportLibraryThingRSSItems does NOT commit every item
// when the context is cancelled mid-batch. It does so deterministically
// by wrapping the context in cancelOnNthErr, which self-cancels on the
// (afterN+1)th Err() call — avoiding the wall-clock flakiness of a
// sleep-then-cancel goroutine (Windows-CI timer resolution is ~15 ms and
// goroutine scheduling sometimes let cancel() land after the 50-item
// batch had already completed).
//
// What this test proves, honestly:
//
//   - committed > 0: the import loop DID run at least one item before
//     cancellation landed — so the history-insert path and the loop's
//     first iteration both executed as expected.
//   - committed < len(items): cancellation stopped further progress
//     before every item was committed.
//
// What this test does NOT prove: that the per-iteration `ctx.Err()` guard
// at the top of the loop is the mechanism breaking the loop early. Once
// the context is cancelled, the modernc SQLite driver also returns
// context.Canceled from subsequent DB operations, so the loop would
// terminate via per-item error accumulation even if the guard were
// deleted. Distinguishing "guard fired" from "driver refused the write"
// would require production-code hooks (an attempted-vs-committed counter
// on the service) which we intentionally do not add. This test therefore
// locks in the observable contract — "a cancelled context does not
// commit every item" — without over-claiming about the code path.
func TestImportLibraryThingRSSItems_CancelMidBatch(t *testing.T) {
	t.Parallel()
	svc, database := newTestImportService(t)

	// Use a batch large enough that by the time cancellation lands, the
	// loop still has items remaining. We then observe that NOT every item
	// was processed AND that at least one item was.
	items := make([]ltapi.RSSItem, 50)
	for i := range items {
		items[i] = ltapi.RSSItem{Title: fmt.Sprintf("Book-%02d", i), Author: "A"}
	}

	// afterN budget: the history-row Create and each per-item Create drive
	// multiple ctx.Err() calls through the modernc SQLite driver
	// (begin/exec/commit all check ctx). Empirically (measured locally),
	// afterN=40 lands cancellation after ~19-20 items committed out of 50
	// — comfortably away from both boundaries (committed > 0 and
	// committed < 50) with only ±1 variance across runs, so neither
	// assertion flakes.
	const afterN int64 = 40
	ctx, cancel := newCancelOnNthErr(context.Background(), afterN)
	defer cancel()

	res, err := svc.ImportLibraryThingRSSItems(ctx, items)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ImportLibraryThingRSSItems: unexpected error %v", err)
	}
	if res == nil && err == nil {
		t.Fatal("ImportLibraryThingRSSItems returned (nil, nil); a non-nil result is expected when err is nil")
	}

	committed := countBooks(t, database)
	if committed == 0 {
		t.Fatalf("committed=0/%d, ErrCalls=%d: cancellation landed before any item was persisted; raise afterN",
			len(items), ctx.ErrCalls())
	}
	if committed >= len(items) {
		t.Fatalf("committed=%d/%d, ErrCalls=%d: cancellation did not stop the loop before every item was persisted",
			committed, len(items), ctx.ErrCalls())
	}
}

// TestImportLibraryThingRSSItems_EmptyInput verifies the no-op path still
// records an ImportHistory row with count=0 so operators can see the
// sync fired and returned nothing new.
func TestImportLibraryThingRSSItems_EmptyInput(t *testing.T) {
	t.Parallel()
	svc, _ := newTestImportService(t)
	res, err := svc.ImportLibraryThingRSSItems(context.Background(), nil)
	if err != nil {
		t.Fatalf("ImportLibraryThingRSSItems: %v", err)
	}
	if res == nil || res.History == nil {
		t.Fatal("expected non-nil history")
	}
	if res.History.RecordCount != 0 {
		t.Errorf("RecordCount = %d, want 0", res.History.RecordCount)
	}
	if res.History.Source != "librarything" {
		t.Errorf("Source = %q, want librarything", res.History.Source)
	}
}
