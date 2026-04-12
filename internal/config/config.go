// Package config provides application configuration loaded from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type writableProbe interface {
	Name() string
	Close() error
}

var createTempWritableProbe = func(dir, pattern string) (writableProbe, error) {
	return os.CreateTemp(dir, pattern)
}

var removeWritableProbeFile = os.Remove

const ownerOnlyDirPerm = 0o700

// Config holds application-wide configuration values.
type Config struct {
	Port                 int
	DBPath               string
	DBReaders            int
	DataDir              string
	TrustProxyHeaders    bool
	TrustedProxyCIDRs    []netip.Prefix
	UnsafeAdminEndpoints bool
	AdminToken           string
	OllamaURL            string
	OllamaModel          string
	OllamaEmbedModel     string

	// SNS fields for mobile push notifications (optional, disabled by default).
	SNSEnabled            bool
	SNSRegion             string
	SNSTopicARN           string
	SNSPlatformARNAndroid string
	SNSPlatformARNiOS     string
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
		OllamaURL:            "http://localhost:11434",
		OllamaModel:          "llama3.2",
		OllamaEmbedModel:     "nomic-embed-text",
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

	if err := ensureDirectorySettingPath(cfg.DataDir, "DATA_DIR", cfg.DataDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.DataDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating data directory %q with mode %04o: %w", cfg.DataDir, ownerOnlyDirPerm, err)
	}
	if err := ensureWritableDir(cfg.DataDir, "DATA_DIR", cfg.DataDir); err != nil {
		return nil, err
	}

	// Fail fast with configuration context when DB_PATH is misconfigured.
	// NewDB performs the same check as defense in depth for callers that don't
	// construct configuration via Load().
	dbDir := filepath.Dir(cfg.DBPath)
	if err := ensureDirectorySettingPath(dbDir, "DB_PATH", cfg.DBPath); err != nil {
		return nil, err
	}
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

func ensureDirectorySettingPath(path, settingName, settingValue string) error {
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
