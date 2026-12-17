package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

func TestRouteAuthenticationMiddlewareRejectsNonAdminForEveryAdminScopedRoute(t *testing.T) {
	t.Parallel()

	identitySvc, nonAdminToken := newAuthMiddlewareTestIdentityService(t)

	for route := range adminScopedRoutes {
		route := route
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
			req.Header.Set(echo.HeaderAuthorization, "Bearer "+nonAdminToken)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("non-admin status = %d, want 403. body=%s", rec.Code, rec.Body.String())
			}
			if handlerReached {
				t.Fatal("admin-scoped route handler ran for non-admin bearer")
			}
		})
	}
}

func newAuthMiddlewareTestIdentityService(t *testing.T) (*services.IdentityService, string) {
	t.Helper()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	userRepo := db.NewUserRepository(database)
	sessionRepo := db.NewSessionRepository(database)
	user := &models.User{
		DisplayName: "Route Non Admin",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(context.Background(), user); err != nil {
		t.Fatalf("creating non-admin user: %v", err)
	}

	rawToken := "route-non-admin-session-token"
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken(non-admin) returned error: %v", err)
	}
	if _, err := sessionRepo.Create(context.Background(), &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating non-admin session: %v", err)
	}

	return services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		sessionRepo,
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	), rawToken
}

func sampleRouteRequestPath(routePath string) string {
	segments := strings.Split(routePath, "/")
	for i, segment := range segments {
		if !strings.HasPrefix(segment, ":") {
			continue
		}
		switch strings.TrimPrefix(segment, ":") {
		case "key":
			segments[i] = "google_books_api_key"
		case "kind":
			segments[i] = "daily"
		case "libraryId", "bookId", "id":
			segments[i] = "1"
		default:
			segments[i] = "sample"
		}
	}
	return strings.Join(segments, "/")
}
