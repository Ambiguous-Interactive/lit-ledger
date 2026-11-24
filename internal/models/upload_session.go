package models

// UploadStatus describes the state of a private staging session.
type UploadStatus string

const (
	// UploadUploading reserves space for an incoming file.
	UploadUploading UploadStatus = "uploading"
	// UploadUploaded indicates that the reserved bytes are staged for validation.
	UploadUploaded UploadStatus = "uploaded"
	// UploadRejected prevents discarded bytes from advancing.
	UploadRejected UploadStatus = "rejected"
)

// UploadSession tracks a private upload before it is attached to a catalog asset.
type UploadSession struct {
	ID             string
	LibraryID      int64
	UploaderUserID int64
	FileName       string
	SizeBytes      int64
	SHA256         string
	StorageKey     string
	Status         UploadStatus
	CreatedAt      UnixTime
	UpdatedAt      UnixTime
	DiscardedAt    *UnixTime
}
