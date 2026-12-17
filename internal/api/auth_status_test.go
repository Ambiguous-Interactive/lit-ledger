package api_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// newAuthStatusServer builds a minimal Echo server exposing only
// GET /api/auth/status, backed by an IdentityService whose bootstrap state and
// OIDC wiring are controlled by the caller. bootstrapCompleted seeds an
// initial admin/session before requests are issued.
func newAuthStatusServer(t *testing.T, bootstrapCompleted, oidcWired bool) *echo.Echo {
	t.Helper()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "auth-status-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if bootstrapCompleted {
		tokenHash, err := models.HashSessionToken("auth-status-bootstrap-token")
		if err != nil {
			t.Fatalf("HashSessionToken: %v", err)
		}
		if _, err := db.NewIdentityBootstrapRepository(database).BootstrapFirstAdmin(
			context.Background(),
			&models.User{DisplayName: "Status Bootstrap Admin", Status: models.UserStatusActive},
			&models.Session{TokenHash: tokenHash, ExpiresAt: models.FromUnixMilli(4_102_444_800_000)},
		); err != nil {
			t.Fatalf("BootstrapFirstAdmin: %v", err)
		}
	}

	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	)
	if oidcWired {
		svc = svc.WithOIDC(
			db.NewExternalIdentityRepository(database),
			db.NewOIDCAuthStateRepository(database),
			&apiFakeOIDCProvider{},
		)
	}

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{})
	e.GET("/api/auth/status", auth.AuthStatus)
	return e
}

func TestAuthStatusReportsPosture(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name                  string
		bootstrapCompleted    bool
		oidcWired             bool
		wantBootstrapRequired bool
		wantOIDCEnabled       bool
	}{
		{
			name:                  "fresh install, no oidc",
			bootstrapCompleted:    false,
			oidcWired:             false,
			wantBootstrapRequired: true,
			wantOIDCEnabled:       false,
		},
		{
			name:                  "fresh install, oidc wired",
			bootstrapCompleted:    false,
			oidcWired:             true,
			wantBootstrapRequired: true,
			wantOIDCEnabled:       true,
		},
		{
			name:                  "bootstrapped, no oidc",
			bootstrapCompleted:    true,
			oidcWired:             false,
			wantBootstrapRequired: false,
			wantOIDCEnabled:       false,
		},
		{
			name:                  "bootstrapped, oidc wired",
			bootstrapCompleted:    true,
			oidcWired:             true,
			wantBootstrapRequired: false,
			wantOIDCEnabled:       true,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := newAuthStatusServer(t, tc.bootstrapCompleted, tc.oidcWired)

			// No Authorization header: the route is public.
			rec := doRequest(t, e, http.MethodGet, "/api/auth/status", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
			}

			var resp struct {
				Data struct {
					BootstrapRequired bool `json:"bootstrapRequired"`
					OIDCEnabled       bool `json:"oidcEnabled"`
				} `json:"data"`
			}
			parseJSON(t, rec.Body, &resp)
			if resp.Data.BootstrapRequired != tc.wantBootstrapRequired {
				t.Fatalf("bootstrapRequired = %t, want %t. body=%s",
					resp.Data.BootstrapRequired, tc.wantBootstrapRequired, rec.Body.String())
			}
			if resp.Data.OIDCEnabled != tc.wantOIDCEnabled {
				t.Fatalf("oidcEnabled = %t, want %t. body=%s",
					resp.Data.OIDCEnabled, tc.wantOIDCEnabled, rec.Body.String())
			}
		})
	}
}

// TestAuthStatusIsPublicNoBearerRequired drives /api/auth/status through the
// real route authentication middleware (via RegisterRoutes) with no
// Authorization header to prove the endpoint is classified public and never
// 401s for an anonymous caller.
func TestAuthStatusIsPublicNoBearerRequired(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "auth-status-public.db"),
		DataDir: t.TempDir(),
	})

	rec := doRequest(t, e, http.MethodGet, "/api/auth/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymous status = %d, want 200 (public route). body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data struct {
			BootstrapRequired bool `json:"bootstrapRequired"`
			OIDCEnabled       bool `json:"oidcEnabled"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	// A fresh RegisterRoutes server has no bootstrap and no OIDC issuer wired.
	if !resp.Data.BootstrapRequired {
		t.Fatalf("bootstrapRequired = false, want true on a fresh install. body=%s", rec.Body.String())
	}
	if resp.Data.OIDCEnabled {
		t.Fatalf("oidcEnabled = true, want false without an OIDC issuer. body=%s", rec.Body.String())
	}
}
