package api

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/deps"
)

// DepsHandler exposes the deps.Registry to HTTP clients via the
// /api/deps surface. It owns no state of its own beyond pointers to the
// shared Registry and HealthCache; both are constructed in
// RegisterRoutes (Phase 6) and reused by GET /api/system/status so the
// banner and the per-dep page agree on what the registry knows.
//
// The handler intentionally never exposes deps.Manager methods directly:
// every endpoint translates to a JSON-stable shape (DepStatus,
// DepEndpoint) so the wire payload stays decoupled from internal
// interface evolution. Phase 7's frontend types pin to those shapes.
type DepsHandler struct {
	reg   *deps.Registry
	cache *deps.HealthCache
}

// NewDepsHandler returns a DepsHandler backed by reg and cache. Both
// arguments are required: a nil Registry would make every request a
// 404 and a nil HealthCache would force every health probe to bypass
// the cache, hammering the supervisor. The constructor panics on a nil
// argument so misconfiguration surfaces at boot rather than under
// load. The guard is expressed via requireNonNilDependency to satisfy
// dependency_guard_test.go's AST audit.
func NewDepsHandler(reg *deps.Registry, cache *deps.HealthCache) *DepsHandler {
	requireNonNilDependency("NewDepsHandler", "reg", reg)
	requireNonNilDependency("NewDepsHandler", "cache", cache)
	return &DepsHandler{reg: reg, cache: cache}
}

// DepStatus is the JSON-stable per-dep payload for /api/deps and
// /api/deps/:id. It is a flattened projection of the Manager surface,
// designed so the frontend can render a card per dep without re-running
// derivations.
//
// JSON field order is alphabetical within the struct definition; the Go
// compiler emits keys in declaration order so the wire payload's key
// order matches what readers expect.
//
// Mode is derived from Manager.DefaultMode (the configured value the
// registry observes today). The richer "Reported vs Effective" pair
// lives on Health, so /api/system/status can render an honest banner
// when an auto-mode dep silently falls back to external.
type DepStatus struct {
	ID         string      `json:"id"`
	EnabledKey string      `json:"enabledKey"`
	ModeKey    string      `json:"modeKey,omitempty"`
	Mode       string      `json:"mode"`
	Health     deps.Health `json:"health"`
	Endpoint   DepEndpoint `json:"endpoint"`
}

// DepEndpoint mirrors Manager.Endpoint()'s (url, ready, reason) tuple
// in JSON-friendly form. URL is omitempty so the wire stays clean for
// not-yet-running deps; Reason carries the operator-facing explanation
// when Ready is false.
type DepEndpoint struct {
	URL    string `json:"url,omitempty"`
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
}

// List handles GET /api/deps. Returns a paged-shape envelope with one
// DepStatus per registered Manager (including disabled ones — the
// frontend renders disabled cards as "off"). Health is computed via
// CheckedHealth so concurrent requests share the same cached snapshot.
//
// The slice is already sorted by Registry.All (DependencyID lexical
// order); the handler does not re-sort.
func (h *DepsHandler) List(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	managers := h.reg.All()
	out := make([]DepStatus, 0, len(managers))
	for _, m := range managers {
		out = append(out, h.buildStatus(c, m))
	}
	return c.JSON(http.StatusOK, ListResponse[DepStatus]{
		Data: out,
		Meta: unpagedListMetadata(len(out)),
	})
}

// Get handles GET /api/deps/:id. Returns 404 when no Manager is
// registered under id. Mirror of List for a single dep.
func (h *DepsHandler) Get(c echo.Context) error {
	id := c.Param("id")
	m, ok := h.reg.Get(id)
	if !ok {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[DepStatus]{Data: h.buildStatus(c, m)})
}

// buildStatus is the shared projection from Manager → DepStatus used
// by both List and Get. Health is fetched via CheckedHealth so the
// cache absorbs duplicate hits when multiple endpoints fire in close
// succession (the Settings page mounts /api/deps and
// /api/system/status simultaneously).
func (h *DepsHandler) buildStatus(c echo.Context, m deps.Manager) DepStatus {
	keys := m.SettingKeys()
	url, ready, reason := m.Endpoint()
	health := deps.CheckedHealth(c.Request().Context(), m, h.cache)
	return DepStatus{
		ID:         m.DependencyID(),
		EnabledKey: keys.EnabledKey,
		ModeKey:    keys.ModeKey,
		Mode:       string(m.DefaultMode()),
		Health:     health,
		Endpoint: DepEndpoint{
			URL:    url,
			Ready:  ready,
			Reason: reason,
		},
	}
}
