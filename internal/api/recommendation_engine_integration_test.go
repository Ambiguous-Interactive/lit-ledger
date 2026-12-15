package api_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCachedRecommendationsUsesDatabasePagination(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Pagination Target"})
	if err != nil {
		t.Fatalf("BookRepository.Create() returned unexpected error: %v", err)
	}

	cacheRepo := db.NewRecommendationCacheRepository(database)
	entries := []models.RecommendationCacheEntry{
		{BookID: bookID, RecommendedTitle: "Top", Source: "awards", Score: 0.9, Reason: "top"},
		{BookID: bookID, RecommendedTitle: "Middle", Source: "awards", Score: 0.8, Reason: "middle"},
		{BookID: bookID, RecommendedTitle: "Low", Source: "awards", Score: 0.7, Reason: "low"},
	}
	for i, entry := range entries {
		entry := entry
		if err := cacheRepo.Upsert(ctx, &entry); err != nil {
			t.Fatalf("RecommendationCacheRepository.Upsert() #%d returned unexpected error: %v", i, err)
		}
	}

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/discover/cached?limit=2&offset=10", bookID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Get cached recommendations (offset beyond total): expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var beyondRangeResp struct {
		Data []struct {
			Title string `json:"title"`
		} `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &beyondRangeResp)

	if len(beyondRangeResp.Data) != 0 {
		t.Fatalf("response data length = %d, want 0", len(beyondRangeResp.Data))
	}
	if beyondRangeResp.Meta.Total != 3 {
		t.Fatalf("meta.total = %d, want 3", beyondRangeResp.Meta.Total)
	}
	if beyondRangeResp.Meta.Limit != 2 {
		t.Fatalf("meta.limit = %d, want 2", beyondRangeResp.Meta.Limit)
	}
	if beyondRangeResp.Meta.Offset != 10 {
		t.Fatalf("meta.offset = %d, want 10", beyondRangeResp.Meta.Offset)
	}

	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/discover/cached?limit=1&offset=1", bookID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Get cached recommendations (middle page): expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var pageResp struct {
		Data []struct {
			Title string `json:"title"`
		} `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &pageResp)

	if len(pageResp.Data) != 1 {
		t.Fatalf("response data length = %d, want 1", len(pageResp.Data))
	}
	if pageResp.Data[0].Title != "Middle" {
		t.Fatalf("response data[0].title = %q, want %q", pageResp.Data[0].Title, "Middle")
	}
	if pageResp.Meta.Total != 3 {
		t.Fatalf("meta.total = %d, want 3", pageResp.Meta.Total)
	}
}
