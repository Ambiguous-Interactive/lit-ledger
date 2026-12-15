package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	"github.com/labstack/echo/v5"
)

// instanceAdminTestPrincipal is the default principal injected by handler test
// rigs that predate library-admin scoping: an instance admin can do everything,
// so those behavioral tests keep exercising handler logic unchanged.
var instanceAdminTestPrincipal = &services.AuthPrincipal{
	User:          services.UserView{ID: 1, DisplayName: "Instance Admin", Status: models.UserStatusActive},
	InstanceAdmin: true,
}

// injectPrincipalMiddleware attaches a fixed principal to every request so a
// handler under test can call requireAuthenticatedPrincipal / requireLibraryAdmin
// without standing up the full bearer-auth middleware. A nil principal attaches
// nothing, which exercises the unauthenticated (401) branch.
func injectPrincipalMiddleware(p *services.AuthPrincipal) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if p != nil {
				c.Set(authPrincipalContextKey, p)
			}
			return next(c)
		}
	}
}

// libraryAdminPrincipal builds a non-instance-admin principal that administers
// exactly the supplied library ids.
func libraryAdminPrincipal(userID int64, adminLibraryIDs ...int64) *services.AuthPrincipal {
	roles := make(map[int64]string, len(adminLibraryIDs))
	for _, id := range adminLibraryIDs {
		roles[id] = models.InvitationRoleLibraryAdmin
	}
	return &services.AuthPrincipal{
		User:         services.UserView{ID: userID, DisplayName: "Library Admin", Status: models.UserStatusActive},
		LibraryRoles: roles,
	}
}

// TestLibraryAdminScopedRoutesAreLibraryClassified pins two invariants: every
// route the middleware admits a library_admin to is (a) also a registered
// admin-scoped route, and (b) classified admin_scope:library in the canonical
// route-classification fixture. A regression that adds an instance-only route
// to libraryAdminScopedRoutes (downgrading its gate) is caught here.
func TestLibraryAdminScopedRoutesAreLibraryClassified(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	fixture := loadRouteClassificationFixture(t, filepath.Join(repoRoot, "docs", "permissions", "route-classification.yaml"))

	classified := make(map[routeAuthKey]routeClassificationEntry, len(fixture.Classifications))
	for _, entry := range fixture.Classifications {
		classified[routeAuthKey{Method: entry.Method, Path: entry.Path}] = entry
	}

	for route := range libraryAdminScopedRoutes {
		if _, ok := adminScopedRoutes[route]; !ok {
			t.Errorf("%s %s is in libraryAdminScopedRoutes but not adminScopedRoutes (must be a strict subset)", route.Method, route.Path)
		}
		entry, ok := classified[route]
		if !ok {
			t.Errorf("%s %s is in libraryAdminScopedRoutes but absent from route-classification.yaml", route.Method, route.Path)
			continue
		}
		if entry.Classification != "admin-scoped" || entry.AdminScope != "library" {
			t.Errorf("%s %s classified (%q, admin_scope=%q), want (admin-scoped, library)", route.Method, route.Path, entry.Classification, entry.AdminScope)
		}
	}
}

// TestLibraryClassifiedRoutesArePartitioned proves the intentional split of the
// fixture's admin_scope:library routes: each is EITHER wired for handler-level
// per-library enforcement (libraryAdminScopedRoutes) OR explicitly deferred to
// instance-admin enforcement because its resource has no library_id dimension
// yet (enrichment jobs). The union must exactly cover the fixture
// set so a newly added library-classified route cannot be silently dropped from
// both buckets.
func TestLibraryClassifiedRoutesArePartitioned(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	fixture := loadRouteClassificationFixture(t, filepath.Join(repoRoot, "docs", "permissions", "route-classification.yaml"))

	// Routes classified admin_scope:library that remain instance-admin-only
	// because their resources are not yet library-scoped in the data model.
	// This bucket is now EMPTY: every admin_scope:library route group (source
	// configs, imports, ebook-sync configs/events, and — as of migration
	// 043/047 — enrichment jobs) carries a library_id dimension and per-library
	// handler enforcement, so all of them live in libraryAdminScopedRoutes. A
	// newly added library-classified route with no per-library enforcement yet
	// would be parked here (and the union check below proves nothing is silently
	// dropped from both buckets).
	pendingInstanceEnforcement := map[routeAuthKey]struct{}{}

	fixtureLibrary := map[routeAuthKey]struct{}{}
	for _, entry := range fixture.Classifications {
		if entry.Classification == "admin-scoped" && entry.AdminScope == "library" {
			fixtureLibrary[routeAuthKey{Method: entry.Method, Path: entry.Path}] = struct{}{}
		}
	}

	// Every fixture library route lands in exactly one bucket.
	for route := range fixtureLibrary {
		_, enforced := libraryAdminScopedRoutes[route]
		_, pending := pendingInstanceEnforcement[route]
		switch {
		case enforced && pending:
			t.Errorf("%s %s is in BOTH libraryAdminScopedRoutes and pendingInstanceEnforcement", route.Method, route.Path)
		case !enforced && !pending:
			t.Errorf("%s %s is admin_scope:library in the fixture but in NEITHER bucket (would be silently dropped)", route.Method, route.Path)
		}
	}
	// Neither bucket may reference a route absent from the fixture set.
	for route := range pendingInstanceEnforcement {
		if _, ok := fixtureLibrary[route]; !ok {
			t.Errorf("pendingInstanceEnforcement lists %s %s which is not admin_scope:library in the fixture", route.Method, route.Path)
		}
	}
	for route := range libraryAdminScopedRoutes {
		if _, ok := fixtureLibrary[route]; !ok {
			t.Errorf("libraryAdminScopedRoutes lists %s %s which is not admin_scope:library in the fixture", route.Method, route.Path)
		}
	}
}

// newLibraryAdminMiddlewareRig builds an IdentityService that authenticates a
// bearer token belonging to a non-instance-admin user who is library_admin of
// exactly one library, with WithMemberships wired so the principal carries the
// role. Returns the service and the raw token.
func newLibraryAdminMiddlewareRig(t *testing.T) (*services.IdentityService, string) {
	t.Helper()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "library-admin-mw.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	userRepo := db.NewUserRepository(database)
	sessionRepo := db.NewSessionRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)

	user := &models.User{DisplayName: "MW Library Admin", Status: models.UserStatusActive}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("creating user: %v", err)
	}
	library := &models.Library{Name: "MW Library"}
	if _, err := libraryRepo.Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID,
		UserID:    user.ID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("granting library_admin: %v", err)
	}

	rawToken := "mw-library-admin-token"
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken: %v", err)
	}
	if _, err := sessionRepo.Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating session: %v", err)
	}

	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		sessionRepo,
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithMemberships(membershipRepo)

	return svc, rawToken
}

// TestRouteAuthenticationMiddlewareLibraryAdminGate proves the coarse gate: a
// library_admin (of some library) is admitted to every admin_scope:library
// route wired for handler enforcement, and rejected (403) from every other
// admin-scoped route, which still demands a full instance admin.
func TestRouteAuthenticationMiddlewareLibraryAdminGate(t *testing.T) {
	t.Parallel()

	identitySvc, token := newLibraryAdminMiddlewareRig(t)

	for route := range adminScopedRoutes {
		route := route
		_, libraryScoped := libraryAdminScopedRoutes[route]
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			e.Use(routeAuthenticationMiddleware(identitySvc))
			handlerReached := false
			e.Add(route.Method, route.Path, func(c *echo.Context) error {
				handlerReached = true
				return c.NoContent(http.StatusNoContent)
			})

			req := httptest.NewRequest(route.Method, sampleRouteRequestPath(route.Path), nil)
			req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if libraryScoped {
				if rec.Code != http.StatusNoContent || !handlerReached {
					t.Fatalf("library_admin on library-scoped route: status=%d handlerReached=%v, want 204/true. body=%s", rec.Code, handlerReached, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusForbidden {
				t.Fatalf("library_admin on instance-only route: status=%d, want 403. body=%s", rec.Code, rec.Body.String())
			}
			if handlerReached {
				t.Fatal("instance-only admin route handler ran for a library_admin bearer")
			}
		})
	}
}

// newSourcesAuthzEcho builds a source-config handler over a single DB seeded
// with two libraries (one config each), then wires the echo to the principal
// returned by principalFor — which receives the freshly-created library ids so
// a caller can scope a library_admin to exactly one of them without relying on
// autoincrement determinism across separate databases.
func newSourcesAuthzEcho(t *testing.T, principalFor func(libA, libB int64) *services.AuthPrincipal) (e *echo.Echo, libA, libB, cfgA, cfgB int64) {
	t.Helper()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "sources-authz.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	repo := db.NewSourceConfigRepository(database)
	libraryRepo := db.NewLibraryRepository(database)

	registry := connector.NewRegistry()
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue: []connector.Capability{
			connector.CapOneShotImport,
			connector.CapTestConnection,
			connector.CapContinuousSync,
		},
		SchemaValue: json.RawMessage(`{"type":"object"}`),
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("registering fake: %v", err)
	}

	libraryA := &models.Library{Name: "Authz Library A"}
	if _, err := libraryRepo.Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Authz Library B"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}

	configA := &models.SourceConfig{LibraryID: libraryA.ID, SourceID: "librarything", Label: "A-config"}
	if err := repo.Create(ctx, configA); err != nil {
		t.Fatalf("creating config A: %v", err)
	}
	configB := &models.SourceConfig{LibraryID: libraryB.ID, SourceID: "librarything", Label: "B-config"}
	if err := repo.Create(ctx, configB); err != nil {
		t.Fatalf("creating config B: %v", err)
	}

	e = echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(injectPrincipalMiddleware(principalFor(libraryA.ID, libraryB.ID)))
	h := NewSourcesHandlerV2(registry, repo)
	e.GET("/api/source-configs", h.ListConfigs)
	e.POST("/api/source-configs", h.CreateConfig)
	e.GET("/api/source-configs/:id", h.GetConfig)
	e.PUT("/api/source-configs/:id", h.UpdateConfig)
	e.DELETE("/api/source-configs/:id", h.DeleteConfig)
	e.POST("/api/source-configs/:id/test", h.TestConfig)
	e.POST("/api/source-configs/:id/sync", h.SyncConfig)
	e.POST("/api/source-configs/:id/import", h.ImportConfig)
	e.PUT("/api/source-configs/:id/schedule", h.SetSchedule)
	e.DELETE("/api/source-configs/:id/schedule", h.ClearSchedule)
	return e, libraryA.ID, libraryB.ID, configA.ID, configB.ID
}

// TestSourcesHandler_LibraryAdminPerLibraryEnforcement proves the handler-level
// half of the dual-layer model: a library_admin of library A may read, edit,
// and delete A's source configs but is 403 on B's; create is gated on the
// target library; and list is SQL-filtered to A only.
func TestSourcesHandler_LibraryAdminPerLibraryEnforcement(t *testing.T) {
	t.Parallel()

	// Scope the principal to library A, resolved from the same DB the
	// assertions run against (no cross-DB id assumption).
	e, libA, libB, cfgA, cfgB := newSourcesAuthzEcho(t, func(a, _ int64) *services.AuthPrincipal {
		return libraryAdminPrincipal(42, a)
	})
	if libA == libB {
		t.Fatalf("expected distinct library ids, got A=B=%d", libA)
	}

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	// GET: A allowed; B's existence is HIDDEN (404, not 403) so a library_admin
	// of A cannot enumerate which config ids belong to libraries they do not
	// administer — matching the catalog read convention.
	if rec := do(http.MethodGet, fmt.Sprintf("/api/source-configs/%d", cfgA), ""); rec.Code != http.StatusOK {
		t.Fatalf("GET config A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, fmt.Sprintf("/api/source-configs/%d", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET config B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}

	// UPDATE: B hidden (404).
	if rec := do(http.MethodPut, fmt.Sprintf("/api/source-configs/%d", cfgB), `{"label":"hijack"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PUT config B: status=%d, want 404 (existence hidden)", rec.Code)
	}

	// Dispatch + import endpoints inherit the existence-hiding check via loadConnector.
	for _, action := range []string{"test", "sync", "import"} {
		if rec := do(http.MethodPost, fmt.Sprintf("/api/source-configs/%d/%s", cfgB, action), ""); rec.Code != http.StatusNotFound {
			t.Fatalf("POST config B /%s: status=%d, want 404 (existence hidden)", action, rec.Code)
		}
	}
	// Schedule mutation routes also gate on the config's own library (hidden → 404).
	if rec := do(http.MethodPut, fmt.Sprintf("/api/source-configs/%d/schedule", cfgB), `{"cron":"0 * * * *"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PUT config B /schedule: status=%d, want 404 (existence hidden)", rec.Code)
	}
	if rec := do(http.MethodDelete, fmt.Sprintf("/api/source-configs/%d/schedule", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE config B /schedule: status=%d, want 404 (existence hidden)", rec.Code)
	}

	// CREATE: the caller names the target library, so a forbidden target is a
	// deliberate 403 (no pre-existing resource's existence is revealed). Target
	// library B forbidden, target library A allowed.
	if rec := do(http.MethodPost, "/api/source-configs", fmt.Sprintf(`{"libraryId":%d,"sourceId":"librarything","label":"new-in-B"}`, libB)); rec.Code != http.StatusForbidden {
		t.Fatalf("CREATE into B: status=%d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/source-configs", fmt.Sprintf(`{"libraryId":%d,"sourceId":"librarything","label":"new-in-A"}`, libA)); rec.Code != http.StatusCreated {
		t.Fatalf("CREATE into A: status=%d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	// LIST: filtered to library A only (A-config + the just-created new-in-A),
	// never B's config.
	rec := do(http.MethodGet, "/api/source-configs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST: status=%d, want 200", rec.Code)
	}
	var list ListResponse[models.SourceConfig]
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decoding list: %v", err)
	}
	for _, cfg := range list.Data {
		if cfg.LibraryID != libA {
			t.Fatalf("LIST leaked config from library %d (id=%d); library_admin must see only library %d", cfg.LibraryID, cfg.ID, libA)
		}
	}
	if len(list.Data) != 2 {
		t.Fatalf("LIST returned %d configs for library A, want 2 (seeded + created)", len(list.Data))
	}

	// DELETE: B hidden (404, and survives), A allowed.
	if rec := do(http.MethodDelete, fmt.Sprintf("/api/source-configs/%d", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE config B: status=%d, want 404 (existence hidden)", rec.Code)
	}
	if rec := do(http.MethodDelete, fmt.Sprintf("/api/source-configs/%d", cfgA), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE config A: status=%d, want 204. body=%s", rec.Code, rec.Body.String())
	}
}

// TestImportHandler_DeleteHistoryPerLibraryEnforcement proves the import
// DELETE-history route checks the record's own library before deletion, and the
// POST import resolver authorizes the target library.
func TestImportHandler_DeleteHistoryPerLibraryEnforcement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "import-authz.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	importRepo := db.NewImportHistoryRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	userRepo := db.NewUserRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	svc := services.NewImportService(
		importRepo,
		db.NewBookRepository(database),
		db.NewAuthorRepository(database),
		db.NewTagRepository(database),
		db.NewCategoryRepository(database),
		db.NewMetadataRepository(database),
	)

	libraryB := &models.Library{Name: "Import Library B"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}
	historyB := &models.ImportHistory{LibraryID: libraryB.ID, Source: "csv", Filename: "b.csv", Status: "completed", ImportedAt: models.Now()}
	if _, err := importRepo.Create(ctx, historyB); err != nil {
		t.Fatalf("creating import history in B: %v", err)
	}
	adminUser := &models.User{DisplayName: "Import Delete Admin", Email: "import-delete-admin@example.test"}
	if _, err := userRepo.Create(ctx, adminUser); err != nil {
		t.Fatalf("creating import delete admin: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryB.ID,
		UserID:    adminUser.ID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("granting import delete admin membership: %v", err)
	}

	buildEcho := func(principal *services.AuthPrincipal) *echo.Echo {
		e := echo.New()
		e.HTTPErrorHandler = ErrorHandler
		e.Use(injectPrincipalMiddleware(principal))
		h := NewImportExportHandler(svc)
		e.POST("/api/import/csv", h.ImportCSV)
		e.POST("/api/import/librarything", h.ImportLibraryThing)
		e.POST("/api/import/json", h.ImportJSON)
		e.DELETE("/api/import/history/:id", h.DeleteHistory)
		return e
	}

	// A library_admin of some OTHER library (id far from B) cannot delete B's
	// history record; its existence is HIDDEN (404, not 403) so the record id
	// cannot be probed across the library boundary.
	otherAdmin := buildEcho(libraryAdminPrincipal(7, libraryB.ID+1000))
	req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/import/history/%d", historyB.ID), nil)
	rec := httptest.NewRecorder()
	otherAdmin.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE B's history as non-admin-of-B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}
	// The record must survive the rejected delete.
	if _, err := svc.GetImportHistory(ctx, historyB.ID); err != nil {
		t.Fatalf("import history B disappeared after a forbidden delete: %v", err)
	}
	// Missing records still require authentication before lookup, so an
	// unauthenticated caller cannot distinguish missing from unauthorized IDs.
	unauthenticated := buildEcho(nil)
	req = httptest.NewRequest(http.MethodDelete, "/api/import/history/999999999", nil)
	rec = httptest.NewRecorder()
	unauthenticated.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("DELETE missing history without auth: status=%d, want 401 before lookup. body=%s", rec.Code, rec.Body.String())
	}

	// The library_admin of B may delete it.
	adminOfB := buildEcho(libraryAdminPrincipal(adminUser.ID, libraryB.ID))
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/import/history/%d", historyB.ID), nil)
	rec = httptest.NewRecorder()
	adminOfB.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE B's history as admin-of-B: status=%d, want 204. body=%s", rec.Code, rec.Body.String())
	}

	// Every POST import route targeting B is forbidden for a non-admin-of-B
	// before multipart parsing. The target library is carried in the query
	// string rather than the multipart body so authorization can happen before
	// FormFile/FormValue can parse or open upload parts.
	importEcho := buildEcho(libraryAdminPrincipal(7, libraryB.ID+1000))
	for _, route := range []string{"/api/import/csv", "/api/import/librarything", "/api/import/json"} {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s?libraryId=%d", route, libraryB.ID), strings.NewReader("not multipart"))
		req.Header.Set(echo.HeaderContentType, "multipart/form-data; boundary=broken")
		rec := httptest.NewRecorder()
		importEcho.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s into B with malformed multipart as non-admin-of-B: status=%d, want 403 before multipart parsing. body=%s", route, rec.Code, rec.Body.String())
		}

		body := &bytes.Buffer{}
		mw := multipart.NewWriter(body)
		fw, err := mw.CreateFormFile("file", "rows.dat")
		if err != nil {
			t.Fatalf("%s: creating form file: %v", route, err)
		}
		if _, err := fw.Write([]byte("title,author\nDune,Herbert\n")); err != nil {
			t.Fatalf("%s: writing payload: %v", route, err)
		}
		if err := mw.Close(); err != nil {
			t.Fatalf("%s: closing multipart writer: %v", route, err)
		}
		req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s?libraryId=%d", route, libraryB.ID), bytes.NewReader(body.Bytes()))
		req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
		rec = httptest.NewRecorder()
		importEcho.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s into B as non-admin-of-B: status=%d, want 403. body=%s", route, rec.Code, rec.Body.String())
		}
	}
}

func TestImportExportHandler_LibraryScopedReadsAndExports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "import-export-read-scope.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	importRepo := db.NewImportHistoryRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	userRepo := db.NewUserRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	categoryRepo := db.NewCategoryRepository(database)
	metadataRepo := db.NewMetadataRepository(database)
	svc := services.NewImportService(importRepo, bookRepo, authorRepo, tagRepo, categoryRepo, metadataRepo)

	libraryA := &models.Library{Name: "Import Export Visible Library"}
	if _, err := libraryRepo.Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Import Export Hidden Library"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}
	user := &models.User{DisplayName: "Import Export Admin", Email: "import-export-admin@example.test"}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("creating admin user: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryA.ID,
		UserID:    user.ID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("granting library A admin membership: %v", err)
	}
	historyA := &models.ImportHistory{LibraryID: libraryA.ID, Source: "csv", Filename: "visible.csv", Status: "completed", ImportedAt: models.FromUnixMilli(1_700_000_001_000)}
	if _, err := importRepo.Create(ctx, historyA); err != nil {
		t.Fatalf("creating history A: %v", err)
	}
	historyB := &models.ImportHistory{LibraryID: libraryB.ID, Source: "json", Filename: "hidden.json", Status: "completed", ImportedAt: models.FromUnixMilli(1_700_000_002_000)}
	if _, err := importRepo.Create(ctx, historyB); err != nil {
		t.Fatalf("creating history B: %v", err)
	}

	authorA := &models.Author{Name: "Visible API Author"}
	authorAID, err := authorRepo.Create(ctx, authorA)
	if err != nil {
		t.Fatalf("creating author A: %v", err)
	}
	authorB := &models.Author{Name: "Hidden API Author"}
	authorBID, err := authorRepo.Create(ctx, authorB)
	if err != nil {
		t.Fatalf("creating author B: %v", err)
	}
	tagA := &models.Tag{Name: "visible-api-tag"}
	tagAID, err := tagRepo.Create(ctx, tagA)
	if err != nil {
		t.Fatalf("creating tag A: %v", err)
	}
	tagB := &models.Tag{Name: "hidden-api-tag"}
	tagBID, err := tagRepo.Create(ctx, tagB)
	if err != nil {
		t.Fatalf("creating tag B: %v", err)
	}
	categoryA := &models.Category{Name: "Visible API Category", Slug: "visible-api-category"}
	categoryAID, err := categoryRepo.Create(ctx, categoryA)
	if err != nil {
		t.Fatalf("creating category A: %v", err)
	}
	categoryB := &models.Category{Name: "Hidden API Category", Slug: "hidden-api-category"}
	categoryBID, err := categoryRepo.Create(ctx, categoryB)
	if err != nil {
		t.Fatalf("creating category B: %v", err)
	}
	bookA := &models.Book{LibraryID: libraryA.ID, Title: "Visible API Export Book"}
	bookAID, err := bookRepo.Create(ctx, bookA)
	if err != nil {
		t.Fatalf("creating book A: %v", err)
	}
	if err := bookRepo.SetBookRelationships(ctx, bookAID, []int64{authorAID}, []int64{categoryAID}, []int64{tagAID}); err != nil {
		t.Fatalf("setting book A relationships: %v", err)
	}
	bookB := &models.Book{LibraryID: libraryB.ID, Title: "Hidden API Export Book"}
	bookBID, err := bookRepo.Create(ctx, bookB)
	if err != nil {
		t.Fatalf("creating book B: %v", err)
	}
	if err := bookRepo.SetBookRelationships(ctx, bookBID, []int64{authorBID}, []int64{categoryBID}, []int64{tagBID}); err != nil {
		t.Fatalf("setting book B relationships: %v", err)
	}

	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(injectPrincipalMiddleware(&services.AuthPrincipal{
		User: services.UserView{ID: user.ID, DisplayName: user.DisplayName, Status: models.UserStatusActive},
	}))
	h := NewImportExportHandler(svc)
	e.GET("/api/import/history", h.ListHistory)
	e.GET("/api/import/history/:id", h.GetHistory)
	e.GET("/api/export/json", h.ExportJSON)
	e.GET("/api/export/csv", h.ExportCSV)

	do := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodGet, fmt.Sprintf("/api/import/history/%d", historyA.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET visible history status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var detail ItemResponse[models.ImportHistory]
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decoding visible history: %v", err)
	}
	if detail.Data.ID != historyA.ID {
		t.Fatalf("visible history ID = %d, want %d", detail.Data.ID, historyA.ID)
	}
	rec = do(http.MethodGet, fmt.Sprintf("/api/import/history/%d", historyB.ID))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET hidden history status=%d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodGet, "/api/import/history")
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST history status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var list ListResponse[models.ImportHistory]
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decoding history list: %v", err)
	}
	if list.Meta.Total != 1 || len(list.Data) != 1 || list.Data[0].ID != historyA.ID {
		t.Fatalf("history list = total %d data %+v, want only visible history %d", list.Meta.Total, list.Data, historyA.ID)
	}

	rec = do(http.MethodGet, "/api/export/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("JSON export status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var export struct {
		Books      []models.Book     `json:"books"`
		Authors    []models.Author   `json:"authors"`
		Tags       []models.Tag      `json:"tags"`
		Categories []models.Category `json:"categories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &export); err != nil {
		t.Fatalf("decoding JSON export: %v", err)
	}
	if len(export.Books) != 1 || export.Books[0].ID != bookAID {
		t.Fatalf("JSON export books = %+v, want only visible book %d", export.Books, bookAID)
	}
	if len(export.Authors) != 1 || export.Authors[0].ID != authorAID {
		t.Fatalf("JSON export authors = %+v, want only visible author %d", export.Authors, authorAID)
	}
	if len(export.Tags) != 1 || export.Tags[0].ID != tagAID {
		t.Fatalf("JSON export tags = %+v, want only visible tag %d", export.Tags, tagAID)
	}
	if len(export.Categories) != 1 || export.Categories[0].ID != categoryAID {
		t.Fatalf("JSON export categories = %+v, want only visible category %d", export.Categories, categoryAID)
	}

	rec = do(http.MethodGet, "/api/export/csv")
	if rec.Code != http.StatusOK {
		t.Fatalf("CSV export status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	csvBody := rec.Body.String()
	if !strings.Contains(csvBody, "Visible API Export Book") {
		t.Fatalf("CSV export missing visible book: %s", csvBody)
	}
	if strings.Contains(csvBody, "Hidden API Export Book") || strings.Contains(csvBody, "Hidden API Author") || strings.Contains(csvBody, "hidden-api-tag") {
		t.Fatalf("CSV export leaked hidden library data: %s", csvBody)
	}
}

// newSyncAuthzEcho builds a sync handler over a single DB seeded with two
// libraries (one config + one event each), then wires the echo to the principal
// returned by principalFor — which receives the freshly-created library ids so a
// caller can scope a library_admin to exactly one of them without relying on
// autoincrement determinism across separate databases. Mirrors
// newSourcesAuthzEcho.
func newSyncAuthzEcho(t *testing.T, principalFor func(libA, libB int64) *services.AuthPrincipal) (e *echo.Echo, libA, libB, cfgA, cfgB, evtA, evtB int64) {
	t.Helper()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "sync-authz.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	libraryRepo := db.NewLibraryRepository(database)
	syncRepo := db.NewSyncRepository(database)

	libraryA := &models.Library{Name: "Sync Authz Library A"}
	if _, err := libraryRepo.Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Sync Authz Library B"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}

	configA := &models.EbookSyncConfig{LibraryID: libraryA.ID, Name: "A-config", Method: "webhook", FilePatterns: "*.epub", IsActive: true}
	if _, err := syncRepo.CreateConfig(ctx, configA); err != nil {
		t.Fatalf("creating config A: %v", err)
	}
	configB := &models.EbookSyncConfig{LibraryID: libraryB.ID, Name: "B-config", Method: "webhook", FilePatterns: "*.epub", IsActive: true}
	if _, err := syncRepo.CreateConfig(ctx, configB); err != nil {
		t.Fatalf("creating config B: %v", err)
	}

	eventA := &models.EbookSyncEvent{LibraryID: libraryA.ID, ConfigID: &configA.ID, Source: "webhook", FileName: "a.epub", Format: "epub", Status: "completed"}
	if _, err := syncRepo.CreateEvent(ctx, eventA); err != nil {
		t.Fatalf("creating event A: %v", err)
	}
	eventB := &models.EbookSyncEvent{LibraryID: libraryB.ID, ConfigID: &configB.ID, Source: "webhook", FileName: "b.epub", Format: "epub", Status: "completed"}
	if _, err := syncRepo.CreateEvent(ctx, eventB); err != nil {
		t.Fatalf("creating event B: %v", err)
	}

	syncSvc := services.NewSyncService(syncRepo)
	ingestSvc := services.NewIngestService(syncRepo, db.NewBookRepository(database), db.NewAuthorRepository(database))

	e = echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(injectPrincipalMiddleware(principalFor(libraryA.ID, libraryB.ID)))
	h := NewSyncHandler(ingestSvc, syncSvc, e.Logger)
	e.GET("/api/sync/configs", h.ListConfigs)
	e.POST("/api/sync/configs", h.CreateConfig)
	e.GET("/api/sync/configs/:id", h.GetConfig)
	e.PUT("/api/sync/configs/:id", h.UpdateConfig)
	e.DELETE("/api/sync/configs/:id", h.DeleteConfig)
	e.POST("/api/sync/configs/:id/start", h.StartWatcher)
	e.POST("/api/sync/configs/:id/stop", h.StopWatcher)
	e.GET("/api/sync/events", h.ListEvents)
	e.GET("/api/sync/events/:id", h.GetEvent)
	return e, libraryA.ID, libraryB.ID, configA.ID, configB.ID, eventA.ID, eventB.ID
}

// TestSyncHandler_LibraryAdminPerLibraryEnforcement proves the handler-level
// half of the dual-layer model for the ebook-sync routes: a library_admin of
// library A may read, edit, delete, start, and stop A's configs but is 404 on
// B's (existence hidden); create is gated on the target library (403 on B);
// config and event listings are SQL-filtered to A only; and an event in B is
// hidden as a 404. Mirrors TestSourcesHandler_LibraryAdminPerLibraryEnforcement.
func TestSyncHandler_LibraryAdminPerLibraryEnforcement(t *testing.T) {
	t.Parallel()

	// Scope the principal to library A, resolved from the same DB the
	// assertions run against (no cross-DB id assumption).
	e, libA, libB, cfgA, cfgB, evtA, evtB := newSyncAuthzEcho(t, func(a, _ int64) *services.AuthPrincipal {
		return libraryAdminPrincipal(42, a)
	})
	if libA == libB {
		t.Fatalf("expected distinct library ids, got A=B=%d", libA)
	}

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	// GET config: A allowed; B's existence is HIDDEN (404, not 403).
	if rec := do(http.MethodGet, fmt.Sprintf("/api/sync/configs/%d", cfgA), ""); rec.Code != http.StatusOK {
		t.Fatalf("GET config A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, fmt.Sprintf("/api/sync/configs/%d", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET config B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}

	// PUT/start/stop config B: hidden (404).
	if rec := do(http.MethodPut, fmt.Sprintf("/api/sync/configs/%d", cfgB), `{"name":"hijack","method":"webhook","folderPath":"","filePatterns":"*.epub"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PUT config B: status=%d, want 404 (existence hidden)", rec.Code)
	}
	if rec := do(http.MethodPost, fmt.Sprintf("/api/sync/configs/%d/start", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("POST config B /start: status=%d, want 404 (existence hidden)", rec.Code)
	}
	if rec := do(http.MethodPost, fmt.Sprintf("/api/sync/configs/%d/stop", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("POST config B /stop: status=%d, want 404 (existence hidden)", rec.Code)
	}

	// CREATE: the caller names the target library, so a forbidden target is a
	// deliberate 403. Target library B forbidden, target library A allowed (and
	// the created config carries LibraryID == A).
	if rec := do(http.MethodPost, "/api/sync/configs", fmt.Sprintf(`{"libraryId":%d,"name":"new-in-B","method":"webhook","filePatterns":"*.epub"}`, libB)); rec.Code != http.StatusForbidden {
		t.Fatalf("CREATE into B: status=%d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec := do(http.MethodPost, "/api/sync/configs", fmt.Sprintf(`{"libraryId":%d,"name":"new-in-A","method":"webhook","filePatterns":"*.epub"}`, libA))
	if rec.Code != http.StatusCreated {
		t.Fatalf("CREATE into A: status=%d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var created ItemResponse[syncConfigResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decoding created config: %v", err)
	}
	if created.Data.LibraryID != libA {
		t.Fatalf("CREATE into A: response LibraryID = %d, want %d", created.Data.LibraryID, libA)
	}

	// LIST configs: filtered to library A only (A-config + the just-created
	// new-in-A), never B's config.
	rec = do(http.MethodGet, "/api/sync/configs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST configs: status=%d, want 200", rec.Code)
	}
	var configList ListResponse[syncConfigResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &configList); err != nil {
		t.Fatalf("decoding config list: %v", err)
	}
	for _, cfg := range configList.Data {
		if cfg.LibraryID != libA {
			t.Fatalf("LIST configs leaked a config from library %d (id=%d); library_admin must see only library %d", cfg.LibraryID, cfg.ID, libA)
		}
	}
	if len(configList.Data) != 2 {
		t.Fatalf("LIST configs returned %d for library A, want 2 (seeded + created)", len(configList.Data))
	}

	// GET event: A allowed; B's existence is HIDDEN (404).
	if rec := do(http.MethodGet, fmt.Sprintf("/api/sync/events/%d", evtA), ""); rec.Code != http.StatusOK {
		t.Fatalf("GET event A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, fmt.Sprintf("/api/sync/events/%d", evtB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET event B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}

	// LIST events: filtered to library A only, never B's event. A library_admin
	// requesting a config in another library gets no rows (existence-hiding).
	rec = do(http.MethodGet, "/api/sync/events", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST events: status=%d, want 200", rec.Code)
	}
	var eventList ListResponse[models.EbookSyncEvent]
	if err := json.Unmarshal(rec.Body.Bytes(), &eventList); err != nil {
		t.Fatalf("decoding event list: %v", err)
	}
	for _, evt := range eventList.Data {
		if evt.LibraryID != libA {
			t.Fatalf("LIST events leaked an event from library %d (id=%d); library_admin must see only library %d", evt.LibraryID, evt.ID, libA)
		}
	}
	if len(eventList.Data) != 1 || eventList.Data[0].ID != evtA {
		t.Fatalf("LIST events = %+v, want only event A (id=%d)", eventList.Data, evtA)
	}
	if eventList.Meta.Total != 1 {
		t.Fatalf("LIST events total = %d, want 1 (library A only)", eventList.Meta.Total)
	}
	// Filtering by B's config id surfaces nothing (existence-hiding via empty rows).
	rec = do(http.MethodGet, fmt.Sprintf("/api/sync/events?config_id=%d", cfgB), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST events (config B): status=%d, want 200", rec.Code)
	}
	var eventListB ListResponse[models.EbookSyncEvent]
	if err := json.Unmarshal(rec.Body.Bytes(), &eventListB); err != nil {
		t.Fatalf("decoding event list (config B): %v", err)
	}
	if len(eventListB.Data) != 0 || eventListB.Meta.Total != 0 {
		t.Fatalf("LIST events filtered to B's config = %+v (total %d), want empty", eventListB.Data, eventListB.Meta.Total)
	}

	// DELETE: B hidden (404, and survives), A allowed.
	if rec := do(http.MethodDelete, fmt.Sprintf("/api/sync/configs/%d", cfgB), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE config B: status=%d, want 404 (existence hidden)", rec.Code)
	}
	if rec := do(http.MethodDelete, fmt.Sprintf("/api/sync/configs/%d", cfgA), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE config A: status=%d, want 204. body=%s", rec.Code, rec.Body.String())
	}

	// An instance admin sees everything: both configs (minus the deleted A) and
	// both events.
	adminEcho, _, _, _, _, _, _ := newSyncAuthzEcho(t, func(_, _ int64) *services.AuthPrincipal {
		return instanceAdminTestPrincipal
	})
	adminDo := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		rec := httptest.NewRecorder()
		adminEcho.ServeHTTP(rec, req)
		return rec
	}
	rec = adminDo(http.MethodGet, "/api/sync/configs")
	if rec.Code != http.StatusOK {
		t.Fatalf("instance admin LIST configs: status=%d, want 200", rec.Code)
	}
	var adminConfigs ListResponse[syncConfigResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &adminConfigs); err != nil {
		t.Fatalf("decoding admin config list: %v", err)
	}
	if len(adminConfigs.Data) != 2 {
		t.Fatalf("instance admin LIST configs = %d, want 2 (both libraries)", len(adminConfigs.Data))
	}
	rec = adminDo(http.MethodGet, "/api/sync/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("instance admin LIST events: status=%d, want 200", rec.Code)
	}
	var adminEvents ListResponse[models.EbookSyncEvent]
	if err := json.Unmarshal(rec.Body.Bytes(), &adminEvents); err != nil {
		t.Fatalf("decoding admin event list: %v", err)
	}
	if adminEvents.Meta.Total != 2 {
		t.Fatalf("instance admin LIST events total = %d, want 2 (both libraries)", adminEvents.Meta.Total)
	}
}

// enrichmentAuthzEnv holds a single DB seeded with two libraries (a book + one
// completed job each) plus the shared EnrichmentJobService, and a buildEcho
// factory that wires the enrichment routes to an arbitrary principal over that
// DB. A single shared DB (unlike newSyncAuthzEcho's per-call DB) is required
// because the single-active-job invariant is server-wide: the instance-admin
// assertions must observe the SAME active job the library_admin flow created.
type enrichmentAuthzEnv struct {
	database  *db.DB
	svc       *services.EnrichmentJobService
	libA      int64
	libB      int64
	jobADone  int64 // completed job in library A
	jobBDone  int64 // completed job in library B
	buildEcho func(principal *services.AuthPrincipal) *echo.Echo
}

// newEnrichmentAuthzEnv builds the shared environment. The EnrichmentJobService
// is constructed WITHOUT a real enricher and is never Start()ed, so the worker
// never runs — enqueued jobs sit as 'queued' and the HTTP authorization surface
// is exercised in isolation.
func newEnrichmentAuthzEnv(t *testing.T) *enrichmentAuthzEnv {
	t.Helper()
	ctx := context.Background()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "enrichment-authz.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	libraryRepo := db.NewLibraryRepository(database)
	enrichmentRepo := db.NewEnrichmentJobsRepository(database)
	bookRepo := db.NewBookRepository(database)

	libraryA := &models.Library{Name: "Enrichment Authz Library A"}
	if _, err := libraryRepo.Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Enrichment Authz Library B"}
	if _, err := libraryRepo.Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}

	// A book in library A so an (empty) filter resolves to a non-empty set when
	// enqueuing into A. Library B intentionally has no book — a library_admin of
	// A never reaches B's filter anyway (403 before resolution).
	bookA := &models.Book{LibraryID: libraryA.ID, Title: "Enrichment Authz Book A", Source: "manual"}
	if _, err := bookRepo.Create(ctx, bookA); err != nil {
		t.Fatalf("creating book A: %v", err)
	}

	// Seed one COMPLETED job in each library (for GetJob/List existence-hiding).
	// Created + transitioned sequentially so the single-active-job index is
	// never violated. The enrichment_job_books.book_id column has no FK, so a
	// placeholder id is sufficient for a seed job.
	completeSeedJob := func(libraryID int64, label string) int64 {
		job := &models.EnrichmentJob{
			LibraryID: libraryID,
			Filter:    models.EnrichmentFilter{TitleContains: label},
		}
		if err := enrichmentRepo.CreateJob(ctx, job, []int64{1}); err != nil {
			t.Fatalf("seeding job %q: %v", label, err)
		}
		if err := enrichmentRepo.MarkRunning(ctx, job.ID); err != nil {
			t.Fatalf("MarkRunning seed %q: %v", label, err)
		}
		if err := enrichmentRepo.MarkJobCompleted(ctx, job.ID, models.EnrichmentJobStatusCompleted, nil); err != nil {
			t.Fatalf("MarkJobCompleted seed %q: %v", label, err)
		}
		return job.ID
	}
	jobADone := completeSeedJob(libraryA.ID, "seed-job-A")
	jobBDone := completeSeedJob(libraryB.ID, "seed-job-B")

	svc := services.NewEnrichmentJobService(enrichmentRepo, nil, bookRepo, nil)

	buildEcho := func(principal *services.AuthPrincipal) *echo.Echo {
		e := echo.New()
		e.HTTPErrorHandler = ErrorHandler
		e.Use(injectPrincipalMiddleware(principal))
		h := NewEnrichmentJobsHandler(svc, false, nil)
		e.POST("/api/enrichment/jobs", h.Enqueue)
		e.GET("/api/enrichment/jobs", h.List)
		e.GET("/api/enrichment/jobs/active", h.GetActive)
		e.POST("/api/enrichment/jobs/preview", h.Preview)
		e.GET("/api/enrichment/jobs/:id", h.GetJob)
		e.POST("/api/enrichment/jobs/:id/cancel", h.CancelJob)
		return e
	}

	return &enrichmentAuthzEnv{
		database:  database,
		svc:       svc,
		libA:      libraryA.ID,
		libB:      libraryB.ID,
		jobADone:  jobADone,
		jobBDone:  jobBDone,
		buildEcho: buildEcho,
	}
}

// TestEnrichmentHandler_LibraryAdminPerLibraryEnforcement proves the
// handler-level half of the dual-layer model for the bulk-enrichment routes: a
// library_admin of library A may preview/enqueue into A and read/cancel A's
// jobs, but is 403 on B's caller-named targets and 404 on B's job ids
// (existence hidden); GetActive and List are SQL-filtered to A; the global
// single-active-job conflict (409) never leaks a cross-library job id; and an
// instance admin sees everything. Mirrors
// TestSyncHandler_LibraryAdminPerLibraryEnforcement, adapted to the global
// single-active-job invariant.
func TestEnrichmentHandler_LibraryAdminPerLibraryEnforcement(t *testing.T) {
	t.Parallel()

	env := newEnrichmentAuthzEnv(t)
	if env.libA == env.libB {
		t.Fatalf("expected distinct library ids, got A=B=%d", env.libA)
	}

	aEcho := env.buildEcho(libraryAdminPrincipal(42, env.libA))

	// Each rate-limited call (Enqueue, Cancel) uses a unique RemoteAddr so the
	// shared per-IP cooldown never interferes with the authz matrix. GET/preview
	// are not rate-limited but get a unique addr anyway for uniformity.
	ipCounter := 0
	do := func(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
		ipCounter++
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		}
		req.RemoteAddr = fmt.Sprintf("10.30.0.%d:1234", ipCounter)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	enqueueJobID := func(rec *httptest.ResponseRecorder) int64 {
		var resp ItemResponse[enqueueResponse]
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding enqueue response: %v (body=%s)", err, rec.Body.String())
		}
		return resp.Data.JobID
	}
	activeJob := func(rec *httptest.ResponseRecorder) *models.EnrichmentJob {
		var resp struct {
			Data *models.EnrichmentJob `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding active response: %v (body=%s)", err, rec.Body.String())
		}
		return resp.Data
	}

	// --- Phase 1: no active job (both seed jobs are completed) --------------

	// PREVIEW: caller-named target B forbidden (403); target A allowed.
	if rec := do(aEcho, http.MethodPost, "/api/enrichment/jobs/preview", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libB)); rec.Code != http.StatusForbidden {
		t.Fatalf("PREVIEW into B: status=%d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(aEcho, http.MethodPost, "/api/enrichment/jobs/preview", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libA)); rec.Code != http.StatusOK {
		t.Fatalf("PREVIEW into A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	} else {
		var resp ItemResponse[previewResponse]
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding preview: %v", err)
		}
		if resp.Data.Count != 1 {
			t.Fatalf("PREVIEW into A count = %d, want 1 (only book A)", resp.Data.Count)
		}
	}

	// ENQUEUE: caller-named target B forbidden (403), no job created.
	if rec := do(aEcho, http.MethodPost, "/api/enrichment/jobs", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libB)); rec.Code != http.StatusForbidden {
		t.Fatalf("ENQUEUE into B: status=%d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	// GET job: A allowed; B's existence is HIDDEN (404).
	if rec := do(aEcho, http.MethodGet, fmt.Sprintf("/api/enrichment/jobs/%d", env.jobADone), ""); rec.Code != http.StatusOK {
		t.Fatalf("GET job A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(aEcho, http.MethodGet, fmt.Sprintf("/api/enrichment/jobs/%d", env.jobBDone), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET job B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}
	// CANCEL job B: hidden (404, authz fires before the cancel); B survives.
	if rec := do(aEcho, http.MethodPost, fmt.Sprintf("/api/enrichment/jobs/%d/cancel", env.jobBDone), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("CANCEL job B: status=%d, want 404 (existence hidden). body=%s", rec.Code, rec.Body.String())
	}

	// LIST: filtered to library A only (the completed seed job A), never B's.
	if rec := do(aEcho, http.MethodGet, "/api/enrichment/jobs", ""); rec.Code != http.StatusOK {
		t.Fatalf("LIST: status=%d, want 200", rec.Code)
	} else {
		var list ListResponse[models.EnrichmentJob]
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatalf("decoding list: %v", err)
		}
		sawA := false
		for _, j := range list.Data {
			if j.LibraryID != env.libA {
				t.Fatalf("LIST leaked job from library %d (id=%d); library_admin must see only library %d", j.LibraryID, j.ID, env.libA)
			}
			if j.ID == env.jobADone {
				sawA = true
			}
		}
		if !sawA {
			t.Fatalf("LIST did not include library A's completed job %d", env.jobADone)
		}
	}

	// GETACTIVE: no active job → null.
	if rec := do(aEcho, http.MethodGet, "/api/enrichment/jobs/active", ""); rec.Code != http.StatusOK || activeJob(rec) != nil {
		t.Fatalf("GETACTIVE (idle): status=%d job=%v, want 200/null. body=%s", rec.Code, activeJob(rec), rec.Body.String())
	}

	// --- Phase 2: enqueue into A creates the active job --------------------

	rec := do(aEcho, http.MethodPost, "/api/enrichment/jobs", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libA))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ENQUEUE into A: status=%d, want 202. body=%s", rec.Code, rec.Body.String())
	}
	jAActive := enqueueJobID(rec)
	if jAActive <= 0 {
		t.Fatalf("ENQUEUE into A returned jobId %d, want > 0", jAActive)
	}
	if rec := do(aEcho, http.MethodGet, fmt.Sprintf("/api/enrichment/jobs/%d", jAActive), ""); rec.Code != http.StatusOK {
		t.Fatalf("GET enqueued job A: status=%d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(aEcho, http.MethodGet, "/api/enrichment/jobs/active", ""); rec.Code != http.StatusOK {
		t.Fatalf("GETACTIVE (A active): status=%d, want 200", rec.Code)
	} else if job := activeJob(rec); job == nil || job.ID != jAActive || job.LibraryID != env.libA {
		t.Fatalf("GETACTIVE (A active) = %+v, want job %d in library %d", job, jAActive, env.libA)
	}

	// --- Phase 3: free the slot, seed an active job in B, prove hiding -----

	if rec := do(aEcho, http.MethodPost, fmt.Sprintf("/api/enrichment/jobs/%d/cancel", jAActive), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("CANCEL job A: status=%d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	jBActive := &models.EnrichmentJob{LibraryID: env.libB, Filter: models.EnrichmentFilter{TitleContains: "active-job-B"}}
	if err := db.NewEnrichmentJobsRepository(env.database).CreateJob(context.Background(), jBActive, []int64{1}); err != nil {
		t.Fatalf("seeding active job B: %v", err)
	}

	// A-admin cannot see B's active job: GetActive hides it, GetJob/Cancel 404.
	if rec := do(aEcho, http.MethodGet, "/api/enrichment/jobs/active", ""); rec.Code != http.StatusOK || activeJob(rec) != nil {
		t.Fatalf("GETACTIVE (B active, A-admin): status=%d job=%v, want 200/null (hidden). body=%s", rec.Code, activeJob(rec), rec.Body.String())
	}
	if rec := do(aEcho, http.MethodGet, fmt.Sprintf("/api/enrichment/jobs/%d", jBActive.ID), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET active job B (A-admin): status=%d, want 404 (hidden)", rec.Code)
	}
	if rec := do(aEcho, http.MethodPost, fmt.Sprintf("/api/enrichment/jobs/%d/cancel", jBActive.ID), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("CANCEL active job B (A-admin): status=%d, want 404 (hidden)", rec.Code)
	}

	// The KEY leak assertion: A-admin enqueuing into A while B holds the global
	// active slot gets a 409 whose body does NOT carry B's job id (hidden → 0).
	rec = do(aEcho, http.MethodPost, "/api/enrichment/jobs", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libA))
	if rec.Code != http.StatusConflict {
		t.Fatalf("ENQUEUE into A (B active): status=%d, want 409. body=%s", rec.Code, rec.Body.String())
	}
	if leaked := enqueueJobID(rec); leaked != 0 {
		t.Fatalf("ENQUEUE 409 leaked cross-library active job id %d, want 0 (hidden)", leaked)
	}

	// --- Phase 4: instance admin sees everything over the same DB ----------

	adminEcho := env.buildEcho(instanceAdminTestPrincipal)
	if rec := do(adminEcho, http.MethodGet, "/api/enrichment/jobs/active", ""); rec.Code != http.StatusOK {
		t.Fatalf("instance admin GETACTIVE: status=%d, want 200", rec.Code)
	} else if job := activeJob(rec); job == nil || job.ID != jBActive.ID {
		t.Fatalf("instance admin GETACTIVE = %+v, want B's active job %d", job, jBActive.ID)
	}
	if rec := do(adminEcho, http.MethodGet, "/api/enrichment/jobs", ""); rec.Code != http.StatusOK {
		t.Fatalf("instance admin LIST: status=%d, want 200", rec.Code)
	} else {
		var list ListResponse[models.EnrichmentJob]
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatalf("decoding admin list: %v", err)
		}
		sawB := false
		for _, j := range list.Data {
			if j.LibraryID == env.libB {
				sawB = true
			}
		}
		if !sawB {
			t.Fatalf("instance admin LIST did not include any library B job; admin must see all libraries")
		}
	}
	// Instance admin's 409 DOES carry the active job id (they may administer it).
	if rec := do(adminEcho, http.MethodPost, "/api/enrichment/jobs", fmt.Sprintf(`{"libraryId":%d,"filter":{}}`, env.libA)); rec.Code != http.StatusConflict {
		t.Fatalf("instance admin ENQUEUE (B active): status=%d, want 409. body=%s", rec.Code, rec.Body.String())
	} else if shown := enqueueJobID(rec); shown != jBActive.ID {
		t.Fatalf("instance admin ENQUEUE 409 jobId = %d, want %d (admin may see the active job)", shown, jBActive.ID)
	}
}
