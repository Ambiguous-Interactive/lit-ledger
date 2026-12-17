package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// MetadataRepository provides database operations for metadata sources and identifiers.
type MetadataRepository struct {
	db *DB
}

// NewMetadataRepository returns a MetadataRepository backed by the given DB.
func NewMetadataRepository(db *DB) *MetadataRepository {
	return &MetadataRepository{db: db}
}

// CreateSource inserts a new metadata source and returns its ID.
func (r *MetadataRepository) CreateSource(ctx context.Context, src *models.MetadataSource) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO metadata_sources (book_id, source, external_id, fetched_at, raw_data)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; source fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		src.BookID,
		src.Source,
		nullString(src.ExternalID),
		src.FetchedAt,
		nullString(src.RawData),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting metadata source: %w", err)
	}

	src.ID = id
	return id, nil
}

// GetSourcesByBookID retrieves all metadata sources for a given book.
func (r *MetadataRepository) GetSourcesByBookID(ctx context.Context, bookID int64) ([]models.MetadataSource, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, book_id, source, external_id, fetched_at, raw_data
		FROM metadata_sources WHERE book_id = ? ORDER BY id`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing metadata sources: %w", err)
	}
	defer rows.Close()

	var sources []models.MetadataSource
	for rows.Next() {
		var s models.MetadataSource
		var externalID, rawData sql.NullString

		if err := rows.Scan(&s.ID, &s.BookID, &s.Source, &externalID, &s.FetchedAt, &rawData); err != nil {
			return nil, fmt.Errorf("scanning metadata source row: %w", err)
		}

		s.ExternalID = externalID.String
		s.RawData = rawData.String
		sources = append(sources, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating metadata source rows: %w", err)
	}
	return sources, nil
}

// DeleteSourcesByBookID removes all metadata sources for a given book.
func (r *MetadataRepository) DeleteSourcesByBookID(ctx context.Context, bookID int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM metadata_sources WHERE book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	_, err := r.db.Writer().ExecContext(ctx, query, bookID)
	if err != nil {
		return fmt.Errorf("deleting metadata sources: %w", err)
	}
	return nil
}

// ReplaceSourcesByBookID atomically replaces all metadata sources for a book.
func (r *MetadataRepository) ReplaceSourcesByBookID(ctx context.Context, bookID int64, sources []*models.MetadataSource) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	deleteQuery := r.db.Dialect().RewritePlaceholders("DELETE FROM metadata_sources WHERE book_id = ?")
	//#nosec G701 -- deleteQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	if _, err := tx.ExecContext(ctx, deleteQuery, bookID); err != nil {
		return fmt.Errorf("deleting metadata sources: %w", err)
	}

	if len(sources) > 0 {
		insertQuery := r.db.Dialect().RewritePlaceholders(
			"INSERT INTO metadata_sources (book_id, source, external_id, fetched_at, raw_data) VALUES (?, ?, ?, ?, ?)")
		//#nosec G701 -- insertQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; source fields are still bound as parameters
		stmt, err := tx.PrepareContext(ctx, insertQuery)
		if err != nil {
			return fmt.Errorf("preparing metadata_sources insert: %w", err)
		}
		defer stmt.Close()

		for _, src := range sources {
			if src == nil {
				return fmt.Errorf("metadata source for book %d must not be nil", bookID)
			}
			src.BookID = bookID
			if _, err := stmt.ExecContext(ctx,
				bookID, src.Source, nullString(src.ExternalID), src.FetchedAt, nullString(src.RawData),
			); err != nil {
				return fmt.Errorf("inserting metadata source: %w", err)
			}
		}
	}

	return tx.Commit()
}

// GetIdentifiersByBookID retrieves all identifiers for a given book.
func (r *MetadataRepository) GetIdentifiersByBookID(ctx context.Context, bookID int64) ([]models.Identifier, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, type, value FROM identifiers WHERE book_id = ? ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing identifiers: %w", err)
	}
	defer rows.Close()

	var identifiers []models.Identifier
	for rows.Next() {
		var ident models.Identifier
		if err := rows.Scan(&ident.ID, &ident.BookID, &ident.Type, &ident.Value); err != nil {
			return nil, fmt.Errorf("scanning identifier row: %w", err)
		}
		identifiers = append(identifiers, ident)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating identifier rows: %w", err)
	}
	return identifiers, nil
}

// GetIdentifiersByBookIDs retrieves identifiers for the supplied books, grouped
// by book ID.
func (r *MetadataRepository) GetIdentifiersByBookIDs(ctx context.Context, bookIDs []int64) (map[int64][]models.Identifier, error) {
	out := make(map[int64][]models.Identifier, len(bookIDs))
	for _, bookID := range bookIDs {
		out[bookID] = []models.Identifier{}
	}
	bookIDs = uniqueInt64s(bookIDs)
	if len(bookIDs) == 0 {
		return out, nil
	}
	if err := forEachInt64Batch(bookIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(
			`SELECT id, book_id, type, value
			   FROM identifiers
			  WHERE book_id IN (` + placeholders + `)
			  ORDER BY book_id, id`)
		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every book id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing identifiers by book ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var ident models.Identifier
			if err := rows.Scan(&ident.ID, &ident.BookID, &ident.Type, &ident.Value); err != nil {
				return fmt.Errorf("scanning identifier row by book ids: %w", err)
			}
			out[ident.BookID] = append(out[ident.BookID], ident)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating identifier rows by book ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateIdentifier inserts a new identifier and returns its ID.
func (r *MetadataRepository) CreateIdentifier(ctx context.Context, ident *models.Identifier) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO identifiers (book_id, type, value) VALUES (?, ?, ?) RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; identifier fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		ident.BookID, ident.Type, ident.Value,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting identifier: %w", err)
	}

	ident.ID = id
	return id, nil
}

// GetIdentifierByTypeAndValue retrieves a single identifier by its type and value.
func (r *MetadataRepository) GetIdentifierByTypeAndValue(ctx context.Context, idType, value string) (*models.Identifier, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, type, value FROM identifiers WHERE type = ? AND value = ?`)

	var ident models.Identifier
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; type and value are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, idType, value).Scan(
		&ident.ID, &ident.BookID, &ident.Type, &ident.Value,
	)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning identifier: %w", err)
	}
	return &ident, nil
}
