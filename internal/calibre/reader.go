// Package calibre provides read-only access to a Calibre metadata.db SQLite database.
package calibre

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	dbpkg "github.com/wallstop/lit-ledger/internal/db"
)

// ErrBookNotFound is returned when a requested Calibre book does not exist.
var ErrBookNotFound = errors.New("calibre book not found")

// calibreTimeFormats lists the timestamp layouts that Calibre's metadata.db
// may produce, ordered from most specific to least specific.
var calibreTimeFormats = []string{
	time.RFC3339,
	"2006-01-02T15:04:05-07:00",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05-07:00",
	"2006-01-02 15:04:05+00:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// CalibreBook represents a book record from the Calibre metadata.db.
type CalibreBook struct {
	ID           int64
	Title        string
	Sort         string
	AuthorSort   string
	ISBN         string
	LCCN         string
	Path         string
	HasCover     bool
	SeriesIndex  float64
	Timestamp    time.Time
	PubDate      time.Time
	LastModified time.Time
	Description  string
}

// CalibreAuthor represents an author record from the Calibre metadata.db.
type CalibreAuthor struct {
	ID   int64
	Name string
	Sort string
	Link string
}

// CalibreSeries represents a series record from the Calibre metadata.db.
type CalibreSeries struct {
	ID          int64
	Name        string
	Sort        string
	SeriesIndex float64
}

// CalibreFormat represents a file format entry from the Calibre data table.
type CalibreFormat struct {
	ID               int64
	BookID           int64
	Format           string
	Name             string
	UncompressedSize int64
}

// CalibreIdentifier represents an external identifier from the Calibre identifiers table.
type CalibreIdentifier struct {
	ID     int64
	BookID int64
	Type   string
	Value  string
}

// Reader provides read-only access to a Calibre metadata.db database.
type Reader struct {
	db *sql.DB
}

// NewReader opens a read-only SQLite connection to the Calibre metadata.db at dbPath.
func NewReader(dbPath string) (*Reader, error) {
	dsn := dbPath + "?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open(dbpkg.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("opening calibre db: %w", err)
	}

	// Limit pool size — Calibre's metadata.db is read-only from our side so
	// a handful of connections is sufficient and avoids stale-handle buildup.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	if err := db.Ping(); err != nil {
		closeErr := db.Close()
		return nil, fmt.Errorf("pinging calibre db: %w", errors.Join(err, closeErr))
	}

	return &Reader{db: db}, nil
}

// Close closes the underlying database connection.
func (r *Reader) Close() error {
	return r.db.Close()
}

// parseTimeField parses an ISO-format timestamp string from Calibre, returning the zero
// value if the string is empty or NULL.
func parseTimeField(s sql.NullString) time.Time {
	if !s.Valid || s.String == "" {
		return time.Time{}
	}

	for _, f := range calibreTimeFormats {
		t, err := time.Parse(f, s.String)
		if err == nil {
			return t
		}
	}
	return time.Time{}
}

// scanBook scans a CalibreBook from a row matching the standard column set:
// id, title, sort, timestamp, pubdate, series_index, author_sort, isbn, lccn, path, has_cover, last_modified, description.
func scanBook(scanner interface {
	Scan(dest ...any) error
}) (*CalibreBook, error) {
	var b CalibreBook
	var (
		sort         sql.NullString
		authorSort   sql.NullString
		isbn         sql.NullString
		lccn         sql.NullString
		path         sql.NullString
		hasCover     sql.NullInt64
		seriesIndex  sql.NullFloat64
		timestamp    sql.NullString
		pubdate      sql.NullString
		lastModified sql.NullString
		description  sql.NullString
	)

	err := scanner.Scan(
		&b.ID,
		&b.Title,
		&sort,
		&timestamp,
		&pubdate,
		&seriesIndex,
		&authorSort,
		&isbn,
		&lccn,
		&path,
		&hasCover,
		&lastModified,
		&description,
	)
	if err != nil {
		return nil, err
	}

	b.Sort = sort.String
	b.AuthorSort = authorSort.String
	b.ISBN = isbn.String
	b.LCCN = lccn.String
	b.Path = path.String
	b.HasCover = hasCover.Valid && hasCover.Int64 != 0
	b.SeriesIndex = seriesIndex.Float64
	b.Timestamp = parseTimeField(timestamp)
	b.PubDate = parseTimeField(pubdate)
	b.LastModified = parseTimeField(lastModified)
	b.Description = description.String

	return &b, nil
}

const bookColumns = `b.id, b.title, b.sort, b.timestamp, b.pubdate, b.series_index, b.author_sort, b.isbn, b.lccn, b.path, b.has_cover, b.last_modified, c.text`

// ListBooks returns all books in the Calibre library with their descriptions.
func (r *Reader) ListBooks(ctx context.Context) ([]CalibreBook, error) {
	query := `SELECT ` + bookColumns + `
		FROM books b
		LEFT JOIN comments c ON c.book = b.id
		ORDER BY b.id`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing calibre books: %w", err)
	}
	defer rows.Close()

	var books []CalibreBook
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning calibre book row: %w", err)
		}
		books = append(books, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre book rows: %w", err)
	}
	return books, nil
}

// GetBook returns a single book by its Calibre ID.
func (r *Reader) GetBook(ctx context.Context, id int64) (*CalibreBook, error) {
	query := `SELECT ` + bookColumns + `
		FROM books b
		LEFT JOIN comments c ON c.book = b.id
		WHERE b.id = ?`

	row := r.db.QueryRowContext(ctx, query, id)
	b, err := scanBook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("calibre book %d: %w", id, ErrBookNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("getting calibre book %d: %w", id, err)
	}
	return b, nil
}

// GetBookAuthors returns the authors associated with a Calibre book.
func (r *Reader) GetBookAuthors(ctx context.Context, bookID int64) ([]CalibreAuthor, error) {
	query := `SELECT a.id, a.name, a.sort, a.link
		FROM authors a
		JOIN books_authors_link bal ON bal.author = a.id
		WHERE bal.book = ?
		ORDER BY a.id`

	rows, err := r.db.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book authors: %w", err)
	}
	defer rows.Close()

	var authors []CalibreAuthor
	for rows.Next() {
		var a CalibreAuthor
		var sort, link sql.NullString
		if err := rows.Scan(&a.ID, &a.Name, &sort, &link); err != nil {
			return nil, fmt.Errorf("scanning calibre author row: %w", err)
		}
		a.Sort = sort.String
		a.Link = link.String
		authors = append(authors, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre author rows: %w", err)
	}
	return authors, nil
}

// GetBookTags returns the tag names associated with a Calibre book.
func (r *Reader) GetBookTags(ctx context.Context, bookID int64) ([]string, error) {
	query := `SELECT t.name
		FROM tags t
		JOIN books_tags_link btl ON btl.tag = t.id
		WHERE btl.book = ?
		ORDER BY t.name`

	rows, err := r.db.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book tags: %w", err)
	}
	defer rows.Close()

	var tags []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning calibre tag row: %w", err)
		}
		tags = append(tags, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre tag rows: %w", err)
	}
	return tags, nil
}

// GetBookSeries returns the series for a Calibre book, or nil if the book is not part of a series.
func (r *Reader) GetBookSeries(ctx context.Context, bookID int64) (*CalibreSeries, error) {
	query := `SELECT s.id, s.name, s.sort, b.series_index
		FROM series s
		JOIN books_series_link bsl ON bsl.series = s.id
		JOIN books b ON b.id = bsl.book
		WHERE bsl.book = ?`

	var cs CalibreSeries
	var sort sql.NullString
	var seriesIndex sql.NullFloat64

	err := r.db.QueryRowContext(ctx, query, bookID).Scan(&cs.ID, &cs.Name, &sort, &seriesIndex)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting calibre book series: %w", err)
	}

	cs.Sort = sort.String
	cs.SeriesIndex = seriesIndex.Float64
	return &cs, nil
}

// GetBookFormats returns the available file formats for a Calibre book.
func (r *Reader) GetBookFormats(ctx context.Context, bookID int64) ([]CalibreFormat, error) {
	query := `SELECT id, book, format, name, uncompressed_size
		FROM data
		WHERE book = ?
		ORDER BY format`

	rows, err := r.db.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book formats: %w", err)
	}
	defer rows.Close()

	var formats []CalibreFormat
	for rows.Next() {
		var f CalibreFormat
		var uncompressedSize sql.NullInt64
		if err := rows.Scan(&f.ID, &f.BookID, &f.Format, &f.Name, &uncompressedSize); err != nil {
			return nil, fmt.Errorf("scanning calibre format row: %w", err)
		}
		f.UncompressedSize = uncompressedSize.Int64
		formats = append(formats, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre format rows: %w", err)
	}
	return formats, nil
}

// GetBookIdentifiers returns the external identifiers for a Calibre book.
func (r *Reader) GetBookIdentifiers(ctx context.Context, bookID int64) ([]CalibreIdentifier, error) {
	query := `SELECT id, book, type, val
		FROM identifiers
		WHERE book = ?
		ORDER BY type`

	rows, err := r.db.QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book identifiers: %w", err)
	}
	defer rows.Close()

	var identifiers []CalibreIdentifier
	for rows.Next() {
		var ident CalibreIdentifier
		if err := rows.Scan(&ident.ID, &ident.BookID, &ident.Type, &ident.Value); err != nil {
			return nil, fmt.Errorf("scanning calibre identifier row: %w", err)
		}
		identifiers = append(identifiers, ident)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre identifier rows: %w", err)
	}
	return identifiers, nil
}

// GetBookPublisher returns the publisher name for a Calibre book, or an empty string if none is set.
func (r *Reader) GetBookPublisher(ctx context.Context, bookID int64) (string, error) {
	query := `SELECT p.name
		FROM publishers p
		JOIN books_publishers_link bpl ON bpl.publisher = p.id
		WHERE bpl.book = ?`

	var name string
	err := r.db.QueryRowContext(ctx, query, bookID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("getting calibre book publisher: %w", err)
	}
	return name, nil
}

// CountBooks returns the total number of books in the Calibre library.
func (r *Reader) CountBooks(ctx context.Context) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM books`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting calibre books: %w", err)
	}
	return count, nil
}

// GetLastModified returns the most recent last_modified timestamp across all books in the Calibre library.
func (r *Reader) GetLastModified(ctx context.Context) (time.Time, error) {
	var lastModified sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT MAX(last_modified) FROM books`).Scan(&lastModified)
	if err != nil {
		return time.Time{}, fmt.Errorf("getting calibre last modified: %w", err)
	}
	return parseTimeField(lastModified), nil
}
