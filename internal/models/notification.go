package models

// Notification represents an in-app notification.
type Notification struct {
	ID        int64    `json:"id"`
	Type      string   `json:"type"` // success, error, warning, info
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Category  string   `json:"category"` // book_saved, import_complete, loan_overdue, backup_complete, backup_failed, calibre_sync, recommendation_ready, ebook_ingested
	IsRead    bool     `json:"isRead"`
	Metadata  string   `json:"metadata,omitempty"` // JSON string
	CreatedAt UnixTime `json:"createdAt"`
}
