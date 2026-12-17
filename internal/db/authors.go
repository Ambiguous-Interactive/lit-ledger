package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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
	return r.create(ctx, r.db.Writer(), author)
}

func (r *AuthorRepository) create(ctx context.Context, queryer editionQueryer, author *models.Author) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO authors (name, sort_name, bio, external_ids)
		VALUES (?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; author fields are still bound as parameters
	err := queryer.QueryRowContext(ctx,
		query,
		author.Name,
		nullString(author.SortName),
		nullString(author.Bio),
		nullString(author.ExternalIDs),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting author: %w", err)
	}

	author.ID = id
	return id, nil
}

// GetByID retrieves a single author by ID.
func (r *AuthorRepository) GetByID(ctx context.Context, id int64) (*models.Author, error) {
	var a models.Author
	var sortName, bio, externalIDs sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, sort_name, bio, external_ids
		FROM authors WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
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

// ListByIDs retrieves authors matching the supplied IDs, ordered by ID.
func (r *AuthorRepository) ListByIDs(ctx context.Context, ids []int64) ([]models.Author, error) {
	ids = sortedUniqueInt64s(ids)
	if len(ids) == 0 {
		return []models.Author{}, nil
	}
	authors := []models.Author{}
	if err := forEachInt64Batch(ids, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(`
			SELECT id, name, sort_name, bio, external_ids
			FROM authors
			WHERE id IN (` + placeholders + `)
			ORDER BY id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every author id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing authors by ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var a models.Author
			var sortName, bio, externalIDs sql.NullString

			if err := rows.Scan(&a.ID, &a.Name, &sortName, &bio, &externalIDs); err != nil {
				return fmt.Errorf("scanning author row by ids: %w", err)
			}
			a.SortName = sortName.String
			a.Bio = bio.String
			a.ExternalIDs = externalIDs.String
			authors = append(authors, a)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating author rows by ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return authors, nil
}

// List retrieves authors with pagination (limit/offset). Returns the authors and total count.
func (r *AuthorRepository) List(ctx context.Context, limit, offset int) ([]models.Author, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM authors")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting authors for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, sort_name, bio, external_ids
		FROM authors ORDER BY id LIMIT ? OFFSET ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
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
	return r.getByName(ctx, r.db.Reader(), name)
}

func (r *AuthorRepository) getByName(ctx context.Context, queryer editionQueryer, name string) (*models.Author, error) {
	var a models.Author
	var sortName, bio, externalIDs sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, sort_name, bio, external_ids
		FROM authors WHERE name = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; name is still bound as a parameter
	err := queryer.QueryRowContext(ctx, query, name).Scan(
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
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE authors SET name = ?, sort_name = ?, bio = ?, external_ids = ?
		WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; author fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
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
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM authors WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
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
