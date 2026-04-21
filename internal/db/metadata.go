package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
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
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO metadata_sources (book_id, source, external_id, fetched_at, raw_data)
		VALUES (?, ?, ?, ?, ?)`,
		src.BookID,
		src.Source,
		nullString(src.ExternalID),
		src.FetchedAt,
		nullString(src.RawData),
	)
	if err != nil {
		return 0, fmt.Errorf("inserting metadata source: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	src.ID = id
	return id, nil
}

// GetSourcesByBookID retrieves all metadata sources for a given book.
func (r *MetadataRepository) GetSourcesByBookID(ctx context.Context, bookID int64) ([]models.MetadataSource, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, book_id, source, external_id, fetched_at, raw_data
		FROM metadata_sources WHERE book_id = ? ORDER BY id`, bookID)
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
	_, err := r.db.Writer().ExecContext(ctx, "DELETE FROM metadata_sources WHERE book_id = ?", bookID)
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

	if _, err := tx.ExecContext(ctx, "DELETE FROM metadata_sources WHERE book_id = ?", bookID); err != nil {
		return fmt.Errorf("deleting metadata sources: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx,
		"INSERT INTO metadata_sources (book_id, source, external_id, fetched_at, raw_data) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("preparing metadata_sources insert: %w", err)
	}
	defer stmt.Close()

	for _, src := range sources {
		if _, err := stmt.ExecContext(ctx,
			src.BookID, src.Source, nullString(src.ExternalID), src.FetchedAt, nullString(src.RawData),
		); err != nil {
			return fmt.Errorf("inserting metadata source: %w", err)
		}
	}

	return tx.Commit()
}

// GetIdentifiersByBookID retrieves all identifiers for a given book.
func (r *MetadataRepository) GetIdentifiersByBookID(ctx context.Context, bookID int64) ([]models.Identifier, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, book_id, type, value FROM identifiers WHERE book_id = ? ORDER BY id`, bookID)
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

// CreateIdentifier inserts a new identifier and returns its ID.
func (r *MetadataRepository) CreateIdentifier(ctx context.Context, ident *models.Identifier) (int64, error) {
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO identifiers (book_id, type, value) VALUES (?, ?, ?)`,
		ident.BookID, ident.Type, ident.Value,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting identifier: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	ident.ID = id
	return id, nil
}

// GetIdentifierByTypeAndValue retrieves a single identifier by its type and value.
func (r *MetadataRepository) GetIdentifierByTypeAndValue(ctx context.Context, idType, value string) (*models.Identifier, error) {
	var ident models.Identifier
	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, book_id, type, value FROM identifiers WHERE type = ? AND value = ?`,
		idType, value,
	).Scan(&ident.ID, &ident.BookID, &ident.Type, &ident.Value)

	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning identifier: %w", err)
	}
	return &ident, nil
}
