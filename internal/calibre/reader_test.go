package calibre

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	dbpkg "github.com/wallstop/lit-ledger/internal/db"
)

const calibreSchema = `
CREATE TABLE books (
	id INTEGER PRIMARY KEY,
	title TEXT NOT NULL,
	sort TEXT,
	timestamp TEXT,
	pubdate TEXT,
	series_index REAL,
	author_sort TEXT,
	isbn TEXT,
	lccn TEXT,
	path TEXT,
	has_cover INTEGER,
	last_modified TEXT
);
CREATE TABLE authors (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	sort TEXT,
	link TEXT
);
CREATE TABLE books_authors_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	author INTEGER
);
CREATE TABLE tags (
	id INTEGER PRIMARY KEY,
	name TEXT
);
CREATE TABLE books_tags_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	tag INTEGER
);
CREATE TABLE series (
	id INTEGER PRIMARY KEY,
	name TEXT,
	sort TEXT
);
CREATE TABLE books_series_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	series INTEGER
);
CREATE TABLE publishers (
	id INTEGER PRIMARY KEY,
	name TEXT,
	sort TEXT
);
CREATE TABLE books_publishers_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	publisher INTEGER
);
CREATE TABLE identifiers (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	type TEXT,
	val TEXT
);
CREATE TABLE data (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	format TEXT,
	uncompressed_size INTEGER,
	name TEXT
);
CREATE TABLE comments (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	text TEXT
);
`

// createTestCalibreDB creates a minimal Calibre metadata.db at the given
// directory, populates it with seed data, and returns the file path.
func createTestCalibreDB(t *testing.T, dir string) string {
	t.Helper()

	dbPath := filepath.Join(dir, "metadata.db")
	db, err := sql.Open(dbpkg.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	seedSQL := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, isbn, lccn, path, has_cover, last_modified)
		VALUES
			(1, 'The Go Programming Language', 'Go Programming Language, The', '2015-10-26T00:00:00+00:00', '2015-10-26T00:00:00+00:00', 0.0, 'Donovan, Alan A.A.', '9780134190440', '', 'Alan A.A. Donovan/The Go Programming Language (1)', 1, '2024-01-15T10:30:00+00:00'),
			(2, 'Effective Java', 'Effective Java', '2018-01-06T00:00:00+00:00', '2018-01-06', 0.0, 'Bloch, Joshua', '', '', 'Joshua Bloch/Effective Java (2)', 0, '2024-01-10T08:00:00+00:00');

		INSERT INTO authors (id, name, sort, link)
		VALUES
			(1, 'Alan A.A. Donovan', 'Donovan, Alan A.A.', ''),
			(2, 'Brian W. Kernighan', 'Kernighan, Brian W.', 'https://www.cs.princeton.edu/~bwk/'),
			(3, 'Joshua Bloch', 'Bloch, Joshua', '');

		INSERT INTO books_authors_link (id, book, author)
		VALUES
			(1, 1, 1),
			(2, 1, 2),
			(3, 2, 3);

		INSERT INTO tags (id, name) VALUES (1, 'Programming'), (2, 'Go'), (3, 'Java');
		INSERT INTO books_tags_link (id, book, tag) VALUES (1, 1, 1), (2, 1, 2), (3, 2, 1), (4, 2, 3);

		INSERT INTO series (id, name, sort) VALUES (1, 'Addison-Wesley Professional Computing Series', 'Addison-Wesley Professional Computing Series');
		INSERT INTO books_series_link (id, book, series) VALUES (1, 1, 1);

		INSERT INTO publishers (id, name, sort) VALUES (1, 'Addison-Wesley', 'Addison-Wesley');
		INSERT INTO books_publishers_link (id, book, publisher) VALUES (1, 1, 1);

		INSERT INTO identifiers (id, book, type, val)
		VALUES
			(1, 1, 'isbn', '9780134190440'),
			(2, 1, 'google', 'SJHvCgAAQBAJ'),
			(3, 2, 'amazon', 'B078H61SCH');

		INSERT INTO data (id, book, format, uncompressed_size, name)
		VALUES
			(1, 1, 'EPUB', 2048000, 'The Go Programming Language - Alan A.A. Donovan'),
			(2, 1, 'PDF', 5120000, 'The Go Programming Language - Alan A.A. Donovan'),
			(3, 2, 'EPUB', 1024000, 'Effective Java - Joshua Bloch');

		INSERT INTO comments (id, book, text)
		VALUES
			(1, 1, 'A comprehensive guide to the Go programming language.'),
			(2, 2, 'Best practices for the Java platform.');
	`
	if _, err := db.Exec(seedSQL); err != nil {
		t.Fatalf("seeding calibre data: %v", err)
	}

	return dbPath
}

func TestNewReader(t *testing.T) {
	t.Parallel()

	t.Run("valid path", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		dbPath := createTestCalibreDB(t, dir)

		reader, err := NewReader(dbPath)
		if err != nil {
			t.Fatalf("NewReader() returned unexpected error: %v", err)
		}
		t.Cleanup(func() { reader.Close() })

		if reader.db == nil {
			t.Error("NewReader() returned reader with nil db")
		}
	})

	t.Run("invalid path", func(t *testing.T) {
		t.Parallel()

		_, err := NewReader("/nonexistent/path/metadata.db")
		if err == nil {
			t.Fatal("NewReader() with invalid path should return error")
		}
	})
}

func TestReader_ListBooks(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()
	books, err := reader.ListBooks(ctx)
	if err != nil {
		t.Fatalf("ListBooks() returned unexpected error: %v", err)
	}

	if len(books) != 2 {
		t.Fatalf("ListBooks() returned %d books, want 2", len(books))
	}

	if books[0].Title != "The Go Programming Language" {
		t.Errorf("books[0].Title = %q, want %q", books[0].Title, "The Go Programming Language")
	}
	if books[0].Description != "A comprehensive guide to the Go programming language." {
		t.Errorf("books[0].Description = %q, want non-empty description", books[0].Description)
	}
	if books[1].Title != "Effective Java" {
		t.Errorf("books[1].Title = %q, want %q", books[1].Title, "Effective Java")
	}
	if books[1].Description != "Best practices for the Java platform." {
		t.Errorf("books[1].Description = %q, want non-empty description", books[1].Description)
	}
}

func TestReader_GetBook(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		t.Parallel()

		book, err := reader.GetBook(ctx, 1)
		if err != nil {
			t.Fatalf("GetBook(1) returned unexpected error: %v", err)
		}
		if book == nil {
			t.Fatal("GetBook(1) returned nil, want non-nil")
		}
		if book.ID != 1 {
			t.Errorf("book.ID = %d, want 1", book.ID)
		}
		if book.Title != "The Go Programming Language" {
			t.Errorf("book.Title = %q, want %q", book.Title, "The Go Programming Language")
		}
		if book.Sort != "Go Programming Language, The" {
			t.Errorf("book.Sort = %q, want %q", book.Sort, "Go Programming Language, The")
		}
		if book.ISBN != "9780134190440" {
			t.Errorf("book.ISBN = %q, want %q", book.ISBN, "9780134190440")
		}
		if !book.HasCover {
			t.Error("book.HasCover = false, want true")
		}
		if book.PubDate.IsZero() {
			t.Error("book.PubDate is zero, want non-zero")
		}
		if book.LastModified.IsZero() {
			t.Error("book.LastModified is zero, want non-zero")
		}
		if book.Description != "A comprehensive guide to the Go programming language." {
			t.Errorf("book.Description = %q, want %q", book.Description, "A comprehensive guide to the Go programming language.")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		_, err := reader.GetBook(ctx, 99999)
		if err == nil {
			t.Fatal("GetBook(99999) should return error")
		}
	})
}

func TestReader_GetBookAuthors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("has authors", func(t *testing.T) {
		t.Parallel()

		authors, err := reader.GetBookAuthors(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookAuthors(1) returned unexpected error: %v", err)
		}
		if len(authors) != 2 {
			t.Fatalf("GetBookAuthors(1) returned %d authors, want 2", len(authors))
		}
		if authors[0].Name != "Alan A.A. Donovan" {
			t.Errorf("authors[0].Name = %q, want %q", authors[0].Name, "Alan A.A. Donovan")
		}
		if authors[0].Sort != "Donovan, Alan A.A." {
			t.Errorf("authors[0].Sort = %q, want %q", authors[0].Sort, "Donovan, Alan A.A.")
		}
		if authors[1].Name != "Brian W. Kernighan" {
			t.Errorf("authors[1].Name = %q, want %q", authors[1].Name, "Brian W. Kernighan")
		}
		if authors[1].Link != "https://www.cs.princeton.edu/~bwk/" {
			t.Errorf("authors[1].Link = %q, want non-empty link", authors[1].Link)
		}
	})

	t.Run("no authors", func(t *testing.T) {
		t.Parallel()

		authors, err := reader.GetBookAuthors(ctx, 99999)
		if err != nil {
			t.Fatalf("GetBookAuthors(99999) returned unexpected error: %v", err)
		}
		if len(authors) != 0 {
			t.Errorf("GetBookAuthors(99999) returned %d authors, want 0", len(authors))
		}
	})
}

func TestReader_GetBookTags(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("has tags", func(t *testing.T) {
		t.Parallel()

		tags, err := reader.GetBookTags(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookTags(1) returned unexpected error: %v", err)
		}
		if len(tags) != 2 {
			t.Fatalf("GetBookTags(1) returned %d tags, want 2", len(tags))
		}
		// Tags are ordered by name.
		if tags[0] != "Go" {
			t.Errorf("tags[0] = %q, want %q", tags[0], "Go")
		}
		if tags[1] != "Programming" {
			t.Errorf("tags[1] = %q, want %q", tags[1], "Programming")
		}
	})

	t.Run("no tags", func(t *testing.T) {
		t.Parallel()

		tags, err := reader.GetBookTags(ctx, 99999)
		if err != nil {
			t.Fatalf("GetBookTags(99999) returned unexpected error: %v", err)
		}
		if len(tags) != 0 {
			t.Errorf("GetBookTags(99999) returned %d tags, want 0", len(tags))
		}
	})
}

func TestReader_GetBookSeries(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("in series", func(t *testing.T) {
		t.Parallel()

		series, err := reader.GetBookSeries(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookSeries(1) returned unexpected error: %v", err)
		}
		if series == nil {
			t.Fatal("GetBookSeries(1) returned nil, want non-nil")
		}
		if series.Name != "Addison-Wesley Professional Computing Series" {
			t.Errorf("series.Name = %q, want %q", series.Name, "Addison-Wesley Professional Computing Series")
		}
	})

	t.Run("not in series", func(t *testing.T) {
		t.Parallel()

		series, err := reader.GetBookSeries(ctx, 2)
		if err != nil {
			t.Fatalf("GetBookSeries(2) returned unexpected error: %v", err)
		}
		if series != nil {
			t.Errorf("GetBookSeries(2) returned %v, want nil", series)
		}
	})
}

func TestReader_GetBookFormats(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("has formats", func(t *testing.T) {
		t.Parallel()

		formats, err := reader.GetBookFormats(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookFormats(1) returned unexpected error: %v", err)
		}
		if len(formats) != 2 {
			t.Fatalf("GetBookFormats(1) returned %d formats, want 2", len(formats))
		}
		// Ordered by format name.
		if formats[0].Format != "EPUB" {
			t.Errorf("formats[0].Format = %q, want %q", formats[0].Format, "EPUB")
		}
		if formats[0].UncompressedSize != 2048000 {
			t.Errorf("formats[0].UncompressedSize = %d, want %d", formats[0].UncompressedSize, 2048000)
		}
		if formats[1].Format != "PDF" {
			t.Errorf("formats[1].Format = %q, want %q", formats[1].Format, "PDF")
		}
	})

	t.Run("no formats", func(t *testing.T) {
		t.Parallel()

		formats, err := reader.GetBookFormats(ctx, 99999)
		if err != nil {
			t.Fatalf("GetBookFormats(99999) returned unexpected error: %v", err)
		}
		if len(formats) != 0 {
			t.Errorf("GetBookFormats(99999) returned %d formats, want 0", len(formats))
		}
	})
}

func TestReader_GetBookIdentifiers(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("has identifiers", func(t *testing.T) {
		t.Parallel()

		identifiers, err := reader.GetBookIdentifiers(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookIdentifiers(1) returned unexpected error: %v", err)
		}
		if len(identifiers) != 2 {
			t.Fatalf("GetBookIdentifiers(1) returned %d identifiers, want 2", len(identifiers))
		}
		// Ordered by type: google, isbn.
		if identifiers[0].Type != "google" {
			t.Errorf("identifiers[0].Type = %q, want %q", identifiers[0].Type, "google")
		}
		if identifiers[0].Value != "SJHvCgAAQBAJ" {
			t.Errorf("identifiers[0].Value = %q, want %q", identifiers[0].Value, "SJHvCgAAQBAJ")
		}
		if identifiers[1].Type != "isbn" {
			t.Errorf("identifiers[1].Type = %q, want %q", identifiers[1].Type, "isbn")
		}
	})

	t.Run("no identifiers", func(t *testing.T) {
		t.Parallel()

		identifiers, err := reader.GetBookIdentifiers(ctx, 99999)
		if err != nil {
			t.Fatalf("GetBookIdentifiers(99999) returned unexpected error: %v", err)
		}
		if len(identifiers) != 0 {
			t.Errorf("GetBookIdentifiers(99999) returned %d identifiers, want 0", len(identifiers))
		}
	})
}

func TestReader_GetBookPublisher(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()

	t.Run("has publisher", func(t *testing.T) {
		t.Parallel()

		publisher, err := reader.GetBookPublisher(ctx, 1)
		if err != nil {
			t.Fatalf("GetBookPublisher(1) returned unexpected error: %v", err)
		}
		if publisher != "Addison-Wesley" {
			t.Errorf("GetBookPublisher(1) = %q, want %q", publisher, "Addison-Wesley")
		}
	})

	t.Run("no publisher", func(t *testing.T) {
		t.Parallel()

		publisher, err := reader.GetBookPublisher(ctx, 2)
		if err != nil {
			t.Fatalf("GetBookPublisher(2) returned unexpected error: %v", err)
		}
		if publisher != "" {
			t.Errorf("GetBookPublisher(2) = %q, want empty string", publisher)
		}
	})
}

func TestReader_CountBooks(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()
	count, err := reader.CountBooks(ctx)
	if err != nil {
		t.Fatalf("CountBooks() returned unexpected error: %v", err)
	}
	if count != 2 {
		t.Errorf("CountBooks() = %d, want 2", count)
	}
}

func TestReader_GetLastModified(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := createTestCalibreDB(t, dir)
	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader() returned unexpected error: %v", err)
	}
	t.Cleanup(func() { reader.Close() })

	ctx := context.Background()
	lastModified, err := reader.GetLastModified(ctx)
	if err != nil {
		t.Fatalf("GetLastModified() returned unexpected error: %v", err)
	}
	if lastModified.IsZero() {
		t.Error("GetLastModified() returned zero time, want non-zero")
	}

	// Book 1 has last_modified 2024-01-15T10:30:00, book 2 has 2024-01-10T08:00:00.
	// The most recent should be 2024-01-15.
	if lastModified.Day() != 15 || lastModified.Month() != 1 || lastModified.Year() != 2024 {
		t.Errorf("GetLastModified() = %v, want 2024-01-15", lastModified)
	}
}
