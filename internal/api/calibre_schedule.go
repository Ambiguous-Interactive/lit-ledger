// Package api exposes the HTTP surface of lit-ledger.
//
// calibre_schedule.go wires the schedule CRUD endpoints (list/create/update/
// delete) for a specific Calibre library. Mutation endpoints route through
// services.SchedulerService so the in-process gocron runner picks changes up
// on the next reload without a process restart; the list endpoint reads
// straight from the repository so the response reflects the persisted row
// even when the scheduler is still reloading after an upsert.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// createScheduleRequest is the JSON body accepted by
// POST /api/calibre/libraries/:libraryId/schedules. LibraryID is taken from
// the path so callers cannot create a schedule for a different library than
// the one they addressed. Exactly one of Cron or IntervalSeconds must be
// non-nil; validation is delegated to models.CalibreSchedule.Validate() to
// avoid drift from the DB CHECK constraints.
type createScheduleRequest struct {
	Kind            models.ScheduleKind `json:"kind"`
	Cron            *string             `json:"cron,omitempty"`
	IntervalSeconds *int64              `json:"intervalSeconds,omitempty"`
	Enabled         bool                `json:"enabled"`
}

// updateScheduleRequest is the JSON body accepted by
// PUT /api/calibre/libraries/:libraryId/schedules/:kind. It has the same
// fields as createScheduleRequest except Kind, which is taken from the path.
type updateScheduleRequest struct {
	Cron            *string `json:"cron,omitempty"`
	IntervalSeconds *int64  `json:"intervalSeconds,omitempty"`
	Enabled         bool    `json:"enabled"`
}

// CalibreScheduleHandler serves the per-library Calibre schedule CRUD
// endpoints. It keeps references to both the scheduler (for upsert/delete,
// which must reload the live runner) and the calibre repository (for list,
// which bypasses the scheduler to keep the response DB-truthful).
type CalibreScheduleHandler struct {
	scheduler *services.SchedulerService
	repo      *db.CalibreRepository
}

// NewCalibreScheduleHandler returns a CalibreScheduleHandler wired to the
// given scheduler and calibre repository. Both dependencies must outlive the
// handler.
func NewCalibreScheduleHandler(scheduler *services.SchedulerService, repo *db.CalibreRepository) *CalibreScheduleHandler {
	requireNonNilDependency("NewCalibreScheduleHandler", "SchedulerService", scheduler)
	requireNonNilDependency("NewCalibreScheduleHandler", "CalibreRepository", repo)
	return &CalibreScheduleHandler{scheduler: scheduler, repo: repo}
}

// ListSchedules returns every schedule row (enabled or not) for the given
// library, ordered by kind. Disabled rows are included so operators can see
// which jobs exist but are paused.
func (h *CalibreScheduleHandler) ListSchedules(c *echo.Context) error {
	libraryID, err := parseID(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}

	if err := h.requireLibraryExists(c.Request().Context(), libraryID); err != nil {
		return handleError(c, err)
	}

	schedules, err := h.repo.ListSchedulesForLibrary(c.Request().Context(), libraryID)
	if err != nil {
		return handleError(c, err)
	}
	if schedules == nil {
		schedules = []models.CalibreSchedule{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.CalibreSchedule]{
		Data: schedules,
		Meta: unpagedListMetadata(len(schedules)),
	})
}

// CreateSchedule inserts a new schedule for the given library. The
// (library_id, kind) pair is unique in SQLite, so POSTing twice for the same
// kind returns HTTP 409 atomically via db.ErrDuplicate — no read-then-write
// race window. Other repo errors route through handleError.
func (h *CalibreScheduleHandler) CreateSchedule(c *echo.Context) error {
	libraryID, err := parseID(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}

	var req createScheduleRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	schedule := &models.CalibreSchedule{
		LibraryID:       libraryID,
		Kind:            req.Kind,
		Cron:            req.Cron,
		IntervalSeconds: req.IntervalSeconds,
		Enabled:         req.Enabled,
	}
	if err := schedule.Validate(); err != nil {
		// schedule.Validate authors client-actionable messages that echo ONLY
		// caller-supplied JSON input (Kind, IntervalSeconds, etc.) — no server
		// internals today. If a future Validate rule adds server-authored state
		// (e.g. config-derived limits), re-review this hoist and either move the
		// server-side fragment into Detail or craft the Message manually.
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: clientSafeMessage(err.Error()),
		})
	}

	if err := h.requireLibraryExists(c.Request().Context(), libraryID); err != nil {
		return handleError(c, err)
	}

	if err := h.scheduler.CreateSchedule(c.Request().Context(), schedule); err != nil {
		// handleError also maps db.ErrDuplicate to 409, but with a generic
		// "resource already exists" message. We intercept here so the
		// caller sees the schedule-specific context (which library and
		// kind they double-POSTed) instead of the cross-resource default.
		// The global mapping stays in handleError for handlers that do not
		// have more-specific messaging to surface; keep these two paths
		// aligned on status code so any future change to one forces a
		// revisit of the other.
		if errors.Is(err, db.ErrDuplicate) {
			return c.JSON(http.StatusConflict, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusConflict,
					Message: "schedule already exists for this library and kind",
				},
			})
		}
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.CalibreSchedule]{Data: *schedule})
}

// UpdateSchedule replaces the fields of the schedule identified by the
// (libraryId, kind) path tuple. The underlying repo UpsertSchedule preserves
// tick-state columns (last_run_at / last_status / ...) so a PUT from an
// operator cannot accidentally clobber live scheduler state.
func (h *CalibreScheduleHandler) UpdateSchedule(c *echo.Context) error {
	libraryID, err := parseID(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}

	kindParam := c.Param("kind")
	kind := models.ScheduleKind(kindParam)
	if !kind.Valid() {
		return handleError(c, &services.ValidationError{Field: "kind", Message: "must be one of sync|backup"})
	}

	var req updateScheduleRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	schedule := &models.CalibreSchedule{
		LibraryID:       libraryID,
		Kind:            kind,
		Cron:            req.Cron,
		IntervalSeconds: req.IntervalSeconds,
		Enabled:         req.Enabled,
	}
	if err := schedule.Validate(); err != nil {
		// schedule.Validate authors client-actionable messages that echo ONLY
		// caller-supplied JSON input (Kind, IntervalSeconds, etc.) — no server
		// internals today. If a future Validate rule adds server-authored state
		// (e.g. config-derived limits), re-review this hoist and either move the
		// server-side fragment into Detail or craft the Message manually.
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: clientSafeMessage(err.Error()),
		})
	}

	if err := h.requireLibraryExists(c.Request().Context(), libraryID); err != nil {
		return handleError(c, err)
	}

	// PUT is update-only: if no row exists for (libraryID, kind), return 404
	// instead of silently creating. This preserves REST semantics and
	// prevents operators from accidentally instantiating a schedule via a
	// misdirected PUT.
	existing, lookupErr := h.repo.GetScheduleByLibraryAndKind(c.Request().Context(), libraryID, kind)
	if lookupErr != nil {
		return handleError(c, lookupErr)
	}
	if existing == nil {
		return handleError(c, db.ErrNotFound)
	}

	if err := h.scheduler.UpsertSchedule(c.Request().Context(), schedule); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.CalibreSchedule]{Data: *schedule})
}

// DeleteSchedule removes the schedule row whose (libraryId, id) pair
// matches both path components. A mismatch -- for example, a DELETE against
// /libraries/{B}/schedules/{id} where the schedule actually belongs to
// library A -- returns 404, not 204, so a caller cannot delete another
// library's schedule by accident (or by scanning ids).
func (h *CalibreScheduleHandler) DeleteSchedule(c *echo.Context) error {
	libraryID, err := parseID(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.requireLibraryExists(c.Request().Context(), libraryID); err != nil {
		return handleError(c, err)
	}

	if err := h.scheduler.DeleteScheduleForLibrary(c.Request().Context(), libraryID, id); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *CalibreScheduleHandler) requireLibraryExists(ctx context.Context, libraryID int64) error {
	_, err := h.repo.GetLibrary(ctx, libraryID)
	return err
}
