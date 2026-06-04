package models

// Notification represents an in-app notification.
type Notification struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"` // success, error, warning, info
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Category string `json:"category"` // book_saved, import_complete, loan_overdue, backup_complete, backup_failed, calibre_sync, recommendation_ready, ebook_ingested
	IsRead   bool   `json:"isRead"`
	// LibraryID is the Phase 6 authorization boundary. nil means a SYSTEM
	// notification visible only to instance admins; a non-nil value scopes the
	// notification to that library's active members (and instance admins, who
	// see every notification). It is nullable because the column is added by a
	// rollout migration and SYSTEM notifications legitimately carry NULL.
	LibraryID *int64   `json:"libraryId,omitempty"`
	Metadata  string   `json:"metadata,omitempty"` // JSON string
	CreatedAt UnixTime `json:"createdAt"`
}
