package models

// UserRating represents a user's 1-5 star rating for a book.
type UserRating struct {
	ID        int64    `json:"id"`
	BookID    int64    `json:"bookId"`
	Rating    int      `json:"rating"` // 1-5
	CreatedAt UnixTime `json:"createdAt"`
	UpdatedAt UnixTime `json:"updatedAt"`
}

// UserReview represents a user's written review for a book.
type UserReview struct {
	ID               int64    `json:"id"`
	BookID           int64    `json:"bookId"`
	ReviewText       string   `json:"reviewText"`
	ContainsSpoilers bool     `json:"containsSpoilers"`
	CreatedAt        UnixTime `json:"createdAt"`
	UpdatedAt        UnixTime `json:"updatedAt"`
}

// ReadingStatus tracks a user's reading progress for a book.
type ReadingStatus struct {
	ID         int64     `json:"id"`
	BookID     int64     `json:"bookId"`
	Status     string    `json:"status"` // want_to_read, reading, read, abandoned
	StartedAt  *UnixTime `json:"startedAt,omitempty"`
	FinishedAt *UnixTime `json:"finishedAt,omitempty"`
	UpdatedAt  UnixTime  `json:"updatedAt"`
}

// PersonalRecommendation represents a book recommendation made to a contact.
type PersonalRecommendation struct {
	ID        int64    `json:"id"`
	BookID    int64    `json:"bookId"`
	ContactID int64    `json:"contactId"`
	Note      string   `json:"note,omitempty"`
	CreatedAt UnixTime `json:"createdAt"`
}

// RecommendationCacheEntry stores a cached external recommendation for a book.
type RecommendationCacheEntry struct {
	ID                int64    `json:"id"`
	BookID            int64    `json:"bookId"`
	RecommendedTitle  string   `json:"recommendedTitle"`
	RecommendedAuthor string   `json:"recommendedAuthor"`
	Source            string   `json:"source"`
	Score             float64  `json:"score"`
	Reason            string   `json:"reason,omitempty"`
	FetchedAt         UnixTime `json:"fetchedAt"`
}
