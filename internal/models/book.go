package models

// Book represents a cataloged work in the library.
type Book struct {
	ID              int64    `json:"id"`
	Title           string   `json:"title"`
	Subtitle        string   `json:"subtitle,omitempty"`
	Description     string   `json:"description,omitempty"`
	PageCount       int      `json:"pageCount,omitempty"`
	Language        string   `json:"language,omitempty"`
	PublicationDate string   `json:"publicationDate,omitempty"`
	CoverImagePath  string   `json:"coverImagePath,omitempty"`
	CreatedAt       UnixTime `json:"createdAt"`
	UpdatedAt       UnixTime `json:"updatedAt"`
}

// Author represents a person who contributed to a book.
type Author struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	SortName    string `json:"sortName,omitempty"`
	Bio         string `json:"bio,omitempty"`
	ExternalIDs string `json:"externalIds,omitempty"` // JSON blob
}

// BookAuthor links a book to an author with a specific role.
type BookAuthor struct {
	BookID   int64  `json:"bookId"`
	AuthorID int64  `json:"authorId"`
	Role     string `json:"role"`
}

// Publisher represents a publishing entity.
type Publisher struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Identifier represents an external identifier for a book.
type Identifier struct {
	ID     int64  `json:"id"`
	BookID int64  `json:"bookId"`
	Type   string `json:"type"`
	Value  string `json:"value"`
}

// BookSeries links a book to a series with a position.
type BookSeries struct {
	BookID   int64    `json:"bookId"`
	SeriesID int64    `json:"seriesId"`
	Position *float64 `json:"position,omitempty"`
}
