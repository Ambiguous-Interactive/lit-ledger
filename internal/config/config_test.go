package config

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

type fakeWritableProbe struct {
	name     string
	closeErr error
}

func (p *fakeWritableProbe) Name() string {
	return p.name
}

func (p *fakeWritableProbe) Close() error {
	return p.closeErr
}

func assertOwnerOnlyDirMode(t *testing.T, dir string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		return
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat(%q) returned error: %v", dir, err)
	}

	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		t.Fatalf("directory %q mode = %04o, want owner-only permissions", dir, perm)
	}
}

func assertErrorContainsFragments(t *testing.T, err error, context string, fragments ...string) {
	t.Helper()

	if err == nil {
		t.Fatalf("%s expected a non-nil error", context)
	}

	msg := err.Error()
	normalizedMsg := strings.ReplaceAll(msg, "\\", "/")
	for _, fragment := range fragments {
		normalizedFragment := strings.ReplaceAll(fragment, "\\", "/")
		if strings.Contains(msg, fragment) || strings.Contains(normalizedMsg, normalizedFragment) {
			continue
		}

		t.Fatalf(
			"%s error = %q, want fragment %q (GOOS=%s, normalized_error=%q)",
			context,
			msg,
			fragment,
			runtime.GOOS,
			normalizedMsg,
		)
	}
}

func assertErrorMentionsPathComponent(t *testing.T, err error, path string) {
	t.Helper()

	if err == nil {
		t.Fatal("assertErrorMentionsPathComponent expected a non-nil error")
	}

	component := filepath.Base(filepath.Clean(path))
	if component == "." || component == "" {
		t.Fatalf("assertErrorMentionsPathComponent received invalid path %q", path)
	}

	msg := err.Error()
	pattern := regexp.MustCompile(`(?i)(^|[/\\"])` + regexp.QuoteMeta(component) + `($|[/\\"])`)
	if pattern.MatchString(msg) {
		return
	}

	t.Fatalf(
		"error = %q, want mention of path component %q from %q (GOOS=%s, normalized_error=%q)",
		msg,
		component,
		path,
		runtime.GOOS,
		strings.ReplaceAll(msg, "\\", "/"),
	)
}

func TestLoadDefaults(t *testing.T) {
	// Use a temp dir for DATA_DIR to avoid side effects on the real filesystem.
	t.Setenv("DATA_DIR", t.TempDir())
	// Clear all config env vars to test defaults.
	t.Setenv("PORT", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("DB_READERS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.DBPath != "data/lit-ledger.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "data/lit-ledger.db")
	}
	if cfg.DBReaders != 4 {
		t.Errorf("DBReaders = %d, want 4", cfg.DBReaders)
	}
	if cfg.TrustProxyHeaders {
		t.Errorf("TrustProxyHeaders = %v, want false", cfg.TrustProxyHeaders)
	}
	if len(cfg.TrustedProxyCIDRs) != 0 {
		t.Errorf("TrustedProxyCIDRs length = %d, want 0", len(cfg.TrustedProxyCIDRs))
	}
	if cfg.UnsafeAdminEndpoints {
		t.Errorf("UnsafeAdminEndpoints = %v, want false", cfg.UnsafeAdminEndpoints)
	}
	if cfg.AdminToken != "" {
		t.Errorf("AdminToken = %q, want empty", cfg.AdminToken)
	}
}

func TestLoadCustomEnvVars(t *testing.T) {
	tests := []struct {
		name     string
		envVars  map[string]string
		wantPort int
		wantDB   string
		wantRead int
		wantData string
	}{
		{
			name: "custom PORT",
			envVars: map[string]string{
				"PORT": "3000",
			},
			wantPort: 3000,
			wantDB:   "data/lit-ledger.db",
			wantRead: 4,
		},
		{
			name: "custom DB_PATH",
			envVars: map[string]string{
				"DB_PATH": "/tmp/custom.db",
			},
			wantPort: 8080,
			wantDB:   "/tmp/custom.db",
			wantRead: 4,
		},
		{
			name: "custom DB_READERS",
			envVars: map[string]string{
				"DB_READERS": "8",
			},
			wantPort: 8080,
			wantDB:   "data/lit-ledger.db",
			wantRead: 8,
		},
		{
			name: "custom DATA_DIR",
			envVars: map[string]string{
				"DATA_DIR": "", // set dynamically in test body
			},
			wantPort: 8080,
			wantDB:   "data/lit-ledger.db",
			wantRead: 4,
		},
		{
			name: "all custom",
			envVars: map[string]string{
				"PORT":       "9090",
				"DB_PATH":    "", // set dynamically in test body
				"DB_READERS": "2",
			},
			wantPort: 9090,
			wantDB:   "",
			wantRead: 2,
		},
		{
			name: "boundary PORT 1",
			envVars: map[string]string{
				"PORT": "1",
			},
			wantPort: 1,
			wantDB:   "data/lit-ledger.db",
			wantRead: 4,
		},
		{
			name: "boundary PORT 65535",
			envVars: map[string]string{
				"PORT": "65535",
			},
			wantPort: 65535,
			wantDB:   "data/lit-ledger.db",
			wantRead: 4,
		},
		{
			name: "DB_READERS minimum 1",
			envVars: map[string]string{
				"DB_READERS": "1",
			},
			wantPort: 8080,
			wantDB:   "data/lit-ledger.db",
			wantRead: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DATA_DIR", dir)
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")

			if tt.name == "custom DATA_DIR" {
				customDir := filepath.Join(dir, "custom-data")
				t.Setenv("DATA_DIR", customDir)
				tt.wantData = customDir
			}
			if tt.name == "all custom" {
				customDBPath := filepath.Join(dir, "custom-db", "test.db")
				t.Setenv("DB_PATH", customDBPath)
				tt.wantDB = customDBPath
			}

			for k, v := range tt.envVars {
				if k == "DATA_DIR" {
					continue // already handled above
				}
				if k == "DB_PATH" && tt.name == "all custom" {
					continue // already handled above
				}
				t.Setenv(k, v)
			}

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() returned unexpected error: %v", err)
			}

			if cfg.Port != tt.wantPort {
				t.Errorf("Port = %d, want %d", cfg.Port, tt.wantPort)
			}
			if cfg.DBPath != tt.wantDB {
				t.Errorf("DBPath = %q, want %q", cfg.DBPath, tt.wantDB)
			}
			if cfg.DBReaders != tt.wantRead {
				t.Errorf("DBReaders = %d, want %d", cfg.DBReaders, tt.wantRead)
			}
			if tt.wantData != "" && cfg.DataDir != tt.wantData {
				t.Errorf("DataDir = %q, want %q", cfg.DataDir, tt.wantData)
			}
		})
	}
}

func TestLoadInvalidPort(t *testing.T) {
	tests := []struct {
		name string
		port string
	}{
		{name: "non-numeric", port: "abc"},
		{name: "float", port: "80.5"},
		{name: "empty string with space", port: " "},
		{name: "zero", port: "0"},
		{name: "negative", port: "-1"},
		{name: "too large", port: "65536"},
		{name: "way too large", port: "99999"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", tt.port)
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")

			_, err := Load()
			if err == nil {
				t.Errorf("Load() with PORT=%q should return error", tt.port)
			}
		})
	}
}

func TestLoadInvalidDBReaders(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{name: "non-numeric", value: "abc"},
		{name: "zero", value: "0"},
		{name: "negative", value: "-1"},
		{name: "float", value: "2.5"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", tt.value)

			_, err := Load()
			if err == nil {
				t.Errorf("Load() with DB_READERS=%q should return error", tt.value)
			}
		})
	}
}

func TestLoadOPDSPublicOrigin(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	for _, tc := range []struct {
		name, input, want string
		invalid           bool
	}{
		{name: "unset"},
		{name: "direct", input: "http://books.local:8080", want: "http://books.local:8080"},
		{name: "TLS proxy", input: " https://books.example.test:8443/ ", want: "https://books.example.test:8443"},
		{name: "IPv4", input: "http://127.0.0.1:8080", want: "http://127.0.0.1:8080"},
		{name: "IPv6", input: "http://[::1]:8080/", want: "http://[::1]:8080"},
		{name: "IPv4-mapped IPv6", input: "http://[::ffff:127.0.0.1]", want: "http://[::ffff:127.0.0.1]"},
		{name: "relative", input: "//books.example.test", invalid: true},
		{name: "unsupported scheme", input: "ftp://books.example.test", invalid: true},
		{name: "no hostname", input: "https://:443", invalid: true},
		{name: "empty DNS label", input: "https://books..example.test", invalid: true},
		{name: "malformed DNS label", input: "https://-books.example.test", invalid: true},
		{name: "invalid IPv4", input: "https://999.999.999.999", invalid: true},
		{name: "short IPv4", input: "http://127.1", invalid: true},
		{name: "single number IPv4", input: "http://2130706433", invalid: true},
		{name: "octal IPv4", input: "http://0177.0.0.1", invalid: true},
		{name: "hexadecimal IPv4", input: "http://0X7F000001", invalid: true},
		{name: "numeric DNS suffix", input: "https://books.09", invalid: true},
		{name: "empty port", input: "https://books.example.test:", invalid: true},
		{name: "invalid port", input: "https://books.example.test:65536", invalid: true},
		{name: "credentials", input: "https://user:password@books.example.test", invalid: true},
		{name: "path", input: "https://books.example.test/opds", invalid: true},
		{name: "encoded path", input: "https://books.example.test/%2f", invalid: true},
		{name: "query", input: "https://books.example.test?q=", invalid: true},
		{name: "empty query", input: "https://books.example.test?", invalid: true},
		{name: "fragment", input: "https://books.example.test/#", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPDS_PUBLIC_ORIGIN", tc.input)
			cfg, err := Load()
			if tc.invalid {
				assertErrorContainsFragments(t, err, "Load()", "OPDS_PUBLIC_ORIGIN")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.OPDSPublicOrigin != tc.want {
				t.Fatalf("OPDSPublicOrigin = %q, want %q", cfg.OPDSPublicOrigin, tc.want)
			}
		})
	}
}

func TestLoadTrustProxyHeadersParsing(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    bool
		wantErr bool
	}{
		{name: "true", value: "true", want: true},
		{name: "false", value: "false", want: false},
		{name: "uppercase true", value: "TRUE", want: true},
		{name: "invalid", value: "definitely-not-bool", wantErr: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")
			t.Setenv("TRUST_PROXY_HEADERS", tc.value)

			cfg, err := Load()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load() with TRUST_PROXY_HEADERS=%q expected error", tc.value)
				}
				if !strings.Contains(err.Error(), "TRUST_PROXY_HEADERS") {
					t.Fatalf("Load() error = %q, want TRUST_PROXY_HEADERS diagnostic", err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() returned unexpected error: %v", err)
			}
			if cfg.TrustProxyHeaders != tc.want {
				t.Fatalf("TrustProxyHeaders = %v, want %v", cfg.TrustProxyHeaders, tc.want)
			}
		})
	}
}

func TestLoadTrustedProxyCIDRsParsing(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    []string
		wantErr bool
	}{
		{name: "single cidr", value: "127.0.0.1/32", want: []string{"127.0.0.1/32"}},
		{name: "multiple cidrs", value: "127.0.0.1/32, ::1/128", want: []string{"127.0.0.1/32", "::1/128"}},
		{name: "normalizes host bits", value: "10.0.0.5/24", want: []string{"10.0.0.0/24"}},
		{name: "invalid cidr", value: "definitely-not-cidr", wantErr: true},
		{name: "whitespace only", value: "   ", wantErr: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")
			t.Setenv("TRUST_PROXY_HEADERS", "")
			t.Setenv("TRUSTED_PROXY_CIDRS", tc.value)

			cfg, err := Load()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load() with TRUSTED_PROXY_CIDRS=%q expected error", tc.value)
				}
				if !strings.Contains(err.Error(), "TRUSTED_PROXY_CIDRS") {
					t.Fatalf("Load() error = %q, want TRUSTED_PROXY_CIDRS diagnostic", err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() returned unexpected error: %v", err)
			}

			if len(tc.want) == 0 {
				if len(cfg.TrustedProxyCIDRs) != 0 {
					t.Fatalf("TrustedProxyCIDRs length = %d, want 0", len(cfg.TrustedProxyCIDRs))
				}
				return
			}

			if len(cfg.TrustedProxyCIDRs) != len(tc.want) {
				t.Fatalf("TrustedProxyCIDRs length = %d, want %d", len(cfg.TrustedProxyCIDRs), len(tc.want))
			}

			for i, wantCIDR := range tc.want {
				if got := cfg.TrustedProxyCIDRs[i].String(); got != wantCIDR {
					t.Fatalf("TrustedProxyCIDRs[%d] = %q, want %q", i, got, wantCIDR)
				}
			}
		})
	}
}

func TestParseCIDRList(t *testing.T) {
	t.Parallel()

	prefixes, err := parseCIDRList("127.0.0.1/32,::1/128")
	if err != nil {
		t.Fatalf("parseCIDRList returned unexpected error: %v", err)
	}
	if len(prefixes) != 2 {
		t.Fatalf("parseCIDRList length = %d, want 2", len(prefixes))
	}
	if prefixes[0] != netip.MustParsePrefix("127.0.0.1/32") {
		t.Fatalf("parseCIDRList first prefix = %q, want %q", prefixes[0], "127.0.0.1/32")
	}
	if prefixes[1] != netip.MustParsePrefix("::1/128") {
		t.Fatalf("parseCIDRList second prefix = %q, want %q", prefixes[1], "::1/128")
	}

	if _, err := parseCIDRList("not-a-cidr"); err == nil {
		t.Fatal("parseCIDRList with invalid CIDR expected error")
	}
	if _, err := parseCIDRList(" , "); err == nil {
		t.Fatal("parseCIDRList with empty values expected error")
	}
}

func TestLoadUnsafeAdminEndpointParsing(t *testing.T) {
	tests := []struct {
		name              string
		envValue          string
		token             string
		recoveryToken     string
		wantFlag          bool
		wantToken         string
		wantRecoveryToken string
		wantErr           bool
	}{
		{name: "defaults", envValue: "", token: "", wantFlag: false, wantToken: ""},
		{name: "enabled", envValue: "true", token: "secret-token", wantFlag: true, wantToken: "secret-token"},
		{name: "disabled", envValue: "false", token: "", wantFlag: false, wantToken: ""},
		{name: "trim token", envValue: "true", token: "  spaced-token  ", wantFlag: true, wantToken: "spaced-token"},
		{name: "whitespace-only token treated as empty", envValue: "true", token: "   ", wantFlag: true, wantToken: ""},
		{name: "trim recovery token", recoveryToken: "  recovery-token  ", wantRecoveryToken: "recovery-token"},
		{name: "whitespace-only recovery token treated as empty", recoveryToken: "   ", wantRecoveryToken: ""},
		{name: "invalid", envValue: "not-bool", wantErr: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")
			t.Setenv("TRUST_PROXY_HEADERS", "")

			t.Setenv("ENABLE_UNSAFE_ADMIN_ENDPOINTS", tc.envValue)
			t.Setenv("ADMIN_TOKEN", tc.token)
			t.Setenv("RECOVERY_TOKEN", tc.recoveryToken)

			cfg, err := Load()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load() with ENABLE_UNSAFE_ADMIN_ENDPOINTS=%q expected error", tc.envValue)
				}
				if !strings.Contains(err.Error(), "ENABLE_UNSAFE_ADMIN_ENDPOINTS") {
					t.Fatalf("Load() error = %q, want ENABLE_UNSAFE_ADMIN_ENDPOINTS diagnostic", err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("Load() returned unexpected error: %v", err)
			}
			if cfg.UnsafeAdminEndpoints != tc.wantFlag {
				t.Fatalf("UnsafeAdminEndpoints = %v, want %v", cfg.UnsafeAdminEndpoints, tc.wantFlag)
			}
			if cfg.AdminToken != tc.wantToken {
				t.Fatalf("AdminToken = %q, want %q", cfg.AdminToken, tc.wantToken)
			}
			if cfg.RecoveryToken != tc.wantRecoveryToken {
				t.Fatalf("RecoveryToken = %q, want %q", cfg.RecoveryToken, tc.wantRecoveryToken)
			}
		})
	}
}

func TestLoadOIDCConfig(t *testing.T) {
	t.Run("configured", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("OIDC_ISSUER_URL", " https://issuer.example.test ")
		t.Setenv("OIDC_CLIENT_ID", " lit-ledger ")
		t.Setenv("OIDC_CLIENT_SECRET", " secret ")
		t.Setenv("OIDC_REDIRECT_URL", " https://app.example.test/auth/callback ")
		t.Setenv("OIDC_NATIVE_REDIRECT_URLS", " litledger:///auth/callback, https://mobile.example.test/auth/callback litledger:///auth/callback ")
		t.Setenv("OIDC_SCOPES", "openid,profile email")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}
		if cfg.OIDCIssuerURL != "https://issuer.example.test" {
			t.Fatalf("OIDCIssuerURL = %q", cfg.OIDCIssuerURL)
		}
		if cfg.OIDCClientID != "lit-ledger" || cfg.OIDCClientSecret != "secret" {
			t.Fatalf("OIDC client fields = id %q secret %q", cfg.OIDCClientID, cfg.OIDCClientSecret)
		}
		if cfg.OIDCRedirectURL != "https://app.example.test/auth/callback" {
			t.Fatalf("OIDCRedirectURL = %q", cfg.OIDCRedirectURL)
		}
		if got := strings.Join(cfg.OIDCNativeRedirectURLs, ","); got != "litledger:///auth/callback,https://mobile.example.test/auth/callback" {
			t.Fatalf("OIDCNativeRedirectURLs = %q", got)
		}
		if got := strings.Join(cfg.OIDCScopes, ","); got != "openid,profile,email" {
			t.Fatalf("OIDCScopes = %q, want openid,profile,email", got)
		}
	})

	t.Run("loopback http allowed for local dev", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("OIDC_ISSUER_URL", "http://127.0.0.1:5556")
		t.Setenv("OIDC_CLIENT_ID", "lit-ledger")
		t.Setenv("OIDC_REDIRECT_URL", "http://localhost:8080/auth/callback")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}
		if cfg.OIDCIssuerURL != "http://127.0.0.1:5556" {
			t.Fatalf("OIDCIssuerURL = %q, want loopback issuer", cfg.OIDCIssuerURL)
		}
	})

	t.Run("native redirects default to the official app when unset", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.test")
		t.Setenv("OIDC_CLIENT_ID", "lit-ledger")
		t.Setenv("OIDC_CLIENT_SECRET", "secret")
		t.Setenv("OIDC_REDIRECT_URL", "https://app.example.test/auth/callback")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}
		if len(cfg.OIDCNativeRedirectURLs) != 1 || cfg.OIDCNativeRedirectURLs[0] != DefaultOIDCNativeRedirectURL {
			t.Fatalf("OIDCNativeRedirectURLs = %q, want [%q]", cfg.OIDCNativeRedirectURLs, DefaultOIDCNativeRedirectURL)
		}
	})

	t.Run("native redirect default does not enable OIDC by itself", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}
		if cfg.OIDCIssuerURL != "" || cfg.OIDCClientID != "" || cfg.OIDCRedirectURL != "" {
			t.Fatalf("OIDC fields = issuer %q client %q redirect %q, want empty", cfg.OIDCIssuerURL, cfg.OIDCClientID, cfg.OIDCRedirectURL)
		}
		if len(cfg.OIDCNativeRedirectURLs) != 1 || cfg.OIDCNativeRedirectURLs[0] != DefaultOIDCNativeRedirectURL {
			t.Fatalf("OIDCNativeRedirectURLs = %q, want the dormant default [%q]", cfg.OIDCNativeRedirectURLs, DefaultOIDCNativeRedirectURL)
		}
	})

	t.Run("explicit empty native redirects opt out", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.test")
		t.Setenv("OIDC_CLIENT_ID", "lit-ledger")
		t.Setenv("OIDC_REDIRECT_URL", "https://app.example.test/auth/callback")
		t.Setenv("OIDC_NATIVE_REDIRECT_URLS", "")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}
		if len(cfg.OIDCNativeRedirectURLs) != 0 {
			t.Fatalf("OIDCNativeRedirectURLs = %q, want empty", cfg.OIDCNativeRedirectURLs)
		}
	})

	t.Run("native redirect default satisfies the validator", func(t *testing.T) {
		if err := validateOIDCNativeRedirectURL(DefaultOIDCNativeRedirectURL); err != nil {
			t.Fatalf("validateOIDCNativeRedirectURL(%q) = %v, want nil", DefaultOIDCNativeRedirectURL, err)
		}
	})

	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "missing issuer",
			env: map[string]string{
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback",
			},
			want: "OIDC_ISSUER_URL",
		},
		{
			name: "invalid redirect",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "https://issuer.example.test",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "://bad",
			},
			want: "OIDC_REDIRECT_URL",
		},
		{
			name: "http issuer must be loopback",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "http://issuer.example.test",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback",
			},
			want: "OIDC_ISSUER_URL must use https unless host is loopback",
		},
		{
			name: "issuer rejects query",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "https://issuer.example.test?tenant=a",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback",
			},
			want: "OIDC_ISSUER_URL must not include a query string",
		},
		{
			name: "redirect rejects fragment",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "https://issuer.example.test",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback#token",
			},
			want: "OIDC_REDIRECT_URL must not include a fragment",
		},
		{
			name: "native redirect rejects unallowlisted http",
			env: map[string]string{
				"OIDC_ISSUER_URL":           "https://issuer.example.test",
				"OIDC_CLIENT_ID":            "client",
				"OIDC_REDIRECT_URL":         "https://app.example.test/auth/callback",
				"OIDC_NATIVE_REDIRECT_URLS": "http://127.0.0.1:8081/auth/callback",
			},
			want: "OIDC_NATIVE_REDIRECT_URLS entries must use https or a private-use app scheme",
		},
		{
			name: "native redirect rejects query",
			env: map[string]string{
				"OIDC_ISSUER_URL":           "https://issuer.example.test",
				"OIDC_CLIENT_ID":            "client",
				"OIDC_REDIRECT_URL":         "https://app.example.test/auth/callback",
				"OIDC_NATIVE_REDIRECT_URLS": "litledger:///auth/callback?next=/",
			},
			want: "OIDC_NATIVE_REDIRECT_URLS entries must not include a query string",
		},
		{
			name: "native redirect rejects blocked scheme",
			env: map[string]string{
				"OIDC_ISSUER_URL":           "https://issuer.example.test",
				"OIDC_CLIENT_ID":            "client",
				"OIDC_REDIRECT_URL":         "https://app.example.test/auth/callback",
				"OIDC_NATIVE_REDIRECT_URLS": "javascript:alert(1)",
			},
			want: "OIDC_NATIVE_REDIRECT_URLS entries must use https or a private-use app scheme",
		},
		{
			name: "issuer rejects userinfo",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "https://user:pass@issuer.example.test",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback",
			},
			want: "OIDC_ISSUER_URL must not include userinfo",
		},
		{
			name: "missing openid scope",
			env: map[string]string{
				"OIDC_ISSUER_URL":   "https://issuer.example.test",
				"OIDC_CLIENT_ID":    "client",
				"OIDC_REDIRECT_URL": "https://app.example.test/auth/callback",
				"OIDC_SCOPES":       "profile email",
			},
			want: "OIDC_SCOPES",
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load() error = %v, want diagnostic containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadDataDirCreation(t *testing.T) {
	base := t.TempDir()
	nested := filepath.Join(base, "a", "b", "c")

	t.Setenv("DATA_DIR", nested)
	t.Setenv("PORT", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("DB_READERS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.DataDir != nested {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, nested)
	}

	info, err := os.Stat(nested)
	if err != nil {
		t.Fatalf("Stat(%q) returned error: %v", nested, err)
	}
	if !info.IsDir() {
		t.Errorf("%q is not a directory", nested)
	}
	assertOwnerOnlyDirMode(t, nested)
}

func TestLoadInvalidOllamaURL(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{name: "missing scheme", value: "localhost:11434"},
		{name: "unsupported scheme", value: "ftp://localhost:11434"},
		{name: "invalid URL", value: "://bad"},
		{name: "missing host", value: "http://"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("DATA_DIR", filepath.Join(base, "data"))
			t.Setenv("DB_PATH", filepath.Join(base, "db", "lit-ledger.db"))
			t.Setenv("OLLAMA_URL", tt.value)

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() with OLLAMA_URL=%q expected error", tt.value)
			}
			if !strings.Contains(err.Error(), "OLLAMA_URL") {
				t.Fatalf("Load() error = %q, want OLLAMA_URL diagnostic", err.Error())
			}
		})
	}
}

func TestLoadSNSEnabledRequiresRegion(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DATA_DIR", filepath.Join(base, "data"))
	t.Setenv("DB_PATH", filepath.Join(base, "db", "lit-ledger.db"))
	t.Setenv("SNS_ENABLED", "true")
	t.Setenv("SNS_REGION", "")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() with SNS_ENABLED=true and empty SNS_REGION expected error")
	}
	if !strings.Contains(err.Error(), "SNS_REGION") {
		t.Fatalf("Load() error = %q, want SNS_REGION diagnostic", err.Error())
	}
}

func TestLoadSNSDisabledDoesNotRequireRegion(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DATA_DIR", filepath.Join(base, "data"))
	t.Setenv("DB_PATH", filepath.Join(base, "db", "lit-ledger.db"))
	t.Setenv("SNS_ENABLED", "false")
	t.Setenv("SNS_REGION", "")

	if _, err := Load(); err != nil {
		t.Fatalf("Load() returned unexpected error when SNS is disabled: %v", err)
	}
}

func TestLoadCreatesDBPathParentDirectoryWhenDivergedFromDataDir(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, "runtime-data")
	dbPath := filepath.Join(base, "external", "db", "lit-ledger.db")

	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("DB_PATH", dbPath)
	t.Setenv("PORT", "")
	t.Setenv("DB_READERS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.DataDir != dataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, dataDir)
	}
	if cfg.DBPath != dbPath {
		t.Fatalf("DBPath = %q, want %q", cfg.DBPath, dbPath)
	}

	if _, err := os.Stat(dataDir); err != nil {
		t.Fatalf("expected DATA_DIR to exist, got error: %v", err)
	}
	assertOwnerOnlyDirMode(t, dataDir)

	dbDir := filepath.Dir(dbPath)
	info, err := os.Stat(dbDir)
	if err != nil {
		t.Fatalf("expected DB_PATH parent directory %q to exist: %v", dbDir, err)
	}
	if !info.IsDir() {
		t.Fatalf("DB_PATH parent %q is not a directory", dbDir)
	}
	assertOwnerOnlyDirMode(t, dbDir)
}

func TestLoadReturnsDirectoryDiagnosticErrorsForInvalidConfiguredPaths(t *testing.T) {
	tests := []struct {
		name          string
		setup         func(t *testing.T, base string) (dataDir string, dbPath string)
		wantFragments []string
	}{
		{
			name: "db path parent cannot be created",
			setup: func(t *testing.T, base string) (string, string) {
				t.Helper()

				blocker := filepath.Join(base, "blocker")
				if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
					t.Fatalf("creating blocker file: %v", err)
				}

				return filepath.Join(base, "data"), filepath.Join(blocker, "nested", "lit-ledger.db")
			},
			wantFragments: []string{"DB_PATH", "must reference a writable directory"},
		},
		{
			name: "data dir points to a file",
			setup: func(t *testing.T, base string) (string, string) {
				t.Helper()

				dataFile := filepath.Join(base, "data-file")
				if err := os.WriteFile(dataFile, []byte("not a directory"), 0o644); err != nil {
					t.Fatalf("WriteFile(%q) returned error: %v", dataFile, err)
				}

				return dataFile, filepath.Join(base, "db", "lit-ledger.db")
			},
			wantFragments: []string{"DATA_DIR", "must reference a writable directory"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			dataDir, dbPath := tc.setup(t, base)

			t.Setenv("DATA_DIR", dataDir)
			t.Setenv("DB_PATH", dbPath)
			t.Setenv("PORT", "")
			t.Setenv("DB_READERS", "")

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() expected error for case %q", tc.name)
			}

			assertErrorContainsFragments(t, err, "Load()", tc.wantFragments...)
		})
	}
}

func TestEnsureDirectorySettingPathRejectsNonDirectoryAncestor(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("creating blocker file: %v", err)
	}

	checkedPath := filepath.Join(blocker, "nested")
	err := ensureDirectorySettingPath(checkedPath, "DB_PATH", filepath.Join(checkedPath, "lit-ledger.db"))
	if err == nil {
		t.Fatal("ensureDirectorySettingPath() expected non-directory ancestor error")
	}

	assertErrorContainsFragments(
		t,
		err,
		"ensureDirectorySettingPath()",
		"DB_PATH",
		"must reference a writable directory",
	)
	assertErrorMentionsPathComponent(t, err, blocker)
}

func TestLoadReturnsDiagnosticErrorWhenDirectoryIsNotWritable(t *testing.T) {
	tests := []struct {
		name          string
		setupPaths    func(t *testing.T, base string) (dataDir string, dbPath string)
		wantFragments []string
	}{
		{
			name: "data dir is not writable",
			setupPaths: func(t *testing.T, base string) (string, string) {
				t.Helper()

				readonlyDir := filepath.Join(base, "readonly-data")
				if err := os.Mkdir(readonlyDir, 0o755); err != nil {
					t.Fatalf("Mkdir(%q): %v", readonlyDir, err)
				}
				requireReadonlyDirSemantics(t, readonlyDir)

				return readonlyDir, filepath.Join(base, "db", "lit-ledger.db")
			},
			wantFragments: []string{"DATA_DIR", "not writable"},
		},
		{
			name: "db path parent is not writable",
			setupPaths: func(t *testing.T, base string) (string, string) {
				t.Helper()

				readonlyDBDir := filepath.Join(base, "readonly-db")
				if err := os.Mkdir(readonlyDBDir, 0o755); err != nil {
					t.Fatalf("Mkdir(%q): %v", readonlyDBDir, err)
				}
				requireReadonlyDirSemantics(t, readonlyDBDir)

				return filepath.Join(base, "data"), filepath.Join(readonlyDBDir, "lit-ledger.db")
			},
			wantFragments: []string{"DB_PATH", "not writable"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()

			dataDir, dbPath := tc.setupPaths(t, base)
			t.Setenv("DATA_DIR", dataDir)
			t.Setenv("DB_PATH", dbPath)
			t.Setenv("PORT", "")
			t.Setenv("DB_READERS", "")

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() expected error for case %q", tc.name)
			}

			assertErrorContainsFragments(t, err, "Load()", tc.wantFragments...)
		})
	}
}

func requireReadonlyDirSemantics(t *testing.T, dir string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("chmod-based writability checks are not reliable on Windows; skipping permission-specific test")
	}
	if os.Geteuid() == 0 {
		t.Skip("permission-based writability checks are unreliable as root")
	}

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("Chmod(%q): %v", dir, err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
	})

	probePath := filepath.Join(dir, ".lit-ledger-readonly-probe")
	probe, err := os.OpenFile(probePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		t.Skipf("filesystem allows writes after chmod 0555 for %q; skipping permission-specific test", dir)
	}
	t.Logf("readonly probe for %q failed as expected: %v", dir, err)
}

func TestEnsureWritableDirStillRemovesProbeWhenCloseFails(t *testing.T) {
	originalCreateTemp := createTempWritableProbe
	originalRemove := removeWritableProbeFile
	t.Cleanup(func() {
		createTempWritableProbe = originalCreateTemp
		removeWritableProbeFile = originalRemove
	})

	closeErr := errors.New("close failed")
	probe := &fakeWritableProbe{name: "/tmp/write-probe", closeErr: closeErr}

	createTempWritableProbe = func(string, string) (writableProbe, error) {
		return probe, nil
	}

	removed := false
	removeWritableProbeFile = func(path string) error {
		if path != probe.name {
			t.Fatalf("remove called with path %q, want %q", path, probe.name)
		}
		removed = true
		return nil
	}

	err := ensureWritableDir("unused", "DATA_DIR", "/tmp/data")
	if err == nil {
		t.Fatal("ensureWritableDir() expected error when close fails")
	}
	if !removed {
		t.Fatal("ensureWritableDir() did not attempt to remove probe when close failed")
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("ensureWritableDir() error = %v, want wrapped close error %v", err, closeErr)
	}
	if !strings.Contains(err.Error(), "closing write probe") {
		t.Fatalf("ensureWritableDir() error = %q, want closing write probe diagnostic", err.Error())
	}
}

func TestEnsureWritableDirReturnsDirectoryDiagnosticWhenPathIsNotDirectory(t *testing.T) {
	originalCreateTemp := createTempWritableProbe
	originalRemove := removeWritableProbeFile
	t.Cleanup(func() {
		createTempWritableProbe = originalCreateTemp
		removeWritableProbeFile = originalRemove
	})

	createTempWritableProbe = func(string, string) (writableProbe, error) {
		return nil, errors.New("not a directory")
	}

	err := ensureWritableDir("unused", "DATA_DIR", "/tmp/data-file")
	if err == nil {
		t.Fatal("ensureWritableDir() expected error when path is not a directory")
	}
	if !strings.Contains(err.Error(), "must reference a writable directory") {
		t.Fatalf("ensureWritableDir() error = %q, want directory-specific diagnostic", err.Error())
	}
}

func TestApplyDataDirOverrideValidOverrideUpdatesDataDirAndRelativeDBPath(t *testing.T) {
	t.Parallel()

	previousDataDir := t.TempDir()
	override := t.TempDir()

	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  "lit-ledger.db", // relative, should follow the override
	}

	if err := ApplyDataDirOverride(cfg, override); err != nil {
		t.Fatalf("ApplyDataDirOverride returned unexpected error: %v", err)
	}

	if cfg.DataDir != override {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, override)
	}
	wantDB := filepath.Join(override, "lit-ledger.db")
	if cfg.DBPath != wantDB {
		t.Fatalf("DBPath = %q, want %q", cfg.DBPath, wantDB)
	}
}

func TestApplyDataDirOverrideRewritesAbsoluteDBPathUnderPreviousDataDir(t *testing.T) {
	t.Parallel()

	previousDataDir := t.TempDir()
	override := t.TempDir()

	previousDB := filepath.Join(previousDataDir, "lit-ledger.db")
	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  previousDB,
	}

	if err := ApplyDataDirOverride(cfg, override); err != nil {
		t.Fatalf("ApplyDataDirOverride returned unexpected error: %v", err)
	}

	wantDB := filepath.Join(override, "lit-ledger.db")
	if cfg.DBPath != wantDB {
		t.Fatalf("DBPath = %q, want %q (absolute DB under previous DataDir should follow override)", cfg.DBPath, wantDB)
	}
	if cfg.DataDir != override {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, override)
	}
}

func TestApplyDataDirOverridePreservesAbsoluteDBPathOutsidePreviousDataDir(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	previousDataDir := filepath.Join(base, "prev-data")
	override := filepath.Join(base, "override-data")
	externalDBDir := filepath.Join(base, "external-db")

	for _, dir := range []string{previousDataDir, override, externalDBDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q): %v", dir, err)
		}
	}

	externalDB := filepath.Join(externalDBDir, "lit-ledger.db")
	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  externalDB,
	}

	if err := ApplyDataDirOverride(cfg, override); err != nil {
		t.Fatalf("ApplyDataDirOverride returned unexpected error: %v", err)
	}

	if cfg.DBPath != externalDB {
		t.Fatalf("DBPath = %q, want preserved %q", cfg.DBPath, externalDB)
	}
	if cfg.DataDir != override {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, override)
	}
}

func TestApplyDataDirOverrideRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	validDir := t.TempDir()
	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	tests := []struct {
		name     string
		override string
	}{
		{name: "empty", override: ""},
		{name: "relative", override: "relative/path"},
		{name: "non-existent", override: filepath.Join(validDir, "does-not-exist", "nested")},
		{name: "not a directory", override: filePath},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			originalDB := filepath.Join(validDir, "lit-ledger.db")
			cfg := &Config{
				DataDir: validDir,
				DBPath:  originalDB,
			}

			err := ApplyDataDirOverride(cfg, tc.override)
			if err == nil {
				t.Fatalf("ApplyDataDirOverride(%q) expected error", tc.override)
			}

			if cfg.DataDir != validDir {
				t.Fatalf("DataDir mutated on error: got %q, want %q", cfg.DataDir, validDir)
			}
			if cfg.DBPath != originalDB {
				t.Fatalf("DBPath mutated on error: got %q, want %q", cfg.DBPath, originalDB)
			}
		})
	}
}

func TestApplyDataDirOverrideRejectsNonWritableDirectory(t *testing.T) {
	t.Parallel()

	readonly := filepath.Join(t.TempDir(), "readonly")
	if err := os.Mkdir(readonly, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	requireReadonlyDirSemantics(t, readonly)

	previousDataDir := t.TempDir()
	originalDB := filepath.Join(previousDataDir, "lit-ledger.db")
	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  originalDB,
	}

	err := ApplyDataDirOverride(cfg, readonly)
	if err == nil {
		t.Fatalf("ApplyDataDirOverride expected error for non-writable directory")
	}
	if cfg.DataDir != previousDataDir {
		t.Fatalf("DataDir mutated on error: got %q, want %q", cfg.DataDir, previousDataDir)
	}
	if cfg.DBPath != originalDB {
		t.Fatalf("DBPath mutated on error: got %q, want %q", cfg.DBPath, originalDB)
	}
}

func TestApplyDataDirOverrideNilConfigReturnsError(t *testing.T) {
	t.Parallel()

	if err := ApplyDataDirOverride(nil, "/tmp"); err == nil {
		t.Fatal("ApplyDataDirOverride(nil, ...) expected error")
	}
}

func TestEnsureWritableDirReturnsJoinedCleanupDiagnostics(t *testing.T) {
	originalCreateTemp := createTempWritableProbe
	originalRemove := removeWritableProbeFile
	t.Cleanup(func() {
		createTempWritableProbe = originalCreateTemp
		removeWritableProbeFile = originalRemove
	})

	closeErr := errors.New("close failed")
	removeErr := errors.New("remove failed")
	probe := &fakeWritableProbe{name: "/tmp/write-probe", closeErr: closeErr}

	createTempWritableProbe = func(string, string) (writableProbe, error) {
		return probe, nil
	}
	removeWritableProbeFile = func(string) error {
		return removeErr
	}

	err := ensureWritableDir("unused", "DB_PATH", "/tmp/db/lit-ledger.db")
	if err == nil {
		t.Fatal("ensureWritableDir() expected error when close/remove cleanup fails")
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("ensureWritableDir() error = %v, want wrapped close error %v", err, closeErr)
	}
	if !errors.Is(err, removeErr) {
		t.Fatalf("ensureWritableDir() error = %v, want wrapped remove error %v", err, removeErr)
	}
	if !strings.Contains(err.Error(), "closing write probe") {
		t.Fatalf("ensureWritableDir() error = %q, want closing diagnostic", err.Error())
	}
	if !strings.Contains(err.Error(), "removing write probe") {
		t.Fatalf("ensureWritableDir() error = %q, want removing diagnostic", err.Error())
	}
	if !strings.Contains(err.Error(), probe.name) {
		t.Fatalf("ensureWritableDir() error = %q, want probe path diagnostic", err.Error())
	}
}

func TestLoadFSBrowseRootsParsing(t *testing.T) {
	sep := string(filepath.ListSeparator)

	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{
			name:  "single root",
			value: "/mnt/books",
			want:  []string{"/mnt/books"},
		},
		{
			name:  "multiple roots separated by list separator",
			value: "/mnt/books" + sep + "/srv/library" + sep + "/opt/archive",
			want:  []string{"/mnt/books", "/srv/library", "/opt/archive"},
		},
		{
			name:  "empty fragments are dropped",
			value: sep + "/mnt/books" + sep + sep + "/srv/library" + sep,
			want:  []string{"/mnt/books", "/srv/library"},
		},
		{
			name:  "whitespace is trimmed",
			value: "  /mnt/books  " + sep + "\t/srv/library\n",
			want:  []string{"/mnt/books", "/srv/library"},
		},
		{
			name:  "only whitespace yields nil",
			value: "   " + sep + "\t",
			want:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("PORT", "")
			t.Setenv("DB_PATH", "")
			t.Setenv("DB_READERS", "")
			t.Setenv("FS_BROWSE_ROOTS", tc.value)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() returned unexpected error: %v", err)
			}

			if len(cfg.FSBrowseRoots) != len(tc.want) {
				t.Fatalf("FSBrowseRoots = %v, want %v", cfg.FSBrowseRoots, tc.want)
			}
			for i, got := range cfg.FSBrowseRoots {
				if got != tc.want[i] {
					t.Fatalf("FSBrowseRoots[%d] = %q, want %q", i, got, tc.want[i])
				}
			}
		})
	}
}

func TestLoadFSBrowseRootsDefaultEmpty(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("PORT", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("DB_READERS", "")
	t.Setenv("FS_BROWSE_ROOTS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}
	if cfg.FSBrowseRoots != nil {
		t.Fatalf("FSBrowseRoots = %v, want nil when env unset", cfg.FSBrowseRoots)
	}
}

func TestValidateWritableDirectorySymlinkToValidDir(t *testing.T) {
	t.Parallel()

	targetDir := t.TempDir()
	linkPath := filepath.Join(t.TempDir(), "link-to-dir")
	testutil.RequireSymlink(t, targetDir, linkPath)

	if err := ValidateWritableDirectory(linkPath, "data_directory_override"); err != nil {
		t.Fatalf("ValidateWritableDirectory(symlink -> valid dir) returned unexpected error: %v", err)
	}
}

func TestValidateWritableDirectorySymlinkToFile(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", target, err)
	}
	linkPath := filepath.Join(t.TempDir(), "link-to-file")
	testutil.RequireSymlink(t, target, linkPath)

	err := ValidateWritableDirectory(linkPath, "data_directory_override")
	if err == nil {
		t.Fatal("ValidateWritableDirectory(symlink -> file) expected error")
	}
	if !strings.Contains(err.Error(), "must reference a writable directory") {
		t.Fatalf("error = %q, want directory-specific diagnostic", err.Error())
	}
}

func TestApplyDataDirOverrideAcceptsSymlinkToValidDir(t *testing.T) {
	t.Parallel()

	targetDir := t.TempDir()
	linkPath := filepath.Join(t.TempDir(), "link-to-valid-dir")
	testutil.RequireSymlink(t, targetDir, linkPath)

	previousDataDir := t.TempDir()
	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  filepath.Join(previousDataDir, "lit-ledger.db"),
	}

	if err := ApplyDataDirOverride(cfg, linkPath); err != nil {
		t.Fatalf("ApplyDataDirOverride(symlink -> valid dir): %v", err)
	}
	// The symlink path is preserved as-is (via filepath.Clean), NOT resolved
	// to the target. This matches operator intent: they may deliberately use
	// a symlink to control where data lands.
	if cfg.DataDir != filepath.Clean(linkPath) {
		t.Fatalf("DataDir = %q, want %q (symlink path, uncleaned of link)", cfg.DataDir, filepath.Clean(linkPath))
	}
}

func TestApplyDataDirOverrideCleansTrailingSeparator(t *testing.T) {
	t.Parallel()

	override := t.TempDir()
	// Deliberately append a trailing separator; Clean should strip it.
	overrideWithSep := override + string(filepath.Separator)
	previousDataDir := t.TempDir()
	cfg := &Config{
		DataDir: previousDataDir,
		DBPath:  "lit-ledger.db",
	}

	if err := ApplyDataDirOverride(cfg, overrideWithSep); err != nil {
		t.Fatalf("ApplyDataDirOverride(%q): %v", overrideWithSep, err)
	}
	if cfg.DataDir != override {
		t.Fatalf("DataDir = %q, want canonicalised %q", cfg.DataDir, override)
	}
}

// TestApplyDataDirOverrideFollowsAbsoluteDBWhenPreviousDataDirRelative
// covers the mixed absolute/relative matrix for DBPath/DataDir. The
// previous filepath.Rel-based implementation returned an error (and
// thus silently "not under") when one input was absolute and the other
// relative, which skipped the rewrite even when the absolute DB
// genuinely lived under the relative DataDir resolved against CWD.
func TestApplyDataDirOverrideFollowsAbsoluteDBWhenPreviousDataDirRelative(t *testing.T) {
	// Subtests below use t.Chdir, so this outer test must not run in
	// parallel with other CWD-sensitive tests. Individual subtests also
	// do not call t.Parallel.

	type want int
	const (
		wantRewrite want = iota
		wantPreserve
	)

	tests := []struct {
		name string
		// setup returns (previousDataDir, dbPath, override, expectedDBPath).
		setup func(t *testing.T) (prev, db, override, expectedDB string)
		want  want
	}{
		{
			name: "both absolute, DB under dir",
			setup: func(t *testing.T) (string, string, string, string) {
				prev := t.TempDir()
				override := t.TempDir()
				db := filepath.Join(prev, "lit-ledger.db")
				expected := filepath.Join(override, "lit-ledger.db")
				return prev, db, override, expected
			},
			want: wantRewrite,
		},
		{
			name: "both absolute, DB outside dir",
			setup: func(t *testing.T) (string, string, string, string) {
				base := t.TempDir()
				prev := filepath.Join(base, "prev")
				externalDir := filepath.Join(base, "external")
				for _, d := range []string{prev, externalDir} {
					if err := os.MkdirAll(d, 0o755); err != nil {
						t.Fatalf("MkdirAll(%q): %v", d, err)
					}
				}
				override := t.TempDir()
				db := filepath.Join(externalDir, "lit-ledger.db")
				return prev, db, override, db
			},
			want: wantPreserve,
		},
		{
			name: "previousDataDir relative, DBPath absolute under CWD/data (bug fix)",
			setup: func(t *testing.T) (string, string, string, string) {
				cwd := t.TempDir()
				t.Chdir(cwd)
				canonCwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if err := os.Mkdir(filepath.Join(canonCwd, "data"), 0o755); err != nil {
					t.Fatalf("Mkdir(data): %v", err)
				}
				db := filepath.Join(canonCwd, "data", "lit-ledger.db")
				override := t.TempDir()
				expected := filepath.Join(override, "lit-ledger.db")
				return "data", db, override, expected
			},
			want: wantRewrite,
		},
		{
			name: "previousDataDir relative, DBPath absolute OUTSIDE CWD/data",
			setup: func(t *testing.T) (string, string, string, string) {
				cwd := t.TempDir()
				t.Chdir(cwd)
				canonCwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if err := os.Mkdir(filepath.Join(canonCwd, "data"), 0o755); err != nil {
					t.Fatalf("Mkdir(data): %v", err)
				}
				externalDir := t.TempDir()
				db := filepath.Join(externalDir, "lit-ledger.db")
				override := t.TempDir()
				return "data", db, override, db
			},
			want: wantPreserve,
		},
		{
			name: "equal paths (DBPath == DataDir) preserved (not under)",
			setup: func(t *testing.T) (string, string, string, string) {
				prev := t.TempDir()
				override := t.TempDir()
				return prev, prev, override, prev
			},
			want: wantPreserve,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			prev, db, override, expected := tc.setup(t)

			cfg := &Config{
				DataDir: prev,
				DBPath:  db,
			}

			if err := ApplyDataDirOverride(cfg, override); err != nil {
				t.Fatalf("ApplyDataDirOverride returned unexpected error: %v", err)
			}

			if cfg.DataDir != override {
				t.Fatalf("DataDir = %q, want %q", cfg.DataDir, override)
			}
			if cfg.DBPath != expected {
				t.Fatalf("DBPath = %q, want %q (case: %s)", cfg.DBPath, expected, tc.name)
			}
		})
	}
}

// TestDBPathIsUnderDir exercises the helper directly across the mixed
// absolute/relative matrix so a regression of the helper's containment
// logic is detectable without routing through ApplyDataDirOverride.
func TestDBPathIsUnderDir(t *testing.T) {
	// Subtests call t.Chdir, so the outer test is serial.

	tests := []struct {
		name  string
		setup func(t *testing.T) (dbPath, dir string)
		want  bool
	}{
		{
			name: "both absolute, under",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				return filepath.Join(dir, "lit-ledger.db"), dir
			},
			want: true,
		},
		{
			name: "both absolute, outside",
			setup: func(t *testing.T) (string, string) {
				base := t.TempDir()
				dir := filepath.Join(base, "dir")
				other := filepath.Join(base, "other")
				for _, d := range []string{dir, other} {
					if err := os.MkdirAll(d, 0o755); err != nil {
						t.Fatalf("MkdirAll(%q): %v", d, err)
					}
				}
				return filepath.Join(other, "lit-ledger.db"), dir
			},
			want: false,
		},
		{
			name: "equal paths (not under)",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				return dir, dir
			},
			want: false,
		},
		{
			name: "absolute db under relative dir resolved against CWD",
			setup: func(t *testing.T) (string, string) {
				cwd := t.TempDir()
				t.Chdir(cwd)
				canonCwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if err := os.Mkdir(filepath.Join(canonCwd, "data"), 0o755); err != nil {
					t.Fatalf("Mkdir(data): %v", err)
				}
				return filepath.Join(canonCwd, "data", "lit-ledger.db"), "data"
			},
			want: true,
		},
		{
			name: "absolute db outside relative dir resolved against CWD",
			setup: func(t *testing.T) (string, string) {
				cwd := t.TempDir()
				t.Chdir(cwd)
				canonCwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if err := os.Mkdir(filepath.Join(canonCwd, "data"), 0o755); err != nil {
					t.Fatalf("Mkdir(data): %v", err)
				}
				other := t.TempDir()
				return filepath.Join(other, "lit-ledger.db"), "data"
			},
			want: false,
		},
		{
			name: "relative db under absolute dir resolved against CWD",
			setup: func(t *testing.T) (string, string) {
				cwd := t.TempDir()
				t.Chdir(cwd)
				canonCwd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if err := os.Mkdir(filepath.Join(canonCwd, "data"), 0o755); err != nil {
					t.Fatalf("Mkdir(data): %v", err)
				}
				return filepath.Join("data", "lit-ledger.db"), canonCwd
			},
			want: true,
		},
		{
			name: "root dir contains nested db",
			setup: func(t *testing.T) (string, string) {
				return "/foo/db.db", "/"
			},
			want: true,
		},
		{
			name: "root dir equals db (equal paths rule)",
			setup: func(t *testing.T) (string, string) {
				return "/", "/"
			},
			want: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			dbPath, dir := tc.setup(t)
			got, err := dbPathIsUnderDir(dbPath, dir)
			if err != nil {
				t.Fatalf("dbPathIsUnderDir(%q, %q): unexpected error: %v", dbPath, dir, err)
			}
			if got != tc.want {
				t.Fatalf("dbPathIsUnderDir(%q, %q) = %v, want %v", dbPath, dir, got, tc.want)
			}
		})
	}

	t.Run("case-insensitive filesystem key folding", func(t *testing.T) {
		if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
			t.Skipf("case-folding only applies on windows/darwin; GOOS=%s", runtime.GOOS)
		}
		// Exercise NormalizeKey directly rather than relying on the
		// on-disk filesystem honouring case-insensitivity, which is not
		// guaranteed in containerised CI environments.
		upper := pathutil.NormalizeKey(filepath.Join(string(filepath.Separator), "Data", "Lit-Ledger.DB"))
		lower := pathutil.NormalizeKey(filepath.Join(string(filepath.Separator), "data", "lit-ledger.db"))
		if upper != lower {
			t.Fatalf("NormalizeKey should fold case on %s: upper=%q lower=%q", runtime.GOOS, upper, lower)
		}
		if !pathutil.HasPathPrefix(
			filepath.Join(string(filepath.Separator), "Data", "lit-ledger.db"),
			filepath.Join(string(filepath.Separator), "data"),
		) {
			t.Fatalf("HasPathPrefix should treat mixed-case as matching on %s", runtime.GOOS)
		}
	})
}
