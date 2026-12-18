package api

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v5"
)

// HealthHandler serves GET /api/health as a real readiness probe: it
// answers 200 only while the configured dependency check — the database
// ping the server wires in — still succeeds, and 503 once it does not.
// The route is public (no authentication) and unauthenticated by design:
// it is the boot probe the launchers, container healthchecks, and the
// deploy pipeline's candidate-container health gate poll, and it exposes
// no data beyond the binary status word.
type HealthHandler struct {
	ping func(context.Context) error
}

// NewHealthHandler builds the readiness handler over the given dependency
// check. The check is expected to bound its own wait (db.PingReadiness
// applies a fixed timeout) so a hung database cannot hang the probe.
func NewHealthHandler(ping func(context.Context) error) *HealthHandler {
	return &HealthHandler{ping: ping}
}

// Health answers with the database-backed readiness verdict. A failed
// check is a 503 with the same envelope shape, so a poller only has to
// branch on the status code while the body stays machine-readable.
func (h *HealthHandler) Health(c *echo.Context) error {
	if err := h.ping(c.Request().Context()); err != nil {
		return c.JSON(http.StatusServiceUnavailable, ItemResponse[StatusPayload]{
			Data: StatusPayload{Status: "unavailable"},
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{
		Data: StatusPayload{Status: "ok"},
	})
}
