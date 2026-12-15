// Package api (sources_handler.go) — HTTP endpoints for the generic
// SourceConnector abstraction introduced in Commit 3 of the sources
// overhaul.
//
// Endpoint summary (all JSON unless noted):
//
//	GET    /api/source-connectors           — registered connectors + metadata
//	GET    /api/source-configs              — list user-created instances
//	GET    /api/source-configs/:id          — single instance
//	POST   /api/source-configs              — create (validates against
//	                                          connector.SettingsSchema)
//	PUT    /api/source-configs/:id          — update
//	DELETE /api/source-configs/:id          — delete (cascades schedule)
//	POST   /api/source-configs/:id/test     — connector.Test dispatch
//	POST   /api/source-configs/:id/sync     — connector.Sync dispatch
//	POST   /api/source-configs/:id/import   — multipart file → ImportOnce
//	PUT    /api/source-configs/:id/schedule — upsert cron schedule
//	DELETE /api/source-configs/:id/schedule — remove cron schedule
//
// Validation policy: Settings on create/update is required to be valid
// JSON; the handler does not currently enforce a full JSON-Schema match
// (no such library is on go.mod), but every connector parses its own
// Settings and returns an error for structural problems, which this
// handler surfaces as 400.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	"github.com/labstack/echo/v5"
	"github.com/robfig/cron/v3"
)

// SchedulerReloader is the minimal surface the handler needs to poke the
// live gocron runner after a schedule mutation. SourceSchedulerService
// implements this; tests substitute a small fake.
type SchedulerReloader interface {
	Reload(ctx context.Context) error
}

// cronParser parses 5-field cron expressions the same way
// github.com/go-co-op/gocron/v2 does internally (no seconds field). Shared
// as a package var so every call site uses the same grammar.
var cronParser = cron.NewParser(
	cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
)

// SourcesHandlerV2 serves the SourceConnector endpoints. Named with a
// V2 suffix to avoid colliding with the pre-existing SourcesHandler in
// sources.go which exposes the static sources.Registry.
type SourcesHandlerV2 struct {
	registry *connector.Registry
	repo     *db.SourceConfigRepository
	// reloader, when non-nil, is poked after successful SetSchedule /
	// ClearSchedule writes so the in-process gocron runner picks the
	// change up without a restart. The field is an interface so tests can
	// substitute a fake; production wires this to
	// *services.SourceSchedulerService via SetReloader (router.go creates
	// the handler before the scheduler to avoid a circular dependency).
	reloader SchedulerReloader
}

// NewSourcesHandlerV2 returns a handler wired to the given registry and
// repository. Both dependencies must outlive the handler. The scheduler
// reloader is injected later via SetReloader because it is constructed
// after the handler (see router.go).
func NewSourcesHandlerV2(registry *connector.Registry, repo *db.SourceConfigRepository) *SourcesHandlerV2 {
	requireNonNilDependency("NewSourcesHandlerV2", "connector.Registry", registry)
	requireNonNilDependency("NewSourcesHandlerV2", "SourceConfigRepository", repo)
	return &SourcesHandlerV2{registry: registry, repo: repo}
}

// SetReloader injects the scheduler reloader used after successful
// schedule mutations. Callers may pass nil to disable reload pokes (e.g.,
// in tests that only want to exercise the repository writes). The field
// is an interface to keep scheduler construction decoupled from handler
// construction; router.go wires the concrete SourceSchedulerService in
// after it is built.
func (h *SourcesHandlerV2) SetReloader(r SchedulerReloader) {
	h.reloader = r
}

// connectorDescriptor is the JSON shape of a registered connector in the
// GET /api/source-connectors response.
type connectorDescriptor struct {
	ID             string                 `json:"id"`
	DisplayName    string                 `json:"displayName"`
	Icon           string                 `json:"icon"`
	Capabilities   []connector.Capability `json:"capabilities"`
	SettingsSchema json.RawMessage        `json:"settingsSchema"`
}

// ListConnectors returns metadata for every registered connector.
func (h *SourcesHandlerV2) ListConnectors(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	conns := h.registry.List()
	out := make([]connectorDescriptor, 0, len(conns))
	for _, conn := range conns {
		src, _ := sources.Get(conn.SourceID())
		out = append(out, connectorDescriptor{
			ID:             conn.SourceID(),
			DisplayName:    src.DisplayName,
			Icon:           src.Icon,
			Capabilities:   conn.Capabilities(),
			SettingsSchema: conn.SettingsSchema(),
		})
	}
	return c.JSON(http.StatusOK, ListResponse[connectorDescriptor]{
		Data: out,
		Meta: unpagedListMetadata(len(out)),
	})
}

// createSourceConfigRequest is the JSON body of POST /api/source-configs.
type createSourceConfigRequest struct {
	LibraryID int64           `json:"libraryId,omitempty"`
	SourceID  string          `json:"sourceId"`
	Label     string          `json:"label"`
	Settings  json.RawMessage `json:"settings,omitempty"`
	Enabled   *bool           `json:"enabled,omitempty"`
}

// updateSourceConfigRequest is the JSON body of PUT /api/source-configs/:id.
type updateSourceConfigRequest struct {
	Label    string          `json:"label"`
	Settings json.RawMessage `json:"settings,omitempty"`
	Enabled  *bool           `json:"enabled,omitempty"`
}

// scheduleRequest is the JSON body of PUT /api/source-configs/:id/schedule.
type scheduleRequestBody struct {
	Cron string `json:"cron"`
}

// syncReportDTO mirrors connector.SyncReport for JSON serialization. The
// Duration field is reported as nanoseconds (int64) under the key
// "durationNanos" so the wire shape matches connector.SyncReport's
// `json:"durationNanos"` tag and the TypeScript SourceSyncReport type.
// The frontend converts nanoseconds to ms/s for display.
type syncReportDTO struct {
	Added         int      `json:"added"`
	Updated       int      `json:"updated"`
	Removed       int      `json:"removed"`
	Skipped       int      `json:"skipped"`
	Errors        []string `json:"errors,omitempty"`
	DurationNanos int64    `json:"durationNanos"`
}

func toReportDTO(rep *connector.SyncReport) syncReportDTO {
	if rep == nil {
		return syncReportDTO{DurationNanos: int64(0 * time.Second)}
	}
	return syncReportDTO{
		Added:         rep.Added,
		Updated:       rep.Updated,
		Removed:       rep.Removed,
		Skipped:       rep.Skipped,
		Errors:        rep.Errors,
		DurationNanos: rep.Duration.Nanoseconds(),
	}
}

// validateSettings asserts that raw is either empty or a valid JSON object.
// Deeper structural validation is delegated to the connector itself.
func validateSettings(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return &services.ValidationError{Field: "settings", Message: "must be valid JSON"}
	}
	if _, ok := v.(map[string]any); !ok {
		return &services.ValidationError{Field: "settings", Message: "must be a JSON object"}
	}
	return nil
}

// ListConfigs returns source config rows the caller may administer. Instance
// admins see every row; a library_admin sees only the configs in the libraries
// they administer, filtered at the SQL layer (ListByLibraryIDs) rather than
// fetching all rows and discarding the unauthorized ones in memory.
func (h *SourcesHandlerV2) ListConfigs(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var configs []models.SourceConfig
	if principal.InstanceAdmin {
		configs, err = h.repo.List(c.Request().Context())
	} else {
		configs, err = h.repo.ListByLibraryIDs(c.Request().Context(), principal.AdminLibraryIDs())
	}
	if err != nil {
		return handleError(c, err)
	}
	if configs == nil {
		configs = []models.SourceConfig{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.SourceConfig]{
		Data: configs,
		Meta: unpagedListMetadata(len(configs)),
	})
}

// GetConfig returns a single source config row, scoped to a library the caller
// administers.
func (h *SourcesHandlerV2) GetConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, err := h.repo.Get(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, cfg.LibraryID); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.SourceConfig]{Data: *cfg})
}

// CreateConfig creates a new source config after validating the sourceId
// is registered and the settings blob parses.
func (h *SourcesHandlerV2) CreateConfig(c *echo.Context) error {
	var req createSourceConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	// Resolve and authorize the target library before any body validation so a
	// caller cannot probe connector registration or settings parsing against a
	// library they do not administer. An omitted libraryId defaults to the
	// shared DefaultLibraryID (mirroring the repository's
	// defaultLibraryIDWhenUnset).
	libraryID := req.LibraryID
	if libraryID == 0 {
		libraryID = models.DefaultLibraryID
	}
	if libraryID <= 0 {
		return handleError(c, &services.ValidationError{Field: "libraryId", Message: "must be a positive library id"})
	}
	if _, err := requireLibraryAdmin(c, libraryID); err != nil {
		return handleError(c, err)
	}

	if req.SourceID == "" {
		return handleError(c, &services.ValidationError{Field: "sourceId", Message: "is required"})
	}
	if req.Label == "" {
		return handleError(c, &services.ValidationError{Field: "label", Message: "is required"})
	}
	if _, ok := h.registry.Get(req.SourceID); !ok {
		return handleError(c, &services.ValidationError{
			Field: "sourceId",
			// req.SourceID is caller-supplied input, not server internals;
			// echoing it back names the rejected value for the client.
			Message: clientSafeMessage(fmt.Sprintf("no connector registered for source %q", req.SourceID)),
		})
	}
	if err := validateSettings(req.Settings); err != nil {
		return handleError(c, err)
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	cfg := &models.SourceConfig{
		LibraryID: libraryID,
		SourceID:  req.SourceID,
		Label:     req.Label,
		Settings:  req.Settings,
		Enabled:   enabled,
	}
	if err := h.repo.Create(c.Request().Context(), cfg); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[models.SourceConfig]{Data: *cfg})
}

// UpdateConfig updates label / settings / enabled on an existing row.
func (h *SourcesHandlerV2) UpdateConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, err := h.repo.Get(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, cfg.LibraryID); err != nil {
		return handleError(c, err)
	}

	var req updateSourceConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	if req.Label != "" {
		cfg.Label = req.Label
	}
	if len(req.Settings) > 0 {
		if err := validateSettings(req.Settings); err != nil {
			return handleError(c, err)
		}
		cfg.Settings = req.Settings
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if err := h.repo.Update(c.Request().Context(), cfg); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.SourceConfig]{Data: *cfg})
}

// DeleteConfig removes a row by ID; schedules cascade via the FK. The row is
// fetched first so the caller's library_admin grant can be checked against the
// config's own library before deletion.
func (h *SourcesHandlerV2) DeleteConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, err := h.repo.Get(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, cfg.LibraryID); err != nil {
		return handleError(c, err)
	}
	if err := h.repo.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// loadConnector resolves the connector for a config or returns an error. It
// also enforces that the caller is a library_admin (or instance admin) of the
// config's own library before any connector state is revealed, so the dispatch
// endpoints (test/sync/import/schedule) inherit per-library authorization from
// one place.
func (h *SourcesHandlerV2) loadConnector(ctx *echo.Context, id int64) (*models.SourceConfig, connector.Connector, error) {
	cfg, err := h.repo.Get(ctx.Request().Context(), id)
	if err != nil {
		return nil, nil, err
	}
	if err := authorizeExistingLibraryResource(ctx, cfg.LibraryID); err != nil {
		return nil, nil, err
	}
	conn, ok := h.registry.Get(cfg.SourceID)
	if !ok {
		return cfg, nil, &services.ValidationError{
			Field: "sourceId",
			// cfg.SourceID is a persisted identifier previously accepted via
			// the Create path; it is a known-safe tag for client display.
			Message: clientSafeMessage(fmt.Sprintf("no connector registered for source %q", cfg.SourceID)),
		}
	}
	return cfg, conn, nil
}

// TestConfig dispatches to connector.Test.
func (h *SourcesHandlerV2) TestConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, conn, err := h.loadConnector(c, id)
	if err != nil {
		return handleError(c, err)
	}
	if !connector.HasCapability(conn, connector.CapTestConnection) {
		return handleError(c, &services.ValidationError{
			Field:   "capability",
			Message: "connector does not support test_connection",
		})
	}
	if err := conn.Test(c.Request().Context(), toConnectorConfig(cfg)); err != nil {
		if errors.Is(err, connector.ErrUnsupported) {
			return handleError(c, &services.ValidationError{
				Field:   "capability",
				Message: "connector does not support test_connection",
			})
		}
		// Raw connector error may include credential fragments, remote
		// hostnames, stack traces, or filesystem paths — log it for
		// operators and return a generic client message instead.
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("connector test failed: id=%d err=%v", id, err))
		return c.JSON(http.StatusOK, ItemResponse[testResultDTO]{
			Data: testResultDTO{OK: false, Message: "connection test failed"},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[testResultDTO]{
		Data: testResultDTO{OK: true},
	})
}

// testResultDTO is the response shape of POST .../test.
type testResultDTO struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// SyncConfig dispatches to connector.Sync.
func (h *SourcesHandlerV2) SyncConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, conn, err := h.loadConnector(c, id)
	if err != nil {
		return handleError(c, err)
	}
	if !connector.HasCapability(conn, connector.CapContinuousSync) {
		return handleError(c, &services.ValidationError{
			Field:   "capability",
			Message: "connector does not support continuous_sync",
		})
	}
	rep, err := conn.Sync(c.Request().Context(), toConnectorConfig(cfg))
	if err != nil {
		if errors.Is(err, connector.ErrUnsupported) {
			return handleError(c, &services.ValidationError{
				Field:   "capability",
				Message: "connector does not support continuous_sync",
			})
		}
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[syncReportDTO]{Data: toReportDTO(rep)})
}

// ImportConfig dispatches to connector.ImportOnce. Accepts a multipart
// form upload under the key "file".
func (h *SourcesHandlerV2) ImportConfig(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, conn, err := h.loadConnector(c, id)
	if err != nil {
		return handleError(c, err)
	}
	if !connector.HasCapability(conn, connector.CapOneShotImport) {
		return handleError(c, &services.ValidationError{
			Field:   "capability",
			Message: "connector does not support one_shot_import",
		})
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		return handleError(c, &services.ValidationError{Field: "file", Message: "is required (multipart form)"})
	}
	fh, err := fileHeader.Open()
	if err != nil {
		return handleError(c, fmt.Errorf("opening uploaded file: %w", err))
	}
	defer fh.Close()

	rep, err := conn.ImportOnce(c.Request().Context(), toConnectorConfig(cfg), fh)
	if err != nil {
		if errors.Is(err, connector.ErrUnsupported) {
			return handleError(c, &services.ValidationError{
				Field:   "capability",
				Message: "connector does not support one_shot_import",
			})
		}
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[syncReportDTO]{Data: toReportDTO(rep)})
}

// SetSchedule upserts the cron schedule for a config.
func (h *SourcesHandlerV2) SetSchedule(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, conn, err := h.loadConnector(c, id)
	if err != nil {
		return handleError(c, err)
	}
	if !connector.HasCapability(conn, connector.CapContinuousSync) {
		return handleError(c, &services.ValidationError{
			Field:   "capability",
			Message: "connector does not support continuous_sync; schedules are unusable",
		})
	}

	var req scheduleRequestBody
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	if req.Cron == "" {
		return handleError(c, &services.ValidationError{Field: "cron", Message: "is required"})
	}
	// Validate the cron expression up front so callers get a 400 with a
	// structured ValidationError rather than a 500 when the scheduler
	// later fails to build the job definition. Uses the same 5-field
	// grammar as the gocron-backed scheduler.
	//
	// The parser's error text may carry structural parse details (field
	// offsets, tokens from the supplied expression, library internals);
	// log it server-side and return a generic client message so a caller
	// cannot use the validation response to probe the parser's grammar
	// or echo back injected text.
	if _, err := cronParser.Parse(req.Cron); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rejected source schedule: id=%d err=%v", cfg.ID, err))
		return handleError(c, &services.ValidationError{
			Field:   "cron",
			Message: "invalid cron expression",
			Detail:  err.Error(),
		})
	}
	if err := h.repo.SetSchedule(c.Request().Context(), cfg.ID, req.Cron); err != nil {
		return handleError(c, err)
	}
	// Poke the live scheduler so the new/updated job takes effect
	// without a process restart. A reload failure is logged but does
	// NOT fail the HTTP request: the schedule row is persisted, and
	// the scheduler will pick it up on its next periodic reload or
	// process restart.
	if h.reloader != nil {
		if err := h.reloader.Reload(c.Request().Context()); err != nil {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("source scheduler reload after SetSchedule(config=%d) failed: %v", cfg.ID, err))
		}
	}
	sched, err := h.repo.GetSchedule(c.Request().Context(), cfg.ID)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.SourceConfigSchedule]{Data: *sched})
}

// ClearSchedule removes the schedule row for a config. The parent config is
// fetched first so the caller's library_admin grant is checked against its
// library before the schedule is removed.
func (h *SourcesHandlerV2) ClearSchedule(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	cfg, err := h.repo.Get(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, cfg.LibraryID); err != nil {
		return handleError(c, err)
	}
	if err := h.repo.ClearSchedule(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}
	// Poke the live scheduler so the removed job stops firing
	// immediately. A reload failure is logged; the DB row is gone and
	// the scheduler will drop the job on its next periodic reload.
	if h.reloader != nil {
		if err := h.reloader.Reload(c.Request().Context()); err != nil {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("source scheduler reload after ClearSchedule(config=%d) failed: %v", id, err))
		}
	}
	return c.NoContent(http.StatusNoContent)
}

// toConnectorConfig converts a DB-layer SourceConfig to the connector-
// layer Config value. Kept as a small helper so the API handler and the
// scheduler share one mapping.
func toConnectorConfig(cfg *models.SourceConfig) connector.Config {
	return connector.Config{
		ID:        cfg.ID,
		LibraryID: cfg.LibraryID,
		SourceID:  cfg.SourceID,
		Label:     cfg.Label,
		Settings:  cfg.Settings,
		Enabled:   cfg.Enabled,
		CreatedAt: cfg.CreatedAt,
		UpdatedAt: cfg.UpdatedAt,
	}
}
