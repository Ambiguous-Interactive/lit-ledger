package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createLibraryRequest struct {
	Name        string `json:"name"`
	LibraryPath string `json:"libraryPath"`
}

type updateLibraryRequest struct {
	Name        string `json:"name"`
	LibraryPath string `json:"libraryPath"`
	IsActive    *bool  `json:"isActive,omitempty"`
}

// CalibreHandler handles Calibre integration API endpoints.
type CalibreHandler struct {
	svc *services.CalibreSyncService
}

// NewCalibreHandler returns a CalibreHandler backed by the given service.
func NewCalibreHandler(svc *services.CalibreSyncService) *CalibreHandler {
	requireNonNilDependency("NewCalibreHandler", "CalibreSyncService", svc)
	return &CalibreHandler{svc: svc}
}

// ListLibraries returns all configured Calibre libraries.
func (h *CalibreHandler) ListLibraries(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	libs, err := h.svc.ListLibraries(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if libs == nil {
		libs = []models.CalibreLibrary{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.CalibreLibrary]{
		Data: libs,
		Meta: unpagedListMetadata(len(libs)),
	})
}

// CreateLibrary adds a new Calibre library and returns it.
func (h *CalibreHandler) CreateLibrary(c *echo.Context) error {
	var req createLibraryRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	lib, err := h.svc.AddLibrary(c.Request().Context(), req.Name, req.LibraryPath)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.CalibreLibrary]{Data: *lib})
}

// GetLibrary returns a single Calibre library by ID.
func (h *CalibreHandler) GetLibrary(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	lib, err := h.svc.GetLibrary(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.CalibreLibrary]{Data: *lib})
}

// UpdateLibrary modifies an existing Calibre library and returns the updated version.
func (h *CalibreHandler) UpdateLibrary(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateLibraryRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	updated, err := h.svc.UpdateLibrarySettings(c.Request().Context(), id, req.Name, req.LibraryPath, req.IsActive)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.CalibreLibrary]{Data: *updated})
}

// DeleteLibrary removes a Calibre library by ID.
func (h *CalibreHandler) DeleteLibrary(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteLibrary(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// TriggerSync starts a sync operation for the specified Calibre library in the
// background and returns the initial sync log with status "running" immediately.
func (h *CalibreHandler) TriggerSync(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	syncLog, err := h.svc.SyncAsync(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusAccepted, ItemResponse[models.CalibreSyncLog]{Data: *syncLog})
}

// GetSyncHistory returns paginated sync history for a Calibre library.
func (h *CalibreHandler) GetSyncHistory(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	limit, offset := parsePagination(c)

	logs, total, err := h.svc.GetSyncHistory(c.Request().Context(), id, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if logs == nil {
		logs = []models.CalibreSyncLog{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.CalibreSyncLog]{
		Data: logs,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// InspectCopyRepair returns current Calibre source evidence for the catalog book.
func (h *CalibreHandler) InspectCopyRepair(c *echo.Context) error {
	bookID, err := parsePositiveInt64QueryParam(c, "bookId")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	ctx := c.Request().Context()
	var preview services.CalibreCopyRepairPreview
	if c.QueryParam("mappingId") != "" {
		mappingID, err := parsePositiveInt64QueryParam(c, "mappingId")
		if err != nil {
			return handleError(c, err)
		}
		preview, err = h.svc.GetCalibreCopySplitProposalForPrincipal(ctx, principal, bookID, mappingID)
		if err != nil {
			return handleError(c, err)
		}
	} else {
		preview, err = h.svc.GetCopyRepairPreviewForPrincipal(ctx, principal, bookID)
		if err != nil {
			return handleError(c, err)
		}
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[services.CalibreCopyRepairPreview]{Data: preview})
}

type applyCalibreCopySplitRequest struct {
	Token string `json:"token"`
}

type applyCalibreCopySplitResult struct {
	BookID int64 `json:"bookId"`
}

// ApplyCopyRepair moves the selected verified Calibre copy to a new catalog book.
func (h *CalibreHandler) ApplyCopyRepair(c *echo.Context) error {
	bookID, err := parsePositiveInt64QueryParam(c, "bookId")
	if err != nil {
		return handleError(c, err)
	}
	mappingID, err := parsePositiveInt64QueryParam(c, "mappingId")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var request applyCalibreCopySplitRequest
	if err := c.Bind(&request); err != nil || request.Token == "" {
		return handleError(c, &services.ValidationError{Field: "token", Message: "a confirmed repair preview is required"})
	}
	newBookID, err := h.svc.UpdateCalibreCopyForPrincipal(c.Request().Context(), principal, bookID, mappingID, request.Token)
	if err != nil {
		return handleError(c, err)
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[applyCalibreCopySplitResult]{Data: applyCalibreCopySplitResult{BookID: newBookID}})
}
