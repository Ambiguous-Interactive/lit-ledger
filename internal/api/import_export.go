package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// resolveImportTargetLibrary reads the optional "libraryId" query parameter,
// defaulting to the shared DefaultLibraryID when absent (mirroring the import
// service's *ToLibrary defaults), and authorizes the caller as a library_admin
// (or instance admin) of that library. The target is deliberately not read from
// multipart form fields: Echo's form helpers parse the upload body, so target
// authorization must finish before any FormFile/FormValue access.
func resolveImportTargetLibrary(c *echo.Context) (int64, error) {
	libraryID := models.DefaultLibraryID
	if raw := c.QueryParam("libraryId"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return 0, &services.ValidationError{Field: "libraryId", Message: "must be a positive library id"}
		}
		libraryID = parsed
	}
	if _, err := requireLibraryAdmin(c, libraryID); err != nil {
		return 0, err
	}
	return libraryID, nil
}

var maxImportFileSizeLimitMessage = fmt.Sprintf("file exceeds %d MiB limit", MaxImportFileSizeMiB)

// ImportExportHandler handles HTTP requests for import and export operations.
type ImportExportHandler struct {
	svc *services.ImportService
}

// NewImportExportHandler returns an ImportExportHandler backed by the given service.
func NewImportExportHandler(svc *services.ImportService) *ImportExportHandler {
	requireNonNilDependency("NewImportExportHandler", "ImportService", svc)
	return &ImportExportHandler{svc: svc}
}

// ImportCSV handles POST /api/import/csv — multipart file upload with column mapping.
func (h *ImportExportHandler) ImportCSV(c *echo.Context) error {
	libraryID, err := resolveImportTargetLibrary(c)
	if err != nil {
		return handleError(c, err)
	}

	file, err := c.FormFile("file")
	if err != nil {
		return handleError(c, &services.ValidationError{Field: "file", Message: "file is required"})
	}
	if file.Size > MaxImportFileSizeBytes {
		return handleError(c, &services.ValidationError{Field: "file", Message: maxImportFileSizeLimitMessage})
	}

	// Parse column mapping from form value.
	mappingStr := c.FormValue("mapping")
	var mapping map[string]string
	if mappingStr != "" {
		if err := json.Unmarshal([]byte(mappingStr), &mapping); err != nil {
			return handleError(c, &services.ValidationError{Field: "mapping", Message: "invalid JSON column mapping"})
		}
	}

	src, err := file.Open()
	if err != nil {
		return handleError(c, fmt.Errorf("opening uploaded file: %w", err))
	}
	defer src.Close()

	record, err := h.svc.ImportCSVToLibrary(c.Request().Context(), libraryID, file.Filename, src, mapping)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ImportLibraryThing handles POST /api/import/librarything — multipart file upload.
func (h *ImportExportHandler) ImportLibraryThing(c *echo.Context) error {
	libraryID, err := resolveImportTargetLibrary(c)
	if err != nil {
		return handleError(c, err)
	}

	file, err := c.FormFile("file")
	if err != nil {
		return handleError(c, &services.ValidationError{Field: "file", Message: "file is required"})
	}
	if file.Size > MaxImportFileSizeBytes {
		return handleError(c, &services.ValidationError{Field: "file", Message: maxImportFileSizeLimitMessage})
	}

	src, err := file.Open()
	if err != nil {
		return handleError(c, fmt.Errorf("opening uploaded file: %w", err))
	}
	defer src.Close()

	record, err := h.svc.ImportLibraryThingTSVToLibrary(c.Request().Context(), libraryID, file.Filename, src)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ImportJSON handles POST /api/import/json — multipart file upload.
func (h *ImportExportHandler) ImportJSON(c *echo.Context) error {
	libraryID, err := resolveImportTargetLibrary(c)
	if err != nil {
		return handleError(c, err)
	}

	file, err := c.FormFile("file")
	if err != nil {
		return handleError(c, &services.ValidationError{Field: "file", Message: "file is required"})
	}
	if file.Size > MaxImportFileSizeBytes {
		return handleError(c, &services.ValidationError{Field: "file", Message: maxImportFileSizeLimitMessage})
	}

	src, err := file.Open()
	if err != nil {
		return handleError(c, fmt.Errorf("opening uploaded file: %w", err))
	}
	defer src.Close()

	record, err := h.svc.ImportJSONToLibrary(c.Request().Context(), libraryID, file.Filename, src)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ListHistory handles GET /api/import/history — paginated list of import history.
func (h *ImportExportHandler) ListHistory(c *echo.Context) error {
	limit, offset := parsePagination(c)

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	records, total, err := h.svc.ListImportHistoryForPrincipal(c.Request().Context(), principal, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if records == nil {
		records = []models.ImportHistory{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.ImportHistory]{
		Data: records,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetHistory handles GET /api/import/history/:id — single import history record.
func (h *ImportExportHandler) GetHistory(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetImportHistoryForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.ImportHistory]{Data: *record})
}

// DeleteHistory handles DELETE /api/import/history/:id — delete import history
// record visible to the authenticated principal.
func (h *ImportExportHandler) DeleteHistory(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteImportHistoryForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ExportJSON handles GET /api/export/json — download JSON export.
func (h *ImportExportHandler) ExportJSON(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var buf bytes.Buffer
	if err := h.svc.ExportJSONForPrincipal(c.Request().Context(), principal, &buf); err != nil {
		return handleError(c, fmt.Errorf("exporting JSON: %w", err))
	}

	filename := fmt.Sprintf("lit-ledger-export-%s.json", time.Now().Format("20060102"))
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	return c.Blob(http.StatusOK, "application/json", buf.Bytes())
}

// ExportCSV handles GET /api/export/csv — download CSV export.
func (h *ImportExportHandler) ExportCSV(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var buf bytes.Buffer
	if err := h.svc.ExportCSVForPrincipal(c.Request().Context(), principal, &buf); err != nil {
		return handleError(c, fmt.Errorf("exporting CSV: %w", err))
	}

	filename := fmt.Sprintf("lit-ledger-export-%s.csv", time.Now().Format("20060102"))
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	return c.Blob(http.StatusOK, "text/csv", buf.Bytes())
}
