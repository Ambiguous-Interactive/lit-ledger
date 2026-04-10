package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// AuthorRepository provides database operations for authors.
type AuthorRepository struct {
	db *DB
}

// NewAuthorRepository returns an AuthorRepository backed by the given DB.
func NewAuthorRepository(db *DB) *AuthorRepository {
	return &AuthorRepository{db: db}
}

// Create inserts a new author and returns its ID.
func (r *AuthorRepository) Create(ctx context.Context, author *models.Author) (int64, error) {
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO authors (name, sort_name, bio, external_ids)
		VALUES (?, ?, ?, ?)`,
		author.Name,
		nullString(author.SortName),
		nullString(author.Bio),
		nullString(author.ExternalIDs),
	)
	if err != nil {
		return 0, fmt.Errorf("inserting author: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	author.ID = id
	return id, nil
}

// GetByID retrieves a single author by ID.
func (r *AuthorRepository) GetByID(ctx context.Context, id int64) (*models.Author, error) {
	var a models.Author
	var sortName, bio, externalIDs sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, sort_name, bio, external_ids
		FROM authors WHERE id = ?`, id).Scan(
		&a.ID, &a.Name, &sortName, &bio, &externalIDs,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning author: %w", err)
	}

	a.SortName = sortName.String
	a.Bio = bio.String
	a.ExternalIDs = externalIDs.String
	return &a, nil
}

// List retrieves authors with pagination (limit/offset). Returns the authors and total count.
func (r *AuthorRepository) List(ctx context.Context, limit, offset int) ([]models.Author, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := r.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM authors`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting authors for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, name, sort_name, bio, external_ids
		FROM authors ORDER BY id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing authors (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var authors []models.Author
	for rows.Next() {
		var a models.Author
		var sortName, bio, externalIDs sql.NullString

		if err := rows.Scan(&a.ID, &a.Name, &sortName, &bio, &externalIDs); err != nil {
			return nil, 0, fmt.Errorf("scanning author row: %w", err)
		}
		a.SortName = sortName.String
		a.Bio = bio.String
		a.ExternalIDs = externalIDs.String
		authors = append(authors, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating author rows: %w", err)
	}
	return authors, total, nil
}

// GetByName retrieves a single author by exact name match, or ErrNotFound if none exists.
func (r *AuthorRepository) GetByName(ctx context.Context, name string) (*models.Author, error) {
	var a models.Author
	var sortName, bio, externalIDs sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, sort_name, bio, external_ids
		FROM authors WHERE name = ?`, name).Scan(
		&a.ID, &a.Name, &sortName, &bio, &externalIDs,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning author by name: %w", err)
	}

	a.SortName = sortName.String
	a.Bio = bio.String
	a.ExternalIDs = externalIDs.String
	return &a, nil
}

// Update modifies an existing author.
func (r *AuthorRepository) Update(ctx context.Context, author *models.Author) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE authors SET name = ?, sort_name = ?, bio = ?, external_ids = ?
		WHERE id = ?`,
		author.Name,
		nullString(author.SortName),
		nullString(author.Bio),
		nullString(author.ExternalIDs),
		author.ID,
	)
	if err != nil {
		return fmt.Errorf("updating author: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("author %d: %w", author.ID, ErrNotFound)
	}
	return nil
}

// Delete removes an author by ID.
func (r *AuthorRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM authors WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting author: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("author %d: %w", id, ErrNotFound)
	}
	return nil
}
