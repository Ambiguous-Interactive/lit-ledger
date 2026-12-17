package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// TagRepository provides database operations for tags.
type TagRepository struct {
	db *DB
}

// NewTagRepository returns a TagRepository backed by the given DB.
func NewTagRepository(db *DB) *TagRepository {
	return &TagRepository{db: db}
}

// Create inserts a new tag and returns its ID.
func (r *TagRepository) Create(ctx context.Context, tag *models.Tag) (int64, error) {
	return r.create(ctx, r.db.Writer(), tag)
}

func (r *TagRepository) create(ctx context.Context, queryer editionQueryer, tag *models.Tag) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO tags (name, color)
		VALUES (?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; tag fields are still bound as parameters
	err := queryer.QueryRowContext(ctx,
		query,
		tag.Name,
		nullString(tag.Color),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting tag: %w", err)
	}

	tag.ID = id
	return id, nil
}

// GetByID retrieves a single tag by ID.
func (r *TagRepository) GetByID(ctx context.Context, id int64) (*models.Tag, error) {
	var t models.Tag
	var color sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, color
		FROM tags WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&t.ID, &t.Name, &color,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning tag: %w", err)
	}

	t.Color = color.String
	return &t, nil
}

// ListByIDs retrieves tags matching the supplied IDs, ordered by ID.
func (r *TagRepository) ListByIDs(ctx context.Context, ids []int64) ([]models.Tag, error) {
	ids = sortedUniqueInt64s(ids)
	if len(ids) == 0 {
		return []models.Tag{}, nil
	}
	tags := []models.Tag{}
	if err := forEachInt64Batch(ids, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(`
			SELECT id, name, color
			FROM tags
			WHERE id IN (` + placeholders + `)
			ORDER BY id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every tag id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing tags by ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var t models.Tag
			var color sql.NullString

			if err := rows.Scan(&t.ID, &t.Name, &color); err != nil {
				return fmt.Errorf("scanning tag row by ids: %w", err)
			}
			t.Color = color.String
			tags = append(tags, t)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating tag rows by ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return tags, nil
}

// GetByName retrieves a tag by its exact name. Returns ErrNotFound if no match.
func (r *TagRepository) GetByName(ctx context.Context, name string) (*models.Tag, error) {
	return r.getByName(ctx, r.db.Reader(), name)
}

func (r *TagRepository) getByName(ctx context.Context, queryer editionQueryer, name string) (*models.Tag, error) {
	var tag models.Tag
	var color sql.NullString
	query := r.db.Dialect().RewritePlaceholders("SELECT id, name, color FROM tags WHERE name = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; name is still bound as a parameter
	err := queryer.QueryRowContext(ctx, query, name).Scan(
		&tag.ID, &tag.Name, &color,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting tag by name: %w", err)
	}
	tag.Color = color.String
	return &tag, nil
}

// List retrieves all tags.
func (r *TagRepository) List(ctx context.Context) ([]models.Tag, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, color
		FROM tags ORDER BY name`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing tags: %w", err)
	}
	defer rows.Close()

	var tags []models.Tag
	for rows.Next() {
		var t models.Tag
		var color sql.NullString

		if err := rows.Scan(&t.ID, &t.Name, &color); err != nil {
			return nil, fmt.Errorf("scanning tag row: %w", err)
		}
		t.Color = color.String
		tags = append(tags, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating tag rows: %w", err)
	}
	return tags, nil
}

// Update modifies an existing tag.
func (r *TagRepository) Update(ctx context.Context, tag *models.Tag) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE tags SET name = ?, color = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; tag fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		tag.Name,
		nullString(tag.Color),
		tag.ID,
	)
	if err != nil {
		return fmt.Errorf("updating tag: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("tag %d: %w", tag.ID, ErrNotFound)
	}
	return nil
}

// Delete removes a tag by ID.
func (r *TagRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM tags WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting tag: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("tag %d: %w", id, ErrNotFound)
	}
	return nil
}
