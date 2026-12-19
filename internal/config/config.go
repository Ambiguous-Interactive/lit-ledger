// Package config provides application configuration loaded from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/netutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/oidcurl"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

type writableProbe interface {
	Name() string
	Close() error
}

var createTempWritableProbe = func(dir, pattern string) (writableProbe, error) {
	return os.CreateTemp(dir, pattern)
}

var removeWritableProbeFile = os.Remove

var numericHostSuffix = regexp.MustCompile(`(?i)^(?:[0-9]+|0x[0-9a-f]*)$`)

const ownerOnlyDirPerm = 0o700

// AppConfigKeyCalibreEnabled is the app_config key gating Calibre integration.
const AppConfigKeyCalibreEnabled = "calibre_enabled"

// AppConfigKeyDataDirectoryOverride is the app_config key that, when set to a
// valid absolute, writable directory, overrides the effective DataDir on the
// next application startup. See ApplyDataDirOverride for the full semantics.
const AppConfigKeyDataDirectoryOverride = "data_directory_override"

// DefaultOIDCNativeRedirectURL is the official mobile app's custom-scheme
// callback. Load allows it for native OIDC sign-in when
// OIDC_NATIVE_REDIRECT_URLS is unset, so a stock server accepts the official
// app's sign-in with no extra setup. Setting that variable replaces the
// default, and an explicit empty value disables native sign-in. The default
// never enables OIDC by itself: native sign-in also requires a configured
// provider, and GET /api/server-info reports nativeRedirect=false until one is.
const DefaultOIDCNativeRedirectURL = "litledger:///auth/callback"

// Config holds application-wide configuration values.
type Config struct {
	Port      int
	DBDialect string
	// DatabaseURL is the Postgres connection string, set only when DBDialect
	// is DBDialectPostgres. It may carry a password: never log it.
	DatabaseURL            string
	DBPath                 string
	DBReaders              int
	DataDir                string
	TrustProxyHeaders      bool
	TrustedProxyCIDRs      []netip.Prefix
	UnsafeAdminEndpoints   bool
	AdminToken             string
	RecoveryToken          string
	OIDCIssuerURL          string
	OIDCClientID           string
	OIDCClientSecret       string
	OIDCRedirectURL        string
	OIDCNativeRedirectURLs []string
	OIDCScopes             []string
	OllamaURL              string
	OllamaModel            string
	OllamaEmbedModel       string

	// Production reports whether the process runs in the managed production
	// deployment (DEPLOYMENT_ENV=production), where the host is disposable
	// and every durable byte must live in Postgres and S3. Load refuses to
	// boot the mode with durable host-local storage — see
	// validateProductionDurability.
	Production bool

	// OPDSPublicOrigin is the optional canonical origin for absolute OPDS search templates.
	OPDSPublicOrigin string

	// SNS fields for mobile push notifications (optional, disabled by default).
	SNSEnabled            bool
	SNSRegion             string
	SNSTopicARN           string
	SNSPlatformARNAndroid string
	SNSPlatformARNiOS     string

	// FSBrowseRoots is an allowlist of absolute directory roots the filesystem
	// browser API is permitted to descend into, in addition to the process
	// $HOME, DATA_DIR, and platform-specific common roots (/mnt and /media on
	// Linux, /Volumes on macOS). Parsed from FS_BROWSE_ROOTS via
	// filepath.SplitList, which uses ':' on Unix and ';' on Windows and
	// honors Windows-style quoting. Empty or whitespace-only fragments are
	// dropped. Paths that do not exist, are not directories, or cannot be
	// canonicalized at service construction time are pruned silently —
	// operators see the effective set via GET /api/fs/roots.
	FSBrowseRoots []string

	// LibraryThingRestBase overrides the LibraryThing REST endpoint used
	// by the source connector's Test probe. Empty means use the
	// production default (https://www.librarything.com/services/rest/1.1).
	// Populated by LIBRARYTHING_REST_BASE so integration tests can point
	// the client at an httptest.Server.
	LibraryThingRestBase string
	// Storage selects and configures the blob backend for uploaded library
	// files. It is validated during Load, so a deployment that would silently
	// write user media onto disposable disk fails to boot instead.
	Storage storage.Config

	// LibraryThingRssBase overrides the LibraryThing RSS base URL
	// consumed by the connector's Sync path. Empty means use the
	// production default (https://www.librarything.com). Populated by
	// LIBRARYTHING_RSS_BASE so integration tests can redirect feed
	// fetches to a stubbed server.
	LibraryThingRssBase string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	cfg := &Config{
		Port:                 8080,
		DBPath:               "data/lit-ledger.db",
		DBReaders:            4,
		DataDir:              "data",
		TrustProxyHeaders:    false,
		TrustedProxyCIDRs:    nil,
		UnsafeAdminEndpoints: false,
		AdminToken:           "",
		RecoveryToken:        "",
		OIDCScopes:           []string{"openid", "profile", "email"},
		OllamaURL:            "http://localhost:11434",
		OllamaModel:          "llama3.2",
		OllamaEmbedModel:     "nomic-embed-text",
		Storage: storage.Config{
			Kind:       storage.KindLocal,
			PresignTTL: storage.DefaultPresignTTL,
		},
	}

	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("parsing PORT: %w", err)
		}
		if p < 1 || p > 65535 {
			return nil, fmt.Errorf("PORT must be between 1 and 65535, got %d", p)
		}
		cfg.Port = p
	}

	if err := loadDatabaseConfig(cfg); err != nil {
		return nil, err
	}

	// Parse the deployment mode before any storage parsing so the
	// production durability rules can drive both their own validation and
	// the storage guard's Production flag.
	if err := loadDeploymentMode(cfg); err != nil {
		return nil, err
	}
	if err := validateProductionDurability(cfg); err != nil {
		return nil, err
	}

	if v := os.Getenv("DB_PATH"); v != "" {
		cfg.DBPath = v
	}

	if v := os.Getenv("DB_READERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("parsing DB_READERS: %w", err)
		}
		if n < 1 {
			return nil, fmt.Errorf("DB_READERS must be >= 1, got %d", n)
		}
		cfg.DBReaders = n
	}

	if v := os.Getenv("DATA_DIR"); v != "" {
		cfg.DataDir = v
	}

	if v := os.Getenv("TRUST_PROXY_HEADERS"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("parsing TRUST_PROXY_HEADERS: %w", err)
		}
		cfg.TrustProxyHeaders = b
	}

	if v := strings.TrimSpace(os.Getenv("TRUSTED_PROXY_CIDRS")); v != "" {
		trustedProxyCIDRs, err := parseCIDRList(v)
		if err != nil {
			return nil, fmt.Errorf("parsing TRUSTED_PROXY_CIDRS: %w", err)
		}
		cfg.TrustedProxyCIDRs = trustedProxyCIDRs
	}

	if v := os.Getenv("ENABLE_UNSAFE_ADMIN_ENDPOINTS"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("parsing ENABLE_UNSAFE_ADMIN_ENDPOINTS: %w", err)
		}
		cfg.UnsafeAdminEndpoints = b
	}

	if v := os.Getenv("ADMIN_TOKEN"); v != "" {
		cfg.AdminToken = strings.TrimSpace(v)
	}
	if v := os.Getenv("RECOVERY_TOKEN"); v != "" {
		cfg.RecoveryToken = strings.TrimSpace(v)
	}
	if v := os.Getenv("OIDC_ISSUER_URL"); v != "" {
		cfg.OIDCIssuerURL = strings.TrimSpace(v)
	}
	if v := os.Getenv("OIDC_CLIENT_ID"); v != "" {
		cfg.OIDCClientID = strings.TrimSpace(v)
	}
	if v := os.Getenv("OIDC_CLIENT_SECRET"); v != "" {
		cfg.OIDCClientSecret = strings.TrimSpace(v)
	}
	if v := os.Getenv("OIDC_REDIRECT_URL"); v != "" {
		cfg.OIDCRedirectURL = strings.TrimSpace(v)
	}
	nativeRedirectsSet := false
	if v, ok := os.LookupEnv("OIDC_NATIVE_REDIRECT_URLS"); ok {
		nativeRedirectsSet = true
		// An explicit value replaces the default; an explicit empty or
		// whitespace-only value keeps the list empty and disables native
		// sign-in.
		cfg.OIDCNativeRedirectURLs = splitOIDCNativeRedirectURLs(v)
	}
	if v := os.Getenv("OIDC_SCOPES"); v != "" {
		cfg.OIDCScopes = splitOIDCScopes(v)
	}
	if err := validateOIDCConfig(cfg); err != nil {
		return nil, err
	}
	if !nativeRedirectsSet {
		// Applied after validation so the default stays dormant: it must not
		// count as "OIDC configured" and demand issuer settings on a server
		// that never opted into OIDC.
		cfg.OIDCNativeRedirectURLs = []string{DefaultOIDCNativeRedirectURL}
	}

	opdsOrigin, err := loadOPDSPublicOrigin(os.Getenv("OPDS_PUBLIC_ORIGIN"))
	if err != nil {
		return nil, err
	}
	cfg.OPDSPublicOrigin = opdsOrigin

	if v := os.Getenv("OLLAMA_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("OLLAMA_URL must be a valid http(s) URL, got %q", v)
		}
		cfg.OllamaURL = v
	}

	if v := os.Getenv("OLLAMA_MODEL"); v != "" {
		cfg.OllamaModel = v
	}

	if v := os.Getenv("OLLAMA_EMBED_MODEL"); v != "" {
		cfg.OllamaEmbedModel = v
	}

	if v := os.Getenv("SNS_ENABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("parsing SNS_ENABLED: %w", err)
		}
		cfg.SNSEnabled = b
	}

	if v := os.Getenv("SNS_REGION"); v != "" {
		cfg.SNSRegion = v
	}

	if v := os.Getenv("SNS_TOPIC_ARN"); v != "" {
		cfg.SNSTopicARN = v
	}

	if v := os.Getenv("SNS_PLATFORM_ARN_ANDROID"); v != "" {
		cfg.SNSPlatformARNAndroid = v
	}

	if v := os.Getenv("SNS_PLATFORM_ARN_IOS"); v != "" {
		cfg.SNSPlatformARNiOS = v
	}

	if cfg.SNSEnabled && cfg.SNSRegion == "" {
		return nil, fmt.Errorf("SNS_REGION is required when SNS_ENABLED is true")
	}

	if v := os.Getenv("FS_BROWSE_ROOTS"); v != "" {
		cfg.FSBrowseRoots = parseFSBrowseRoots(v)
	}

	if v := os.Getenv("LIBRARYTHING_REST_BASE"); v != "" {
		cfg.LibraryThingRestBase = v
	}
	if v := os.Getenv("LIBRARYTHING_RSS_BASE"); v != "" {
		cfg.LibraryThingRssBase = v
	}

	if err := loadStorageConfig(cfg); err != nil {
		return nil, err
	}

	if err := ensureDirectorySettingPath(cfg.DataDir, "DATA_DIR", cfg.DataDir); err != nil {
		return nil, err
	}
	//#nosec G703 -- DATA_DIR is operator-supplied config; ensureDirectorySettingPath above validates the path exists or has a directory ancestor before we MkdirAll
	if err := os.MkdirAll(cfg.DataDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating data directory %q with mode %04o: %w", cfg.DataDir, ownerOnlyDirPerm, err)
	}
	if err := ensureWritableDir(cfg.DataDir, "DATA_DIR", cfg.DataDir); err != nil {
		return nil, err
	}

	if cfg.DBDialect != DBDialectSQLite {
		return cfg, nil
	}

	// Fail fast with configuration context when DB_PATH is misconfigured.
	// NewDB performs the same check as defense in depth for callers that don't
	// construct configuration via Load().
	dbDir := filepath.Dir(cfg.DBPath)
	if err := ensureDirectorySettingPath(dbDir, "DB_PATH", cfg.DBPath); err != nil {
		return nil, err
	}
	//#nosec G703 -- DB_PATH is operator-supplied config; ensureDirectorySettingPath above validates the parent path before we MkdirAll
	if err := os.MkdirAll(dbDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating database directory %q for DB_PATH %q with mode %04o: %w", dbDir, cfg.DBPath, ownerOnlyDirPerm, err)
	}
	if err := ensureWritableDir(dbDir, "DB_PATH", cfg.DBPath); err != nil {
		return nil, err
	}

	return cfg, nil
}

func ensureWritableDir(dir, settingName, settingValue string) error {
	f, err := createTempWritableProbe(dir, ".lit-ledger-write-check-*")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not a directory") {
			return fmt.Errorf(
				"%s %q must reference a writable directory (checked path %q): %w",
				settingName,
				settingValue,
				dir,
				err,
			)
		}
		return fmt.Errorf(
			"%s %q is not writable (checked path %q): %w; if running in Docker, ensure the mounted host directory is writable by the container user",
			settingName,
			settingValue,
			dir,
			err,
		)
	}

	name := f.Name()
	closeErr := f.Close()
	removeErr := removeWritableProbeFile(name)

	cleanupErr := errors.Join(
		wrapWritableProbeCleanupError(closeErr, "closing", settingName, settingValue, name),
		wrapWritableProbeCleanupError(removeErr, "removing", settingName, settingValue, name),
	)
	if cleanupErr != nil {
		return cleanupErr
	}

	return nil
}

func validateOIDCConfig(cfg *Config) error {
	if cfg == nil {
		return nil
	}
	enabled := cfg.OIDCIssuerURL != "" ||
		cfg.OIDCClientID != "" ||
		cfg.OIDCClientSecret != "" ||
		cfg.OIDCRedirectURL != "" ||
		len(cfg.OIDCNativeRedirectURLs) > 0
	if !enabled {
		return nil
	}
	if cfg.OIDCIssuerURL == "" {
		return fmt.Errorf("OIDC_ISSUER_URL is required when OIDC is configured")
	}
	if cfg.OIDCClientID == "" {
		return fmt.Errorf("OIDC_CLIENT_ID is required when OIDC is configured")
	}
	if cfg.OIDCRedirectURL == "" {
		return fmt.Errorf("OIDC_REDIRECT_URL is required when OIDC is configured")
	}
	if err := validateOIDCSettingURL(cfg.OIDCIssuerURL, "OIDC_ISSUER_URL", false); err != nil {
		return err
	}
	if err := validateOIDCSettingURL(cfg.OIDCRedirectURL, "OIDC_REDIRECT_URL", true); err != nil {
		return err
	}
	for _, redirectURL := range cfg.OIDCNativeRedirectURLs {
		if err := validateOIDCNativeRedirectURL(redirectURL); err != nil {
			return err
		}
	}
	if len(cfg.OIDCScopes) == 0 {
		cfg.OIDCScopes = []string{"openid", "profile", "email"}
	}
	hasOpenID := false
	for _, scope := range cfg.OIDCScopes {
		if scope == "openid" {
			hasOpenID = true
			break
		}
	}
	if !hasOpenID {
		return fmt.Errorf("OIDC_SCOPES must include openid")
	}
	return nil
}

func loadOPDSPublicOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	invalid := errors.New("OPDS_PUBLIC_ORIGIN must be an HTTP or HTTPS origin with a valid host and optional port, without credentials, a path, a query, or a fragment")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		!validOPDSPublicHostname(u.Hostname()) || strings.HasSuffix(u.Host, ":") || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") {
		return "", invalid
	}
	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", invalid
		}
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), nil
}

func validOPDSPublicHostname(host string) bool {
	if !netutil.ValidHostname(host) {
		return false
	}
	// Browser URL parsers treat a numeric final label as IPv4. Only accept
	// such a host if it is already a standard IP literal.
	lastLabel := host[strings.LastIndexByte(host, '.')+1:]
	if !numericHostSuffix.MatchString(lastLabel) {
		return true
	}
	_, err := netip.ParseAddr(host)
	return err == nil
}

// validateOIDCSettingURL delegates parsing and rule enforcement to the
// shared oidcurl package and wraps the typed Error with the operator-facing
// setting name so existing diagnostic substring assertions
// ("<SETTING> must ..." / "<SETTING> must not ...") continue to hold.
func validateOIDCSettingURL(value, settingName string, allowQuery bool) error {
	if _, err := oidcurl.Setting(value, allowQuery); err != nil {
		return fmt.Errorf("%s %s", settingName, err.Error())
	}
	return nil
}

func validateOIDCNativeRedirectURL(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must be valid URLs")
	}
	if u.User != nil {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must not include userinfo")
	}
	if u.Fragment != "" {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must not include a fragment")
	}
	if u.RawQuery != "" {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must not include a query string")
	}
	if u.Scheme == "https" {
		if _, err := oidcurl.Setting(trimmed, false); err != nil {
			return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries %s", err.Error())
		}
		return nil
	}
	if u.Scheme == "http" || isBlockedNativeRedirectScheme(u.Scheme) {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must use https or a private-use app scheme")
	}
	if u.Host == "" && u.Path == "" && u.Opaque == "" {
		return fmt.Errorf("OIDC_NATIVE_REDIRECT_URLS entries must include a host or path")
	}
	return nil
}

func isBlockedNativeRedirectScheme(scheme string) bool {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "", "data", "file", "ftp", "javascript", "mailto", "tel":
		return true
	default:
		return false
	}
}

func splitOIDCScopes(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	scopes := make([]string, 0, len(fields))
	seen := map[string]struct{}{}
	for _, field := range fields {
		scope := strings.TrimSpace(field)
		if scope == "" {
			continue
		}
		if _, ok := seen[scope]; ok {
			continue
		}
		seen[scope] = struct{}{}
		scopes = append(scopes, scope)
	}
	return scopes
}

func splitOIDCNativeRedirectURLs(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	redirects := make([]string, 0, len(fields))
	seen := map[string]struct{}{}
	for _, field := range fields {
		redirectURL := strings.TrimSpace(field)
		if redirectURL == "" {
			continue
		}
		if _, ok := seen[redirectURL]; ok {
			continue
		}
		seen[redirectURL] = struct{}{}
		redirects = append(redirects, redirectURL)
	}
	return redirects
}

func ensureDirectorySettingPath(path, settingName, settingValue string) error {
	//#nosec G703 -- this Stat IS the validator for operator-supplied DATA_DIR/DB_PATH; we classify the result and reject non-directory shapes
	info, err := os.Stat(path)
	if err == nil {
		if info.IsDir() {
			return nil
		}
		return fmt.Errorf(
			"%s %q must reference a writable directory (checked path %q): path exists but is not a directory",
			settingName,
			settingValue,
			path,
		)
	}

	if errors.Is(err, os.ErrNotExist) {
		if err := ensureNoNonDirectoryPathComponents(path, settingName, settingValue); err != nil {
			return err
		}
		return nil
	}
	if strings.Contains(strings.ToLower(err.Error()), "not a directory") {
		return fmt.Errorf(
			"%s %q must reference a writable directory (checked path %q): %w",
			settingName,
			settingValue,
			path,
			err,
		)
	}

	return fmt.Errorf(
		"checking directory path for %s %q (checked path %q): %w",
		settingName,
		settingValue,
		path,
		err,
	)
}

func ensureNoNonDirectoryPathComponents(path, settingName, settingValue string) error {
	current := filepath.Dir(path)
	for {
		//#nosec G703 -- ancestor traversal validator for operator-supplied DATA_DIR/DB_PATH; rejects non-directory components before MkdirAll
		info, err := os.Stat(current)
		if err == nil {
			if info.IsDir() {
				return nil
			}
			return fmt.Errorf(
				"%s %q must reference a writable directory (checked path %q): path component %q exists but is not a directory",
				settingName,
				settingValue,
				path,
				current,
			)
		}

		if errors.Is(err, os.ErrNotExist) {
			next := filepath.Dir(current)
			if next == current {
				return nil
			}
			current = next
			continue
		}

		if strings.Contains(strings.ToLower(err.Error()), "not a directory") {
			return fmt.Errorf(
				"%s %q must reference a writable directory (checked path %q): %w",
				settingName,
				settingValue,
				path,
				err,
			)
		}

		return fmt.Errorf(
			"checking directory path for %s %q (checked path %q): %w",
			settingName,
			settingValue,
			current,
			err,
		)
	}
}

func wrapWritableProbeCleanupError(err error, operation, settingName, settingValue, probePath string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf(
		"%s write probe for %s %q (probe path %q): %w",
		operation,
		settingName,
		settingValue,
		probePath,
		err,
	)
}

// parseFSBrowseRoots parses a FS_BROWSE_ROOTS env value into a slice of root
// paths. Splitting is delegated to filepath.SplitList, which uses ':' on Unix
// and ';' on Windows and understands Windows quoted-path escapes that a raw
// strings.Split on filepath.ListSeparator would mis-split. Empty/whitespace-
// only entries are dropped. Paths are returned verbatim (no Clean/Stat) so
// callers can decide how to canonicalize and prune.
func parseFSBrowseRoots(value string) []string {
	parts := filepath.SplitList(value)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseCIDRList(value string) ([]netip.Prefix, error) {
	parts := strings.Split(value, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		cidr := strings.TrimSpace(part)
		if cidr == "" {
			continue
		}

		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", cidr, err)
		}

		prefixes = append(prefixes, prefix.Masked())
	}

	if len(prefixes) == 0 {
		return nil, errors.New("must include at least one CIDR value")
	}

	return prefixes, nil
}

// ValidateWritableDirectory checks that the given path is an absolute path
// that already exists, is a directory, and is writable. It is exported so
// HTTP handlers that persist directory-valued configuration can share the
// same validation logic used by Config.Load() and ApplyDataDirOverride.
//
// settingName is embedded in error messages for operator-friendly diagnostics
// (for example "data_directory_override").
//
// The canonical checks live in ensureDirectorySettingPath (exists-and-is-a-
// directory) and ensureWritableDir (probe-write). Keep this function thin so
// call sites share identical error message wording.
func ValidateWritableDirectory(path, settingName string) error {
	if path == "" {
		return fmt.Errorf("%s must not be empty", settingName)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s %q must be an absolute path", settingName, path)
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s %q does not exist", settingName, path)
		}
		return fmt.Errorf("checking %s %q: %w", settingName, path, err)
	}

	if err := ensureDirectorySettingPath(path, settingName, path); err != nil {
		return err
	}
	return ensureWritableDir(path, settingName, path)
}

// ApplyDataDirOverride applies a runtime override to cfg.DataDir sourced from
// persisted application configuration (app_config).
//
// The override must be a non-empty, absolute filesystem path that already
// exists, is a directory, and is writable; validation reuses the same helpers
// (ensureDirectorySettingPath / ensureWritableDir) that Config.Load() uses for
// DATA_DIR. An empty override is rejected so callers can distinguish "unset"
// (skip calling this function entirely) from "configured but invalid".
//
// DBPath preservation rules:
//   - If cfg.DBPath is RELATIVE, it is rewritten to
//     filepath.Join(override, filepath.Base(cfg.DBPath)) so the DB follows the
//     new data directory.
//   - If cfg.DBPath is ABSOLUTE and lives under the PREVIOUS cfg.DataDir, it is
//     rewritten in the same way (the DB was implicitly anchored to DataDir).
//   - If cfg.DBPath is ABSOLUTE and lives OUTSIDE the previous cfg.DataDir (for
//     example because DB_PATH was set explicitly by the operator to an
//     unrelated location), it is left untouched. This avoids clobbering a
//     deliberately externalised DB_PATH.
//
// On success cfg.DataDir is set to override and cfg.DBPath is updated per the
// rules above. On error cfg is left unmodified.
func ApplyDataDirOverride(cfg *Config, override string) error {
	if cfg == nil {
		return errors.New("ApplyDataDirOverride: cfg must not be nil")
	}
	if override == "" {
		return fmt.Errorf("%s value must not be empty", AppConfigKeyDataDirectoryOverride)
	}
	if !filepath.IsAbs(override) {
		return fmt.Errorf(
			"%s %q must be an absolute path",
			AppConfigKeyDataDirectoryOverride,
			override,
		)
	}

	if err := ValidateWritableDirectory(override, AppConfigKeyDataDirectoryOverride); err != nil {
		return err
	}

	cleanOverride := filepath.Clean(override)
	previousDataDir := cfg.DataDir
	newDBPath := cfg.DBPath
	if !filepath.IsAbs(cfg.DBPath) {
		newDBPath = filepath.Join(cleanOverride, filepath.Base(cfg.DBPath))
	} else if previousDataDir != "" {
		under, err := dbPathIsUnderDir(cfg.DBPath, previousDataDir)
		if err != nil {
			return fmt.Errorf("%s: %w", AppConfigKeyDataDirectoryOverride, err)
		}
		if under {
			newDBPath = filepath.Join(cleanOverride, filepath.Base(cfg.DBPath))
		}
	}

	newLocalRoot, err := reanchorStorageRoot(cfg.Storage.LocalRoot, previousDataDir, cleanOverride)
	if err != nil {
		return fmt.Errorf("%s: %w", AppConfigKeyDataDirectoryOverride, err)
	}

	cfg.DataDir = cleanOverride
	cfg.DBPath = newDBPath
	cfg.Storage.LocalRoot = newLocalRoot
	return nil
}

// reanchorStorageRoot decides whether the local media root follows a data
// directory override, mirroring the DBPath rules above.
//
// The default root is derived from DataDir (`<DATA_DIR>/media`), so leaving it
// behind on an override would silently split library files away from the active
// data directory — new uploads would land beside the old database. A root the
// operator set explicitly OUTSIDE the previous data directory is deliberate and
// is preserved.
//
// The sub-path is preserved rather than rebuilt from the base name, so a
// configured `<DATA_DIR>/nested/media` re-anchors as `<override>/nested/media`.
//
// Containment and suffix extraction MUST use the same case semantics.
// pathutil.HasPathPrefix folds case on Windows and macOS; filepath.Rel does
// not. Mixing them lets a root that differs from the data directory only by
// case pass containment and then produce a `..`-prefixed suffix — for example
// Rel("/srv/data", "/srv/Data/media") is "../Data/media", which rejoins to
// "/srv/Data/media" and silently pins the media root back to the OLD location
// the override was meant to leave. The suffix is therefore taken by dropping
// the data directory's segment count, and the result is re-checked for
// containment so an unexpected shape fails closed instead of escaping.
func reanchorStorageRoot(localRoot, previousDataDir, override string) (string, error) {
	if localRoot == "" || previousDataDir == "" {
		return localRoot, nil
	}
	if !pathutil.HasPathPrefix(localRoot, previousDataDir) {
		return localRoot, nil
	}

	absRoot, err := filepath.Abs(localRoot)
	if err != nil {
		return "", fmt.Errorf("resolving absolute storage root %q: %w", localRoot, err)
	}
	absPrevious, err := filepath.Abs(previousDataDir)
	if err != nil {
		return "", fmt.Errorf("resolving absolute data directory %q: %w", previousDataDir, err)
	}

	rootSegments := pathSegments(absRoot)
	previousSegments := pathSegments(absPrevious)
	if len(rootSegments) < len(previousSegments) {
		return "", fmt.Errorf(
			"storage root %q is shorter than data directory %q despite being contained in it",
			localRoot, previousDataDir,
		)
	}

	reanchored := filepath.Join(append([]string{override}, rootSegments[len(previousSegments):]...)...)
	if !pathutil.HasPathPrefix(reanchored, override) {
		return "", fmt.Errorf(
			"re-anchoring storage root %q under %q escaped the target directory (got %q)",
			localRoot, override, reanchored,
		)
	}
	return reanchored, nil
}

// pathSegments splits a cleaned absolute path into its non-empty path
// components, excluding any volume name, so two paths can be compared and
// sliced by depth rather than by byte length (which case folding does not
// preserve).
func pathSegments(path string) []string {
	trimmed := strings.TrimPrefix(path, filepath.VolumeName(path))
	trimmed = strings.Trim(filepath.ToSlash(filepath.Clean(trimmed)), "/")
	if trimmed == "" || trimmed == "." {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// dbPathIsUnderDir reports whether dbPath is lexically contained within dir.
// Used by ApplyDataDirOverride to decide whether DBPath was implicitly anchored
// to the previous DataDir (and should follow the override) or deliberately
// externalised (and should be preserved).
//
// Both inputs are normalised to absolute form before comparison so a
// mixed absolute/relative pair (e.g. DataDir="data", DBPath=/abs/data/lit-ledger.db)
// is resolved consistently against the current working directory instead
// of silently returning false via filepath.Rel's cross-root error.
// Equal paths return false — matching the previous filepath.Rel-based
// implementation where Rel(dir, dir) == "." was treated as not under.
func dbPathIsUnderDir(dbPath, dir string) (bool, error) {
	absDB, err := filepath.Abs(dbPath)
	if err != nil {
		return false, fmt.Errorf("resolving absolute db path %q: %w", dbPath, err)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false, fmt.Errorf("resolving absolute dir %q: %w", dir, err)
	}
	if pathutil.NormalizeKey(absDB) == pathutil.NormalizeKey(absDir) {
		return false, nil
	}
	return pathutil.HasPathPrefix(absDB, absDir), nil
}

// Deployment mode values accepted by DEPLOYMENT_ENV. Anything else is a
// configuration error so a typo like "prodution" cannot silently boot what
// looks like production to the operator but like development to the guard.
const (
	// DeploymentDevelopment is the implicit default: a self-hosted or
	// developer machine that may keep durable state on local disk.
	DeploymentDevelopment = "development"

	// DeploymentProduction is the managed deployment: disposable hosts,
	// durable data only in Postgres and S3.
	DeploymentProduction = "production"
)

// loadDeploymentMode reads DEPLOYMENT_ENV. The empty value is the
// development default so existing single-node installs keep booting
// unchanged; only an explicit value can arm the production guard.
func loadDeploymentMode(cfg *Config) error {
	mode := strings.TrimSpace(os.Getenv("DEPLOYMENT_ENV"))
	switch mode {
	case "":
		mode = DeploymentDevelopment
	case DeploymentDevelopment, DeploymentProduction:
	default:
		return fmt.Errorf("DEPLOYMENT_ENV must be %q or %q, got %q", DeploymentDevelopment, DeploymentProduction, mode)
	}
	cfg.Production = mode == DeploymentProduction
	return nil
}

// validateProductionDurability is the fail-closed boot guard for
// DEPLOYMENT_ENV=production. The managed runtime is disposable, so every
// surface that would silently keep durable bytes on host-local disk must
// refuse the mode at boot instead of discarding data at the first host
// replacement:
//
//   - the SQLite database file (which also holds asset metadata, upload
//     scan state, and KOReader positions),
//   - the SQLite-file backup archives the built-in backup engine writes
//     under DATA_DIR (reachable only on the SQLite dialect; on Postgres the
//     backup API already refuses),
//   - media and upload-session staged bytes, which the storage guard
//     (storage.Config.Validate via the Storage.Production flag set below in
//     loadStorageConfig) refuses unless the operator points STORAGE_PROVIDER
//     at s3 or passes the explicit single-node escape hatch.
func validateProductionDurability(cfg *Config) error {
	if !cfg.Production {
		return nil
	}
	if cfg.DBDialect != DBDialectPostgres {
		return errors.New(
			"DEPLOYMENT_ENV=production requires DB_DIALECT=postgres: the SQLite database file, its backup " +
				"archives, upload scan state, and asset metadata are durable host-local storage a disposable " +
				"host discards on replacement",
		)
	}
	return nil
}

// loadStorageConfig reads the STORAGE_* environment contract into cfg.Storage
// and validates it.
//
// The default is local storage rooted under DATA_DIR, which is what a
// development or single-node self-hosted install wants. Production deployments
// must opt into S3 (or explicitly acknowledge durable local disk) — see
// [storage.Config.Validate].
func loadStorageConfig(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("STORAGE_PROVIDER")); v != "" {
		cfg.Storage.Kind = storage.Kind(strings.ToLower(v))
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_LOCAL_ROOT")); v != "" {
		cfg.Storage.LocalRoot = v
	}
	if cfg.Storage.LocalRoot == "" {
		cfg.Storage.LocalRoot = filepath.Join(cfg.DataDir, "media")
	}
	cfg.Storage.ClamdSocket = strings.TrimSpace(os.Getenv("STORAGE_CLAMD_SOCKET"))

	if v := strings.TrimSpace(os.Getenv("STORAGE_S3_BUCKET")); v != "" {
		cfg.Storage.Bucket = v
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_S3_REGION")); v != "" {
		cfg.Storage.Region = v
	}
	if v := os.Getenv("STORAGE_S3_PREFIX"); v != "" {
		cfg.Storage.Prefix = storage.NormalizePrefix(v)
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_S3_ENDPOINT")); v != "" {
		cfg.Storage.Endpoint = v
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_S3_KMS_KEY_ID")); v != "" {
		cfg.Storage.KMSKeyID = v
	}

	if v := strings.TrimSpace(os.Getenv("STORAGE_PRESIGN_TTL")); v != "" {
		ttl, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("parsing STORAGE_PRESIGN_TTL: %w", err)
		}
		cfg.Storage.PresignTTL = ttl
	}

	if v := os.Getenv("STORAGE_PRODUCTION"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("parsing STORAGE_PRODUCTION: %w", err)
		}
		cfg.Storage.Production = b
	}
	// The deployment mode drives the storage guard too: production with the
	// default local provider must fail closed even when STORAGE_PRODUCTION
	// was never set. An explicit STORAGE_PRODUCTION=false cannot defeat the
	// mode's guard; STORAGE_ALLOW_LOCAL_IN_PRODUCTION stays the only way to
	// acknowledge durable local disk.
	if cfg.Production {
		cfg.Storage.Production = true
	}
	if v := os.Getenv("STORAGE_ALLOW_LOCAL_IN_PRODUCTION"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("parsing STORAGE_ALLOW_LOCAL_IN_PRODUCTION: %w", err)
		}
		cfg.Storage.AllowLocalInProduction = b
	}

	if err := cfg.Storage.Validate(); err != nil {
		return fmt.Errorf("invalid storage configuration: %w", err)
	}
	return nil
}
