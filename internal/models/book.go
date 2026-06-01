package models

// MediaType enumerates the "how is this book embodied" axis independent of
// the ingesting source. The values are the full wire vocabulary surfaced on
// `Book.MediaType` and the `?mediaType=` list-filter parameter. Adding a
// new value is a four-touchpoint change: these constants, migration 020's
// CHECK list, the frontend `MediaType` union in `web/src/lib/types.ts`, and
// the `media-type-coverage` skill's enumeration.
const (
	// MediaTypeUnknown is the default stamped on any Book the ingest
	// path could not classify (manual edit, CSV/JSON import without
	// formats, early ebook_sync event that hasn't attached a format
	// yet). It is a legitimate terminal value — rendering "Unknown" in
	// the UI is preferred over lying about a book being digital or
	// physical.
	MediaTypeUnknown = "unknown"
	// MediaTypeDigital is stamped when the book has at least one
	// lit-ledger-observed digital format (epub, pdf, mobi, azw3, cbz,
	// cbr, djvu, txt, rtf).
	MediaTypeDigital = "digital"
	// MediaTypePhysical is stamped on connector-produced books that
	// describe a physical copy only (LibraryThing TSV / RSS today;
	// future Goodreads / Hardcover integrations are the same shape).
	MediaTypePhysical = "physical"
	// MediaTypeBoth is stamped when a single Book row has evidence of
	// both a digital format AND a physical edition. PR-4 (Workstream
	// 4c) is what actually populates this by folding cross-source
	// duplicates into one row; until then `both` only appears if a
	// caller explicitly sets it.
	MediaTypeBoth = "both"
)

// Book represents a cataloged work in one shared library.
//
// LibraryID is the Phase 6 authorization boundary; legacy single-library rows
// live in DefaultLibraryID.
//
// Scalar fields describe the work itself (Title, Subtitle, Description,
// PageCount, Language, PublicationDate). CoverImagePath points at a local
// cover file; CoverImageURL is an alternate remote URL when no file has
// been downloaded. Summary is a short editorial blurb distinct from
// Description. Rating is the 0.0–5.0 reader rating; nil means "unrated".
// PublisherID/SeriesID are nullable FKs; SeriesPosition is the book's
// position within its series and is pointer-typed so position 0 (a prequel)
// is distinguishable from "unset". Source is the registry id of the
// ingestor that wrote the row. MediaType describes how the book is
// embodied (digital/physical/both/unknown) independent of Source; it is
// derived at ingest time from the per-book format set and the connector's
// DefaultMediaType (see internal/services/mediatype.go).
//
// CoverGeneration is the additive cache-bust counter the enrichment
// apply path bumps on every invocation (even no-op merges) so the
// frontend cover URL — `${updatedAt}.${coverGeneration}` — varies
// even when the row content does not. See migration
// `026_book_cover_generation.sql` for the column rationale.
type Book struct {
	ID              int64    `json:"id"`
	LibraryID       int64    `json:"libraryId"`
	Title           string   `json:"title"`
	Subtitle        string   `json:"subtitle,omitempty"`
	Description     string   `json:"description,omitempty"`
	PageCount       int      `json:"pageCount,omitempty"`
	Language        string   `json:"language,omitempty"`
	PublicationDate string   `json:"publicationDate,omitempty"`
	CoverImagePath  string   `json:"coverImagePath,omitempty"`
	Summary         string   `json:"summary,omitempty"`
	Rating          *float64 `json:"rating,omitempty"`
	CoverImageURL   string   `json:"coverImageUrl,omitempty"`
	PublisherID     *int64   `json:"publisherId,omitempty"`
	SeriesID        *int64   `json:"seriesId,omitempty"`
	SeriesPosition  *float64 `json:"seriesPosition,omitempty"`
	Source          string   `json:"source"`
	MediaType       string   `json:"mediaType"`
	CreatedAt       UnixTime `json:"createdAt"`
	UpdatedAt       UnixTime `json:"updatedAt"`
	CoverGeneration int64    `json:"coverGeneration"`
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
//
// Deprecated: use books.series_id + books.series_position. The
// `book_series` join table is kept for read-compat but is no longer the
// source of truth; new code should read/write the scalar columns on the
// books row instead.
type BookSeries struct {
	BookID   int64    `json:"bookId"`
	SeriesID int64    `json:"seriesId"`
	Position *float64 `json:"position,omitempty"`
}

// BookFormat is a single Calibre-observed file-format copy of a book (epub,
// pdf, mobi, ...). Rows are owned by the Calibre sync service and replaced
// wholesale per-book on every sync so the set always matches Calibre's
// current view. RelativePath is the Calibre-relative path to the on-disk
// file (empty for future non-Calibre sources that surface formats without
// a local file). SizeBytes mirrors Calibre's `data.uncompressed_size`.
//
// SizeBytes == 0 is the single "size unknown or zero" sentinel. Calibre
// occasionally omits uncompressed_size and the schema column is nullable,
// but the repository scans SQL NULL back into 0, so callers and consumers
// must treat 0 uniformly as "no size to display" (the web UI already does
// this via a truthy `sizeBytes` check). Distinguishing genuine zero-byte
// files from "unknown" would require `*int64` across the wire + UI; the
// Calibre data has never surfaced that distinction in practice.
type BookFormat struct {
	ID           int64    `json:"id"`
	BookID       int64    `json:"bookId"`
	Format       string   `json:"format"`
	RelativePath string   `json:"relativePath,omitempty"`
	SizeBytes    int64    `json:"sizeBytes,omitempty"`
	CreatedAt    UnixTime `json:"createdAt"`
}
