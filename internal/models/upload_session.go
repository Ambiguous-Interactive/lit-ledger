package models

// UploadStatus describes the state of a private staging session.
type UploadStatus string

const (
	// UploadUploading reserves space for an incoming file.
	UploadUploading UploadStatus = "uploading"
	// UploadUploaded indicates that the reserved bytes are staged for validation.
	UploadUploaded UploadStatus = "uploaded"
	// UploadRejected prevents discarded or invalid bytes from advancing.
	UploadRejected UploadStatus = "rejected"
	// UploadPublished means the library owns a separate, verified asset.
	UploadPublished UploadStatus = "published"
)

// UploadEPUBMetadata holds display suggestions from a staged EPUB package.
type UploadEPUBMetadata struct {
	Title   string `json:"title"`
	Creator string `json:"creator,omitempty"`
}

// UploadValidationError explains why a staged upload failed validation.
type UploadValidationError string

const (
	UploadInvalidEPUB     UploadValidationError = "invalid_epub"
	UploadContentMismatch UploadValidationError = "content_mismatch"
)

// UploadScanStatus describes the malware scan of the reserved bytes.
type UploadScanStatus string

const (
	UploadScanRunning  UploadScanStatus = "scanning"
	UploadScanClean    UploadScanStatus = "clean"
	UploadScanInfected UploadScanStatus = "infected"
	UploadScanFailed   UploadScanStatus = "failed"
	// UploadScanUnscanned marks a validated upload published by a server
	// with no malware scanner configured. The bytes passed EPUB
	// validation only; recording the state honestly beats blocking
	// publication forever (a scannerless deployment would otherwise
	// stall every upload before review) while never faking "clean".
	UploadScanUnscanned UploadScanStatus = "unscanned"
)

// UploadEditionReview is the uploader's explicit catalog target for a staged EPUB.
type UploadEditionReview struct {
	BookID     int64  `json:"bookId"`
	EditionID  *int64 `json:"editionId,omitempty"`
	NewEdition bool   `json:"newEdition,omitempty"`
}

// Valid reports whether exactly one catalog edition choice was provided.
func (r UploadEditionReview) Valid() bool {
	return r.BookID > 0 && r.NewEdition != (r.EditionID != nil) &&
		(r.EditionID == nil || *r.EditionID > 0)
}

// UploadSession tracks a private upload before it is attached to a catalog asset.
type UploadSession struct {
	ID              string
	LibraryID       int64
	UploaderUserID  int64
	FileName        string
	SizeBytes       int64
	SHA256          string
	StorageKey      string
	Status          UploadStatus
	EPUBMetadata    *UploadEPUBMetadata
	ValidationError UploadValidationError
	ScanStatus      UploadScanStatus
	EditionReview   *UploadEditionReview
	CreatedAt       UnixTime
	UpdatedAt       UnixTime
	DiscardedAt     *UnixTime
	PublishedAt     *UnixTime
}

// LibraryEPUBAsset describes one library-owned EPUB attachment.
type LibraryEPUBAsset struct {
	ID          string    `json:"id"`
	LibraryID   int64     `json:"libraryId"`
	EditionID   int64     `json:"editionId"`
	Format      string    `json:"format"`
	SizeBytes   int64     `json:"sizeBytes"`
	PublishedAt *UnixTime `json:"publishedAt"`
	StorageKey  string    `json:"-"`
	IntakeKey   string    `json:"-"`
}
