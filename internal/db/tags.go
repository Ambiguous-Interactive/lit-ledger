package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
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
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO tags (name, color)
		VALUES (?, ?)`,
		tag.Name,
		nullString(tag.Color),
	)
	if err != nil {
		return 0, fmt.Errorf("inserting tag: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	tag.ID = id
	return id, nil
}

// GetByID retrieves a single tag by ID.
func (r *TagRepository) GetByID(ctx context.Context, id int64) (*models.Tag, error) {
	var t models.Tag
	var color sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, color
		FROM tags WHERE id = ?`, id).Scan(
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

// GetByName retrieves a tag by its exact name. Returns ErrNotFound if no match.
func (r *TagRepository) GetByName(ctx context.Context, name string) (*models.Tag, error) {
	var tag models.Tag
	var color sql.NullString
	err := r.db.Reader().QueryRowContext(ctx,
		"SELECT id, name, color FROM tags WHERE name = ?", name).Scan(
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
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, name, color
		FROM tags ORDER BY name`)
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
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE tags SET name = ?, color = ?
		WHERE id = ?`,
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
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM tags WHERE id = ?", id)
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
