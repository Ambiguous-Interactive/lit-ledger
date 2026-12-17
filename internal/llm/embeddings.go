package llm

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CosineSimilarity computes the cosine similarity between two vectors.
// Returns a value between -1 and 1, where 1 means identical direction.
func CosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}

	var dotProduct, normA, normB float64
	for i := range a {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	denominator := math.Sqrt(normA) * math.Sqrt(normB)
	if denominator == 0 {
		return 0
	}
	return dotProduct / denominator
}

// EncodeEmbedding serializes a float64 slice to JSON bytes for storage.
func EncodeEmbedding(embedding []float64) ([]byte, error) {
	data, err := json.Marshal(embedding)
	if err != nil {
		return nil, fmt.Errorf("encoding embedding: %w", err)
	}
	return data, nil
}

// DecodeEmbedding deserializes a JSON byte slice back to a float64 slice.
func DecodeEmbedding(data []byte) ([]float64, error) {
	var embedding []float64
	if err := json.Unmarshal(data, &embedding); err != nil {
		return nil, fmt.Errorf("decoding embedding: %w", err)
	}
	return embedding, nil
}

// BuildBookText constructs the text representation of a book for embedding.
// It combines title, authors, description, and tags into a single string.
func BuildBookText(book models.Book, authors []string, tags []string) string {
	var parts []string

	parts = append(parts, book.Title)
	if book.Subtitle != "" {
		parts = append(parts, book.Subtitle)
	}
	if len(authors) > 0 {
		parts = append(parts, "by "+strings.Join(authors, ", "))
	}
	if book.Description != "" {
		parts = append(parts, book.Description)
	}
	if len(tags) > 0 {
		parts = append(parts, "Tags: "+strings.Join(tags, ", "))
	}
	if book.Language != "" {
		parts = append(parts, "Language: "+book.Language)
	}

	return strings.Join(parts, ". ")
}
