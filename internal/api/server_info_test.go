package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

const serverInfoPath = "/api/server-info"

// TestServerInfoIsPublicAndExposesOnlyTheDiscoveryDocument drives
// GET /api/server-info through RegisterRoutes with no Authorization header.
// Each case seeds operator values that must never reach an anonymous caller,
// then requires the exact documented key set and those values' absence.
func TestServerInfoIsPublicAndExposesOnlyTheDiscoveryDocument(t *testing.T) {
	t.Parallel()

	const nativeRedirect = "litledger-test://auth/callback"
	const opdsOrigin = "https://books.internal.example"
	cases := []struct {
		name               string
		oidc               bool
		storage            func(root string) storage.Config
		wantNativeRedirect bool
		wantFeatures       []string
	}{
		{
			name:         "stock server without oidc or upload storage",
			wantFeatures: []string{"koreaderSync", "opds"},
		},
		{
			name: "oidc with a native redirect and local upload storage",
			oidc: true,
			storage: func(root string) storage.Config {
				return storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(root, "media")}
			},
			wantNativeRedirect: true,
			wantFeatures:       []string{"koreaderSync", "opds", "uploads"},
		},
		{
			// An s3 deployment carries the default STORAGE_LOCAL_ROOT
			// (DATA_DIR/media) as its staging scratch root and the default
			// presign TTL; the durable copies land in the bucket.
			name: "oidc with a native redirect and s3 upload storage",
			oidc: true,
			storage: func(root string) storage.Config {
				return storage.Config{Kind: storage.KindS3, LocalRoot: filepath.Join(root, "media"), Bucket: "lit-ledger-server-info", Region: "us-west-2", PresignTTL: storage.DefaultPresignTTL}
			},
			wantNativeRedirect: true,
			wantFeatures:       []string{"koreaderSync", "opds", "uploads"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			cfg := &config.Config{
				DBPath:                 filepath.Join(root, "server-info.db"),
				DataDir:                filepath.Join(root, "data"),
				OIDCNativeRedirectURLs: []string{nativeRedirect},
				OPDSPublicOrigin:       opdsOrigin,
			}
			secrets := []string{root, nativeRedirect, opdsOrigin}
			if tc.oidc {
				issuer, _ := newInvitationTestProvider(t)
				cfg.OIDCIssuerURL = issuer
				cfg.OIDCClientID = testInvitationOIDCClient
				cfg.OIDCRedirectURL = "http://127.0.0.1/auth/callback"
				secrets = append(secrets, issuer, testInvitationOIDCClient, cfg.OIDCRedirectURL)
			}
			if tc.storage != nil {
				cfg.Storage = tc.storage(root)
			}
			e, _ := setupTestServerWithoutDefaultAuth(t, cfg)

			rec := doRequest(t, e, http.MethodGet, serverInfoPath, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("anonymous GET %s status = %d, want 200 (public route). body=%s", serverInfoPath, rec.Code, rec.Body.String())
			}
			body := rec.Body.String()
			for _, secret := range secrets {
				if strings.Contains(body, secret) {
					t.Fatalf("GET %s leaked operator value %q. body=%s", serverInfoPath, secret, body)
				}
			}

			var envelope map[string]json.RawMessage
			parseJSON(t, rec.Body, &envelope)
			assertJSONKeys(t, "response", envelope, "data")
			var data map[string]json.RawMessage
			decodeServerInfoField(t, envelope["data"], &data)
			assertJSONKeys(t, "data", data, "apiVersion", "auth", "features", "minClientApiVersion", "name", "version")
			var auth map[string]json.RawMessage
			decodeServerInfoField(t, data["auth"], &auth)
			assertJSONKeys(t, "data.auth", auth, "invitations", "nativeRedirect", "oidc")

			var info struct {
				Name                string   `json:"name"`
				Version             string   `json:"version"`
				APIVersion          int      `json:"apiVersion"`
				MinClientAPIVersion int      `json:"minClientApiVersion"`
				Features            []string `json:"features"`
				Auth                struct {
					OIDC           bool `json:"oidc"`
					NativeRedirect bool `json:"nativeRedirect"`
					Invitations    bool `json:"invitations"`
				} `json:"auth"`
			}
			decodeServerInfoField(t, envelope["data"], &info)
			if info.Name != "lit-ledger" {
				t.Errorf("name = %q, want %q", info.Name, "lit-ledger")
			}
			if info.Version == "" {
				t.Error("version is empty; want a release version or \"dev\"")
			}
			if info.APIVersion != 1 || info.MinClientAPIVersion != 1 {
				t.Errorf("apiVersion = %d, minClientApiVersion = %d; want 1 and 1", info.APIVersion, info.MinClientAPIVersion)
			}
			if !slices.Equal(info.Features, tc.wantFeatures) {
				t.Errorf("features = %q, want %q", info.Features, tc.wantFeatures)
			}
			if info.Auth.OIDC != tc.oidc {
				t.Errorf("auth.oidc = %t, want %t", info.Auth.OIDC, tc.oidc)
			}
			if info.Auth.NativeRedirect != tc.wantNativeRedirect {
				t.Errorf("auth.nativeRedirect = %t, want %t", info.Auth.NativeRedirect, tc.wantNativeRedirect)
			}
			if !info.Auth.Invitations {
				t.Error("auth.invitations = false, want true")
			}
		})
	}
}

// TestServerInfoIsRateLimitedPerClient floods the public discovery route from
// one client address and requires a 429 with the standard error envelope,
// while a second address still succeeds.
func TestServerInfoIsRateLimitedPerClient(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(root, "server-info-rate.db"),
		DataDir: filepath.Join(root, "data"),
	})

	const flood = 100
	limited := 0
	for range flood {
		rec := doRequestRaw(t, e, http.MethodGet, serverInfoPath, "", "198.51.100.7:4000", nil)
		switch rec.Code {
		case http.StatusOK:
		case http.StatusTooManyRequests:
			limited++
			var resp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &resp)
			if resp.Error.Code != http.StatusTooManyRequests || resp.Error.Message != "too many requests" {
				t.Fatalf("429 body = %+v, want the standard too-many-requests error", resp.Error)
			}
		default:
			t.Fatalf("GET %s status = %d, want 200 or 429. body=%s", serverInfoPath, rec.Code, rec.Body.String())
		}
	}
	if limited == 0 {
		t.Fatalf("%d rapid requests from one client were never rate limited", flood)
	}

	other := doRequestRaw(t, e, http.MethodGet, serverInfoPath, "", "203.0.113.9:4000", nil)
	if other.Code != http.StatusOK {
		t.Fatalf("second client status = %d, want 200; limits must be per client. body=%s", other.Code, other.Body.String())
	}
}

func decodeServerInfoField(t *testing.T, raw json.RawMessage, target any) {
	t.Helper()
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decoding %s: %v", string(raw), err)
	}
}

func assertJSONKeys(t *testing.T, label string, object map[string]json.RawMessage, want ...string) {
	t.Helper()
	got := make([]string, 0, len(object))
	for key := range object {
		got = append(got, key)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s keys = %q, want exactly %q", label, got, want)
	}
}
