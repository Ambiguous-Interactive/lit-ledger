package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"github.com/labstack/echo/v5"
)

// SourcesHandler exposes the registered media sources registry.
//
// The struct is stateless today, but is kept (rather than inlining the
// handler as a package-level function) for DI consistency with other
// handlers: if the registry ever needs to be injected — for example to
// filter by tenant or to augment entries from a service — dependencies can
// be added to this struct without touching the call-site wiring in
// RegisterRoutes.
type SourcesHandler struct{}

// NewSourcesHandler returns a SourcesHandler.
func NewSourcesHandler() *SourcesHandler {
	return &SourcesHandler{}
}

// List returns the canonical ordered registry of sources.
func (h *SourcesHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	all := sources.All()
	return c.JSON(http.StatusOK, ListResponse[sources.Source]{
		Data: all,
		Meta: unpagedListMetadata(len(all)),
	})
}
