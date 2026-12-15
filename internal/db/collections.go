package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	insertCollectionReturningIDSQL = `
		INSERT INTO collections (library_id, name, description, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`

	updateCollectionSQL = `
		UPDATE collections
		SET name = ?, description = ?, updated_at = ?
		WHERE id = ?`

	selectCollectionColumns = `id, library_id, name, description, created_by_user_id, created_at, updated_at`
)

// CollectionRepository provides database operations for curated library
// collections and their book assignments.
type CollectionRepository struct {
	db *DB
}

// NewCollectionRepository returns a CollectionRepository backed by the given DB.
func NewCollectionRepository(db *DB) *CollectionRepository {
	return &CollectionRepository{db: db}
}

// Create inserts a collection and returns its ID.
func (r *CollectionRepository) Create(ctx context.Context, collection *models.Collection) (int64, error) {
	if err := validateCollectionForWrite(collection); err != nil {
		return 0, err
	}
	now := models.Now()
	collection.Name = strings.TrimSpace(collection.Name)
	collection.Description = strings.TrimSpace(collection.Description)
	collection.CreatedAt = now
	collection.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(insertCollectionReturningIDSQL)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; collection fields are still bound as parameters
	if err := r.db.Writer().QueryRowContext(ctx,
		query,
		collection.LibraryID,
		collection.Name,
		nullString(collection.Description),
		nullInt64Ptr(collection.CreatedByUserID),
		collection.CreatedAt,
		collection.UpdatedAt,
	).Scan(&id); err != nil {
		if IsUniqueConstraintErr(err) {
			return 0, fmt.Errorf("creating collection: %w", ErrDuplicate)
		}
		return 0, fmt.Errorf("creating collection: %w", err)
	}
	collection.ID = id
	return id, nil
}

// GetByID retrieves one collection by ID.
func (r *CollectionRepository) GetByID(ctx context.Context, collectionID int64) (*models.Collection, error) {
	if err := requirePositiveCollectionID("collection repository", collectionID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT ` + selectCollectionColumns + `
		FROM collections
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; collection id is still bound as a parameter
	return scanCollection(r.db.Reader().QueryRowContext(ctx, query, collectionID))
}

// GetVisibleByID retrieves one collection only when userID is an active member
// of the collection's library.
func (r *CollectionRepository) GetVisibleByID(ctx context.Context, collectionID, userID int64) (*models.Collection, error) {
	if err := requirePositiveCollectionID("collection repository", collectionID); err != nil {
		return nil, err
	}
	if err := requirePositiveUserID("collection repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT c.id, c.library_id, c.name, c.description, c.created_by_user_id, c.created_at, c.updated_at
		FROM collections c
		INNER JOIN library_memberships lm ON lm.library_id = c.library_id
		WHERE c.id = ?
		  AND lm.user_id = ?
		  AND lm.role <> ?
		  AND lm.revoked_at IS NULL`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	return scanCollection(r.db.Reader().QueryRowContext(ctx, query, collectionID, userID, models.InvitationRoleRevoked))
}

// ListByLibrary returns collections in one library ordered by ID.
func (r *CollectionRepository) ListByLibrary(ctx context.Context, libraryID int64, limit, offset int) ([]models.Collection, int, error) {
	if err := requirePositiveLibraryID("collection repository", libraryID); err != nil {
		return nil, 0, err
	}
	return r.listByLibraryWhere(ctx, "WHERE library_id = ?", []any{libraryID}, limit, offset)
}

// ListVisibleByLibraryForUser returns collections in one library when userID
// has an active membership in that library.
func (r *CollectionRepository) ListVisibleByLibraryForUser(ctx context.Context, libraryID, userID int64, limit, offset int) ([]models.Collection, int, error) {
	if err := requirePositiveLibraryID("collection repository", libraryID); err != nil {
		return nil, 0, err
	}
	if err := requirePositiveUserID("collection repository", userID); err != nil {
		return nil, 0, err
	}
	where := `
		INNER JOIN library_memberships lm ON lm.library_id = c.library_id
		WHERE c.library_id = ?
		  AND lm.user_id = ?
		  AND lm.role <> ?
		  AND lm.revoked_at IS NULL`
	return r.listByLibraryJoinWhere(ctx, where, []any{libraryID, userID, models.InvitationRoleRevoked}, limit, offset)
}

func (r *CollectionRepository) listByLibraryWhere(ctx context.Context, where string, args []any, limit, offset int) ([]models.Collection, int, error) {
	return r.listByLibraryJoinWhere(ctx, where, args, limit, offset)
}

func (r *CollectionRepository) listByLibraryJoinWhere(ctx context.Context, where string, args []any, limit, offset int) ([]models.Collection, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM collections c " + where)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; filters are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting collections: %w", err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT c.id, c.library_id, c.name, c.description, c.created_by_user_id, c.created_at, c.updated_at
		FROM collections c ` + where + `
		ORDER BY c.id ASC
		LIMIT ? OFFSET ?`)
	queryArgs := append(append([]any{}, args...), limit, offset)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; filters are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing collections: %w", err)
	}
	defer rows.Close()
	collections, err := scanCollectionRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return collections, total, nil
}

// Update rewrites mutable collection metadata.
func (r *CollectionRepository) Update(ctx context.Context, collection *models.Collection) error {
	if err := validateCollectionForWrite(collection); err != nil {
		return err
	}
	if err := requirePositiveCollectionID("collection repository", collection.ID); err != nil {
		return err
	}
	collection.Name = strings.TrimSpace(collection.Name)
	collection.Description = strings.TrimSpace(collection.Description)
	collection.UpdatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(updateCollectionSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; collection fields are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, collection.Name, nullString(collection.Description), collection.UpdatedAt, collection.ID)
	if err != nil {
		if IsUniqueConstraintErr(err) {
			return fmt.Errorf("updating collection %d: %w", collection.ID, ErrDuplicate)
		}
		return fmt.Errorf("updating collection %d: %w", collection.ID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking collection update rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("collection %d: %w", collection.ID, ErrNotFound)
	}
	return nil
}

// Delete removes one collection.
func (r *CollectionRepository) Delete(ctx context.Context, collectionID int64) error {
	if err := requirePositiveCollectionID("collection repository", collectionID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM collections WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; collection id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, collectionID)
	if err != nil {
		return fmt.Errorf("deleting collection %d: %w", collectionID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking collection delete rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("collection %d: %w", collectionID, ErrNotFound)
	}
	return nil
}

// AddBook assigns a book to a collection. The insert is atomic and only
// succeeds when the book and collection belong to the same library. Duplicate
// assignments are treated as idempotent success.
func (r *CollectionRepository) AddBook(ctx context.Context, collectionID, bookID int64, addedByUserID *int64) error {
	if err := validateCollectionBookIDs(collectionID, bookID); err != nil {
		return err
	}
	if addedByUserID != nil {
		if err := requirePositiveUserID("collection repository", *addedByUserID); err != nil {
			return err
		}
	}
	now := models.Now()
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO collection_books (collection_id, book_id, library_id, added_by_user_id, created_at)
		SELECT c.id, b.id, c.library_id, ?, ?
		FROM collections c
		INNER JOIN books b ON b.id = ? AND b.library_id = c.library_id
		WHERE c.id = ?
		` + r.db.Dialect().OnConflictDoNothing(" (collection_id, book_id)"))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, nullInt64Ptr(addedByUserID), now, bookID, collectionID)
	if err != nil {
		return fmt.Errorf("adding book %d to collection %d: %w", bookID, collectionID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking collection book insert rows affected: %w", err)
	}
	if rowsAffected == 1 {
		return nil
	}
	if _, err := r.GetBook(ctx, collectionID, bookID); err == nil {
		return nil
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	return fmt.Errorf("collection %d book %d: %w", collectionID, bookID, ErrNotFound)
}

// RemoveBook removes a book assignment from a collection.
func (r *CollectionRepository) RemoveBook(ctx context.Context, collectionID, bookID int64) error {
	if err := validateCollectionBookIDs(collectionID, bookID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM collection_books WHERE collection_id = ? AND book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, collectionID, bookID)
	if err != nil {
		return fmt.Errorf("removing book %d from collection %d: %w", bookID, collectionID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking collection book delete rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("collection %d book %d: %w", collectionID, bookID, ErrNotFound)
	}
	return nil
}

// GetBook retrieves one book assignment.
func (r *CollectionRepository) GetBook(ctx context.Context, collectionID, bookID int64) (*models.CollectionBook, error) {
	if err := validateCollectionBookIDs(collectionID, bookID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT collection_id, book_id, added_by_user_id, created_at
		FROM collection_books
		WHERE collection_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	return scanCollectionBook(r.db.Reader().QueryRowContext(ctx, query, collectionID, bookID))
}

// ListBooks returns book assignments in one collection.
func (r *CollectionRepository) ListBooks(ctx context.Context, collectionID int64, limit, offset int) ([]models.CollectionBook, int, error) {
	if err := requirePositiveCollectionID("collection repository", collectionID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM collection_books WHERE collection_id = ?")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; collection id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, collectionID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting collection books for collection %d: %w", collectionID, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT collection_id, book_id, added_by_user_id, created_at
		FROM collection_books
		WHERE collection_id = ?
		ORDER BY created_at ASC, book_id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; filters are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, collectionID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing collection books for collection %d: %w", collectionID, err)
	}
	defer rows.Close()
	books, err := scanCollectionBookRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return books, total, nil
}

func requirePositiveCollectionID(repository string, collectionID int64) error {
	if collectionID <= 0 {
		return fmt.Errorf("%s: collectionID must be positive, got %d", repository, collectionID)
	}
	return nil
}

func validateCollectionForWrite(collection *models.Collection) error {
	if collection == nil {
		return fmt.Errorf("collection is nil")
	}
	if err := requirePositiveLibraryID("collection repository", collection.LibraryID); err != nil {
		return err
	}
	if strings.TrimSpace(collection.Name) == "" {
		return fmt.Errorf("collection repository: name is required")
	}
	if collection.CreatedByUserID != nil {
		if err := requirePositiveUserID("collection repository", *collection.CreatedByUserID); err != nil {
			return err
		}
	}
	return nil
}

func validateCollectionBookIDs(collectionID, bookID int64) error {
	if err := requirePositiveCollectionID("collection repository", collectionID); err != nil {
		return err
	}
	if bookID <= 0 {
		return fmt.Errorf("collection repository: bookID must be positive, got %d", bookID)
	}
	return nil
}

func scanCollection(row interface {
	Scan(dest ...any) error
}) (*models.Collection, error) {
	collection, err := scanCollectionRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning collection: %w", err)
	}
	return collection, nil
}

func scanCollectionRow(row interface {
	Scan(dest ...any) error
}) (*models.Collection, error) {
	var (
		collection      models.Collection
		description     sql.NullString
		createdByUserID sql.NullInt64
	)
	if err := row.Scan(
		&collection.ID,
		&collection.LibraryID,
		&collection.Name,
		&description,
		&createdByUserID,
		&collection.CreatedAt,
		&collection.UpdatedAt,
	); err != nil {
		return nil, err
	}
	collection.Description = description.String
	collection.CreatedByUserID = toInt64Ptr(createdByUserID)
	return &collection, nil
}

func scanCollectionRows(rows *sql.Rows) ([]models.Collection, error) {
	var collections []models.Collection
	for rows.Next() {
		collection, err := scanCollectionRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning collection row: %w", err)
		}
		collections = append(collections, *collection)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating collection rows: %w", err)
	}
	return collections, nil
}

func scanCollectionBook(row interface {
	Scan(dest ...any) error
}) (*models.CollectionBook, error) {
	book, err := scanCollectionBookRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning collection book: %w", err)
	}
	return book, nil
}

func scanCollectionBookRow(row interface {
	Scan(dest ...any) error
}) (*models.CollectionBook, error) {
	var (
		book          models.CollectionBook
		addedByUserID sql.NullInt64
	)
	if err := row.Scan(&book.CollectionID, &book.BookID, &addedByUserID, &book.CreatedAt); err != nil {
		return nil, err
	}
	book.AddedByUserID = toInt64Ptr(addedByUserID)
	return &book, nil
}

func scanCollectionBookRows(rows *sql.Rows) ([]models.CollectionBook, error) {
	var books []models.CollectionBook
	for rows.Next() {
		book, err := scanCollectionBookRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning collection book row: %w", err)
		}
		books = append(books, *book)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating collection book rows: %w", err)
	}
	return books, nil
}
