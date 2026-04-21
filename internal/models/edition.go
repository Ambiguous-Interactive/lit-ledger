package models

// Edition represents a specific format or printing of a book.
//
// PR-4 Workstream 4c extended the row shape with source-aware columns
// (SourceID, ExternalID, CreatedAt) so the cross-source dedupe path can
// fold matching works via a work key and attach a new edition rather than
// creating a duplicate Book row. The pre-existing fields (ISBN / Pages /
// Dimensions / Weight / Notes) describe the physical characteristics of
// the printing; the new fields describe who said so and when.
type Edition struct {
	ID         int64  `json:"id"`
	BookID     int64  `json:"bookId"`
	Format     string `json:"format"`
	IsPhysical bool   `json:"isPhysical"`
	ISBN       string `json:"isbn,omitempty"`
	Pages      int    `json:"pages,omitempty"`
	Dimensions string `json:"dimensions,omitempty"`
	Weight     string `json:"weight,omitempty"`
	Notes      string `json:"notes,omitempty"`

	// SourceID is the internal/sources registry id of the connector that
	// produced this edition (calibre / librarything / manual / ...). Empty
	// string for pre-PR-4 rows that were inserted before migration 021
	// stamped source_id on every edition; the dedupe path treats those as
	// legacy untagged rows and re-stamps them when their book is re-synced.
	SourceID string `json:"sourceId,omitempty"`
	// ExternalID is the source-native identifier (Calibre book id,
	// LibraryThing work id, etc.) when known. Used as a fast-path hint by
	// the dedupe code so a re-sync can short-circuit the work-key match.
	ExternalID string `json:"externalId,omitempty"`
	// CreatedAt is the Unix-millisecond stamp on insert. Nil for pre-PR-4
	// rows inserted before migration 021 added the column.
	CreatedAt *UnixTime `json:"createdAt,omitempty"`
}

// BookInstance represents a specific owned copy of an edition.
type BookInstance struct {
	ID                int64  `json:"id"`
	EditionID         int64  `json:"editionId"`
	Condition         string `json:"condition,omitempty"`
	AcquisitionDate   string `json:"acquisitionDate,omitempty"`
	AcquisitionSource string `json:"acquisitionSource,omitempty"`
	AcquisitionPrice  string `json:"acquisitionPrice,omitempty"`
	Location          string `json:"location,omitempty"`
	Notes             string `json:"notes,omitempty"`
	IsActive          bool   `json:"isActive"`
}

// DigitalFile represents a digital copy of an edition.
type DigitalFile struct {
	ID           int64     `json:"id"`
	EditionID    int64     `json:"editionId"`
	FilePath     string    `json:"filePath"`
	FileSize     int64     `json:"fileSize,omitempty"`
	FileHash     string    `json:"fileHash,omitempty"`
	CalibreID    *int64    `json:"calibreId,omitempty"`
	LastSyncedAt *UnixTime `json:"lastSyncedAt,omitempty"`
}
