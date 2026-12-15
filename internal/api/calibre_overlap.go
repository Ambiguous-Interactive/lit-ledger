// Package api exposes the HTTP surface of lit-ledger.
//
// calibre_overlap.go defines the read-only overlap/history endpoints that
// project Phase 4 OverlapService output onto the public API. Writes go
// through calibre_schedule.go; book-level Calibre CRUD lives in calibre.go.
package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// BookPresenceTimelineDTO is the API-layer projection of
// services.BookPresenceTimeline. It exists so the on-the-wire JSON shape has
// stable camelCase field names (services types expose only struct field
// names, without JSON tags, because they are internal). The struct mirrors
// BookPresenceTimeline field-for-field; if that type grows a field, add it
// here too.
type BookPresenceTimelineDTO struct {
	BookID       int64                         `json:"bookId"`
	Observations []models.CalibreBookPresence  `json:"observations"`
	Tombstones   []models.CalibreBookTombstone `json:"tombstones"`
}

// newBookPresenceTimelineDTO converts a services.BookPresenceTimeline to the
// API DTO, replacing nil slices with empty ones so JSON emits `[]` instead
// of `null` (consistent with the rest of the API surface).
func newBookPresenceTimelineDTO(t services.BookPresenceTimeline) BookPresenceTimelineDTO {
	obs := t.Observations
	if obs == nil {
		obs = []models.CalibreBookPresence{}
	}
	tomb := t.Tombstones
	if tomb == nil {
		tomb = []models.CalibreBookTombstone{}
	}
	return BookPresenceTimelineDTO{
		BookID:       t.BookID,
		Observations: obs,
		Tombstones:   tomb,
	}
}

// CalibreOverlapHandler serves the read-only Calibre overlap endpoints:
// cross-library overlap rows and per-book presence / version timelines.
type CalibreOverlapHandler struct {
	svc     *services.OverlapService
	bookSvc *services.BookService
}

// NewCalibreOverlapHandler returns a CalibreOverlapHandler backed by the
// given OverlapService. The service must outlive the handler.
func NewCalibreOverlapHandler(svc *services.OverlapService) *CalibreOverlapHandler {
	requireNonNilDependency("NewCalibreOverlapHandler", "OverlapService", svc)
	return &CalibreOverlapHandler{svc: svc}
}

// WithBookService wires principal-aware book visibility checks for
// book-scoped Calibre overlap routes.
func (h *CalibreOverlapHandler) WithBookService(bookSvc *services.BookService) *CalibreOverlapHandler {
	h.bookSvc = bookSvc
	return h
}

func (h *CalibreOverlapHandler) requireVisibleBook(c *echo.Context, bookID int64) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return err
	}
	if h.bookSvc == nil {
		return services.ErrForbidden
	}
	_, err = h.bookSvc.GetByIDForPrincipal(c.Request().Context(), principal, bookID)
	return err
}

// ListOverlap returns every book that is currently present in two or more
// Calibre libraries. Response envelope matches the repo-wide ListResponse[T]
// convention (rule 12) even though the collection is unbounded and not
// paginated at the DB layer -- the view itself filters to library_count > 1
// so bounded cardinality is an emergent property of the data.
func (h *CalibreOverlapHandler) ListOverlap(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	rows, err := h.svc.ListOverlap(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if rows == nil {
		rows = []models.CalibreOverlapRow{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.CalibreOverlapRow]{
		Data: rows,
		Meta: unpagedListMetadata(len(rows)),
	})
}

// GetBookPresence returns the merged presence/tombstone timeline for one
// logical book.
func (h *CalibreOverlapHandler) GetBookPresence(c *echo.Context) error {
	bookID, err := parseID(c, "bookId")
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireVisibleBook(c, bookID); err != nil {
		return handleError(c, err)
	}

	timeline, err := h.svc.BookPresenceHistory(c.Request().Context(), bookID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[BookPresenceTimelineDTO]{
		Data: newBookPresenceTimelineDTO(timeline),
	})
}

// GetBookVersions returns the distinct file-hash versions observed for one
// book. Response is a ListResponse[BookVersion] so the frontend can render a
// stable table with a `meta.total` count, matching rule 12.
func (h *CalibreOverlapHandler) GetBookVersions(c *echo.Context) error {
	bookID, err := parseID(c, "bookId")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	if err := h.requireVisibleBook(c, bookID); err != nil {
		return handleError(c, err)
	}

	versions, err := h.svc.BookVersions(c.Request().Context(), bookID)
	if err != nil {
		return handleError(c, err)
	}
	if versions == nil {
		versions = []models.BookVersion{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.BookVersion]{
		Data: versions,
		Meta: unpagedListMetadata(len(versions)),
	})
}
