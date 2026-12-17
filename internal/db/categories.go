package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CategoryRepository provides database operations for categories.
type CategoryRepository struct {
	db *DB
}

// NewCategoryRepository returns a CategoryRepository backed by the given DB.
func NewCategoryRepository(db *DB) *CategoryRepository {
	return &CategoryRepository{db: db}
}

// Create inserts a new category and returns its ID.
func (r *CategoryRepository) Create(ctx context.Context, category *models.Category) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO categories (name, parent_id, slug)
		VALUES (?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; category fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		category.Name,
		nullInt64Ptr(category.ParentID),
		category.Slug,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting category: %w", err)
	}

	category.ID = id
	return id, nil
}

// GetByID retrieves a single category by ID.
func (r *CategoryRepository) GetByID(ctx context.Context, id int64) (*models.Category, error) {
	var c models.Category
	var parentID sql.NullInt64

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, parent_id, slug
		FROM categories WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&c.ID, &c.Name, &parentID, &c.Slug,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning category: %w", err)
	}

	c.ParentID = toInt64Ptr(parentID)
	return &c, nil
}

// ListByIDs retrieves categories matching the supplied IDs, ordered by ID.
func (r *CategoryRepository) ListByIDs(ctx context.Context, ids []int64) ([]models.Category, error) {
	ids = sortedUniqueInt64s(ids)
	if len(ids) == 0 {
		return []models.Category{}, nil
	}
	categories := []models.Category{}
	if err := forEachInt64Batch(ids, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(`
			SELECT id, name, parent_id, slug
			FROM categories
			WHERE id IN (` + placeholders + `)
			ORDER BY id`)

		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every category id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing categories by ids: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var c models.Category
			var parentID sql.NullInt64

			if err := rows.Scan(&c.ID, &c.Name, &parentID, &c.Slug); err != nil {
				return fmt.Errorf("scanning category row by ids: %w", err)
			}
			c.ParentID = toInt64Ptr(parentID)
			categories = append(categories, c)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating category rows by ids: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return categories, nil
}

// List retrieves all categories.
func (r *CategoryRepository) List(ctx context.Context) ([]models.Category, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, parent_id, slug
		FROM categories ORDER BY name`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing categories: %w", err)
	}
	defer rows.Close()

	var categories []models.Category
	for rows.Next() {
		var c models.Category
		var parentID sql.NullInt64

		if err := rows.Scan(&c.ID, &c.Name, &parentID, &c.Slug); err != nil {
			return nil, fmt.Errorf("scanning category row: %w", err)
		}
		c.ParentID = toInt64Ptr(parentID)
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating category rows: %w", err)
	}
	return categories, nil
}

// GetBySlug retrieves a single category by its slug.
func (r *CategoryRepository) GetBySlug(ctx context.Context, slug string) (*models.Category, error) {
	var c models.Category
	var parentID sql.NullInt64

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, name, parent_id, slug
		FROM categories WHERE slug = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; slug is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, slug).Scan(
		&c.ID, &c.Name, &parentID, &c.Slug,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning category by slug: %w", err)
	}

	c.ParentID = toInt64Ptr(parentID)
	return &c, nil
}

// UpdateParentID sets the parent_id of a category.
func (r *CategoryRepository) UpdateParentID(ctx context.Context, id int64, parentID *int64) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE categories SET parent_id = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; parent ID and category ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		nullInt64Ptr(parentID), id,
	)
	if err != nil {
		return fmt.Errorf("updating category parent_id: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("category %d: %w", id, ErrNotFound)
	}
	return nil
}

// Delete removes a category by ID.
func (r *CategoryRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM categories WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting category: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("category %d: %w", id, ErrNotFound)
	}
	return nil
}

// nullInt64Ptr converts a *int64 to a sql.NullInt64 for nullable INTEGER columns.
func nullInt64Ptr(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

// toInt64Ptr converts a sql.NullInt64 to a *int64.
func toInt64Ptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}
