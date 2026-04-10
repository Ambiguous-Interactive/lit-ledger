package api

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type setConfigRequest struct {
	Value string `json:"value"`
}

// ConfigHandler handles HTTP requests for application configuration.
type ConfigHandler struct {
	svc *services.ConfigService
}

// NewConfigHandler returns a ConfigHandler backed by the given service.
func NewConfigHandler(svc *services.ConfigService) *ConfigHandler {
	requireNonNilDependency("NewConfigHandler", "ConfigService", svc)
	return &ConfigHandler{svc: svc}
}

// List returns all config entries.
func (h *ConfigHandler) List(c echo.Context) error {
	configs, err := h.svc.List(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if configs == nil {
		configs = []models.AppConfig{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.AppConfig]{
		Data: configs,
		Meta: ListMetadata{
			Total:  len(configs),
			Limit:  len(configs),
			Offset: 0,
		},
	})
}

// Get returns a single config entry by key.
func (h *ConfigHandler) Get(c echo.Context) error {
	key := c.Param("key")

	cfg, err := h.svc.Get(c.Request().Context(), key)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.AppConfig]{Data: *cfg})
}

// Set upserts a config entry by key.
func (h *ConfigHandler) Set(c echo.Context) error {
	key := c.Param("key")

	var req setConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	if err := h.svc.Set(c.Request().Context(), key, req.Value); err != nil {
		return handleError(c, err)
	}

	cfg, err := h.svc.Get(c.Request().Context(), key)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.AppConfig]{Data: *cfg})
}

// Delete removes a config entry by key.
func (h *ConfigHandler) Delete(c echo.Context) error {
	key := c.Param("key")

	if err := h.svc.Delete(c.Request().Context(), key); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}
