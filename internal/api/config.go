package api

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type setConfigRequest struct {
	Value string `json:"value"`
}

// ConfigHandler handles HTTP requests for application configuration.
//
// resetLimiter / resetLimiterOnce back the per-IP rate limiter shared by
// ResetAll and ResetKey (defined in config_reset.go). They are created
// lazily on first reset so non-reset code paths never allocate the
// limiter table — and so NewConfigHandler stays a one-arg constructor.
type ConfigHandler struct {
	svc              *services.ConfigService
	resetLimiterOnce sync.Once
	resetLimiter     *resetRateLimiter
}

// NewConfigHandler returns a ConfigHandler backed by the given service.
func NewConfigHandler(svc *services.ConfigService) *ConfigHandler {
	requireNonNilDependency("NewConfigHandler", "ConfigService", svc)
	return &ConfigHandler{svc: svc}
}

// configKeyValidators maps known, safety-sensitive config keys to a validator
// function run on the raw value before it is persisted. Unknown keys fall
// through to the generic behavior (no validation beyond non-empty key).
var configKeyValidators = map[string]func(string) error{
	config.AppConfigKeyDataDirectoryOverride: validateDataDirectoryOverrideValue,
	config.AppConfigKeyCalibreEnabled:        validateCalibreEnabledValue,
}

// validateDataDirectoryOverrideValue runs the same write-check the startup
// path runs, BUT expects its caller to have already trimmed leading/trailing
// whitespace so stored and validated values agree. An empty value is treated
// as "clear the override" and accepted: the Set handler deletes the row
// rather than persisting an empty string.
//
// Field is "value" (matching the JSON body field on setConfigRequest) so
// clients can bind the validation error back to the request shape. Client-
// facing Message embeds the config key (so operators see which key failed)
// but intentionally OMITS the raw filesystem path value — the raw path
// and underlying-error text go in Detail, which handleError logs server-
// side without serializing to the response. This prevents /api/config
// (unauthenticated) from being used to probe server filesystem state.
//
// Failure reasons are deliberately collapsed to two client-visible
// messages — "must be an absolute path" or "must be an existing, writable
// directory" — so a client cannot distinguish "not a directory" from "does
// not exist" from "permission denied". The specific failure taxonomy stays
// in Detail.
func validateDataDirectoryOverrideValue(value string) error {
	if value == "" {
		return nil
	}
	if !filepath.IsAbs(value) {
		return &services.ValidationError{
			Field: "value",
			// Only the config key (a compile-time constant, not caller
			// input) is interpolated; safe to echo to the client.
			Message: clientSafeMessage(fmt.Sprintf("must be an absolute path for %s", config.AppConfigKeyDataDirectoryOverride)),
			Detail:  fmt.Sprintf("rejected %q as non-absolute", value),
		}
	}
	if err := config.ValidateWritableDirectory(value, "value"); err != nil {
		return &services.ValidationError{
			Field: "value",
			// Only the config key (compile-time constant) is interpolated.
			Message: clientSafeMessage(fmt.Sprintf("must be an existing, writable directory for %s", config.AppConfigKeyDataDirectoryOverride)),
			Detail:  err.Error(),
		}
	}
	return nil
}

// validateCalibreEnabledValue expects its caller to have already trimmed
// whitespace. An empty value is treated as "no-op / unset" and accepted; the
// Set handler stores the empty string (distinct from the missing row).
//
// Field is "value" (matching the JSON body field on setConfigRequest) so
// clients can bind the validation error back to the request shape. Client-
// facing Message embeds the config key; the attempted value is routed to
// Detail for parity with validateDataDirectoryOverrideValue, so every
// validator in this package follows one uniform separation rule (client-
// safe Message, operator-only Detail).
func validateCalibreEnabledValue(value string) error {
	if value == "" {
		return nil
	}
	lower := strings.ToLower(value)
	if lower != "true" && lower != "false" {
		return &services.ValidationError{
			Field: "value",
			// Only the config key (compile-time constant) is interpolated.
			Message: clientSafeMessage(fmt.Sprintf("must be \"true\" or \"false\" for %s", config.AppConfigKeyCalibreEnabled)),
			Detail:  fmt.Sprintf("rejected %q as non-boolean", value),
		}
	}
	return nil
}

// List returns all config entries.
//
// Sensitivity-aware filtering (Phase 6): every row is cross-referenced
// against settings.Get(key) to decide whether to include it as-is, redact
// its value, or omit the row entirely. Legacy keys not yet migrated to
// the registry pass through unchanged so this handler stays
// backward-compatible while the rest of the codebase finishes Phase 1-2
// registrations.
//
//   - settings.Setting.TestOnly == true             → row omitted
//   - settings.Setting.Sensitivity == SensSecret    → row omitted
//   - settings.Setting.Sensitivity == SensRedactInList → row included,
//     Value replaced with "***"
//
// Filtering happens AFTER the repository call so the SQL surface stays
// untouched; the filter is a pure function over the response slice and
// is exercised directly by config_reset_test.go.
func (h *ConfigHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	configs, err := h.svc.List(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if configs == nil {
		configs = []models.AppConfig{}
	}
	configs = listAfterRedaction(configs)
	return c.JSON(http.StatusOK, ListResponse[models.AppConfig]{
		Data: configs,
		Meta: unpagedListMetadata(len(configs)),
	})
}

// Get returns a single config entry by key.
func (h *ConfigHandler) Get(c *echo.Context) error {
	key := c.Param("key")

	cfg, err := h.svc.Get(c.Request().Context(), key)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.AppConfig]{Data: *cfg})
}

// Set upserts a config entry by key. Known safety-sensitive keys are validated
// via configKeyValidators; unknown keys pass through unchanged.
//
// Special case for data_directory_override: an empty value means "clear the
// override" and deletes the row (if present). All stored values for keys with
// dedicated validators are trimmed before persistence so read-back matches the
// shape the validator accepted.
func (h *ConfigHandler) Set(c *echo.Context) error {
	key := c.Param("key")

	var req setConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	value := req.Value
	if _, ok := configKeyValidators[key]; ok {
		value = strings.TrimSpace(value)
	}
	if key == config.AppConfigKeyCalibreEnabled {
		value = strings.ToLower(value)
	}

	if validator, ok := configKeyValidators[key]; ok {
		if err := validator(value); err != nil {
			return handleError(c, err)
		}
	}

	// Empty-string semantics for data_directory_override: delete the row so
	// applyPersistedDataDirOverride treats it as unset on next startup. A
	// cleared override must not round-trip as an empty string stored in
	// app_config, which would look like a deliberate "empty" value to the
	// read-only peek at startup.
	if key == config.AppConfigKeyDataDirectoryOverride && value == "" {
		if err := h.svc.Delete(c.Request().Context(), key); err != nil && !errors.Is(err, db.ErrNotFound) {
			return handleError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}

	if err := h.svc.Set(c.Request().Context(), key, value); err != nil {
		return handleError(c, err)
	}

	cfg, err := h.svc.Get(c.Request().Context(), key)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.AppConfig]{Data: *cfg})
}

// Delete removes a config entry by key.
func (h *ConfigHandler) Delete(c *echo.Context) error {
	key := c.Param("key")

	if err := h.svc.Delete(c.Request().Context(), key); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}
