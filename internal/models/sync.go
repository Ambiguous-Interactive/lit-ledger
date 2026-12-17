package models

// EbookSyncConfig represents a configured ebook sync source.
type EbookSyncConfig struct {
	ID int64 `json:"id"`
	// LibraryID is the owning library; the sync config's routes enforce
	// per-library library-admin authorization against it.
	LibraryID     int64    `json:"libraryId"`
	Name          string   `json:"name"`
	Method        string   `json:"method"` // "folder_watch", "webhook"
	FolderPath    string   `json:"folderPath,omitempty"`
	FilePatterns  string   `json:"filePatterns"`
	WebhookSecret string   `json:"webhookSecret,omitempty"`
	IsActive      bool     `json:"isActive"`
	CreatedAt     UnixTime `json:"createdAt"`
	UpdatedAt     UnixTime `json:"updatedAt"`
}

// EbookSyncEvent records an individual ebook ingestion event.
type EbookSyncEvent struct {
	ID int64 `json:"id"`
	// LibraryID is the owning library; event reads/listings enforce
	// per-library library-admin authorization against it.
	LibraryID    int64     `json:"libraryId"`
	ConfigID     *int64    `json:"configId,omitempty"`
	Source       string    `json:"source"` // "folder_watch", "webhook", "manual"
	FilePath     string    `json:"filePath,omitempty"`
	FileName     string    `json:"fileName"`
	Format       string    `json:"format"`
	Status       string    `json:"status"` // "pending", "processing", "completed", "failed"
	BookID       *int64    `json:"bookId,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	CreatedAt    UnixTime  `json:"createdAt"`
	CompletedAt  *UnixTime `json:"completedAt,omitempty"`
}
