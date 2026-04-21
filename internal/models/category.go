package models

// Category represents a hierarchical classification for books.
type Category struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId,omitempty"`
	Slug     string `json:"slug"`
}

// Tag represents a user-defined label for books.
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Series represents a named sequence of related books. SortName is the
// canonical sort form (e.g. "Foundation, The" for "The Foundation") added
// in migration 018 so UpsertSeries can carry a curated ordering key; it is
// optional on older rows.
type Series struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	SortName    string `json:"sortName,omitempty"`
	Description string `json:"description,omitempty"`
}
