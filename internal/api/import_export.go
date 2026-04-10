package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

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
func (h *ImportExportHandler) ImportCSV(c echo.Context) error {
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

	// Parse column mapping from form value.
	mappingStr := c.FormValue("mapping")
	var mapping map[string]string
	if mappingStr != "" {
		if err := json.Unmarshal([]byte(mappingStr), &mapping); err != nil {
			return handleError(c, &services.ValidationError{Field: "mapping", Message: "invalid JSON column mapping"})
		}
	}

	record, err := h.svc.ImportCSV(c.Request().Context(), file.Filename, src, mapping)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ImportLibraryThing handles POST /api/import/librarything — multipart file upload.
func (h *ImportExportHandler) ImportLibraryThing(c echo.Context) error {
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

	record, err := h.svc.ImportLibraryThingTSV(c.Request().Context(), file.Filename, src)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ImportJSON handles POST /api/import/json — multipart file upload.
func (h *ImportExportHandler) ImportJSON(c echo.Context) error {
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

	record, err := h.svc.ImportJSON(c.Request().Context(), file.Filename, src)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.ImportHistory]{Data: *record})
}

// ListHistory handles GET /api/import/history — paginated list of import history.
func (h *ImportExportHandler) ListHistory(c echo.Context) error {
	limit, offset := parsePagination(c)

	records, total, err := h.svc.ListImportHistory(c.Request().Context(), limit, offset)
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
func (h *ImportExportHandler) GetHistory(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetImportHistory(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.ImportHistory]{Data: *record})
}

// DeleteHistory handles DELETE /api/import/history/:id — delete import history record.
func (h *ImportExportHandler) DeleteHistory(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteImportHistory(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ExportJSON handles GET /api/export/json — download JSON export.
func (h *ImportExportHandler) ExportJSON(c echo.Context) error {
	var buf bytes.Buffer
	if err := h.svc.ExportJSON(c.Request().Context(), &buf); err != nil {
		return handleError(c, fmt.Errorf("exporting JSON: %w", err))
	}

	filename := fmt.Sprintf("lit-ledger-export-%s.json", time.Now().Format("20060102"))
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	return c.Blob(http.StatusOK, "application/json", buf.Bytes())
}

// ExportCSV handles GET /api/export/csv — download CSV export.
func (h *ImportExportHandler) ExportCSV(c echo.Context) error {
	var buf bytes.Buffer
	if err := h.svc.ExportCSV(c.Request().Context(), &buf); err != nil {
		return handleError(c, fmt.Errorf("exporting CSV: %w", err))
	}

	filename := fmt.Sprintf("lit-ledger-export-%s.csv", time.Now().Format("20060102"))
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	return c.Blob(http.StatusOK, "text/csv", buf.Bytes())
}
