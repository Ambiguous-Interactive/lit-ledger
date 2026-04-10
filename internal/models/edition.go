package models

// Edition represents a specific format or printing of a book.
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
