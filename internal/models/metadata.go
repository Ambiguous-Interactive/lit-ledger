package models

// CustomMetadata represents user-defined key-value metadata attached to a book.
type CustomMetadata struct {
	ID          int64     `json:"id"`
	BookID      int64     `json:"bookId"`
	Key         string    `json:"key"`
	ValueText   string    `json:"valueText,omitempty"`
	ValueNumber float64   `json:"valueNumber,omitempty"`
	ValueDate   *UnixTime `json:"valueDate,omitempty"`
	ValueType   string    `json:"valueType"`
}

// MetadataSource tracks the origin of enriched book metadata.
type MetadataSource struct {
	ID         int64    `json:"id"`
	BookID     int64    `json:"bookId"`
	Source     string   `json:"source"`
	ExternalID string   `json:"externalId,omitempty"`
	FetchedAt  UnixTime `json:"fetchedAt"`
	RawData    string   `json:"rawData,omitempty"` // JSON blob
}

// AppConfig represents an application configuration entry.
type AppConfig struct {
	Key   string `json:"key"`
	Value string `json:"value"` // JSON blob
}

// ImportHistory records a data import operation for one shared library.
type ImportHistory struct {
	ID          int64    `json:"id"`
	LibraryID   int64    `json:"libraryId"`
	Source      string   `json:"source"`
	Filename    string   `json:"filename,omitempty"`
	RecordCount int      `json:"recordCount,omitempty"`
	ImportedAt  UnixTime `json:"importedAt"`
	Status      string   `json:"status"`
	Errors      string   `json:"errors,omitempty"` // JSON blob
}

// BackupRecord represents a backup operation entry in the history.
type BackupRecord struct {
	ID           int64     `json:"id"`
	Filename     string    `json:"filename"`
	SizeBytes    int64     `json:"sizeBytes"`
	Type         string    `json:"type"`
	Status       string    `json:"status"`
	StartedAt    UnixTime  `json:"startedAt"`
	CompletedAt  *UnixTime `json:"completedAt,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	Notes        string    `json:"notes,omitempty"`
}

const (
	// BackupStatusRunning indicates a backup is currently in progress.
	BackupStatusRunning = "running"
	// BackupStatusCompleted indicates a backup finished successfully.
	BackupStatusCompleted = "completed"
	// BackupStatusFailed indicates a backup finished with an error.
	BackupStatusFailed = "failed"
)
