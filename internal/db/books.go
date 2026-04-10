package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
)

// BookFilter contains optional filter parameters for listing books.
type BookFilter struct {
	CategoryID    *int64
	TagID         *int64
	Language      string
	ReadingStatus string
	Sort          string // "title", "-title", "created", "-created", "updated", "-updated"
}

// BookRepository provides database operations for books.
type BookRepository struct {
	db *DB
}

// NewBookRepository returns a BookRepository backed by the given DB.
func NewBookRepository(db *DB) *BookRepository {
	return &BookRepository{db: db}
}

// Create inserts a new book and returns its ID.
func (r *BookRepository) Create(ctx context.Context, book *models.Book) (int64, error) {
	if book.CreatedAt.Time.IsZero() {
		book.CreatedAt = models.Now()
	}
	if book.UpdatedAt.Time.IsZero() {
		book.UpdatedAt = models.Now()
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO books (title, subtitle, description, page_count, language, publication_date, cover_image_path, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		book.Title,
		nullString(book.Subtitle),
		nullString(book.Description),
		nullInt(book.PageCount),
		nullString(book.Language),
		nullString(book.PublicationDate),
		nullString(book.CoverImagePath),
		book.CreatedAt,
		book.UpdatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting book: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	book.ID = id
	return id, nil
}

// GetByID retrieves a single book by ID.
func (r *BookRepository) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, title, subtitle, description, page_count, language, publication_date, cover_image_path, created_at, updated_at
		FROM books WHERE id = ?`, id)

	b, err := scanBook(row)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// List retrieves books with pagination and optional filters. Returns the books and total count.
func (r *BookRepository) List(ctx context.Context, limit, offset int, filter BookFilter) ([]models.Book, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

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
		conditions = append(conditions, "b.language COLLATE NOCASE = ?")
		args = append(args, filter.Language)
	}
	if filter.ReadingStatus != "" {
		conditions = append(conditions, "rs.status = ?")
		args = append(args, filter.ReadingStatus)
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := "SELECT COUNT(*)" + fromClause.String() + whereClause
	var total int
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting books for list (limit=%d offset=%d sort=%q): %w", limit, offset, filter.Sort, err)
	}

	var query strings.Builder
	query.WriteString("SELECT b.id, b.title, b.subtitle, b.description, b.page_count, b.language, b.publication_date, b.cover_image_path, b.created_at, b.updated_at")
	query.WriteString(fromClause.String())
	query.WriteString(whereClause)

	switch filter.Sort {
	case "title":
		query.WriteString(" ORDER BY b.title COLLATE NOCASE ASC")
	case "-title":
		query.WriteString(" ORDER BY b.title COLLATE NOCASE DESC")
	case "created":
		query.WriteString(" ORDER BY b.created_at ASC")
	case "-created":
		query.WriteString(" ORDER BY b.created_at DESC")
	case "updated":
		query.WriteString(" ORDER BY b.updated_at ASC")
	case "-updated":
		query.WriteString(" ORDER BY b.updated_at DESC")
	default:
		query.WriteString(" ORDER BY b.id")
	}

	query.WriteString(" LIMIT ? OFFSET ?")
	pagedArgs := append(append([]any{}, args...), limit, offset)

	rows, err := r.db.Reader().QueryContext(ctx, query.String(), pagedArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing books (limit=%d offset=%d sort=%q): %w", limit, offset, filter.Sort, err)
	}
	defer rows.Close()

	var books []models.Book
	for rows.Next() {
		var b models.Book
		var subtitle, description, language, pubDate, coverPath sql.NullString
		var pageCount sql.NullInt64

		err := rows.Scan(
			&b.ID, &b.Title, &subtitle, &description, &pageCount,
			&language, &pubDate, &coverPath, &b.CreatedAt, &b.UpdatedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning book row: %w", err)
		}

		b.Subtitle = subtitle.String
		b.Description = description.String
		b.PageCount = int(pageCount.Int64)
		b.Language = language.String
		b.PublicationDate = pubDate.String
		b.CoverImagePath = coverPath.String
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating book rows: %w", err)
	}
	return books, total, nil
}

// Update modifies an existing book.
func (r *BookRepository) Update(ctx context.Context, book *models.Book) error {
	book.UpdatedAt = models.Now()

	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE books SET title = ?, subtitle = ?, description = ?, page_count = ?, language = ?, publication_date = ?, cover_image_path = ?, updated_at = ?
		WHERE id = ?`,
		book.Title,
		nullString(book.Subtitle),
		nullString(book.Description),
		nullInt(book.PageCount),
		nullString(book.Language),
		nullString(book.PublicationDate),
		nullString(book.CoverImagePath),
		book.UpdatedAt,
		book.ID,
	)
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
	return nil
}

// Delete removes a book by ID.
func (r *BookRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM books WHERE id = ?", id)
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

// Search performs full-text search using FTS5. Returns matching books.
func (r *BookRepository) Search(ctx context.Context, query string, limit, offset int) ([]models.Book, error) {
	sanitized := sanitizeFTSQuery(query)
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT b.id, b.title, b.subtitle, b.description, b.page_count, b.language, b.publication_date, b.cover_image_path, b.created_at, b.updated_at
		FROM books_fts fts JOIN books b ON b.id = fts.rowid
		WHERE books_fts MATCH ?
		ORDER BY rank LIMIT ? OFFSET ?`,
		sanitized, limit, offset)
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

// scanBook scans a single book from a *sql.Row.
func scanBook(row *sql.Row) (*models.Book, error) {
	var b models.Book
	var subtitle, description, language, pubDate, coverPath sql.NullString
	var pageCount sql.NullInt64

	err := row.Scan(
		&b.ID, &b.Title, &subtitle, &description, &pageCount,
		&language, &pubDate, &coverPath, &b.CreatedAt, &b.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning book: %w", err)
	}

	b.Subtitle = subtitle.String
	b.Description = description.String
	b.PageCount = int(pageCount.Int64)
	b.Language = language.String
	b.PublicationDate = pubDate.String
	b.CoverImagePath = coverPath.String
	return &b, nil
}

// scanBookRows scans a single book from *sql.Rows.
func scanBookRows(rows *sql.Rows) (*models.Book, error) {
	var b models.Book
	var subtitle, description, language, pubDate, coverPath sql.NullString
	var pageCount sql.NullInt64

	err := rows.Scan(
		&b.ID, &b.Title, &subtitle, &description, &pageCount,
		&language, &pubDate, &coverPath, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("scanning book row: %w", err)
	}

	b.Subtitle = subtitle.String
	b.Description = description.String
	b.PageCount = int(pageCount.Int64)
	b.Language = language.String
	b.PublicationDate = pubDate.String
	b.CoverImagePath = coverPath.String
	return &b, nil
}

// GetBookAuthors returns all authors linked to a book.
func (r *BookRepository) GetBookAuthors(ctx context.Context, bookID int64) ([]models.BookAuthor, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT book_id, author_id, role FROM book_authors WHERE book_id = ? ORDER BY role, author_id`, bookID)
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

// SetBookAuthors replaces all author links for a book.
func (r *BookRepository) SetBookAuthors(ctx context.Context, bookID int64, authorIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM book_authors WHERE book_id = ?`, bookID); err != nil {
		return fmt.Errorf("deleting book authors: %w", err)
	}

	for _, authorID := range authorIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')`,
			bookID, authorID); err != nil {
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
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT category_id FROM book_categories WHERE book_id = ?`, bookID)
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

// SetBookCategories replaces all category links for a book.
func (r *BookRepository) SetBookCategories(ctx context.Context, bookID int64, categoryIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM book_categories WHERE book_id = ?`, bookID); err != nil {
		return fmt.Errorf("deleting book categories: %w", err)
	}

	for _, categoryID := range categoryIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO book_categories (book_id, category_id) VALUES (?, ?)`,
			bookID, categoryID); err != nil {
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
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT tag_id FROM book_tags WHERE book_id = ?`, bookID)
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

// SetBookTags replaces all tag links for a book.
func (r *BookRepository) SetBookTags(ctx context.Context, bookID int64, tagIDs []int64) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM book_tags WHERE book_id = ?`, bookID); err != nil {
		return fmt.Errorf("deleting book tags: %w", err)
	}

	for _, tagID := range tagIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)`,
			bookID, tagID); err != nil {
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
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM book_authors WHERE book_id = ? AND role = 'author'", bookID); err != nil {
		return fmt.Errorf("deleting book authors: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_categories WHERE book_id = ?", bookID); err != nil {
		return fmt.Errorf("deleting book categories: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM book_tags WHERE book_id = ?", bookID); err != nil {
		return fmt.Errorf("deleting book tags: %w", err)
	}

	for _, aid := range authorIDs {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')", bookID, aid); err != nil {
			return fmt.Errorf("inserting book author %d: %w", aid, err)
		}
	}

	for _, cid := range categoryIDs {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO book_categories (book_id, category_id) VALUES (?, ?)", bookID, cid); err != nil {
			return fmt.Errorf("inserting book category %d: %w", cid, err)
		}
	}

	for _, tid := range tagIDs {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)", bookID, tid); err != nil {
			return fmt.Errorf("inserting book tag %d: %w", tid, err)
		}
	}

	return tx.Commit()
}

// nullString converts a Go string to sql.NullString for nullable TEXT columns.
func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// nullInt converts a Go int to sql.NullInt64 for nullable INTEGER columns.
func nullInt(n int) sql.NullInt64 {
	if n == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(n), Valid: true}
}
