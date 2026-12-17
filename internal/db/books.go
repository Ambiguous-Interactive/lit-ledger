package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"golang.org/x/text/unicode/norm"
)

// BookFilter contains optional filter parameters for listing books.
type BookFilter struct {
	CategoryID    *int64
	TagID         *int64
	Language      string
	ReadingStatus string
	// LibraryID restricts rows to one shared library's catalog. The service
	// layer authorizes the scope (active membership or instance admin) before
	// the filter reaches this repository; here it is a plain equality filter.
	// Nil means no library restriction beyond visibility.
	LibraryID *int64
	// UserID scopes the ReadingStatus filter join to a single user. It applies
	// ONLY when ReadingStatus != "": Phase 5 made reading_status per-user, so
	// the readingStatus filter must restrict the join to the requesting user's
	// rows (otherwise it leaks other users' reading state and can return
	// duplicate book rows). It has no effect on any other filter. Callers that
	// set ReadingStatus MUST set UserID to the authenticated principal's id; the
	// readingStatus route is auth-gated, so a principal is always present.
	UserID int64
	// VisibleToUserID restricts rows to books whose library has an active
	// library_memberships grant for the given user. It is independent of
	// UserID: UserID scopes per-user reading_status rows, while
	// VisibleToUserID scopes catalog metadata visibility.
	VisibleToUserID int64
	// Sources restricts results to rows whose source matches one of the IDs.
	// Nil/empty slice means no source filter. Callers MUST bound the slice
	// length to at most len(sources.IDs()) — the API layer deduplicates
	// repeated values and rejects unknown ones, so in practice the slice is
	// tiny, but the invariant lives here for future callers.
	Sources []string
	// MediaTypes restricts results to rows whose media_type matches one of
	// the enumerated constants (models.MediaType*). Nil/empty slice means
	// no filter. Callers MUST validate values against the known set before
	// passing them in; the API layer does this.
	MediaTypes []string
	Sort       string // "title", "-title", "created", "-created", "updated", "-updated"
}

// validateOrDefaultSource canonicalises book.Source. An empty or whitespace
// value is replaced with sources.DefaultID. A non-empty value that is not a
// registered source returns ErrInvalidSource so the caller can surface it
// without silently mislabelling the row as manual.
func validateOrDefaultSource(book *models.Book) error {
	trimmed := strings.TrimSpace(book.Source)
	if trimmed == "" {
		book.Source = sources.DefaultID
		return nil
	}
	if !sources.Valid(trimmed) {
		return fmt.Errorf("source %q: %w", trimmed, ErrInvalidSource)
	}
	book.Source = trimmed
	return nil
}

func sourceIDUpdate(book *models.Book) (string, bool, error) {
	trimmed := strings.TrimSpace(book.Source)
	if trimmed == "" {
		return "", false, nil
	}
	if !sources.Valid(trimmed) {
		return "", false, fmt.Errorf("source %q: %w", trimmed, ErrInvalidSource)
	}
	return trimmed, true, nil
}

func mediaTypeUpdate(book *models.Book) (string, bool) {
	if book.MediaType == "" {
		return "", false
	}
	return book.MediaType, true
}

// bookSelectColumns is the single source of truth for the SELECT projection
// used every time we materialize a *models.Book. Adding a new persisted field
// is a four-touchpoint change: models.Book, this constant, scanBook/scanBookRows,
// and the Create/Update INSERT/UPDATE column lists. Centralizing the SELECT
// list here makes Wave-N widening a single-diff chore and prevents the
// historical drift where GetByID reads columns Search silently skips.
const bookSelectColumns = `id, library_id, title, subtitle, description, page_count, language, publication_date,
		cover_image_path, summary, rating, cover_image_url,
		publisher_id, series_id, series_position,
		source, media_type, created_at, updated_at, cover_generation`

// bookSelectColumnsAliased is bookSelectColumns with the `b.` alias applied,
// for queries that need to disambiguate against joined tables. Derived at
// package init from bookSelectColumns so the two lists cannot drift — every
// identifier gains a `b.` prefix by substituting each column name token.
var bookSelectColumnsAliased = deriveAliasedColumns(bookSelectColumns, "b")

// deriveAliasedColumns prefixes each column identifier in `cols` with
// "<alias>.". Tokens are detected by splitting on commas and trimming
// surrounding whitespace; the resulting string preserves the original
// whitespace layout (including newlines and tab indentation) so query logs
// stay readable.
func deriveAliasedColumns(cols, alias string) string {
	parts := strings.Split(cols, ",")
	for i, raw := range parts {
		// Preserve the leading whitespace exactly so multi-line constants
		// keep their original indentation.
		trimmed := strings.TrimLeft(raw, " \t\n\r")
		lead := raw[:len(raw)-len(trimmed)]
		parts[i] = lead + alias + "." + trimmed
	}
	return strings.Join(parts, ",")
}

// BookRepository provides database operations for books.
type BookRepository struct {
	db *DB
}

// NewBookRepository returns a BookRepository backed by the given DB.
func NewBookRepository(db *DB) *BookRepository {
	return &BookRepository{db: db}
}

func (r *BookRepository) rewrite(query string) string {
	return r.db.Dialect().RewritePlaceholders(query)
}

// Create inserts a new book and returns its ID.
func (r *BookRepository) Create(ctx context.Context, book *models.Book) (int64, error) {
	return r.createWith(ctx, nil, book)
}

// CreateInTx inserts a new book using the supplied transaction. Used by
// multi-step importers (the Calibre sync service, the LibraryThing TSV
// importer) that want the book insert, the author/tag link writes, and the
// publisher/series upserts to commit or roll back as one unit. Passing nil
// delegates to the shared writer pool — callers that do not need atomic
// composition should call Create instead for clarity.
func (r *BookRepository) CreateInTx(ctx context.Context, tx *sql.Tx, book *models.Book) (int64, error) {
	return r.createWith(ctx, tx, book)
}

// createWith is the shared insert path behind Create and CreateInTx. The
// tx may be nil; in that case we use the writer pool. Keeping one path means
// the Wave-N column list exists in exactly one place.
func (r *BookRepository) createWith(ctx context.Context, tx *sql.Tx, book *models.Book) (int64, error) {
	if book.CreatedAt.Time.IsZero() {
		book.CreatedAt = models.Now()
	}
	if book.UpdatedAt.Time.IsZero() {
		book.UpdatedAt = models.Now()
	}
	// Source contract: callers must pass either a registry-valid ID or the
	// empty string (the latter falls back to DefaultID here). Unknown IDs
	// are a programmer error — earlier validation at the API/service layer
	// should have rejected them with ValidationError{Field:"source"}; we
	// additionally reject them here as defense in depth rather than
	// silently masquerading the row as manual.
	if err := validateOrDefaultSource(book); err != nil {
		return 0, err
	}
	libraryID, err := defaultLibraryIDWhenUnset("book repository", book.LibraryID)
	if err != nil {
		return 0, err
	}
	book.LibraryID = libraryID

	// media_type: fall back to "unknown" when the caller did not stamp
	// one. Invalid values are caught by the migration-020 CHECK constraint,
	// which surfaces as a domain error here; stamping "unknown" is always
	// legal and matches the column default.
	if book.MediaType == "" {
		book.MediaType = models.MediaTypeUnknown
	}

	ex := r.pickExecer(tx)
	query := r.rewrite(`
		INSERT INTO books (
			library_id, title, subtitle, description, page_count, language, publication_date,
			cover_image_path, summary, rating, cover_image_url,
			publisher_id, series_id, series_position,
			source, media_type, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err = ex.QueryRowContext(ctx,
		query,
		book.LibraryID,
		book.Title,
		nullString(book.Subtitle),
		nullString(book.Description),
		nullIntUnknownZero(book.PageCount),
		nullString(book.Language),
		nullString(book.PublicationDate),
		nullString(book.CoverImagePath),
		nullString(book.Summary),
		nullFloat64Ptr(book.Rating),
		nullString(book.CoverImageURL),
		nullInt64Ptr(book.PublisherID),
		nullInt64Ptr(book.SeriesID),
		nullFloat64Ptr(book.SeriesPosition),
		book.Source,
		book.MediaType,
		book.CreatedAt,
		book.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting book: %w", err)
	}

	book.ID = id
	return id, nil
}

// GetByID retrieves a single book by ID.
func (r *BookRepository) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	query := r.rewrite(`SELECT ` + bookSelectColumns + ` FROM books WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, id)

	b, err := scanBook(row)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// GetByIDVisibleToUser retrieves one book only when userID has an active
// membership in the book's owning library.
func (r *BookRepository) GetByIDVisibleToUser(ctx context.Context, id, userID int64) (*models.Book, error) {
	if err := requirePositiveUserID("book repository visibility", userID); err != nil {
		return nil, err
	}
	query := r.rewrite(`SELECT ` + bookSelectColumnsAliased + ` FROM books b WHERE b.id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	args := appendBookVisibleToUserArgs([]any{id}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids/roles are still bound as parameters
	row := r.db.Reader().QueryRowContext(ctx, query, args...)

	b, err := scanBook(row)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// List retrieves books with pagination and optional filters. Returns the books and total count.
func (r *BookRepository) List(ctx context.Context, limit, offset int, filter BookFilter) ([]models.Book, int, error) {
	if filter.ReadingStatus != "" {
		if err := requirePositiveUserID("book repository reading status filter", filter.UserID); err != nil {
			return nil, 0, err
		}
	}
	if filter.VisibleToUserID != 0 {
		if err := requirePositiveUserID("book repository visibility filter", filter.VisibleToUserID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset = normalizePagination(limit, offset)

	var fromClause strings.Builder
	var args []any

	fromClause.WriteString(" FROM books b")

	if filter.CategoryID != nil {
		fromClause.WriteString(" JOIN book_categories bc ON bc.book_id = b.id")
	}
	if filter.TagID != nil {
		fromClause.WriteString(" JOIN book_tags bt ON bt.book_id = b.id")
	}
	if filter.ReadingStatus != "" {
		fromClause.WriteString(" JOIN reading_status rs ON rs.book_id = b.id")
	}

	var conditions []string
	if filter.CategoryID != nil {
		conditions = append(conditions, "bc.category_id = ?")
		args = append(args, *filter.CategoryID)
	}
	if filter.TagID != nil {
		conditions = append(conditions, "bt.tag_id = ?")
		args = append(args, *filter.TagID)
	}
	if filter.Language != "" {
		conditions = append(conditions, "LOWER(b.language) = LOWER(?)")
		args = append(args, filter.Language)
	}
	if filter.ReadingStatus != "" {
		// Scope the per-user reading_status join to the requesting user. With
		// the Phase 5 composite UNIQUE(user_id, book_id), this predicate yields
		// at most one rs row per book, so the join cannot produce duplicate
		// book rows and the COUNT(*) stays exact — no DISTINCT is required.
		conditions = append(conditions, "rs.status = ?", "rs.user_id = ?")
		args = append(args, filter.ReadingStatus, filter.UserID)
	}
	if len(filter.Sources) > 0 {
		placeholders := make([]string, 0, len(filter.Sources))
		for _, src := range filter.Sources {
			placeholders = append(placeholders, "?")
			args = append(args, src)
		}
		conditions = append(conditions, "b.source IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(filter.MediaTypes) > 0 {
		placeholders := make([]string, 0, len(filter.MediaTypes))
		for _, mt := range filter.MediaTypes {
			placeholders = append(placeholders, "?")
			args = append(args, mt)
		}
		conditions = append(conditions, "b.media_type IN ("+strings.Join(placeholders, ",")+")")
	}
	if filter.LibraryID != nil {
		// Default-library scope includes legacy rows stored with library_id 0,
		// matching libraryFilterSQL and the visibility condition's
		// normalization, so a scoped list cannot omit books the unscoped
		// default-library view includes.
		librarySQL, libraryArgs := libraryFilterSQL("b.library_id", *filter.LibraryID)
		conditions = append(conditions, strings.TrimPrefix(librarySQL, " AND "))
		args = append(args, libraryArgs...)
	}
	if filter.VisibleToUserID != 0 {
		conditions = append(conditions, bookVisibleToUserCondition("b.library_id"))
		args = appendBookVisibleToUserArgs(args, filter.VisibleToUserID)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := r.rewrite("SELECT COUNT(*)" + fromClause.String() + whereClause)
	var total int
	//#nosec G701 -- countQuery is built from repository-owned fragments and passed through the fixed dialect placeholder rewriter; filter values are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting books for list (limit=%d offset=%d sort=%q): %w", limit, offset, filter.Sort, err)
	}

	var query strings.Builder
	query.WriteString("SELECT ")
	query.WriteString(bookSelectColumnsAliased)
	query.WriteString(fromClause.String())
	query.WriteString(whereClause)

	switch filter.Sort {
	case "title":
		query.WriteString(" ORDER BY LOWER(b.title) ASC, b.title ASC, b.id ASC")
	case "-title":
		query.WriteString(" ORDER BY LOWER(b.title) DESC, b.title DESC, b.id DESC")
	case "created":
		query.WriteString(" ORDER BY b.created_at ASC, b.id ASC")
	case "-created":
		query.WriteString(" ORDER BY b.created_at DESC, b.id DESC")
	case "updated":
		query.WriteString(" ORDER BY b.updated_at ASC, b.id ASC")
	case "-updated":
		query.WriteString(" ORDER BY b.updated_at DESC, b.id DESC")
	default:
		query.WriteString(" ORDER BY b.id ASC")
	}

	query.WriteString(" LIMIT ? OFFSET ?")
	pagedArgs := append(append([]any{}, args...), limit, offset)
	listQuery := r.rewrite(query.String())

	//#nosec G701 -- listQuery is built from repository-owned fragments and passed through the fixed dialect placeholder rewriter; filter/pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, pagedArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing books (limit=%d offset=%d sort=%q): %w", limit, offset, filter.Sort, err)
	}
	defer rows.Close()

	var books []models.Book
	for rows.Next() {
		b, err := scanBookRows(rows)
		if err != nil {
			return nil, 0, err
		}
		books = append(books, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating book rows: %w", err)
	}
	return books, total, nil
}

// CountTotal returns the total number of rows in the books table.
func (r *BookRepository) CountTotal(ctx context.Context) (int, error) {
	var n int
	if err := r.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM books`).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting total books: %w", err)
	}
	return n, nil
}

// CountTotalVisibleToUser returns the number of books visible to userID
// through active library memberships.
func (r *BookRepository) CountTotalVisibleToUser(ctx context.Context, userID int64) (int, error) {
	if err := requirePositiveUserID("book repository visibility count", userID); err != nil {
		return 0, err
	}
	query := r.rewrite(`SELECT COUNT(*) FROM books b WHERE ` + bookVisibleToUserCondition("b.library_id"))
	args := appendBookVisibleToUserArgs(nil, userID)
	var n int
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user/role values are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting visible books for user %d: %w", userID, err)
	}
	return n, nil
}

// CountBySource returns a map from source ID to the count of books with that
// source. Sources with zero rows are omitted; callers that need a stable zero
// baseline should fill in missing registry IDs explicitly.
func (r *BookRepository) CountBySource(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT source, COUNT(*) FROM books GROUP BY source`)
	if err != nil {
		return nil, fmt.Errorf("counting books by source: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var src string
		var n int
		if err := rows.Scan(&src, &n); err != nil {
			return nil, fmt.Errorf("scanning source count row: %w", err)
		}
		counts[src] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating source count rows: %w", err)
	}
	return counts, nil
}

// CountBySourceVisibleToUser returns source counts restricted to libraries
// where userID has an active membership.
func (r *BookRepository) CountBySourceVisibleToUser(ctx context.Context, userID int64) (map[string]int, error) {
	if err := requirePositiveUserID("book repository source visibility count", userID); err != nil {
		return nil, err
	}
	query := r.rewrite(`SELECT b.source, COUNT(*) FROM books b WHERE ` + bookVisibleToUserCondition("b.library_id") + ` GROUP BY b.source`)
	args := appendBookVisibleToUserArgs(nil, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user/role values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting visible books by source for user %d: %w", userID, err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var src string
		var n int
		if err := rows.Scan(&src, &n); err != nil {
			return nil, fmt.Errorf("scanning visible source count row: %w", err)
		}
		counts[src] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating visible source count rows: %w", err)
	}
	return counts, nil
}

// CountByMediaType returns a map from media_type value to the count of
// books carrying that value. Callers that need a stable zero baseline for
// every enumerated MediaType* constant should fill in missing keys
// explicitly — this method omits zero-count buckets so a freshly-migrated
// empty database reads as an empty map rather than four zero entries.
func (r *BookRepository) CountByMediaType(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT media_type, COUNT(*) FROM books GROUP BY media_type`)
	if err != nil {
		return nil, fmt.Errorf("counting books by media_type: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var mt string
		var n int
		if err := rows.Scan(&mt, &n); err != nil {
			return nil, fmt.Errorf("scanning media_type count row: %w", err)
		}
		counts[mt] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating media_type count rows: %w", err)
	}
	return counts, nil
}

// CountByMediaTypeVisibleToUser returns media-type counts restricted to
// libraries where userID has an active membership.
func (r *BookRepository) CountByMediaTypeVisibleToUser(ctx context.Context, userID int64) (map[string]int, error) {
	if err := requirePositiveUserID("book repository media-type visibility count", userID); err != nil {
		return nil, err
	}
	query := r.rewrite(`SELECT b.media_type, COUNT(*) FROM books b WHERE ` + bookVisibleToUserCondition("b.library_id") + ` GROUP BY b.media_type`)
	args := appendBookVisibleToUserArgs(nil, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user/role values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting visible books by media_type for user %d: %w", userID, err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var mt string
		var n int
		if err := rows.Scan(&mt, &n); err != nil {
			return nil, fmt.Errorf("scanning visible media_type count row: %w", err)
		}
		counts[mt] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating visible media_type count rows: %w", err)
	}
	return counts, nil
}

// ReattributeManualSource rewrites `source` from 'manual' to target for every
// book whose `created_at` falls within [fromMs, toMs]. Returns the number of
// rows affected. Callers must validate `target` against the source registry
// before calling.
//
// This is the primitive behind the `POST /api/admin/reattribute-source`
// operator endpoint; migration 016 implements equivalent logic directly in
// SQL. Idempotent: only 'manual' rows are matched, so re-running with the
// same window is a no-op.
func (r *BookRepository) ReattributeManualSource(ctx context.Context, target string, fromMs, toMs int64) (int64, error) {
	if !sources.Valid(target) {
		return 0, fmt.Errorf("target %q: %w", target, ErrInvalidSource)
	}
	if target == "manual" {
		// Flipping manual->manual is a no-op; reject to catch caller bugs.
		return 0, fmt.Errorf("target must not be 'manual'")
	}
	if fromMs > toMs {
		return 0, fmt.Errorf("fromMs=%d must be <= toMs=%d", fromMs, toMs)
	}

	query := r.rewrite(`
		UPDATE books
		SET    source = ?, updated_at = ?
		WHERE  source = 'manual'
		  AND  created_at >= ?
		  AND  created_at <= ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; target/window values are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		target, models.Now(), fromMs, toMs)
	if err != nil {
		return 0, fmt.Errorf("reattributing manual books to %q: %w", target, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("reading rows affected: %w", err)
	}
	return n, nil
}

type bookCoverWrite uint8

const (
	preserveBookCover bookCoverWrite = iota
	replaceBookCover
	replaceUnselectedBookCover
)

// Update modifies an existing book.
func (r *BookRepository) Update(ctx context.Context, book *models.Book) error {
	return r.updateWith(ctx, nil, book, replaceBookCover)
}

// UpdateMetadata modifies an existing book while preserving its cover.
func (r *BookRepository) UpdateMetadata(ctx context.Context, book *models.Book) error {
	return r.UpdateMetadataInTx(ctx, nil, book)
}

// UpdateSourceMerge applies merged book metadata and preserves a selected Calibre cover.
func (r *BookRepository) UpdateSourceMerge(ctx context.Context, book *models.Book) error {
	return r.updateWith(ctx, nil, book, replaceUnselectedBookCover)
}

// UpdateInTx modifies an existing book using the supplied transaction.
// Used by composite write paths that need the per-column update and a
// sibling write (e.g. cover_generation bump) to commit or roll back as
// one unit. Passing nil delegates to the writer pool — callers without
// transactional needs should call Update for clarity.
func (r *BookRepository) UpdateInTx(ctx context.Context, tx *sql.Tx, book *models.Book) error {
	return r.updateWith(ctx, tx, book, replaceBookCover)
}

// UpdateMetadataInTx modifies an existing book while preserving its cover.
// A nil transaction delegates to the writer pool.
func (r *BookRepository) UpdateMetadataInTx(ctx context.Context, tx *sql.Tx, book *models.Book) error {
	return r.updateWith(ctx, tx, book, preserveBookCover)
}

func (r *BookRepository) updateWith(ctx context.Context, tx *sql.Tx, book *models.Book, coverWrite bookCoverWrite) error {
	book.UpdatedAt = models.Now()
	source, updateSource, err := sourceIDUpdate(book)
	if err != nil {
		return err
	}
	libraryID, updateLibraryID, err := libraryIDUpdate("book repository", book.LibraryID)
	if err != nil {
		return err
	}
	mediaType, updateMediaType := mediaTypeUpdate(book)

	ex := r.pickExecer(tx)
	query := `
		UPDATE books SET
			title = ?, subtitle = ?, description = ?, page_count = ?, language = ?,
			publication_date = ?, summary = ?, rating = ?,
			publisher_id = ?, series_id = ?, series_position = ?,`
	args := []any{
		book.Title,
		nullString(book.Subtitle),
		nullString(book.Description),
		nullIntUnknownZero(book.PageCount),
		nullString(book.Language),
		nullString(book.PublicationDate),
		nullString(book.Summary),
		nullFloat64Ptr(book.Rating),
		nullInt64Ptr(book.PublisherID),
		nullInt64Ptr(book.SeriesID),
		nullFloat64Ptr(book.SeriesPosition),
	}
	switch coverWrite {
	case replaceBookCover:
		query += `
			cover_image_path = ?, cover_image_url = ?,
			cover_calibre_mapping_id = CASE
				WHEN COALESCE(cover_image_path, '') = ? AND COALESCE(cover_image_url, '') = ? THEN cover_calibre_mapping_id
				ELSE NULL
			END,`
		args = append(args, nullString(book.CoverImagePath), nullString(book.CoverImageURL), book.CoverImagePath, book.CoverImageURL)
	case replaceUnselectedBookCover:
		query += `
			cover_image_path = CASE WHEN cover_calibre_mapping_id IS NULL THEN ? ELSE cover_image_path END,
			cover_image_url = CASE WHEN cover_calibre_mapping_id IS NULL THEN ? ELSE cover_image_url END,`
		args = append(args, nullString(book.CoverImagePath), nullString(book.CoverImageURL))
	}
	if updateMediaType {
		query += `
			media_type = ?,`
		args = append(args, mediaType)
		book.MediaType = mediaType
	}
	if updateSource {
		query += `
			source = ?,`
		args = append(args, source)
		book.Source = source
	}
	if updateLibraryID {
		query += `
			library_id = ?,`
		args = append(args, libraryID)
		book.LibraryID = libraryID
	}
	query += `
			updated_at = ?
		WHERE id = ?`
	args = append(args, book.UpdatedAt, book.ID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	result, err := ex.ExecContext(ctx, r.rewrite(query), args...)
	if err != nil {
		return fmt.Errorf("updating book: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("book %d: %w", book.ID, ErrNotFound)
	}
	if !updateLibraryID || !updateSource || !updateMediaType {
		libraryID, source, mediaType, err := r.currentBookPreservedFields(ctx, ex, book.ID)
		if err != nil {
			return err
		}
		if !updateLibraryID {
			book.LibraryID = libraryID
		}
		if !updateSource {
			book.Source = source
		}
		if !updateMediaType {
			book.MediaType = mediaType
		}
	}
	return nil
}

func (r *BookRepository) currentBookPreservedFields(ctx context.Context, ex execer, bookID int64) (int64, string, string, error) {
	query := r.rewrite(`SELECT library_id, source, media_type FROM books WHERE id = ?`)
	var libraryID int64
	var source string
	var mediaType string
	if err := ex.QueryRowContext(ctx, query, bookID).Scan(&libraryID, &source, &mediaType); err != nil {
		return 0, "", "", fmt.Errorf("reading book %d preserved fields after update: %w", bookID, err)
	}
	libraryID = models.NormalizeLibraryIDForRead(libraryID)
	return libraryID, source, mediaType, nil
}

// WithTxWriter runs fn against the writer pool inside a transaction.
// On any error returned by fn (or by Commit), the tx rolls back. Used
// by service callers that need to compose multiple writes atomically
// without exposing the *sql.DB pool directly.
func (r *BookRepository) WithTxWriter(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// execer is the minimal surface BookRepository needs to execute a single
// statement against either the pooled writer DB or a caller-supplied *sql.Tx.
// The Wave-3 importer will stitch multi-book ingest into one atomic transaction
// by threading *sql.Tx into UpsertPublisher / UpsertSeries; Wave-2 callers that
// don't care about transaction composition simply pass nil.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// pickExecer returns tx if non-nil, otherwise the repository's writer pool.
// The writer pool is shared across the process and serializes writes via
// SQLite's WAL; passing a tx lets the caller bundle the upsert with
// surrounding writes so a partial ingest doesn't leak orphan publisher rows.
func (r *BookRepository) pickExecer(tx *sql.Tx) execer {
	if tx != nil {
		return tx
	}
	return r.db.Writer()
}

// UpsertPublisher inserts a publisher row or returns the id of the existing
// row with a matching `name`. Match is case-sensitive and exact — the
// publishers table's UNIQUE(name) constraint (migration 001) does the
// deduplication; we deliberately do NOT normalize whitespace or case here
// because "O'Reilly" and "O'Reilly Media, Inc." are separate publishing
// entities to a cataloger and should not collapse.
//
// The tx parameter is optional: pass a non-nil *sql.Tx to participate in a
// larger transaction, or nil to use the repository's writer pool. Returns the
// publisher id on success.
func (r *BookRepository) UpsertPublisher(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("upsert publisher: name must not be empty")
	}

	ex := r.pickExecer(tx)
	// INSERT ... ON CONFLICT (name) DO UPDATE SET name = excluded.name RETURNING id
	// is the canonical SQLite upsert-with-id pattern: the DO UPDATE is a no-op
	// on the row's content but makes RETURNING fire for both insert and
	// conflict paths, giving us the id in one round-trip either way.
	query := r.rewrite(`
		INSERT INTO publishers (name) VALUES (?)
		` + r.db.Dialect().OnConflictDoUpdate(" (name)", `
			name = excluded.name
		RETURNING id`))
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; name is still bound as a parameter
	err := ex.QueryRowContext(ctx, query, name).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("upsert publisher %q: %w", name, err)
	}
	return id, nil
}

// UpsertSeries inserts a series row or returns the id of the existing row
// with a matching `name`. sortName is the canonical sort form ("Foundation,
// The" for "The Foundation") and is written on insert but NEVER overwritten
// on conflict — a human may have curated a better sort form since the last
// import, and the importer's generated form must not clobber it. Pass an
// empty sortName to skip sort-name management.
//
// Depends on the UNIQUE INDEX on series(name) added by migration 018.
// The tx parameter is optional: see UpsertPublisher for semantics.
func (r *BookRepository) UpsertSeries(ctx context.Context, tx *sql.Tx, name string, sortName string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("upsert series: name must not be empty")
	}

	ex := r.pickExecer(tx)
	query := r.rewrite(`
		INSERT INTO series (name, sort_name) VALUES (?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (name)", `
			name = excluded.name
		RETURNING id`))
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; series values are still bound as parameters
	err := ex.QueryRowContext(ctx, query, name, nullString(strings.TrimSpace(sortName))).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("upsert series %q: %w", name, err)
	}
	return id, nil
}

// GetPublisherByID returns the publisher row with the given id or ErrNotFound.
// This is a thin reader used by the API layer to resolve publisher_id into a
// displayable name without giving callers a full Publisher repository surface
// — a dedicated PublisherRepository can graduate in a later wave if the
// publisher-CRUD API materializes.
func (r *BookRepository) GetPublisherByID(ctx context.Context, id int64) (*models.Publisher, error) {
	var p models.Publisher
	query := r.rewrite(`SELECT id, name FROM publishers WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&p.ID, &p.Name)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting publisher %d: %w", id, err)
	}
	return &p, nil
}

// Series is an alias for models.Series so callers that already depend on the
// db package for series reads keep working unchanged; new code should import
// models.Series directly. The canonical definition lives in
// internal/models/book.go.
type Series = models.Series

// GetSeriesByID returns the series row with the given id or ErrNotFound.
func (r *BookRepository) GetSeriesByID(ctx context.Context, id int64) (*models.Series, error) {
	var s models.Series
	var sortName sql.NullString
	query := r.rewrite(`SELECT id, name, sort_name FROM series WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&s.ID, &s.Name, &sortName)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting series %d: %w", id, err)
	}
	s.SortName = sortName.String
	return &s, nil
}

// Delete removes a book by ID.
func (r *BookRepository) Delete(ctx context.Context, id int64) error {
	query := r.rewrite("DELETE FROM books WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting book: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("book %d: %w", id, ErrNotFound)
	}
	return nil
}

// sanitizeFTSQuery escapes double quotes in user input and wraps each
// whitespace-separated token in double quotes for safe FTS5 MATCH usage.
func sanitizeFTSQuery(query string) string {
	tokens := strings.Fields(query)
	for i, t := range tokens {
		tokens[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return strings.Join(tokens, " ")
}

// Search performs full-text search using the database's native search path.
// SQLite uses the existing FTS5 table; Postgres uses the generated tsvector
// column indexed by the Postgres migration baseline.
func (r *BookRepository) Search(ctx context.Context, query string, limit, offset int) ([]models.Book, error) {
	if strings.TrimSpace(query) == "" {
		return []models.Book{}, nil
	}

	searchQuery, args := r.searchQueryAndArgs(query, limit, offset)
	searchQuery = r.rewrite(searchQuery)
	//#nosec G701 -- searchQuery is selected from repository-owned dialect branches and passed through the fixed dialect placeholder rewriter; search/pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, searchQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("searching books: %w", err)
	}
	defer rows.Close()

	var books []models.Book
	for rows.Next() {
		b, err := scanBookRows(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating search rows: %w", err)
	}
	return books, nil
}

// SearchVisibleToUser performs full-text search restricted to libraries where
// userID has an active membership.
func (r *BookRepository) SearchVisibleToUser(ctx context.Context, query string, limit, offset int, userID int64) ([]models.Book, error) {
	if err := requirePositiveUserID("book repository search visibility", userID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return []models.Book{}, nil
	}

	searchQuery, args := r.searchQueryAndArgsForVisibleUser(query, limit, offset, userID)
	searchQuery = r.rewrite(searchQuery)
	//#nosec G701 -- searchQuery is selected from repository-owned dialect branches and passed through the fixed dialect placeholder rewriter; search/user/pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, searchQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("searching visible books for user %d: %w", userID, err)
	}
	defer rows.Close()

	var books []models.Book
	for rows.Next() {
		b, err := scanBookRows(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating visible search rows: %w", err)
	}
	return books, nil
}

// SearchInLibrary performs full-text search restricted to one shared library.
func (r *BookRepository) SearchInLibrary(ctx context.Context, libraryID int64, query string, limit, offset int) ([]models.Book, error) {
	if err := requirePositiveLibraryID("book repository search", libraryID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return []models.Book{}, nil
	}

	searchQuery, args := r.searchQueryAndArgsForLibrary(query, limit, offset, libraryID)
	searchQuery = r.rewrite(searchQuery)
	//#nosec G701 -- searchQuery is selected from repository-owned dialect branches and passed through the fixed dialect placeholder rewriter; search/pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, searchQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("searching books in library %d: %w", libraryID, err)
	}
	defer rows.Close()

	var books []models.Book
	for rows.Next() {
		b, err := scanBookRows(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating library search rows: %w", err)
	}
	return books, nil
}

func (r *BookRepository) searchQueryAndArgs(query string, limit, offset int) (string, []any) {
	return r.searchQueryAndArgsForLibrary(query, limit, offset, 0)
}

func (r *BookRepository) searchQueryAndArgsForVisibleUser(query string, limit, offset int, principalID int64) (string, []any) {
	limit, offset = normalizePagination(limit, offset)
	visibilityArgs := appendBookVisibleToUserArgs(nil, principalID)

	switch r.db.Dialect().Name() {
	case dialect.NamePostgres:
		return postgresBookSearchQuery(" AND " + bookVisibleToUserCondition("b.library_id")),
			append(append([]any{query}, visibilityArgs...), limit, offset)
	default:
		return sqliteBookSearchQuery(" AND " + bookVisibleToUserCondition("b.library_id")),
			append(append([]any{sanitizeFTSQuery(query)}, visibilityArgs...), limit, offset)
	}
}

func (r *BookRepository) searchQueryAndArgsForLibrary(query string, limit, offset int, libraryID int64) (string, []any) {
	limit, offset = normalizePagination(limit, offset)

	switch r.db.Dialect().Name() {
	case dialect.NamePostgres:
		libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", libraryID)
		return postgresBookSearchQuery(libraryWhere), append(append([]any{query}, libraryArgs...), limit, offset)
	default:
		libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", libraryID)
		return sqliteBookSearchQuery(libraryWhere), append(append([]any{sanitizeFTSQuery(query)}, libraryArgs...), limit, offset)
	}
}

func postgresBookSearchQuery(extraWhere string) string {
	return `WITH q AS (
					SELECT plainto_tsquery('simple', ?) AS ts_query
				)
				SELECT ` + bookSelectColumnsAliased + `
				FROM books b
				CROSS JOIN q
				WHERE b.search_vector @@ q.ts_query
				` + extraWhere + `
				ORDER BY ts_rank(b.search_vector, q.ts_query) DESC, b.id ASC
				LIMIT ? OFFSET ?`
}

func sqliteBookSearchQuery(extraWhere string) string {
	return `SELECT ` + bookSelectColumnsAliased + `
				FROM books_fts fts JOIN books b ON b.id = fts.rowid
			WHERE books_fts MATCH ?
			` + extraWhere + `
			ORDER BY rank, b.id ASC LIMIT ? OFFSET ?`
}

func libraryFilterSQL(column string, libraryID int64) (string, []any) {
	if libraryID <= 0 {
		return "", nil
	}
	if libraryID == models.DefaultLibraryID {
		return " AND (" + column + " = ? OR " + column + " = 0)", []any{libraryID}
	}
	return " AND " + column + " = ?", []any{libraryID}
}

func normalizedLibraryColumnSQL(column string) string {
	return "(CASE WHEN " + column + " = 0 THEN " + fmt.Sprint(models.DefaultLibraryID) + " ELSE " + column + " END)"
}

func libraryVisibleToUserCondition(libraryColumn string) string {
	libraryColumn = normalizedLibraryColumnSQL(libraryColumn)
	return `EXISTS (
							SELECT 1
							FROM library_memberships lm
							WHERE lm.library_id = ` + libraryColumn + `
						AND lm.user_id = ?
						AND lm.role IN (?, ?, ?)
						AND lm.revoked_at IS NULL
					)`
}

func libraryAdminVisibleToUserCondition(libraryColumn string) string {
	libraryColumn = normalizedLibraryColumnSQL(libraryColumn)
	return `EXISTS (
							SELECT 1
							FROM library_memberships lm
						WHERE lm.library_id = ` + libraryColumn + `
						AND lm.user_id = ?
						AND lm.role = ?
						AND lm.revoked_at IS NULL
					)`
}

func bookVisibleToUserCondition(libraryColumn string) string {
	return libraryVisibleToUserCondition(libraryColumn)
}

func appendLibraryVisibleToUserArgs(args []any, userID int64) []any {
	return append(args,
		userID,
		models.InvitationRoleLibraryAdmin,
		models.InvitationRoleContributor,
		models.InvitationRoleReader,
	)
}

func appendLibraryAdminVisibleToUserArgs(args []any, userID int64) []any {
	return append(args, userID, models.InvitationRoleLibraryAdmin)
}

func appendBookVisibleToUserArgs(args []any, userID int64) []any {
	return appendLibraryVisibleToUserArgs(args, userID)
}

// FindByWorkKey returns the book whose `work_key` column exactly matches the
// supplied key. Used by the cross-source dedupe path (PR-4 Workstream 4c):
// the ingest helper computes services.WorkKey for the incoming row, looks
// up any existing Book carrying the same key, and — on hit — attaches a
// new Edition to that Book rather than creating a duplicate.
//
// An empty key returns ErrNotFound without touching SQL — callers MUST
// treat "no work key" as "cannot dedupe" and skip straight to Create.
// Returns ErrNotFound when no matching row exists.
func (r *BookRepository) FindByWorkKey(ctx context.Context, workKey string) (*models.Book, error) {
	return r.findByWorkKey(ctx, 0, workKey)
}

// FindByWorkKeyInLibrary returns the matching book within one shared library.
func (r *BookRepository) FindByWorkKeyInLibrary(ctx context.Context, libraryID int64, workKey string) (*models.Book, error) {
	if err := requirePositiveLibraryID("book repository work-key lookup", libraryID); err != nil {
		return nil, err
	}
	return r.findByWorkKey(ctx, libraryID, workKey)
}

func (r *BookRepository) findByWorkKey(ctx context.Context, libraryID int64, workKey string) (*models.Book, error) {
	workKey = strings.TrimSpace(workKey)
	if workKey == "" {
		return nil, ErrNotFound
	}
	whereClause := "WHERE work_key = ?"
	args := []any{workKey}
	libraryWhere, libraryArgs := libraryFilterSQL("library_id", libraryID)
	whereClause += libraryWhere
	args = append(args, libraryArgs...)
	query := r.rewrite(`SELECT ` + bookSelectColumns + `
		FROM books
		` + whereClause + `
		ORDER BY id ASC
		LIMIT 1`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; workKey is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, args...)
	return scanBook(row)
}

// SetWorkKey stamps `work_key` on the given book row. The ingest path calls
// this immediately after Create (or after a work-key match returns a
// pre-existing book id whose work_key is still NULL from a pre-migration
// row). Idempotent on repeated calls with the same value.
func (r *BookRepository) SetWorkKey(ctx context.Context, bookID int64, workKey string) error {
	return r.setWorkKey(ctx, nil, bookID, workKey)
}

func (r *BookRepository) setWorkKey(ctx context.Context, tx *sql.Tx, bookID int64, workKey string) error {
	workKey = strings.TrimSpace(workKey)
	var val any
	if workKey != "" {
		val = workKey
	}
	query := r.rewrite(`UPDATE books SET work_key = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; workKey/bookID are still bound as parameters
	_, err := r.pickExecer(tx).ExecContext(ctx,
		query,
		val, bookID,
	)
	if err != nil {
		return fmt.Errorf("setting work_key on book %d: %w", bookID, err)
	}
	return nil
}

// StampWorkKeyIfUnset records a work key only when the book has no key.
func (r *BookRepository) StampWorkKeyIfUnset(ctx context.Context, bookID int64, workKey string) error {
	query := r.rewrite(`UPDATE books SET work_key = ? WHERE id = ? AND work_key IS NULL`)
	//#nosec G701 -- work key and book ID are bound parameters
	if _, err := r.db.Writer().ExecContext(ctx, query, workKey, bookID); err != nil {
		return fmt.Errorf("stamping work key on book %d: %w", bookID, err)
	}
	return nil
}

// BumpCoverGeneration increments `books.cover_generation` for the given
// book by exactly 1 in a single SQL statement. The bump is the cache-bust
// signal the frontend cover URL bakes into `?v=${updatedAt}.${gen}` so
// even no-op merges (apply where every field would be a wash) force the
// browser to re-fetch the cover image. Called by
// `internal/services/enrichment_apply.go::ApplyMergedToBook` on every
// invocation regardless of whether the row's other columns changed.
//
// The tx parameter is optional: pass a non-nil *sql.Tx to participate in
// a larger transaction (so a tx rollback rolls the bump back too), or
// nil to use the writer pool. Returns wrap-formatted errors so callers
// can `errors.Is(...)` the underlying SQL failure if needed.
func (r *BookRepository) BumpCoverGeneration(ctx context.Context, tx *sql.Tx, bookID int64) error {
	ex := r.pickExecer(tx)
	query := r.rewrite(`UPDATE books SET cover_generation = cover_generation + 1 WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	result, err := ex.ExecContext(ctx,
		query,
		bookID)
	if err != nil {
		return fmt.Errorf("bumping cover_generation on book %d: %w", bookID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("book %d: %w", bookID, ErrNotFound)
	}
	return nil
}

// UpdateMediaType sets an explicit classification without touching updated_at.
// An empty value becomes unknown. The books table validates other values.
func (r *BookRepository) UpdateMediaType(ctx context.Context, bookID int64, mediaType string) error {
	mt := strings.TrimSpace(mediaType)
	if mt == "" {
		mt = models.MediaTypeUnknown
	}
	query := r.rewrite(`UPDATE books SET media_type = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; mediaType/bookID are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		mt, bookID,
	)
	if err != nil {
		return fmt.Errorf("updating media_type on book %d: %w", bookID, err)
	}
	return nil
}

// RecomputeMediaTypeFromEditions classifies the current editions without
// changing the book's updated_at. Its transaction retries if EPUB publication
// changes the same book during classification.
func (r *BookRepository) RecomputeMediaTypeFromEditions(ctx context.Context, bookID int64) error {
	query := r.rewrite(`
		UPDATE books SET media_type = (
			SELECT CASE
				WHEN COUNT(*) = 0 THEN 'unknown'
				WHEN COUNT(CASE WHEN is_physical = 1 THEN 1 END) = COUNT(*) THEN 'physical'
				WHEN COUNT(CASE WHEN is_physical = 1 THEN 1 END) = 0 THEN 'digital'
				ELSE 'both'
			END
			FROM editions WHERE editions.book_id = books.id
		)
		WHERE id = ?`)
	_, err := withSerializableTx(ctx, r.db.Writer(), "classify book editions", func(tx *sql.Tx) (struct{}, error) {
		//#nosec G701 -- fixed, dialect-rewritten SQL with a bound book ID
		_, err := tx.ExecContext(ctx, query, bookID)
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("classifying editions for book %d: %w", bookID, err)
	}
	return nil
}

// FindByISBN returns the book whose identifiers table contains a matching
// isbn10 or isbn13 row. ISBN is normalized (all dashes and whitespace
// stripped) before the lookup so callers can pass either "978-0-306-
// 40615-7" or "9780306406157" and get the same result. Returns
// ErrNotFound when no match exists.
//
// This is the dedupe primitive that one-shot importers (LibraryThing TSV,
// CSV, JSON) call before issuing Create so re-importing the same export
// does not produce duplicate book rows.
func (r *BookRepository) FindByISBN(ctx context.Context, isbn string) (*models.Book, error) {
	return r.findByISBN(ctx, 0, isbn)
}

// FindByISBNInLibrary returns the matching ISBN book within one shared library.
func (r *BookRepository) FindByISBNInLibrary(ctx context.Context, libraryID int64, isbn string) (*models.Book, error) {
	if err := requirePositiveLibraryID("book repository ISBN lookup", libraryID); err != nil {
		return nil, err
	}
	return r.findByISBN(ctx, libraryID, isbn)
}

func (r *BookRepository) findByISBN(ctx context.Context, libraryID int64, isbn string) (*models.Book, error) {
	norm := normalizeISBN(isbn)
	if norm == "" {
		return nil, ErrNotFound
	}
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", libraryID)
	query := r.rewrite(`SELECT ` + bookSelectColumnsAliased + `
		FROM books b
		JOIN identifiers i ON i.book_id = b.id
		WHERE i.type IN ('isbn10','isbn13') AND i.value = ?
		` + libraryWhere + `
		ORDER BY b.id ASC
		LIMIT 1`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ISBN is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, append([]any{norm}, libraryArgs...)...)
	return scanBook(row)
}

// FindByTitleAndAuthor returns the first book whose normalized title and
// any linked author's normalized name both match the supplied values.
// Normalization lower-cases and collapses internal whitespace so
// "The Great Gatsby" / "the great  gatsby" dedupe. Returns ErrNotFound
// when no match exists.
func (r *BookRepository) FindByTitleAndAuthor(ctx context.Context, title, authorName string) (*models.Book, error) {
	return r.findByTitleAndAuthor(ctx, 0, title, authorName)
}

// FindByTitleAndAuthorInLibrary returns the matching title+author book within one shared library.
func (r *BookRepository) FindByTitleAndAuthorInLibrary(ctx context.Context, libraryID int64, title, authorName string) (*models.Book, error) {
	if err := requirePositiveLibraryID("book repository title+author lookup", libraryID); err != nil {
		return nil, err
	}
	return r.findByTitleAndAuthor(ctx, libraryID, title, authorName)
}

func (r *BookRepository) findByTitleAndAuthor(ctx context.Context, libraryID int64, title, authorName string) (*models.Book, error) {
	normTitle := normalizeForMatch(title)
	normAuthor := normalizeForMatch(authorName)
	if normTitle == "" || normAuthor == "" {
		return nil, ErrNotFound
	}
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", libraryID)
	query := r.rewrite(`SELECT ` + bookSelectColumnsAliased + `
		FROM books b
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors      a  ON a.id = ba.author_id
		WHERE LOWER(TRIM(b.title)) = ?
		  AND LOWER(TRIM(a.name))  = ?
		` + libraryWhere + `
		ORDER BY b.id ASC
		LIMIT 1`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; title/author values are still bound as parameters
	row := r.db.Reader().QueryRowContext(ctx, query, append([]any{normTitle, normAuthor}, libraryArgs...)...)
	return scanBook(row)
}

// FindByFuzzyTitleAndAuthor returns the best high-confidence fuzzy
// title+author match for dedupe callers. It is intentionally separate from
// Search: this path is a last-resort identity fallback after work key, ISBN,
// and exact title+author matching have all missed.
func (r *BookRepository) FindByFuzzyTitleAndAuthor(ctx context.Context, title, authorName string) (*models.Book, error) {
	input := newFuzzyTitleAuthorInput(title, authorName)
	return r.findByFuzzyTitleAndAuthor(ctx, input)
}

// FindByFuzzyTitleAndAuthorInLibrary returns the best fuzzy title+author match within one shared library.
func (r *BookRepository) FindByFuzzyTitleAndAuthorInLibrary(ctx context.Context, libraryID int64, title, authorName string) (*models.Book, error) {
	if err := requirePositiveLibraryID("book repository fuzzy title+author lookup", libraryID); err != nil {
		return nil, err
	}
	input := newFuzzyTitleAuthorInput(title, authorName)
	input.libraryID = libraryID
	return r.findByFuzzyTitleAndAuthor(ctx, input)
}

func (r *BookRepository) findByFuzzyTitleAndAuthor(ctx context.Context, input fuzzyTitleAuthorInput) (*models.Book, error) {
	if !input.usable() {
		return nil, ErrNotFound
	}

	return findBestFuzzyTitleAuthorMatch(
		ctx,
		input,
		r.db.Dialect().Name(),
		r.postgresTrigramTitleAuthorCandidates,
		r.genericFuzzyTitleAuthorCandidates,
	)
}

type fuzzyTitleAuthorCandidateProvider func(context.Context, fuzzyTitleAuthorInput) ([]bookTitleAuthorCandidate, error)

func findBestFuzzyTitleAuthorMatch(
	ctx context.Context,
	input fuzzyTitleAuthorInput,
	dialectName string,
	postgresTrigramCandidates fuzzyTitleAuthorCandidateProvider,
	genericCandidates fuzzyTitleAuthorCandidateProvider,
) (*models.Book, error) {
	if dialectName == dialect.NamePostgres {
		candidates, err := postgresTrigramCandidates(ctx, input)
		if err == nil {
			if book, found := bestFuzzyTitleAuthorMatch(input, candidates); found {
				return book, nil
			}
			// pg_trgm is only a fast prefilter. If its threshold misses or its
			// candidates fail final Go scoring, continue into the indexed
			// title-search-vector path before declaring no match.
		} else if !isPostgresTrigramUnavailable(err) {
			return nil, err
		}
	}

	candidates, err := genericCandidates(ctx, input)
	if err != nil {
		return nil, err
	}
	if book, found := bestFuzzyTitleAuthorMatch(input, candidates); found {
		return book, nil
	}
	return nil, ErrNotFound
}

func (r *BookRepository) postgresTrigramTitleAuthorCandidates(ctx context.Context, input fuzzyTitleAuthorInput) ([]bookTitleAuthorCandidate, error) {
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", input.libraryID)
	args := []any{
		input.normalizedTitle,
		input.normalizedAuthor,
	}
	args = append(args, libraryArgs...)
	args = append(args,
		postgresTrigramCandidateMinSimilarity,
		postgresTrigramCandidateMinSimilarity,
		postgresTrigramCandidateLimit,
	)
	query := r.rewrite(`WITH q AS (
			SELECT lower(?) AS title, lower(?) AS author
		)
		SELECT ` + bookSelectColumnsAliased + `, a.name
		FROM books b
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors      a  ON a.id = ba.author_id
		CROSS JOIN q
		CROSS JOIN LATERAL (
			SELECT similarity(lower(b.title), q.title) AS title_similarity,
			       similarity(lower(a.name), q.author) AS author_similarity
		) s
		WHERE lower(b.title) % q.title
		  AND lower(a.name) % q.author
		` + libraryWhere + `
		  AND s.title_similarity >= ?
		  AND s.author_similarity >= ?
		ORDER BY ((s.title_similarity * 0.6) + (s.author_similarity * 0.4)) DESC, b.id ASC
		LIMIT ?`)
	//#nosec G701 -- query is repository-owned Postgres SQL passed through the fixed dialect placeholder rewriter; fuzzy lookup values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("finding fuzzy title+author candidates with pg_trgm: %w", err)
	}
	defer rows.Close()

	candidates, err := scanBookTitleAuthorCandidates(rows)
	if err != nil {
		return nil, err
	}
	return candidates, nil
}

func (r *BookRepository) genericFuzzyTitleAuthorCandidates(ctx context.Context, input fuzzyTitleAuthorInput) ([]bookTitleAuthorCandidate, error) {
	query, args, ok := r.genericFuzzyTitleAuthorCandidateQueryAndArgs(input)
	if !ok {
		return nil, nil
	}

	started := time.Now()
	titleCandidates, err := r.queryGenericFuzzyTitleAuthorCandidates(ctx, query, args, "title")
	if err != nil {
		return nil, err
	}
	r.logGenericFuzzyTitleAuthorCandidates(input, len(titleCandidates), len(titleCandidates), 0, false, time.Since(started))
	return titleCandidates, nil
}

func (r *BookRepository) queryGenericFuzzyTitleAuthorCandidates(ctx context.Context, query string, args []any, stage string) ([]bookTitleAuthorCandidate, error) {
	query = r.rewrite(query)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fuzzy candidate fragments and passed through the fixed dialect placeholder rewriter; fuzzy values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("finding fuzzy title+author %s candidates: %w", stage, err)
	}
	defer rows.Close()

	candidates, err := scanBookTitleAuthorCandidates(rows)
	if err != nil {
		return nil, err
	}
	return candidates, nil
}

func (r *BookRepository) genericFuzzyTitleAuthorCandidateQueryAndArgs(input fuzzyTitleAuthorInput) (string, []any, bool) {
	switch r.db.Dialect().Name() {
	case dialect.NameSQLite:
		return sqliteFuzzyTitleAuthorCandidateQueryAndArgs(input)
	case dialect.NamePostgres:
		return postgresSearchVectorTitleAuthorCandidateQueryAndArgs(input)
	default:
		return portableFuzzyTitleAuthorCandidateQueryAndArgs(input)
	}
}

func sqliteFuzzyTitleAuthorCandidateQueryAndArgs(input fuzzyTitleAuthorInput) (string, []any, bool) {
	titlePrefixes := fuzzyCandidateTokenPrefixes(input.normalizedTitle)
	authorPrefixes := fuzzyCandidateTokenPrefixes(input.normalizedAuthor)
	if len(titlePrefixes) == 0 || len(authorPrefixes) == 0 {
		return "", nil, false
	}

	args := make([]any, 0)
	args = append(args, sqliteFTSPrefixQuery("title", titlePrefixes))
	args = append(args, sqliteFTSPrefixQuery("name", authorPrefixes))
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", input.libraryID)
	args = append(args, libraryArgs...)
	args = appendFuzzyCandidateLengthOrderArgs(args, input)
	args = append(args, genericFuzzyCandidateLimit)

	query := `SELECT ` + bookSelectColumnsAliased + `, a.name
		FROM books_title_fuzzy_fts
		JOIN books b ON b.id = books_title_fuzzy_fts.rowid
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors      a  ON a.id = ba.author_id
		JOIN authors_fuzzy_fts ON authors_fuzzy_fts.rowid = a.id
		WHERE books_title_fuzzy_fts MATCH ?
		  AND authors_fuzzy_fts MATCH ?
		` + libraryWhere + `
		ORDER BY bm25(books_title_fuzzy_fts) ASC,
		         bm25(authors_fuzzy_fts) ASC,
		         ABS(LENGTH(b.title) - ?) ASC,
		         ABS(LENGTH(a.name) - ?) ASC,
		         b.id ASC,
		         a.id ASC
		LIMIT ?`
	return query, args, true
}

func postgresSearchVectorTitleAuthorCandidateQueryAndArgs(input fuzzyTitleAuthorInput) (string, []any, bool) {
	titlePrefixes := fuzzyCandidateTokenPrefixes(input.normalizedTitle)
	authorPrefixes := fuzzyCandidateTokenPrefixes(input.normalizedAuthor)
	if len(titlePrefixes) == 0 || len(authorPrefixes) == 0 {
		return "", nil, false
	}

	args := make([]any, 0)
	args = append(args, postgresTSPrefixQuery(titlePrefixes))
	args = append(args, postgresTSPrefixQuery(authorPrefixes))
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", input.libraryID)
	args = append(args, libraryArgs...)
	args = appendFuzzyCandidateLengthOrderArgs(args, input)
	args = append(args, genericFuzzyCandidateLimit)

	query := `WITH q AS (
			SELECT to_tsquery('simple', ?) AS title_query,
			       to_tsquery('simple', ?) AS author_query
		)
		SELECT ` + bookSelectColumnsAliased + `, a.name
		FROM books b
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors      a  ON a.id = ba.author_id
		CROSS JOIN q
		WHERE b.title_search_vector @@ q.title_query
		  AND a.name_search_vector @@ q.author_query
		` + libraryWhere + `
		ORDER BY ts_rank(b.title_search_vector, q.title_query) DESC,
		         ts_rank(a.name_search_vector, q.author_query) DESC,
		         ABS(LENGTH(b.title) - ?) ASC,
		         ABS(LENGTH(a.name) - ?) ASC,
		         b.id ASC,
		         a.id ASC
		LIMIT ?`
	return query, args, true
}

func portableFuzzyTitleAuthorCandidateQueryAndArgs(input fuzzyTitleAuthorInput) (string, []any, bool) {
	titlePatterns := fuzzyCandidateLikePatterns(input.normalizedTitle)
	authorPatterns := fuzzyCandidateLikePatterns(input.normalizedAuthor)
	if len(titlePatterns) == 0 || len(authorPatterns) == 0 {
		return "", nil, false
	}

	titleWhere, titleWhereArgs := fuzzyLikeAnySQL("LOWER(b.title)", titlePatterns)
	authorWhere, authorWhereArgs := fuzzyLikeAnySQL("LOWER(a.name)", authorPatterns)
	titleRank, titleRankArgs := fuzzyLikeRankSQL("LOWER(b.title)", titlePatterns)
	authorRank, authorRankArgs := fuzzyLikeRankSQL("LOWER(a.name)", authorPatterns)

	args := make([]any, 0)
	args = append(args, titleWhereArgs...)
	args = append(args, authorWhereArgs...)
	libraryWhere, libraryArgs := libraryFilterSQL("b.library_id", input.libraryID)
	args = append(args, libraryArgs...)
	args = append(args, titleRankArgs...)
	args = append(args, authorRankArgs...)
	args = appendFuzzyCandidateLengthOrderArgs(args, input)
	args = append(args, genericFuzzyCandidateLimit)

	query := `SELECT ` + bookSelectColumnsAliased + `, a.name
		FROM books b
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors      a  ON a.id = ba.author_id
		WHERE ` + titleWhere + `
		  AND ` + authorWhere + `
		` + libraryWhere + `
		ORDER BY (` + titleRank + ` + ` + authorRank + `) DESC,
		         ABS(LENGTH(b.title) - ?) ASC,
		         ABS(LENGTH(a.name) - ?) ASC,
		         b.id ASC,
		         a.id ASC
		LIMIT ?`
	return query, args, true
}

func appendFuzzyCandidateLengthOrderArgs(args []any, input fuzzyTitleAuthorInput) []any {
	return append(args, runeLen(input.normalizedTitle), runeLen(input.normalizedAuthor))
}

func sqliteFTSPrefixQuery(column string, prefixes []string) string {
	terms := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		terms = append(terms, column+":"+prefix+"*")
	}
	return strings.Join(terms, " OR ")
}

func postgresTSPrefixQuery(prefixes []string) string {
	terms := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		terms = append(terms, prefix+":*")
	}
	return strings.Join(terms, " | ")
}

func fuzzyLikeAnySQL(expr string, patterns []string) (string, []any) {
	clauses := make([]string, 0, len(patterns))
	args := make([]any, 0, len(patterns))
	for _, pattern := range patterns {
		clauses = append(clauses, expr+" LIKE ?")
		args = append(args, pattern)
	}
	return "(" + strings.Join(clauses, " OR ") + ")", args
}

func fuzzyLikeRankSQL(expr string, patterns []string) (string, []any) {
	terms := make([]string, 0, len(patterns))
	args := make([]any, 0, len(patterns))
	for _, pattern := range patterns {
		terms = append(terms, "CASE WHEN "+expr+" LIKE ? THEN 1 ELSE 0 END")
		args = append(args, pattern)
	}
	return "(" + strings.Join(terms, " + ") + ")", args
}

func fuzzyCandidateLikePatterns(normalized string) []string {
	return fuzzyCandidateLikePatternsFromPrefixes(fuzzyCandidateTokenPrefixes(normalized))
}

func fuzzyCandidateLikePatternsFromPrefixes(prefixes []string) []string {
	patterns := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		patterns = append(patterns, "%"+prefix+"%")
	}
	return patterns
}

func fuzzyCandidateTokenPrefixes(normalized string) []string {
	seen := make(map[string]struct{})
	prefixes := make([]string, 0, 4)
	for _, token := range strings.Fields(normalized) {
		prefix := fuzzyCandidateTokenPrefix(token)
		if prefix == "" {
			continue
		}
		if _, exists := seen[prefix]; exists {
			continue
		}
		seen[prefix] = struct{}{}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

func fuzzyCandidateTokenPrefix(token string) string {
	if runeLen(token) < genericFuzzyCandidateMinTokenRunes {
		return ""
	}
	if allASCIIDigits(token) || runeLen(token) <= genericFuzzyCandidateFullTokenRunes {
		return token
	}
	return firstRunes(token, genericFuzzyCandidatePrefixRunes)
}

func firstRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	for idx := range s {
		if n == 0 {
			return s[:idx]
		}
		n--
	}
	return s
}

func allASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (r *BookRepository) logGenericFuzzyTitleAuthorCandidates(input fuzzyTitleAuthorInput, candidateCount, titleCandidateCount, fallbackCandidateCount int, fallbackUsed bool, elapsed time.Duration) {
	if r.db == nil || r.db.logger == nil || r.db.Dialect() == nil {
		return
	}
	r.db.logger.Debug("db: fuzzy title+author generic candidates",
		slog.String("dialect", r.db.Dialect().Name()),
		slog.Int("candidates", candidateCount),
		slog.Int("limit", genericFuzzyCandidateLimit),
		slog.Bool("limit_hit", titleCandidateCount >= genericFuzzyCandidateLimit || fallbackCandidateCount >= genericFuzzyCandidateLimit),
		slog.Int("title_candidates", titleCandidateCount),
		slog.Bool("fallback_used", fallbackUsed),
		slog.Int("fallback_candidates", fallbackCandidateCount),
		slog.Int("title_tokens", len(strings.Fields(input.normalizedTitle))),
		slog.Int("author_tokens", len(strings.Fields(input.normalizedAuthor))),
		slog.Duration("elapsed", elapsed),
	)
}

func isPostgresTrigramUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlstate 42883") ||
		(strings.Contains(msg, "function similarity") && strings.Contains(msg, "does not exist"))
}

const (
	fuzzyDedupeMinTitleRunes         = 6
	fuzzyDedupeMinAuthorRunes        = 6
	fuzzyDedupeMinTitleSimilarity    = 0.86
	fuzzyDedupeMinAuthorSimilarity   = 0.91
	fuzzyDedupeMinCombinedSimilarity = 0.90
	fuzzyDedupeReorderedTokenMax     = 0.85

	postgresTrigramCandidateLimit         = 50
	postgresTrigramCandidateMinSimilarity = 0.30

	genericFuzzyCandidateLimit          = 250
	genericFuzzyCandidateMinTokenRunes  = 2
	genericFuzzyCandidateFullTokenRunes = 3
	genericFuzzyCandidatePrefixRunes    = 2
)

type fuzzyTitleAuthorInput struct {
	normalizedTitle  string
	normalizedAuthor string
	libraryID        int64
}

func newFuzzyTitleAuthorInput(title, author string) fuzzyTitleAuthorInput {
	return fuzzyTitleAuthorInput{
		normalizedTitle:  normalizeForFuzzyMatch(title),
		normalizedAuthor: normalizeForFuzzyMatch(author),
	}
}

func (input fuzzyTitleAuthorInput) usable() bool {
	return runeLen(input.normalizedTitle) >= fuzzyDedupeMinTitleRunes &&
		runeLen(input.normalizedAuthor) >= fuzzyDedupeMinAuthorRunes
}

type bookTitleAuthorCandidate struct {
	book       *models.Book
	authorName string
}

func bestFuzzyTitleAuthorMatch(input fuzzyTitleAuthorInput, candidates []bookTitleAuthorCandidate) (*models.Book, bool) {
	var best *models.Book
	var bestScore float64
	for _, candidate := range candidates {
		if candidate.book == nil {
			continue
		}
		titleScore := fuzzyTextSimilarity(input.normalizedTitle, normalizeForFuzzyMatch(candidate.book.Title))
		authorScore := fuzzyTextSimilarity(input.normalizedAuthor, normalizeForFuzzyMatch(candidate.authorName))
		combined := titleScore*0.6 + authorScore*0.4
		if titleScore < fuzzyDedupeMinTitleSimilarity ||
			authorScore < fuzzyDedupeMinAuthorSimilarity ||
			combined < fuzzyDedupeMinCombinedSimilarity {
			continue
		}
		if best == nil || combined > bestScore || (combined == bestScore && candidate.book.ID < best.ID) {
			bookCopy := *candidate.book
			best = &bookCopy
			bestScore = combined
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

func scanBookTitleAuthorCandidates(rows *sql.Rows) ([]bookTitleAuthorCandidate, error) {
	var candidates []bookTitleAuthorCandidate
	for rows.Next() {
		var b models.Book
		var buf bookScanBuffer
		var authorName string
		targets := append(buf.targets(&b), &authorName)
		if err := rows.Scan(targets...); err != nil {
			return nil, fmt.Errorf("scanning fuzzy title+author candidate row: %w", err)
		}
		buf.applyTo(&b)
		bookCopy := b
		candidates = append(candidates, bookTitleAuthorCandidate{book: &bookCopy, authorName: authorName})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating fuzzy title+author candidate rows: %w", err)
	}
	return candidates, nil
}

func normalizeForFuzzyMatch(raw string) string {
	if raw == "" {
		return ""
	}
	decomposed := norm.NFKD.String(raw)
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		switch {
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func fuzzyTextSimilarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	aTokens := strings.Fields(a)
	bTokens := strings.Fields(b)
	edit := damerauLevenshteinSimilarity(a, b)
	if hasConflictingShortIdentityTokens(aTokens, bTokens) && edit > fuzzyDedupeReorderedTokenMax {
		edit = fuzzyDedupeReorderedTokenMax
	}
	jaccard := tokenJaccardSimilarity(aTokens, bTokens)
	if jaccard > edit {
		return jaccard
	}
	return edit
}

func damerauLevenshteinSimilarity(a, b string) float64 {
	ar := []rune(a)
	br := []rune(b)
	maxLen := len(ar)
	if len(br) > maxLen {
		maxLen = len(br)
	}
	if maxLen == 0 {
		return 1
	}
	distance := damerauLevenshteinDistance(ar, br)
	return 1 - float64(distance)/float64(maxLen)
}

func damerauLevenshteinDistance(a, b []rune) int {
	rows := len(a) + 1
	cols := len(b) + 1
	dp := make([][]int, rows)
	for i := range dp {
		dp[i] = make([]int, cols)
		dp[i][0] = i
	}
	for j := 0; j < cols; j++ {
		dp[0][j] = j
	}
	for i := 1; i < rows; i++ {
		for j := 1; j < cols; j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			dp[i][j] = minInt(
				dp[i-1][j]+1,
				dp[i][j-1]+1,
				dp[i-1][j-1]+cost,
			)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				dp[i][j] = minInt(dp[i][j], dp[i-2][j-2]+1)
			}
		}
	}
	return dp[len(a)][len(b)]
}

func tokenJaccardSimilarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	aCounts := make(map[string]int, len(a))
	for _, token := range a {
		aCounts[token]++
	}
	bCounts := make(map[string]int, len(b))
	for _, token := range b {
		bCounts[token]++
	}

	intersection, union := 0, 0
	for token, aCount := range aCounts {
		bCount := bCounts[token]
		if aCount < bCount {
			intersection += aCount
			union += bCount
		} else {
			intersection += bCount
			union += aCount
		}
		delete(bCounts, token)
	}
	for _, bCount := range bCounts {
		union += bCount
	}
	if union == 0 {
		return 0
	}
	score := float64(intersection) / float64(union)
	if score > 1 {
		score = 1
	}
	if score == 1 && !sameTokenSequence(a, b) {
		return fuzzyDedupeReorderedTokenMax
	}
	return score
}

func hasConflictingShortIdentityTokens(a, b []string) bool {
	aCounts := make(map[string]int, len(a))
	for _, token := range a {
		aCounts[token]++
	}
	bCounts := make(map[string]int, len(b))
	for _, token := range b {
		bCounts[token]++
	}

	aHasShortMismatch := false
	for token, aCount := range aCounts {
		if aCount > bCounts[token] && isShortIdentityToken(token) {
			aHasShortMismatch = true
			break
		}
	}
	if !aHasShortMismatch {
		return false
	}
	for token, bCount := range bCounts {
		if bCount > aCounts[token] && isShortIdentityToken(token) {
			return true
		}
	}
	return false
}

func isShortIdentityToken(token string) bool {
	if token == "" {
		return false
	}
	if runeLen(token) <= 3 {
		return true
	}
	allDigits := true
	for _, r := range token {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	return allDigits
}

func sameTokenSequence(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func runeLen(s string) int {
	return len([]rune(s))
}

func minInt(v int, rest ...int) int {
	min := v
	for _, candidate := range rest {
		if candidate < min {
			min = candidate
		}
	}
	return min
}

// normalizeISBN strips dashes and whitespace from an ISBN so
// "978-0-306-40615-7" and "9780306406157" canonicalize identically. Empty
// or non-ISBN input returns "".
func normalizeISBN(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '-' || r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// normalizeForMatch is the shared title/author canonicaliser used by
// FindByTitleAndAuthor. It lower-cases and collapses interior whitespace.
func normalizeForMatch(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(strings.Join(strings.Fields(trimmed), " "))
}

// bookScanBuffer holds the sql.Null* wrappers needed to scan every nullable
// books-table column into a *models.Book. Kept as a struct (instead of a dozen
// loose locals) so scanBook and scanBookRows share the exact same field-by-
// field mapping — any future column addition needs one edit here plus one in
// bookSelectColumns.
type bookScanBuffer struct {
	subtitle, description, language, pubDate sql.NullString
	coverPath, summary, coverURL             sql.NullString
	pageCount, publisherID, seriesID         sql.NullInt64
	rating, seriesPosition                   sql.NullFloat64
}

// targets returns the Scan argument list in the exact order declared by
// bookSelectColumns. Non-nullable fields (id, library_id, title, source,
// timestamps, cover_generation) are written directly into the destination Book;
// nullable fields are unwrapped by applyTo.
func (buf *bookScanBuffer) targets(b *models.Book) []any {
	return []any{
		&b.ID, &b.LibraryID, &b.Title, &buf.subtitle, &buf.description, &buf.pageCount,
		&buf.language, &buf.pubDate, &buf.coverPath,
		&buf.summary, &buf.rating, &buf.coverURL,
		&buf.publisherID, &buf.seriesID, &buf.seriesPosition,
		&b.Source, &b.MediaType, &b.CreatedAt, &b.UpdatedAt,
		&b.CoverGeneration,
	}
}

// applyTo copies the scanned null-wrapped values into the target Book.
// Pointer fields are nil when the underlying column was NULL, non-nil (and
// preserving 0 as a legitimate value) otherwise.
func (buf *bookScanBuffer) applyTo(b *models.Book) {
	b.LibraryID = models.NormalizeLibraryIDForRead(b.LibraryID)
	b.Subtitle = buf.subtitle.String
	b.Description = buf.description.String
	b.PageCount = 0
	if buf.pageCount.Valid {
		b.PageCount = int(buf.pageCount.Int64)
	}
	b.Language = buf.language.String
	b.PublicationDate = buf.pubDate.String
	b.CoverImagePath = buf.coverPath.String
	b.Summary = buf.summary.String
	if buf.rating.Valid {
		v := buf.rating.Float64
		b.Rating = &v
	}
	b.CoverImageURL = buf.coverURL.String
	if buf.publisherID.Valid {
		v := buf.publisherID.Int64
		b.PublisherID = &v
	}
	if buf.seriesID.Valid {
		v := buf.seriesID.Int64
		b.SeriesID = &v
	}
	if buf.seriesPosition.Valid {
		v := buf.seriesPosition.Float64
		b.SeriesPosition = &v
	}
}

// scanBook scans a single book from a *sql.Row.
func scanBook(row *sql.Row) (*models.Book, error) {
	var b models.Book
	var buf bookScanBuffer
	err := row.Scan(buf.targets(&b)...)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning book: %w", err)
	}
	buf.applyTo(&b)
	return &b, nil
}

// scanBookRows scans a single book from *sql.Rows.
func scanBookRows(rows *sql.Rows) (*models.Book, error) {
	var b models.Book
	var buf bookScanBuffer
	if err := rows.Scan(buf.targets(&b)...); err != nil {
		return nil, fmt.Errorf("scanning book row: %w", err)
	}
	buf.applyTo(&b)
	return &b, nil
}

// GetBookAuthors returns all authors linked to a book.
func (r *BookRepository) GetBookAuthors(ctx context.Context, bookID int64) ([]models.BookAuthor, error) {
	query := r.rewrite(`SELECT book_id, author_id, role FROM book_authors WHERE book_id = ? ORDER BY role, author_id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing book authors: %w", err)
	}
	defer rows.Close()

	var authors []models.BookAuthor
	for rows.Next() {
		var ba models.BookAuthor
		if err := rows.Scan(&ba.BookID, &ba.AuthorID, &ba.Role); err != nil {
			return nil, fmt.Errorf("scanning book author row: %w", err)
		}
		authors = append(authors, ba)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating book author rows: %w", err)
	}
	return authors, nil
}

// GetBookAuthorsByBookIDs returns author links for the supplied books, grouped
// by book ID.
func (r *BookRepository) GetBookAuthorsByBookIDs(ctx context.Context, bookIDs []int64) (map[int64][]models.BookAuthor, error) {
	out := make(map[int64][]models.BookAuthor, len(bookIDs))
	for _, bookID := range bookIDs {
		out[bookID] = []models.BookAuthor{}
	}
	bookIDs = uniqueInt64s(bookIDs)
	if len(bookIDs) == 0 {
		return out, nil
	}
	if err := forEachInt64Batch(bookIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.rewrite(`
			SELECT book_id, author_id, role
			FROM book_authors
			WHERE book_id IN (` + placeholders + `)
			ORDER BY book_id, role, author_id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every book id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing book authors by book ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var ba models.BookAuthor
			if err := rows.Scan(&ba.BookID, &ba.AuthorID, &ba.Role); err != nil {
				return fmt.Errorf("scanning book author row by book ids: %w", err)
			}
			out[ba.BookID] = append(out[ba.BookID], ba)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating book author rows by book ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SetBookAuthors replaces all author links for a book.
func (r *BookRepository) SetBookAuthors(ctx context.Context, bookID int64, authorIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	deleteQuery := r.rewrite(`DELETE FROM book_authors WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	if _, err := tx.ExecContext(ctx, deleteQuery, bookID); err != nil {
		return fmt.Errorf("deleting book authors: %w", err)
	}

	insertQuery := r.rewrite(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		insertQuery)
	if err != nil {
		return fmt.Errorf("preparing book_authors insert: %w", err)
	}
	defer stmt.Close()

	for _, authorID := range authorIDs {
		if _, err := stmt.ExecContext(ctx, bookID, authorID); err != nil {
			return fmt.Errorf("inserting book author: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing book authors: %w", err)
	}
	return nil
}

// GetBookCategories returns all category IDs linked to a book.
func (r *BookRepository) GetBookCategories(ctx context.Context, bookID int64) ([]int64, error) {
	query := r.rewrite(`SELECT category_id FROM book_categories WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing book categories: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning book category row: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating book category rows: %w", err)
	}
	return ids, nil
}

// GetBookCategoriesByBookIDs returns category IDs for the supplied books,
// grouped by book ID.
func (r *BookRepository) GetBookCategoriesByBookIDs(ctx context.Context, bookIDs []int64) (map[int64][]int64, error) {
	out := make(map[int64][]int64, len(bookIDs))
	for _, bookID := range bookIDs {
		out[bookID] = []int64{}
	}
	bookIDs = uniqueInt64s(bookIDs)
	if len(bookIDs) == 0 {
		return out, nil
	}
	if err := forEachInt64Batch(bookIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.rewrite(`
			SELECT book_id, category_id
			FROM book_categories
			WHERE book_id IN (` + placeholders + `)
			ORDER BY book_id, category_id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every book id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing book categories by book ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var bookID, categoryID int64
			if err := rows.Scan(&bookID, &categoryID); err != nil {
				return fmt.Errorf("scanning book category row by book ids: %w", err)
			}
			out[bookID] = append(out[bookID], categoryID)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating book category rows by book ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SetBookCategories replaces all category links for a book.
func (r *BookRepository) SetBookCategories(ctx context.Context, bookID int64, categoryIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	deleteQuery := r.rewrite(`DELETE FROM book_categories WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	if _, err := tx.ExecContext(ctx, deleteQuery, bookID); err != nil {
		return fmt.Errorf("deleting book categories: %w", err)
	}

	insertQuery := r.rewrite(`INSERT INTO book_categories (book_id, category_id) VALUES (?, ?)`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		insertQuery)
	if err != nil {
		return fmt.Errorf("preparing book_categories insert: %w", err)
	}
	defer stmt.Close()

	for _, categoryID := range categoryIDs {
		if _, err := stmt.ExecContext(ctx, bookID, categoryID); err != nil {
			return fmt.Errorf("inserting book category: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing book categories: %w", err)
	}
	return nil
}

// GetBookTags returns all tag IDs linked to a book.
func (r *BookRepository) GetBookTags(ctx context.Context, bookID int64) ([]int64, error) {
	query := r.rewrite(`SELECT tag_id FROM book_tags WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing book tags: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning book tag row: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating book tag rows: %w", err)
	}
	return ids, nil
}

// GetBookTagsByBookIDs returns tag IDs for the supplied books, grouped by book
// ID.
func (r *BookRepository) GetBookTagsByBookIDs(ctx context.Context, bookIDs []int64) (map[int64][]int64, error) {
	out := make(map[int64][]int64, len(bookIDs))
	for _, bookID := range bookIDs {
		out[bookID] = []int64{}
	}
	bookIDs = uniqueInt64s(bookIDs)
	if len(bookIDs) == 0 {
		return out, nil
	}
	if err := forEachInt64Batch(bookIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.rewrite(`
			SELECT book_id, tag_id
			FROM book_tags
			WHERE book_id IN (` + placeholders + `)
			ORDER BY book_id, tag_id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every book id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing book tags by book ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var bookID, tagID int64
			if err := rows.Scan(&bookID, &tagID); err != nil {
				return fmt.Errorf("scanning book tag row by book ids: %w", err)
			}
			out[bookID] = append(out[bookID], tagID)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating book tag rows by book ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SetBookTags replaces all tag links for a book.
func (r *BookRepository) SetBookTags(ctx context.Context, bookID int64, tagIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	deleteQuery := r.rewrite(`DELETE FROM book_tags WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	if _, err := tx.ExecContext(ctx, deleteQuery, bookID); err != nil {
		return fmt.Errorf("deleting book tags: %w", err)
	}

	insertQuery := r.rewrite(`INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		insertQuery)
	if err != nil {
		return fmt.Errorf("preparing book_tags insert: %w", err)
	}
	defer stmt.Close()

	for _, tagID := range tagIDs {
		if _, err := stmt.ExecContext(ctx, bookID, tagID); err != nil {
			return fmt.Errorf("inserting book tag: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing book tags: %w", err)
	}
	return nil
}

// SetBookRelationships atomically replaces all author, category, and tag links for a book.
// Only author-role links are replaced; other roles (editor, illustrator, translator) are preserved.
func (r *BookRepository) SetBookRelationships(ctx context.Context, bookID int64, authorIDs, categoryIDs, tagIDs []int64) error {
	// Calibre can fill empty relationships during an initial attachment.
	// Both writers use serializable isolation so curation cannot merge with
	// a source fill after observing the same empty links.
	_, err := withSerializableTx(ctx, r.db.Writer(), "book relationships", func(tx *sql.Tx) (struct{}, error) {
		deleteAuthors := r.rewrite("DELETE FROM book_authors WHERE book_id = ? AND role = 'author'")
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
		if _, err := tx.ExecContext(ctx, deleteAuthors, bookID); err != nil {
			return struct{}{}, fmt.Errorf("deleting book authors: %w", err)
		}
		deleteCategories := r.rewrite("DELETE FROM book_categories WHERE book_id = ?")
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
		if _, err := tx.ExecContext(ctx, deleteCategories, bookID); err != nil {
			return struct{}{}, fmt.Errorf("deleting book categories: %w", err)
		}
		deleteTags := r.rewrite("DELETE FROM book_tags WHERE book_id = ?")
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
		if _, err := tx.ExecContext(ctx, deleteTags, bookID); err != nil {
			return struct{}{}, fmt.Errorf("deleting book tags: %w", err)
		}

		if err := r.insertBookAuthorLinks(ctx, tx, bookID, authorIDs); err != nil {
			return struct{}{}, err
		}
		if err := r.insertBookCategoryLinks(ctx, tx, bookID, categoryIDs); err != nil {
			return struct{}{}, err
		}
		if err := r.insertBookTagLinks(ctx, tx, bookID, tagIDs); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

// insertBookAuthorLinks prepares a single INSERT statement for book_authors
// (role='author') and executes it for every author id. The prepared statement
// is closed before the helper returns so the next helper can prepare its own
// without overlapping resources.
func (r *BookRepository) insertBookAuthorLinks(ctx context.Context, tx *sql.Tx, bookID int64, authorIDs []int64) error {
	if len(authorIDs) == 0 {
		return nil
	}
	query := r.rewrite("INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		query)
	if err != nil {
		return fmt.Errorf("preparing book_authors insert: %w", err)
	}
	defer stmt.Close()
	for _, aid := range authorIDs {
		if _, err := stmt.ExecContext(ctx, bookID, aid); err != nil {
			return fmt.Errorf("inserting book author %d: %w", aid, err)
		}
	}
	return nil
}

// insertBookCategoryLinks prepares a single INSERT statement for book_categories
// and executes it for every category id, closing the prepared statement before
// returning.
func (r *BookRepository) insertBookCategoryLinks(ctx context.Context, tx *sql.Tx, bookID int64, categoryIDs []int64) error {
	if len(categoryIDs) == 0 {
		return nil
	}
	query := r.rewrite("INSERT INTO book_categories (book_id, category_id) VALUES (?, ?)")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		query)
	if err != nil {
		return fmt.Errorf("preparing book_categories insert: %w", err)
	}
	defer stmt.Close()
	for _, cid := range categoryIDs {
		if _, err := stmt.ExecContext(ctx, bookID, cid); err != nil {
			return fmt.Errorf("inserting book category %d: %w", cid, err)
		}
	}
	return nil
}

// insertBookTagLinks prepares a single INSERT statement for book_tags and
// executes it for every tag id, closing the prepared statement before
// returning.
func (r *BookRepository) insertBookTagLinks(ctx context.Context, tx *sql.Tx, bookID int64, tagIDs []int64) error {
	if len(tagIDs) == 0 {
		return nil
	}
	query := r.rewrite("INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; link values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx,
		query)
	if err != nil {
		return fmt.Errorf("preparing book_tags insert: %w", err)
	}
	defer stmt.Close()
	for _, tid := range tagIDs {
		if _, err := stmt.ExecContext(ctx, bookID, tid); err != nil {
			return fmt.Errorf("inserting book tag %d: %w", tid, err)
		}
	}
	return nil
}

// nullString converts a Go string to sql.NullString for nullable TEXT columns.
func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// nullIntUnknownZero converts a Go int to sql.NullInt64 for nullable INTEGER
// columns where 0 means "unknown"/"unset".
func nullIntUnknownZero(n int) sql.NullInt64 {
	if n == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(n), Valid: true}
}

// nullIntPreserveZero converts a Go int to sql.NullInt64 while preserving
// 0 as an explicit, meaningful value.
func nullIntPreserveZero(n int) sql.NullInt64 {
	return sql.NullInt64{Int64: int64(n), Valid: true}
}

// nullFloat64Ptr converts a *float64 to sql.NullFloat64. A nil pointer maps to
// NULL; any non-nil value (including 0.0) round-trips. SeriesPosition uses this
// because a book can legitimately sit at position 0 (prequels).
func nullFloat64Ptr(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}
