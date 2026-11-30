package models

// KOReaderPosition is a private XPointer in a single published EPUB.
type KOReaderPosition struct {
	Locator    string   `json:"locator"`
	Percentage float64  `json:"percentage"`
	Device     string   `json:"device"`
	DeviceID   string   `json:"deviceId"`
	UpdatedAt  UnixTime `json:"updatedAt"`
}

// KOReaderPositionExport combines an owned position with its exact asset identity.
type KOReaderPositionExport struct {
	AssetID   string `json:"assetId"`
	LibraryID int64  `json:"libraryId"`
	KOReaderPosition
}
