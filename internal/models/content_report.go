package models

// Content report lifecycle status values stored in
// content_reports.status and enforced by the table CHECK constraint.
const (
	// ContentReportStatusOpen marks a report awaiting library-admin review.
	ContentReportStatusOpen = "open"
	// ContentReportStatusDismissed marks a report a library admin closed.
	ContentReportStatusDismissed = "dismissed"
)

// ContentReport records a member-reported book or member awaiting review by
// the owning library's admins. Exactly one of BookID / ReportedUserID names
// the reported subject; ReporterUserID is the member who filed the report and
// is always set. Dismissal keeps the row: status flips to dismissed and the
// dismissing admin (plus an optional note) are recorded for audit.
type ContentReport struct {
	ID                int64    `json:"id"`
	LibraryID         int64    `json:"libraryId"`
	BookID            *int64   `json:"bookId,omitempty"`
	ReportedUserID    *int64   `json:"reportedUserId,omitempty"`
	ReporterUserID    int64    `json:"reporterUserId"`
	Reason            string   `json:"reason"`
	Status            string   `json:"status"`
	DismissedByUserID *int64   `json:"dismissedByUserId,omitempty"`
	DismissalNote     *string  `json:"dismissalNote,omitempty"`
	CreatedAt         UnixTime `json:"createdAt"`
	UpdatedAt         UnixTime `json:"updatedAt"`
}

// ContentReportView is an admin-facing ContentReport enriched with display
// fields resolved through LEFT JOINs: the reported book's title and the
// reported user's display name. Both stay nil when the report targets the
// other subject kind or the subject row is gone.
type ContentReportView struct {
	ContentReport
	BookTitle        *string `json:"bookTitle,omitempty"`
	ReportedUserName *string `json:"reportedUserName,omitempty"`
}
