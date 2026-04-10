package models

// CalibreLibrary represents a configured Calibre library connection.
type CalibreLibrary struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	LibraryPath string    `json:"libraryPath"`
	IsActive    bool      `json:"isActive"`
	LastSyncAt  *UnixTime `json:"lastSyncAt,omitempty"`
	CreatedAt   UnixTime  `json:"createdAt"`
	UpdatedAt   UnixTime  `json:"updatedAt"`
}

// CalibreSyncLog records the result of a sync operation.
type CalibreSyncLog struct {
	ID           int64     `json:"id"`
	LibraryID    int64     `json:"libraryId"`
	Status       string    `json:"status"` // "running", "completed", "failed"
	BooksAdded   int       `json:"booksAdded"`
	BooksUpdated int       `json:"booksUpdated"`
	BooksSkipped int       `json:"booksSkipped"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	StartedAt    UnixTime  `json:"startedAt"`
	CompletedAt  *UnixTime `json:"completedAt,omitempty"`
}

// CalibreBookMapping tracks the correspondence between Calibre book IDs and our book IDs.
type CalibreBookMapping struct {
	ID            int64    `json:"id"`
	LibraryID     int64    `json:"libraryId"`
	CalibreBookID int64    `json:"calibreBookId"`
	BookID        int64    `json:"bookId"`
	LastSyncAt    UnixTime `json:"lastSyncAt"`
}
