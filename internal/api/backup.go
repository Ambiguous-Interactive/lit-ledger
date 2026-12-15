package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// BackupHandler handles HTTP requests for backup operations.
type BackupHandler struct {
	svc *services.BackupService
}

// NewBackupHandler returns a BackupHandler backed by the given service.
func NewBackupHandler(svc *services.BackupService) *BackupHandler {
	requireNonNilDependency("NewBackupHandler", "BackupService", svc)
	return &BackupHandler{svc: svc}
}

// Create triggers a new backup and returns the backup record.
func (h *BackupHandler) Create(c *echo.Context) error {
	record, err := h.svc.CreateBackup(c.Request().Context(), "manual")
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.BackupRecord]{Data: *record})
}

// List returns a paginated list of backup history records.
func (h *BackupHandler) List(c *echo.Context) error {
	limit, offset := parsePagination(c)

	records, total, err := h.svc.ListBackups(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if records == nil {
		records = []models.BackupRecord{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.BackupRecord]{
		Data: records,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetByID returns a single backup record by ID.
func (h *BackupHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetBackup(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.BackupRecord]{Data: *record})
}

// Delete removes a backup file and its history record.
func (h *BackupHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteBackup(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// Verify checks the integrity of a backup file.
func (h *BackupHandler) Verify(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.VerifyBackup(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetBackup(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.BackupRecord]{Data: *record})
}

// Download serves the backup archive file for download.
func (h *BackupHandler) Download(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetBackup(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	if record.Status != models.BackupStatusCompleted {
		return handleError(c, &services.ValidationError{
			Field:   "status",
			Message: "can only download completed backups",
		})
	}

	filePath, err := h.svc.GetBackupFilePath(record)
	if err != nil {
		return handleError(c, fmt.Errorf("resolving backup download path for %d: %w", record.ID, err))
	}
	c.Response().Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=%q", record.Filename))
	c.Response().Header().Set("Content-Type", "application/gzip")

	return c.FileFS(filepath.Base(filePath), os.DirFS(filepath.Dir(filePath)))
}
