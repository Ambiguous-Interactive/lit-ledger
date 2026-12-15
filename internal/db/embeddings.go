package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// EmbeddingRepository provides CRUD operations for book embeddings.
type EmbeddingRepository struct {
	db *DB
}

// NewEmbeddingRepository creates a new EmbeddingRepository.
func NewEmbeddingRepository(db *DB) *EmbeddingRepository {
	return &EmbeddingRepository{db: db}
}

// Upsert inserts or updates an embedding for a book+model combination.
func (r *EmbeddingRepository) Upsert(ctx context.Context, emb *models.BookEmbedding) (int64, error) {
	upsertQuery := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO book_embeddings (book_id, model, embedding, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (book_id, model)", `
			embedding = excluded.embedding,
			updated_at = excluded.updated_at`))
	//#nosec G701 -- upsertQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; embedding fields are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		upsertQuery,
		emb.BookID,
		emb.Model,
		emb.Embedding,
		emb.CreatedAt.Time.UnixMilli(),
		emb.UpdatedAt.Time.UnixMilli(),
	)
	if err != nil {
		return 0, fmt.Errorf("upserting book embedding: %w", err)
	}

	var id int64
	selectQuery := r.db.Dialect().RewritePlaceholders("SELECT id FROM book_embeddings WHERE book_id = ? AND model = ?")
	//#nosec G701 -- selectQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; lookup values are still bound as parameters
	err = r.db.Reader().QueryRowContext(ctx, selectQuery, emb.BookID, emb.Model).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("fetching upserted embedding id: %w", err)
	}
	emb.ID = id
	return id, nil
}

// GetByBookID returns the embedding for a specific book and model.
func (r *EmbeddingRepository) GetByBookID(ctx context.Context, bookID int64, model string) (*models.BookEmbedding, error) {
	var emb models.BookEmbedding
	var createdAt, updatedAt int64

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, book_id, model, embedding, created_at, updated_at
		FROM book_embeddings WHERE book_id = ? AND model = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; lookup values are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, bookID, model).Scan(
		&emb.ID, &emb.BookID, &emb.Model, &emb.Embedding, &createdAt, &updatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning book embedding: %w", err)
	}

	emb.CreatedAt = models.FromUnixMilli(createdAt)
	emb.UpdatedAt = models.FromUnixMilli(updatedAt)
	return &emb, nil
}

// ListAll returns all embeddings for a given model.
func (r *EmbeddingRepository) ListAll(ctx context.Context, model string) ([]models.BookEmbedding, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, book_id, model, embedding, created_at, updated_at
		FROM book_embeddings WHERE model = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; model is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, model)
	if err != nil {
		return nil, fmt.Errorf("listing book embeddings: %w", err)
	}
	defer rows.Close()

	var embeddings []models.BookEmbedding
	for rows.Next() {
		var emb models.BookEmbedding
		var createdAt, updatedAt int64
		if err := rows.Scan(&emb.ID, &emb.BookID, &emb.Model, &emb.Embedding, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scanning book embedding row: %w", err)
		}
		emb.CreatedAt = models.FromUnixMilli(createdAt)
		emb.UpdatedAt = models.FromUnixMilli(updatedAt)
		embeddings = append(embeddings, emb)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating book embedding rows: %w", err)
	}
	return embeddings, nil
}

// DeleteByBookID removes the embedding for a specific book and model.
func (r *EmbeddingRepository) DeleteByBookID(ctx context.Context, bookID int64, model string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM book_embeddings WHERE book_id = ? AND model = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; lookup values are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, bookID, model)
	if err != nil {
		return fmt.Errorf("deleting book embedding: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("book embedding for book %d model %q: %w", bookID, model, ErrNotFound)
	}
	return nil
}

// CountByModel returns the number of embeddings stored for a given model.
func (r *EmbeddingRepository) CountByModel(ctx context.Context, model string) (int, error) {
	var count int
	query := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM book_embeddings WHERE model = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; model is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, model).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting book embeddings: %w", err)
	}
	return count, nil
}
