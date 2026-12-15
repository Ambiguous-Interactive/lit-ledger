package db

import (
	"context"
	"fmt"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func createTestBooks(t *testing.T, repo *BookRepository, count int) []int64 {
	t.Helper()

	ctx := context.Background()
	ids := make([]int64, 0, count)
	for i := 0; i < count; i++ {
		book := &models.Book{Title: fmt.Sprintf("Pagination Contract Book %d", i)}
		id, err := repo.Create(ctx, book)
		if err != nil {
			t.Fatalf("BookRepository.Create() #%d returned unexpected error: %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestPaginationTotalContract_UntestedRepositories(t *testing.T) {
	t.Parallel()

	t.Run("RecommendationRepository ListRecent beyond range keeps total", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		bookRepo := NewBookRepository(database)
		repo := NewRecommendationRepository(database)
		ctx := context.Background()

		bookIDs := createTestBooks(t, bookRepo, 1)
		for i := 0; i < 3; i++ {
			rec := &models.Recommendation{
				BookID:      bookIDs[0],
				Title:       fmt.Sprintf("Rec %d", i),
				Author:      "Author",
				Reason:      "Reason",
				Confidence:  0.9,
				Source:      "llm",
				GeneratedAt: models.Now(),
			}
			if _, err := repo.Create(ctx, rec); err != nil {
				t.Fatalf("RecommendationRepository.Create() #%d returned unexpected error: %v", i, err)
			}
		}

		recs, total, err := repo.ListRecent(ctx, int64(1), 2, 10, "")
		if err != nil {
			t.Fatalf("RecommendationRepository.ListRecent() returned unexpected error: %v", err)
		}
		if len(recs) != 0 {
			t.Fatalf("RecommendationRepository.ListRecent() returned %d items, want 0", len(recs))
		}
		if total != 3 {
			t.Fatalf("RecommendationRepository.ListRecent() total = %d, want 3", total)
		}
	})

	t.Run("RecommendationCacheRepository ListByBookID beyond range keeps total", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		bookRepo := NewBookRepository(database)
		repo := NewRecommendationCacheRepository(database)
		ctx := context.Background()

		bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Cache Pagination Book"})
		if err != nil {
			t.Fatalf("BookRepository.Create() returned unexpected error: %v", err)
		}

		entries := []models.RecommendationCacheEntry{
			{BookID: bookID, RecommendedTitle: "Top", Source: "awards", Score: 0.9, Reason: "top"},
			{BookID: bookID, RecommendedTitle: "Middle", Source: "awards", Score: 0.8, Reason: "middle"},
			{BookID: bookID, RecommendedTitle: "Low", Source: "awards", Score: 0.7, Reason: "low"},
		}
		for i, entry := range entries {
			entry := entry
			if err := repo.Upsert(ctx, &entry); err != nil {
				t.Fatalf("RecommendationCacheRepository.Upsert() #%d returned unexpected error: %v", i, err)
			}
		}

		cacheEntries, total, err := repo.ListByBookID(ctx, bookID, 2, 10)
		if err != nil {
			t.Fatalf("RecommendationCacheRepository.ListByBookID() returned unexpected error: %v", err)
		}
		if len(cacheEntries) != 0 {
			t.Fatalf("RecommendationCacheRepository.ListByBookID() returned %d items, want 0", len(cacheEntries))
		}
		if total != 3 {
			t.Fatalf("RecommendationCacheRepository.ListByBookID() total = %d, want 3", total)
		}
	})

	t.Run("SyncRepository ListEvents beyond range keeps total with and without config filter", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		repo := NewSyncRepository(database)
		ctx := context.Background()

		cfgA := &models.EbookSyncConfig{Name: "cfgA", Method: "folder_watch", FilePatterns: "*.epub"}
		cfgAID, err := repo.CreateConfig(ctx, cfgA)
		if err != nil {
			t.Fatalf("SyncRepository.CreateConfig(cfgA) returned unexpected error: %v", err)
		}

		cfgB := &models.EbookSyncConfig{Name: "cfgB", Method: "folder_watch", FilePatterns: "*.pdf"}
		cfgBID, err := repo.CreateConfig(ctx, cfgB)
		if err != nil {
			t.Fatalf("SyncRepository.CreateConfig(cfgB) returned unexpected error: %v", err)
		}

		for i := 0; i < 3; i++ {
			cfgID := cfgAID
			if i == 2 {
				cfgID = cfgBID
			}
			evt := &models.EbookSyncEvent{
				ConfigID: &cfgID,
				Source:   "folder_watch",
				FileName: fmt.Sprintf("book-%d.epub", i),
				Format:   "epub",
				Status:   "completed",
			}
			if _, err := repo.CreateEvent(ctx, evt); err != nil {
				t.Fatalf("SyncRepository.CreateEvent() #%d returned unexpected error: %v", i, err)
			}
		}

		events, total, err := repo.ListEvents(ctx, 0, 2, 10)
		if err != nil {
			t.Fatalf("SyncRepository.ListEvents(all) returned unexpected error: %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("SyncRepository.ListEvents(all) returned %d items, want 0", len(events))
		}
		if total != 3 {
			t.Fatalf("SyncRepository.ListEvents(all) total = %d, want 3", total)
		}

		events, total, err = repo.ListEvents(ctx, cfgAID, 2, 10)
		if err != nil {
			t.Fatalf("SyncRepository.ListEvents(cfgA) returned unexpected error: %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("SyncRepository.ListEvents(cfgA) returned %d items, want 0", len(events))
		}
		if total != 2 {
			t.Fatalf("SyncRepository.ListEvents(cfgA) total = %d, want 2", total)
		}
	})

	t.Run("User content list methods beyond range keep totals", func(t *testing.T) {
		t.Parallel()

		database := newTestDBWithMigrations(t)
		bookRepo := NewBookRepository(database)
		ratingRepo := NewUserRatingRepository(database)
		reviewRepo := NewUserReviewRepository(database)
		statusRepo := NewReadingStatusRepository(database)
		cacheRepo := NewRecommendationCacheRepository(database)
		ctx := context.Background()

		// Phase 5: ratings/reviews/reading_status are per-user, so seed a user
		// to own all the rows this pagination contract writes.
		userID := createUserContentContractUser(t, database, userContentContractUserDisplayNamePrefix+"Pagination")

		bookIDs := createTestBooks(t, bookRepo, 4)

		for i := 0; i < 3; i++ {
			rating := &models.UserRating{BookID: bookIDs[i], Rating: 5}
			if err := ratingRepo.Upsert(ctx, userID, rating); err != nil {
				t.Fatalf("UserRatingRepository.Upsert() #%d returned unexpected error: %v", i, err)
			}

			review := &models.UserReview{BookID: bookIDs[i], ReviewText: "great", ContainsSpoilers: false}
			if _, err := reviewRepo.Create(ctx, userID, review); err != nil {
				t.Fatalf("UserReviewRepository.Create() #%d returned unexpected error: %v", i, err)
			}
		}

		statuses := []string{"reading", "reading", "read", "reading"}
		for i, value := range statuses {
			entry := &models.ReadingStatus{BookID: bookIDs[i], Status: value}
			if err := statusRepo.Upsert(ctx, userID, entry); err != nil {
				t.Fatalf("ReadingStatusRepository.Upsert() #%d returned unexpected error: %v", i, err)
			}
		}

		sources := []string{"tastedive", "tastedive", "other", "tastedive"}
		for i, source := range sources {
			entry := &models.RecommendationCacheEntry{
				BookID:            bookIDs[i],
				RecommendedTitle:  fmt.Sprintf("Recommended %d", i),
				RecommendedAuthor: "Author",
				Source:            source,
				Score:             0.75,
				Reason:            "reason",
			}
			if err := cacheRepo.Upsert(ctx, entry); err != nil {
				t.Fatalf("RecommendationCacheRepository.Upsert() #%d returned unexpected error: %v", i, err)
			}
		}

		ratings, total, err := ratingRepo.List(ctx, userID, 2, 10)
		if err != nil {
			t.Fatalf("UserRatingRepository.List() returned unexpected error: %v", err)
		}
		if len(ratings) != 0 {
			t.Fatalf("UserRatingRepository.List() returned %d items, want 0", len(ratings))
		}
		if total != 3 {
			t.Fatalf("UserRatingRepository.List() total = %d, want 3", total)
		}

		reviews, total, err := reviewRepo.List(ctx, userID, 2, 10)
		if err != nil {
			t.Fatalf("UserReviewRepository.List() returned unexpected error: %v", err)
		}
		if len(reviews) != 0 {
			t.Fatalf("UserReviewRepository.List() returned %d items, want 0", len(reviews))
		}
		if total != 3 {
			t.Fatalf("UserReviewRepository.List() total = %d, want 3", total)
		}

		statusesAll, total, err := statusRepo.List(ctx, userID, 2, 10)
		if err != nil {
			t.Fatalf("ReadingStatusRepository.List() returned unexpected error: %v", err)
		}
		if len(statusesAll) != 0 {
			t.Fatalf("ReadingStatusRepository.List() returned %d items, want 0", len(statusesAll))
		}
		if total != 4 {
			t.Fatalf("ReadingStatusRepository.List() total = %d, want 4", total)
		}

		statusesReading, total, err := statusRepo.ListByStatus(ctx, userID, "reading", 2, 10)
		if err != nil {
			t.Fatalf("ReadingStatusRepository.ListByStatus() returned unexpected error: %v", err)
		}
		if len(statusesReading) != 0 {
			t.Fatalf("ReadingStatusRepository.ListByStatus() returned %d items, want 0", len(statusesReading))
		}
		if total != 3 {
			t.Fatalf("ReadingStatusRepository.ListByStatus() total = %d, want 3", total)
		}

		cacheEntries, total, err := cacheRepo.ListBySource(ctx, "tastedive", 2, 10)
		if err != nil {
			t.Fatalf("RecommendationCacheRepository.ListBySource() returned unexpected error: %v", err)
		}
		if len(cacheEntries) != 0 {
			t.Fatalf("RecommendationCacheRepository.ListBySource() returned %d items, want 0", len(cacheEntries))
		}
		if total != 3 {
			t.Fatalf("RecommendationCacheRepository.ListBySource() total = %d, want 3", total)
		}
	})
}
