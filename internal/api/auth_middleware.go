package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

const authPrincipalContextKey = "auth-principal"

// AuthenticatedPrincipal returns the bearer-authenticated principal attached
// to the request by the route authentication middleware.
func AuthenticatedPrincipal(c *echo.Context) (*services.AuthPrincipal, bool) {
	principal, ok := c.Get(authPrincipalContextKey).(*services.AuthPrincipal)
	return principal, ok && principal != nil
}

func routeAuthenticationMiddleware(svc *services.IdentityService) echo.MiddlewareFunc {
	requireNonNilDependency("routeAuthenticationMiddleware", "IdentityService", svc)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if !routeRequiresBearerSession(c.Request().Method, c.Path(), c.Request().URL.Path) {
				return next(c)
			}

			principal, err := svc.AuthenticateBearerToken(c.Request().Context(), bearerToken(c))
			if err != nil {
				if c.Request().Method == http.MethodPost &&
					c.Path() == "/api/auth/session/refresh" &&
					errors.Is(err, services.ErrSessionAuthenticationReadFailed) {
					return respondSessionRefreshNotStarted(c, err)
				}
				return handleError(c, err)
			}
			c.Set(authPrincipalContextKey, principal)
			if routeRequiresAdminScopedSession(c.Request().Method, c.Path(), c.Request().URL.Path) {
				if principal == nil {
					return handleError(c, services.ErrUnauthenticated)
				}
				// admin_scope:library routes with handler-level per-library
				// enforcement (library invitation creation, membership management,
				// source configs, imports, sync configs/events, enrichment jobs)
				// admit any principal who can administer SOME library — instance
				// admin or a library_admin — and the handler narrows the grant to
				// the resource's own library. Every other admin-scoped route still
				// requires a full instance admin.
				var permitted bool
				if routeRequiresLibraryAdminScopedSession(c.Request().Method, c.Path(), c.Request().URL.Path) {
					permitted = principal.IsLibraryAdminOfAny()
				} else {
					permitted = principal.InstanceAdmin
				}
				if !permitted {
					return c.JSON(http.StatusForbidden, ErrorResponse{
						Error: ErrorDetail{
							Code:    http.StatusForbidden,
							Message: "forbidden",
						},
					})
				}
			}
			return next(c)
		}
	}
}

type routeAuthKey struct {
	Method string
	Path   string
}

// libraryAdminScopedRoutes is the subset of adminScopedRoutes that carry
// handler-level per-library authorization (every handler resolves the target
// library and enforces ownership with requireLibraryAdmin or an equivalent
// target-library check). For these routes the middleware admits any principal
// who can administer at least one library
// (IsLibraryAdminOfAny); the handler then enforces the specific library. This
// is the dual-layer model from ADR 0002 §D7: coarse gate at the middleware,
// resource-specific enforcement at the handler.
//
// Membership here is a strict subset of adminScopedRoutes and every entry MUST
// be classified admin_scope:library in route-classification.yaml — both
// invariants are pinned by TestLibraryAdminScopedRoutesAreLibraryClassified.
//
// This set now covers EVERY admin_scope:library route: library-scoped
// invitation creation, library membership management, source configs, imports,
// ebook-sync configs/events, and enrichment jobs all carry a library_id
// dimension and per-library handler enforcement. The
// TestLibraryClassifiedRoutesArePartitioned guard confirms no library-classified
// route is left in an instance-admin-only fallback bucket.
var libraryAdminScopedRoutes = map[routeAuthKey]struct{}{
	{Method: http.MethodGet, Path: "/api/calibre/copy-repair"}:            {},
	{Method: http.MethodPut, Path: "/api/calibre/copy-repair"}:            {},
	{Method: http.MethodPost, Path: "/api/auth/invitations"}:              {},
	{Method: http.MethodPost, Path: "/api/auth/invitations/oidc"}:         {},
	{Method: http.MethodGet, Path: "/api/source-configs"}:                 {},
	{Method: http.MethodPost, Path: "/api/source-configs"}:                {},
	{Method: http.MethodGet, Path: "/api/source-configs/:id"}:             {},
	{Method: http.MethodPut, Path: "/api/source-configs/:id"}:             {},
	{Method: http.MethodDelete, Path: "/api/source-configs/:id"}:          {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/test"}:       {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/sync"}:       {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/import"}:     {},
	{Method: http.MethodPut, Path: "/api/source-configs/:id/schedule"}:    {},
	{Method: http.MethodDelete, Path: "/api/source-configs/:id/schedule"}: {},
	{Method: http.MethodPost, Path: "/api/import/csv"}:                    {},
	{Method: http.MethodPost, Path: "/api/import/librarything"}:           {},
	{Method: http.MethodPost, Path: "/api/import/json"}:                   {},
	{Method: http.MethodGet, Path: "/api/import/history"}:                 {},
	{Method: http.MethodGet, Path: "/api/import/history/:id"}:             {},
	{Method: http.MethodDelete, Path: "/api/import/history/:id"}:          {},
	{Method: http.MethodPut, Path: "/api/libraries"}:                      {},
	{Method: http.MethodGet, Path: "/api/library-membership-candidates"}:  {},
	{Method: http.MethodGet, Path: "/api/library-memberships"}:            {},
	{Method: http.MethodPut, Path: "/api/library-memberships"}:            {},
	{Method: http.MethodGet, Path: "/api/sync/configs"}:                   {},
	{Method: http.MethodPost, Path: "/api/sync/configs"}:                  {},
	{Method: http.MethodGet, Path: "/api/sync/configs/:id"}:               {},
	{Method: http.MethodPut, Path: "/api/sync/configs/:id"}:               {},
	{Method: http.MethodDelete, Path: "/api/sync/configs/:id"}:            {},
	{Method: http.MethodPost, Path: "/api/sync/configs/:id/start"}:        {},
	{Method: http.MethodPost, Path: "/api/sync/configs/:id/stop"}:         {},
	{Method: http.MethodGet, Path: "/api/sync/events"}:                    {},
	{Method: http.MethodGet, Path: "/api/sync/events/:id"}:                {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs"}:               {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs"}:                {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs/active"}:         {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs/preview"}:       {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs/:id"}:            {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs/:id/cancel"}:    {},
	{Method: http.MethodGet, Path: "/api/reports"}:                        {},
	{Method: http.MethodPost, Path: "/api/reports/:id/dismiss"}:           {},
}

// adminScopedRoutes mirrors every docs/permissions/route-classification.yaml
// row with classification=admin-scoped. Routes also present in
// libraryAdminScopedRoutes admit a library_admin (narrowed per-library by the
// handler); all others require an instance admin.
var adminScopedRoutes = map[routeAuthKey]struct{}{
	{Method: http.MethodGet, Path: "/api/calibre/copy-repair"}:                           {},
	{Method: http.MethodPut, Path: "/api/calibre/copy-repair"}:                           {},
	{Method: http.MethodGet, Path: "/api/audit/events"}:                                  {},
	{Method: http.MethodGet, Path: "/api/auth/invitations"}:                              {},
	{Method: http.MethodPost, Path: "/api/auth/invitations"}:                             {},
	{Method: http.MethodPost, Path: "/api/auth/invitations/oidc"}:                        {},
	{Method: http.MethodPost, Path: "/api/auth/invitations/revoke"}:                      {},
	{Method: http.MethodGet, Path: "/api/config"}:                                        {},
	{Method: http.MethodGet, Path: "/api/config/:key"}:                                   {},
	{Method: http.MethodPut, Path: "/api/config/:key"}:                                   {},
	{Method: http.MethodDelete, Path: "/api/config/:key"}:                                {},
	{Method: http.MethodPost, Path: "/api/config/reset"}:                                 {},
	{Method: http.MethodPost, Path: "/api/config/:key/reset"}:                            {},
	{Method: http.MethodGet, Path: "/api/wizard"}:                                        {},
	{Method: http.MethodPut, Path: "/api/wizard/:step"}:                                  {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs"}:                              {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs"}:                               {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs/active"}:                        {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs/preview"}:                      {},
	{Method: http.MethodGet, Path: "/api/enrichment/jobs/:id"}:                           {},
	{Method: http.MethodPost, Path: "/api/enrichment/jobs/:id/cancel"}:                   {},
	{Method: http.MethodPost, Path: "/api/backups"}:                                      {},
	{Method: http.MethodGet, Path: "/api/backups"}:                                       {},
	{Method: http.MethodGet, Path: "/api/backups/:id"}:                                   {},
	{Method: http.MethodDelete, Path: "/api/backups/:id"}:                                {},
	{Method: http.MethodPost, Path: "/api/backups/:id/verify"}:                           {},
	{Method: http.MethodGet, Path: "/api/backups/:id/download"}:                          {},
	{Method: http.MethodPost, Path: "/api/import/csv"}:                                   {},
	{Method: http.MethodPost, Path: "/api/import/librarything"}:                          {},
	{Method: http.MethodPost, Path: "/api/import/json"}:                                  {},
	{Method: http.MethodGet, Path: "/api/import/history"}:                                {},
	{Method: http.MethodGet, Path: "/api/import/history/:id"}:                            {},
	{Method: http.MethodDelete, Path: "/api/import/history/:id"}:                         {},
	{Method: http.MethodPost, Path: "/api/libraries"}:                                    {},
	{Method: http.MethodPut, Path: "/api/libraries"}:                                     {},
	{Method: http.MethodGet, Path: "/api/library-membership-candidates"}:                 {},
	{Method: http.MethodGet, Path: "/api/library-memberships"}:                           {},
	{Method: http.MethodPut, Path: "/api/library-memberships"}:                           {},
	{Method: http.MethodGet, Path: "/api/source-configs"}:                                {},
	{Method: http.MethodPost, Path: "/api/source-configs"}:                               {},
	{Method: http.MethodGet, Path: "/api/source-configs/:id"}:                            {},
	{Method: http.MethodPut, Path: "/api/source-configs/:id"}:                            {},
	{Method: http.MethodDelete, Path: "/api/source-configs/:id"}:                         {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/test"}:                      {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/sync"}:                      {},
	{Method: http.MethodPost, Path: "/api/source-configs/:id/import"}:                    {},
	{Method: http.MethodPut, Path: "/api/source-configs/:id/schedule"}:                   {},
	{Method: http.MethodDelete, Path: "/api/source-configs/:id/schedule"}:                {},
	{Method: http.MethodGet, Path: "/api/calibre/libraries"}:                             {},
	{Method: http.MethodPost, Path: "/api/calibre/libraries"}:                            {},
	{Method: http.MethodGet, Path: "/api/calibre/libraries/:id"}:                         {},
	{Method: http.MethodPut, Path: "/api/calibre/libraries/:id"}:                         {},
	{Method: http.MethodDelete, Path: "/api/calibre/libraries/:id"}:                      {},
	{Method: http.MethodPost, Path: "/api/calibre/libraries/:id/sync"}:                   {},
	{Method: http.MethodGet, Path: "/api/calibre/libraries/:id/sync/history"}:            {},
	{Method: http.MethodGet, Path: "/api/calibre/overlap"}:                               {},
	{Method: http.MethodGet, Path: "/api/calibre/libraries/:libraryId/schedules"}:        {},
	{Method: http.MethodPost, Path: "/api/calibre/libraries/:libraryId/schedules"}:       {},
	{Method: http.MethodPut, Path: "/api/calibre/libraries/:libraryId/schedules/:kind"}:  {},
	{Method: http.MethodDelete, Path: "/api/calibre/libraries/:libraryId/schedules/:id"}: {},
	{Method: http.MethodGet, Path: "/api/llm/status"}:                                    {},
	{Method: http.MethodGet, Path: "/api/llm/stats"}:                                     {},
	{Method: http.MethodPost, Path: "/api/llm/embed-all"}:                                {},
	{Method: http.MethodPost, Path: "/api/backup/calibre/run"}:                           {},
	{Method: http.MethodGet, Path: "/api/backup/calibre/status"}:                         {},
	{Method: http.MethodGet, Path: "/api/backup/calibre/history"}:                        {},
	{Method: http.MethodGet, Path: "/api/backup/calibre/history/:id"}:                    {},
	{Method: http.MethodDelete, Path: "/api/backup/calibre/history/:id"}:                 {},
	{Method: http.MethodPost, Path: "/api/backup/calibre/verify/:id"}:                    {},
	{Method: http.MethodPost, Path: "/api/backup/calibre/restore"}:                       {},
	{Method: http.MethodGet, Path: "/api/backup/calibre/config"}:                         {},
	{Method: http.MethodPut, Path: "/api/backup/calibre/config"}:                         {},
	{Method: http.MethodPost, Path: "/api/mega-backup/run"}:                              {},
	{Method: http.MethodGet, Path: "/api/mega-backup/status"}:                            {},
	{Method: http.MethodGet, Path: "/api/mega-backup/history"}:                           {},
	{Method: http.MethodGet, Path: "/api/mega-backup/history/:id"}:                       {},
	{Method: http.MethodDelete, Path: "/api/mega-backup/history/:id"}:                    {},
	{Method: http.MethodPost, Path: "/api/mega-backup/verify/:id"}:                       {},
	{Method: http.MethodPost, Path: "/api/mega-backup/restore"}:                          {},
	{Method: http.MethodGet, Path: "/api/mega-backup/config"}:                            {},
	{Method: http.MethodPut, Path: "/api/mega-backup/config"}:                            {},
	{Method: http.MethodGet, Path: "/api/sync/configs"}:                                  {},
	{Method: http.MethodPost, Path: "/api/sync/configs"}:                                 {},
	{Method: http.MethodGet, Path: "/api/sync/configs/:id"}:                              {},
	{Method: http.MethodPut, Path: "/api/sync/configs/:id"}:                              {},
	{Method: http.MethodDelete, Path: "/api/sync/configs/:id"}:                           {},
	{Method: http.MethodPost, Path: "/api/sync/configs/:id/start"}:                       {},
	{Method: http.MethodPost, Path: "/api/sync/configs/:id/stop"}:                        {},
	{Method: http.MethodGet, Path: "/api/sync/events"}:                                   {},
	{Method: http.MethodGet, Path: "/api/sync/events/:id"}:                               {},
	{Method: http.MethodGet, Path: "/api/deps"}:                                          {},
	{Method: http.MethodGet, Path: "/api/deps/:id"}:                                      {},
	{Method: http.MethodPost, Path: "/api/deps/:id/ensure"}:                              {},
	{Method: http.MethodPost, Path: "/api/deps/:id/restart"}:                             {},
	{Method: http.MethodGet, Path: "/api/otel/spans"}:                                    {},
	{Method: http.MethodGet, Path: "/api/otel/spans/export"}:                             {},
	{Method: http.MethodGet, Path: "/api/otel/metrics"}:                                  {},
	{Method: http.MethodGet, Path: "/api/otel/metrics/export"}:                           {},
	{Method: http.MethodGet, Path: "/api/otel/logs"}:                                     {},
	{Method: http.MethodGet, Path: "/api/otel/logs/export"}:                              {},
	{Method: http.MethodGet, Path: "/api/otel/events"}:                                   {},
	{Method: http.MethodGet, Path: "/api/otel/events/export"}:                            {},
	{Method: http.MethodGet, Path: "/api/reports"}:                                       {},
	{Method: http.MethodPost, Path: "/api/reports/:id/dismiss"}:                          {},
	{Method: http.MethodGet, Path: "/api/fs/roots"}:                                      {},
	{Method: http.MethodGet, Path: "/api/fs/browse"}:                                     {},
	{Method: http.MethodGet, Path: "/api/fs/stat"}:                                       {},
	{Method: http.MethodPost, Path: "/api/fs/mkdir"}:                                     {},
}

func routeRequiresBearerSession(method, routePath, requestPath string) bool {
	if strings.EqualFold(method, http.MethodOptions) {
		return false
	}
	if !strings.HasPrefix(requestPath, "/api/") {
		return false
	}
	if routeAuthenticationIsPublic(method, routePath, requestPath) {
		return false
	}
	if routeAuthenticationIsDelegatedUnsafeAdmin(method, routePath, requestPath) {
		return false
	}
	return true
}

func routeRequiresAdminScopedSession(method, routePath, requestPath string) bool {
	method = strings.ToUpper(strings.TrimSpace(method))
	routePath = strings.TrimSpace(routePath)
	requestPath = strings.TrimSpace(requestPath)

	if _, ok := adminScopedRoutes[routeAuthKey{Method: method, Path: routePath}]; ok {
		return true
	}
	if _, ok := adminScopedRoutes[routeAuthKey{Method: method, Path: requestPath}]; ok {
		return true
	}
	return false
}

// routeRequiresLibraryAdminScopedSession reports whether the route is gated by
// "administer at least one library" rather than full instance admin. It is only
// consulted for routes that already require an admin-scoped session.
func routeRequiresLibraryAdminScopedSession(method, routePath, requestPath string) bool {
	method = strings.ToUpper(strings.TrimSpace(method))
	routePath = strings.TrimSpace(routePath)
	requestPath = strings.TrimSpace(requestPath)

	if _, ok := libraryAdminScopedRoutes[routeAuthKey{Method: method, Path: routePath}]; ok {
		return true
	}
	if _, ok := libraryAdminScopedRoutes[routeAuthKey{Method: method, Path: requestPath}]; ok {
		return true
	}
	return false
}

func routeAuthenticationIsPublic(method, routePath, requestPath string) bool {
	method = strings.ToUpper(strings.TrimSpace(method))
	routePath = strings.TrimSpace(routePath)
	requestPath = strings.TrimSpace(requestPath)

	switch {
	case method == http.MethodGet && routePath == "/api/auth/status":
		return true
	case method == http.MethodPost && routePath == "/api/auth/bootstrap":
		return true
	case method == http.MethodPost && routePath == "/api/auth/recovery-session":
		return true
	case method == http.MethodGet && routePath == "/api/auth/oidc/start":
		return true
	case method == http.MethodPost && routePath == "/api/auth/oidc/start":
		return true
	case method == http.MethodPost && routePath == "/api/auth/oidc/callback":
		return true
	case method == http.MethodPost && routePath == "/api/auth/invitations/redeem":
		return true
	case method == http.MethodPost && routePath == "/api/auth/invitations/oidc/start":
		return true
	case method == http.MethodPost && routePath == "/api/webhooks/ebook-ready":
		return true
	case method == http.MethodGet && requestPath == "/api/health":
		return true
	case method == http.MethodGet && routePath == "/api/server-info":
		return true
	default:
		return false
	}
}

func routeAuthenticationIsDelegatedUnsafeAdmin(method, routePath, requestPath string) bool {
	method = strings.ToUpper(strings.TrimSpace(method))
	routePath = strings.TrimSpace(routePath)
	requestPath = strings.TrimSpace(requestPath)
	if method != http.MethodPost {
		return false
	}
	switch routePath {
	case "/api/push/test",
		"/api/admin/reattribute-source",
		"/api/push/devices/test":
		return true
	}
	switch requestPath {
	case "/api/push/test",
		"/api/admin/reattribute-source",
		"/api/push/devices/test":
		return true
	default:
		return false
	}
}
