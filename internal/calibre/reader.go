// Package calibre provides read-only access to a Calibre metadata.db SQLite database.
package calibre

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dbpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/db"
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
//
// Identifiers live in Calibre's identifiers table. ListBooksForSync reads
// ISBNs from that table in the same snapshot as the book rows.
//
// Sidecar enrichment fields (Language, Publisher, Series, Rating) live on
// this struct but are not populated by scanBook — they require separate
// per-book reader calls (GetBookLanguage, GetBookPublisher, GetBookSeries,
// GetBookRating). The sync service populates them before calling MapBook
// so the mapper has a single source of truth for the domain Book it builds.
type CalibreBook struct {
	ID           int64
	UUID         string
	Title        string
	Sort         string
	AuthorSort   string
	Path         string
	HasCover     bool
	SeriesIndex  float64
	Timestamp    time.Time
	PubDate      time.Time
	LastModified time.Time
	Description  string
	ISBNs        []string
	Formats      []CalibreFormat

	// Language is the ISO 639 code or human name from Calibre's languages
	// table. Empty if the book has no language set.
	Language string
	// Publisher is the publisher name from Calibre's publishers table. Empty
	// if the book has no publisher set.
	Publisher string
	// Series carries the series name/sort for this book (nil if the book is
	// not part of a series). SeriesIndex above is the position within it.
	Series *CalibreSeries
	// Rating is the 0.0–5.0 user rating from Calibre's ratings table, or
	// nil when the book is unrated. Calibre stores ratings as integers
	// 0–10 (half-star granularity); we divide by 2 to land on the canonical
	// 0.0–5.0 scale that matches models.Book.Rating.
	Rating *float64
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
	db         *sql.DB
	uuidColumn string
}

// NewReader opens a read-only SQLite connection to the Calibre metadata.db at dbPath.
//
// NewReader accepts either a plain filesystem path or a `file:` URI. It
// validates the target via dbpkg.StatLocalDBPath up front and returns a
// clear error for ENOENT or non-regular-file inputs before touching the
// SQLite driver. modernc.org/sqlite silently creates an empty file even
// when opened with mode=ro, which would otherwise mask a missing-library
// bug and leave a 0-byte artifact on disk.
//
// The resolved local filesystem path (not the original dbPath) is forwarded
// to dbpkg.BuildFileURI, which re-encodes it as a canonical `file:///...`
// DSN. A caller that passes a file:// URI therefore observes the round
// trip: user URI → local path → canonical file URI, with the normalized
// path used consistently for both the stat check and the DSN build. Paths
// containing spaces, `?`, `#`, or other URI-reserved characters are
// percent-encoded correctly by BuildFileURI.
func NewReader(dbPath string) (*Reader, error) {
	local, err := dbpkg.StatLocalDBPath(dbPath)
	if err != nil {
		return nil, fmt.Errorf("calibre %w", err)
	}

	dsn := dbpkg.BuildFileURI(local,
		"mode=ro",
		"_pragma=query_only(ON)",
		"_pragma=busy_timeout(5000)",
		"_pragma=foreign_keys(ON)",
	)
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

	var hasUUID bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info('books') WHERE name = 'uuid')`).Scan(&hasUUID); err != nil {
		return nil, fmt.Errorf("checking calibre book UUID column: %w", errors.Join(err, db.Close()))
	}
	uuidColumn := "NULL"
	if hasUUID {
		uuidColumn = "b.uuid"
	}
	return &Reader{db: db, uuidColumn: uuidColumn}, nil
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
// id, title, sort, timestamp, pubdate, series_index, author_sort, path,
// has_cover, last_modified, description, uuid.
//
// ISBNs and LCCNs are NOT scanned here — Calibre's real schema has no
// `books.isbn` or `books.lccn` columns. Callers must pull them via
// GetBookIdentifiers + MapIdentifiers (type='isbn' / type='lccn').
func scanBook(scanner interface {
	Scan(dest ...any) error
}) (*CalibreBook, error) {
	var b CalibreBook
	var (
		sort         sql.NullString
		authorSort   sql.NullString
		path         sql.NullString
		hasCover     sql.NullInt64
		seriesIndex  sql.NullFloat64
		timestamp    sql.NullString
		pubdate      sql.NullString
		lastModified sql.NullString
		description  sql.NullString
		uuid         sql.NullString
	)

	err := scanner.Scan(
		&b.ID,
		&b.Title,
		&sort,
		&timestamp,
		&pubdate,
		&seriesIndex,
		&authorSort,
		&path,
		&hasCover,
		&lastModified,
		&description,
		&uuid,
	)
	if err != nil {
		return nil, err
	}

	b.Sort = sort.String
	b.AuthorSort = authorSort.String
	b.Path = path.String
	b.HasCover = hasCover.Valid && hasCover.Int64 != 0
	b.SeriesIndex = seriesIndex.Float64
	b.Timestamp = parseTimeField(timestamp)
	b.PubDate = parseTimeField(pubdate)
	b.LastModified = parseTimeField(lastModified)
	b.Description = description.String
	b.UUID = uuid.String

	return &b, nil
}

const bookColumns = `b.id, b.title, b.sort, b.timestamp, b.pubdate, b.series_index, b.author_sort, b.path, b.has_cover, b.last_modified, c.text`

// ListBooks returns all books in the Calibre library with their descriptions.
func (r *Reader) ListBooks(ctx context.Context) ([]CalibreBook, error) {
	return r.listBooks(ctx, r.db)
}

// ListBooksForSync reads books and ISBNs from one source snapshot. A non-nil
// includeFormats selects which ISBN-bearing books also need formats. Observe
// runs for those selected books while the read transaction is open. Keep both
// callbacks to quick metadata reads so Calibre can resume writes promptly.
// After a sidecar read error, the returned headers still identify removed or
// replaced sources whose old asset coordinates must be withdrawn.
func (r *Reader) ListBooksForSync(ctx context.Context, includeFormats func(*CalibreBook) bool, observe func(*CalibreBook)) ([]CalibreBook, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("opening Calibre book snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	books, err := r.listBooks(ctx, tx)
	if err != nil || len(books) == 0 {
		return books, err
	}
	isbns, err := readSyncISBNs(ctx, tx, nil)
	if err != nil {
		return books, err
	}
	isbnBookIDs := make([]int64, 0, len(isbns))
	isbnBooks := make([]*CalibreBook, 0, len(isbns))
	for i := range books {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		book := &books[i]
		book.ISBNs = isbns[book.ID]
		if len(book.ISBNs) == 0 || (includeFormats != nil && !includeFormats(book)) {
			continue
		}
		isbnBookIDs = append(isbnBookIDs, book.ID)
		isbnBooks = append(isbnBooks, book)
	}
	if len(isbnBookIDs) == 0 {
		return books, nil
	}
	formats, err := readBookFormats(ctx, tx, isbnBookIDs)
	if err != nil {
		return books, err
	}
	isbnFormats := make(map[int64][]CalibreFormat, len(isbnBookIDs))
	for _, format := range formats {
		isbnFormats[format.BookID] = append(isbnFormats[format.BookID], format)
	}
	for _, book := range isbnBooks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		book.Formats = isbnFormats[book.ID]
		if observe != nil {
			observe(book)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return books, nil
}

// GetBookForSync reads the current header, ISBNs, and formats for one observed book.
func (r *Reader) GetBookForSync(ctx context.Context, id int64) (*CalibreBook, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("opening Calibre book snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	book, err := r.getBook(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	isbns, err := readSyncISBNs(ctx, tx, &id)
	if err != nil {
		return nil, err
	}
	book.ISBNs = isbns[id]
	book.Formats, err = readBookFormats(ctx, tx, []int64{id})
	if err != nil {
		return nil, err
	}
	return book, nil
}

type calibreBookQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *Reader) listBooks(ctx context.Context, reader calibreBookQueryer) ([]CalibreBook, error) {
	//#nosec G202 -- uuidColumn is one of two repository-owned SQL literals selected at open
	query := `SELECT ` + bookColumns + ", " + r.uuidColumn + `
		FROM books b
		LEFT JOIN comments c ON c.book = b.id
		ORDER BY b.id`

	//#nosec G701 -- query fragments are repository-owned and never include input
	rows, err := reader.QueryContext(ctx, query)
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

// readSyncISBNs omits unreadable ISBNs without stopping the catalog import.
func readSyncISBNs(ctx context.Context, tx *sql.Tx, bookID *int64) (map[int64][]string, error) {
	var hasISBNColumns bool
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) = 3 FROM pragma_table_info('identifiers')
		WHERE lower(name) IN ('book', 'type', 'val')`).Scan(&hasISBNColumns); err != nil {
		return nil, fmt.Errorf("checking Calibre identifier columns: %w", err)
	}
	if !hasISBNColumns {
		return nil, nil
	}

	query := `SELECT book, type, val FROM identifiers`
	var args []any
	if bookID != nil {
		query += ` WHERE book = ?`
		args = append(args, *bookID)
	}
	//#nosec G701 -- query fragments are repository-owned and book ID is bound
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing Calibre ISBNs: %w", err)
	}
	defer rows.Close()

	isbns := make(map[int64][]string)
	unreadable := make(map[int64]bool)
	for rows.Next() {
		var id sql.NullInt64
		var kind, value sql.NullString
		if err := rows.Scan(&id, &kind, &value); err != nil || !id.Valid {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(kind.String), "isbn") {
			continue
		}
		if !value.Valid {
			unreadable[id.Int64] = true
			delete(isbns, id.Int64)
			continue
		}
		if !unreadable[id.Int64] {
			isbns[id.Int64] = append(isbns[id.Int64], value.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating Calibre ISBNs: %w", err)
	}
	return isbns, nil
}

// GetBook returns a single book by its Calibre ID.
func (r *Reader) GetBook(ctx context.Context, id int64) (*CalibreBook, error) {
	return r.getBook(ctx, r.db, id)
}

func (r *Reader) getBook(ctx context.Context, reader calibreBookQueryer, id int64) (*CalibreBook, error) {
	//#nosec G202 -- uuidColumn is one of two repository-owned SQL literals and the ID is bound
	query := `SELECT ` + bookColumns + ", " + r.uuidColumn + `
		FROM books b
		LEFT JOIN comments c ON c.book = b.id
		WHERE b.id = ?`

	//#nosec G701 -- query fragments are repository-owned and book ID is bound
	row := reader.QueryRowContext(ctx, query, id)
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
	return readBookFormats(ctx, r.db, []int64{bookID})
}

func readBookFormats(ctx context.Context, reader calibreBookQueryer, bookIDs []int64) ([]CalibreFormat, error) {
	ids, err := json.Marshal(bookIDs)
	if err != nil {
		return nil, fmt.Errorf("encoding Calibre format book IDs: %w", err)
	}
	// Bind the IDs as one value so large libraries stay below SQLite's parameter limit.
	query := `SELECT id, book, format, name, uncompressed_size FROM data
		WHERE book IN (SELECT value FROM json_each(?))
		ORDER BY book, format, id`
	rows, err := reader.QueryContext(ctx, query, string(ids))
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

// GetBookLanguage returns the primary language code for a Calibre book, or
// an empty string if none is set. Calibre stores language as a `languages`
// table row referenced via `books_languages_link`; the value is typically
// an ISO 639 code (e.g. "eng", "fra"). Multi-language books are possible
// in Calibre's model; we take the lowest-`item_order` row so the returned
// value is stable and matches the order Calibre displays in its UI.
func (r *Reader) GetBookLanguage(ctx context.Context, bookID int64) (string, error) {
	query := `SELECT l.lang_code
		FROM languages l
		JOIN books_languages_link bll ON bll.lang_code = l.id
		WHERE bll.book = ?
		ORDER BY bll.item_order ASC, l.id ASC
		LIMIT 1`

	var lang string
	err := r.db.QueryRowContext(ctx, query, bookID).Scan(&lang)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("getting calibre book language: %w", err)
	}
	return lang, nil
}

// GetBookRating returns the 0.0–5.0 rating for a Calibre book, or nil if
// the book has no rating row. Calibre stores ratings as integers 0–10
// (half-star granularity), so the raw value is divided by 2 before it is
// returned on the canonical 0.0–5.0 scale that matches models.Book.Rating.
// ErrNoRows is NOT propagated as an error — unrated books return (nil, nil)
// so callers can distinguish "no rating" from "fetch failed".
//
// The ORDER BY is defense-in-depth: production Calibre schemas carry at
// most one books_ratings_link row per book, but the SQLite UNIQUE is
// (book, rating) — (book) alone is not UNIQUE, so a corrupted or
// nonstandard DB could contain multiple rows for a single book. The
// ORDER BY guarantees callers see the same value on every read rather
// than whatever SQLite happens to scan first. We do not claim
// "most recent wins" semantics because Calibre's write path for rating
// changes (delete-and-reinsert vs update-in-place) has not been verified
// end-to-end; the ordering here is a stability guarantee, not a freshness
// guarantee.
func (r *Reader) GetBookRating(ctx context.Context, bookID int64) (*float64, error) {
	query := `SELECT r.rating
		FROM ratings r
		JOIN books_ratings_link brl ON brl.rating = r.id
		WHERE brl.book = ?
		ORDER BY brl.id DESC, r.id DESC
		LIMIT 1`

	var raw sql.NullInt64
	err := r.db.QueryRowContext(ctx, query, bookID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting calibre book rating: %w", err)
	}
	if !raw.Valid {
		return nil, nil
	}
	v := float64(raw.Int64) / 2.0
	return &v, nil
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
