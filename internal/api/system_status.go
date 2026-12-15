package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// calibreLibraryLister is the minimal read surface SystemStatusHandler uses
// to evaluate Calibre availability. The concrete *services.CalibreSyncService
// satisfies it structurally; tests inject stubs that return synthetic errors
// so the "service errored" branch can be exercised without spinning up a
// real database.
type calibreLibraryLister interface {
	ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error)
}

// ebookSyncConfigLister is the minimal read surface SystemStatusHandler uses
// to evaluate ebook-sync availability. *services.SyncService satisfies it
// structurally; tests inject stubs to drive the error branch.
type ebookSyncConfigLister interface {
	ListConfigs(ctx context.Context) ([]models.EbookSyncConfig, error)
}

// SubsystemStatus describes whether a single subsystem is currently
// usable along with a short, client-safe reason when it is not.
//
// Reason voice is consistent across subsystems:
//   - "" when Available is true (omitted from the JSON via omitempty).
//   - "no <thing> configured" when the subsystem is wired but holds no rows
//     (the user has not configured anything yet).
//   - "temporarily unavailable" when the underlying service errored. The
//     real diagnostic is logged at warn level; the wire payload stays
//     client-safe and stable so dashboards can switch on it.
type SubsystemStatus struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// SystemStatusPayload is the dashboard-facing shape returned by
// GET /api/system/status. The map is keyed by subsystem identifier so
// new subsystems can be added without breaking existing clients that
// only consume the keys they recognize.
//
// Phase 6 additions:
//
//   - Healthy: a single roll-up boolean (true iff every classical
//     subsystem is Available AND every enabled dep is Healthy).
//   - Reasons: short, client-safe messages describing why Healthy is
//     false. Empty when Healthy is true.
//   - Deps: per-dep summary derived from deps.Registry.AllEnabled() with
//     CheckedHealth applied. Contains one entry per ENABLED dep — the
//     frontend renders the rest from /api/deps when it needs the full
//     picture. The slice is empty (never nil) when no dep is enabled,
//     so JSON consumers can iterate without nil checks.
type SystemStatusPayload struct {
	Healthy   bool               `json:"healthy"`
	Reasons   []string           `json:"reasons,omitempty"`
	Loans     SubsystemStatus    `json:"loans"`
	Contacts  SubsystemStatus    `json:"contacts"`
	Calibre   SubsystemStatus    `json:"calibre"`
	EbookSync SubsystemStatus    `json:"ebookSync"`
	Deps      []DepStatusSummary `json:"deps"`
}

// DepStatusSummary is the per-dep entry in SystemStatusPayload.Deps. It
// is intentionally narrower than DepStatus (the /api/deps shape): the
// banner only needs id/healthy/mode/reason, and trimming the surface
// keeps the system-status payload small enough to land in a single
// response body even with a dozen registered deps.
//
// Reason mirrors Health.Reason and is omitempty for the same reason
// SubsystemStatus.Reason is — when Healthy is true, no reason exists.
type DepStatusSummary struct {
	ID      string `json:"id"`
	Healthy bool   `json:"healthy"`
	Mode    string `json:"mode"`
	Reason  string `json:"reason,omitempty"`
}

// SystemStatusHandler reports per-subsystem availability so the
// dashboard can render skeleton/empty/disabled states without probing
// each list endpoint individually.
//
// reg / cache are optional — when nil the dep summary in the payload is
// an empty slice (preserving the legacy four-field shape). Production
// callers pass non-nil values so the banner reflects deps health.
type SystemStatusHandler struct {
	calibre   calibreLibraryLister
	ebookSync ebookSyncConfigLister
	reg       *deps.Registry
	cache     *deps.HealthCache
}

// NewSystemStatusHandler returns a SystemStatusHandler backed by the
// given Calibre and ebook-sync listers. Both listers are required:
// the handler reports their availability and cannot do that with a nil
// dependency. Production callers pass *services.CalibreSyncService and
// *services.SyncService, which satisfy the interfaces structurally.
//
// The interface params bypass the generic requireNonNilDependency
// helper (which is parameterised over *T pointer types). The
// TestNewHandlerConstructorsGuardPointerDependencies AST audit only
// inspects pointer-typed params, so the inline nil check here is
// equivalent for our purposes — same panic-message shape via
// dependencyPanicMessage, just expressed against interface values.
//
// To attach the deps registry and health cache (Phase 6), use
// (*SystemStatusHandler).WithDeps. Keeping that wiring out of the
// constructor preserves the existing two-arg test signature and lets
// non-deps tests stay decoupled from the deps package.
func NewSystemStatusHandler(calibre calibreLibraryLister, ebookSync ebookSyncConfigLister) *SystemStatusHandler {
	if calibre == nil {
		panic(dependencyPanicMessage("NewSystemStatusHandler", "calibreLibraryLister"))
	}
	if ebookSync == nil {
		panic(dependencyPanicMessage("NewSystemStatusHandler", "ebookSyncConfigLister"))
	}
	return &SystemStatusHandler{
		calibre:   calibre,
		ebookSync: ebookSync,
	}
}

// WithDeps installs the deps.Registry + HealthCache that GetStatus uses
// to produce the per-dep summary. Returns the receiver so callers can
// fluent-chain in RegisterRoutes. Passing nil for either arg is a
// no-op (the handler keeps whatever was previously configured); the
// argument check is intentional so partial wiring does not silently
// disable an already-attached registry.
func (h *SystemStatusHandler) WithDeps(reg *deps.Registry, cache *deps.HealthCache) *SystemStatusHandler {
	if reg != nil {
		h.reg = reg
	}
	if cache != nil {
		h.cache = cache
	}
	return h
}

// GetStatus returns the per-subsystem availability snapshot. Loans and
// contacts are always available because their tables are guaranteed by
// the migration set; Calibre and ebook-sync are gated on whether at
// least one row exists in their respective configuration tables.
//
// A repository error from either subsystem is reported as
// "temporarily unavailable" (distinct from the empty-rows
// "no ... configured" reason) so the dashboard does not mistake a
// transient backend failure for a fresh-install state and prompt the
// user to set up something they have already configured. The whole
// response stays HTTP 200: the dashboard prefers a degraded but
// consistent view to a 5xx that masks every other subsystem's state.
func (h *SystemStatusHandler) GetStatus(c *echo.Context) error {
	ctx := c.Request().Context()

	payload := SystemStatusPayload{
		Loans:    SubsystemStatus{Available: true},
		Contacts: SubsystemStatus{Available: true},
		Deps:     []DepStatusSummary{},
	}

	libs, err := h.calibre.ListLibraries(ctx)
	switch {
	case err != nil:
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("system status: listing calibre libraries: %v", err))
		payload.Calibre = SubsystemStatus{Available: false, Reason: "temporarily unavailable"}
	case len(libs) == 0:
		payload.Calibre = SubsystemStatus{Available: false, Reason: "no libraries configured"}
	default:
		payload.Calibre = SubsystemStatus{Available: true}
	}

	configs, err := h.ebookSync.ListConfigs(ctx)
	switch {
	case err != nil:
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("system status: listing ebook sync configs: %v", err))
		payload.EbookSync = SubsystemStatus{Available: false, Reason: "temporarily unavailable"}
	case len(configs) == 0:
		payload.EbookSync = SubsystemStatus{Available: false, Reason: "no sync configs configured"}
	default:
		payload.EbookSync = SubsystemStatus{Available: true}
	}

	// Per-dep summary. Only enabled deps participate: a disabled dep
	// has no expectation of being healthy, so reporting one as
	// "unhealthy" in the banner would mislead operators who explicitly
	// turned it off. Per-dep details (including disabled ones) live at
	// /api/deps.
	if h.reg != nil {
		enabled := h.reg.AllEnabledEntries()
		summaries := make([]DepStatusSummary, 0, len(enabled))
		for _, entry := range enabled {
			health := deps.CheckedHealthForID(ctx, entry.ID, entry.Manager, h.cache)
			summaries = append(summaries, DepStatusSummary{
				ID:      entry.ID,
				Healthy: health.Healthy,
				Mode:    string(health.Effective),
				Reason:  health.Reason,
			})
		}
		payload.Deps = summaries
	}

	// Compute the roll-up. Healthy is true iff every classical
	// subsystem reports Available AND every enabled dep reports
	// Healthy. Loans and Contacts are always Available so they never
	// contribute a reason; Calibre and EbookSync contribute one only
	// when the underlying service errored (the empty-rows reason is a
	// fresh-install signal, not a degraded-service signal — the wizard
	// handles it). Dep failures contribute "<id>: <reason>" so the
	// banner names the offender without re-fetching /api/deps.
	reasons := make([]string, 0)
	if !payload.Calibre.Available && payload.Calibre.Reason == "temporarily unavailable" {
		reasons = append(reasons, "calibre: "+payload.Calibre.Reason)
	}
	if !payload.EbookSync.Available && payload.EbookSync.Reason == "temporarily unavailable" {
		reasons = append(reasons, "ebookSync: "+payload.EbookSync.Reason)
	}
	for _, dep := range payload.Deps {
		if dep.Healthy {
			continue
		}
		reason := dep.Reason
		if reason == "" {
			reason = "unhealthy"
		}
		reasons = append(reasons, dep.ID+": "+reason)
	}
	payload.Healthy = len(reasons) == 0
	if len(reasons) > 0 {
		payload.Reasons = reasons
	}

	return c.JSON(http.StatusOK, ItemResponse[SystemStatusPayload]{Data: payload})
}
