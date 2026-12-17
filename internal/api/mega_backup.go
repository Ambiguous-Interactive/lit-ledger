package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// MegaBackupHandler handles HTTP requests for mega library backup operations.
type MegaBackupHandler struct {
	svc *services.MegaBackupService
}

// NewMegaBackupHandler returns a MegaBackupHandler backed by the given service.
func NewMegaBackupHandler(svc *services.MegaBackupService) *MegaBackupHandler {
	requireNonNilDependency("NewMegaBackupHandler", "MegaBackupService", svc)
	return &MegaBackupHandler{svc: svc}
}

// RunBackup triggers a manual mega library backup asynchronously.
func (h *MegaBackupHandler) RunBackup(c *echo.Context) error {
	record, err := h.svc.StartBackup(c.Request().Context(), "manual")
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusAccepted, ItemResponse[models.MegaBackupRecord]{Data: *record})
}

// GetStatus returns the current mega backup config and the latest backup status.
func (h *MegaBackupHandler) GetStatus(c *echo.Context) error {
	ctx := c.Request().Context()

	cfg, err := h.svc.GetConfig(ctx)
	if err != nil {
		return handleError(c, err)
	}

	records, _, err := h.svc.ListHistory(ctx, 1, 0)
	if err != nil {
		return handleError(c, err)
	}

	type statusResponse struct {
		Config     *models.MegaBackupConfig `json:"config"`
		LastBackup *models.MegaBackupRecord `json:"lastBackup,omitempty"`
	}

	resp := statusResponse{Config: cfg}
	if len(records) > 0 {
		resp.LastBackup = &records[0]
	}

	return c.JSON(http.StatusOK, ItemResponse[statusResponse]{Data: resp})
}

// ListHistory returns paginated mega backup history.
func (h *MegaBackupHandler) ListHistory(c *echo.Context) error {
	limit, offset := parsePagination(c)

	records, total, err := h.svc.ListHistory(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if records == nil {
		records = []models.MegaBackupRecord{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.MegaBackupRecord]{
		Data: records,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetHistory returns a single mega backup history record.
func (h *MegaBackupHandler) GetHistory(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	record, err := h.svc.GetHistory(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.MegaBackupRecord]{Data: *record})
}

// DeleteHistory removes a mega backup history record.
func (h *MegaBackupHandler) DeleteHistory(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteHistory(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// Verify runs verification on a specific backup.
func (h *MegaBackupHandler) Verify(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.Verify(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.MegaBackupVerifyResult]{Data: *result})
}

// Restore performs a restore from a mega library backup.
func (h *MegaBackupHandler) Restore(c *echo.Context) error {
	var req models.MegaBackupRestoreRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	result, err := h.svc.Restore(c.Request().Context(), &req)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.MegaBackupRestoreResult]{Data: *result})
}

// GetConfig returns the current mega backup configuration.
func (h *MegaBackupHandler) GetConfig(c *echo.Context) error {
	cfg, err := h.svc.GetConfig(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.MegaBackupConfig]{Data: *cfg})
}

// SaveConfig updates the mega backup configuration.
func (h *MegaBackupHandler) SaveConfig(c *echo.Context) error {
	var cfg models.MegaBackupConfig
	if err := c.Bind(&cfg); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	if err := h.svc.SaveConfig(c.Request().Context(), &cfg); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.MegaBackupConfig]{Data: cfg})
}
