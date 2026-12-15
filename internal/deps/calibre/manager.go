// Package calibre provides the deps.Manager for the Calibre dependency.
// The Manager bridges dep.calibre.* settings and the supervisor RPC so
// the rest of lit-ledger can reach Calibre uniformly across auto-host
// (Docker) and external (local binary) modes. Two narrow adapter
// interfaces (ConfigReader, BinaryProbe) keep the Manager testable
// without SQLite or os/exec.
package calibre

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
)

const (
	// DepID is the canonical identifier for the Calibre dependency.
	// Mirrored in supervisor.proto's DepID allowlist and dep.calibre.*
	// settings keys.
	DepID = "calibre"
	// AutoEndpoint is the in-cluster address the supervisor exposes the
	// calibre auto-host container at. Fixed by docker/docker-compose.dependencies.yml
	// (Phase 6); intentionally not configurable via the Settings UI.
	AutoEndpoint = "https://lit-ledger-calibre:8181"

	EnabledKey    = "dep.calibre.enabled"
	ModeKey       = "dep.calibre.mode"
	BinaryPathKey = "dep.calibre.binary_path"
)

// ConfigReader is the narrow adapter the Manager uses to read its own
// settings. found=false means the row is absent from app_config — the
// Manager treats that as "use the default". Implementations MUST be
// goroutine-safe.
type ConfigReader interface {
	Get(ctx context.Context, key string) (value string, found bool, err error)
}

// BinaryProbe is the narrow adapter for the local calibredb binary
// check used in ModeExternal. The version string is opaque (calibredb's
// "version" output) and surfaced through Health for observability only.
type BinaryProbe interface {
	IsAvailable(ctx context.Context) (available bool, version string, err error)
}

// Manager owns the Calibre dependency lifecycle, configuration, and
// health reporting. Goroutine-safe; see deps.Manager for the contract.
type Manager struct {
	settings ConfigReader
	sup      *supervisor.Client
	binary   BinaryProbe

	mu           sync.RWMutex
	autoEndpoint string
}

// New constructs a Calibre Manager. Passing nil for sup is supported
// only when no calibre Setting has Mode=auto; production wiring in
// cmd/server/main.go MUST always pass a real Client because the user
// can flip dep.calibre.mode to "auto" at any time and EnsureRunning /
// HealthCheck would otherwise return the "supervisor not configured"
// sentinel error. Passing nil for cfg or bin panics.
func New(cfg ConfigReader, sup *supervisor.Client, bin BinaryProbe) *Manager {
	if cfg == nil {
		panic("deps/calibre: New called with nil ConfigReader")
	}
	if bin == nil {
		panic("deps/calibre: New called with nil BinaryProbe")
	}
	return &Manager{
		settings: cfg,
		sup:      sup,
		binary:   bin,
	}
}

// DependencyID returns "calibre".
func (m *Manager) DependencyID() string { return DepID }

// DefaultMode returns deps.ModeAuto: friction-free first-run for users
// without a local Calibre install.
func (m *Manager) DefaultMode() deps.Mode { return deps.ModeAuto }

// SupportedModes returns both modes in canonical order.
func (m *Manager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}

// SettingKeys returns the dep.calibre.* keys this Manager owns.
// BinaryPathKey is OptionalKey: only consulted in ModeExternal.
func (m *Manager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{
		EnabledKey:   EnabledKey,
		ModeKey:      ModeKey,
		OptionalKeys: []string{BinaryPathKey},
	}
}

// String returns "<DepID>@<configured-mode>" for log lines. Falls back
// to DefaultMode when settings are unreachable so log lines remain stable.
func (m *Manager) String() string {
	mode := m.configuredMode(context.Background())
	return fmt.Sprintf("%s@%s", DepID, mode)
}

// EnsureRunning starts the dep in ModeAuto via the supervisor RPC, or
// is a no-op in ModeExternal. Defensively re-reads the enabled flag
// (the registry's AllEnabled filter is the primary short-circuit).
func (m *Manager) EnsureRunning(ctx context.Context) error {
	enabled, err := m.readEnabled(ctx)
	if err != nil {
		return fmt.Errorf("deps/calibre: reading %q: %w", EnabledKey, err)
	}
	if !enabled {
		return nil
	}

	mode, err := m.readMode(ctx)
	if err != nil {
		return fmt.Errorf("deps/calibre: reading %q: %w", ModeKey, err)
	}

	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			return errors.New("deps/calibre: supervisor RPC client is not configured but mode=auto; wire a *supervisor.Client in cmd/server/main.go or set dep.calibre.mode=external")
		}
		resp, err := m.sup.Ensure(ctx, DepID)
		if err != nil {
			return fmt.Errorf("deps/calibre: supervisor Ensure: %w", err)
		}
		if resp.Error != "" {
			return fmt.Errorf("deps/calibre: supervisor Ensure reported error: %s", resp.Error)
		}
		m.setAutoEndpoint(resp.Endpoint)
		return nil
	case deps.ModeExternal:
		// Nothing to start: the operator runs calibre out-of-band.
		return nil
	default:
		return fmt.Errorf("deps/calibre: unsupported mode %q", mode)
	}
}

// HealthCheck reports current health. Always populates Reported and
// Effective. ModeAuto with an unreachable supervisor returns
// Healthy=false (Effective=Reported) rather than silently rewriting
// Effective to ModeExternal — Phase 6 may revisit.
func (m *Manager) HealthCheck(ctx context.Context) deps.Health {
	mode := m.configuredMode(ctx)
	h := deps.Health{Reported: mode, Effective: mode}

	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			h.Healthy = false
			h.Reason = "supervisor RPC client is not configured; cannot reach auto-host calibre"
			return h
		}
		resp, err := m.sup.Status(ctx, DepID)
		if err != nil {
			h.Healthy = false
			h.Reason = wrapSupervisorRPCReason("supervisor Status failed", err)
			return h
		}
		if !resp.Running {
			h.Healthy = false
			if resp.Error != "" {
				h.Reason = resp.Error
			} else {
				h.Reason = "supervisor reports calibre is not running"
			}
			return h
		}
		m.setAutoEndpoint(resp.Endpoint)
		h.Healthy = true
		h.Reason = ""
		return h
	case deps.ModeExternal:
		ok, _, err := m.binary.IsAvailable(ctx)
		if err != nil || !ok {
			h.Healthy = false
			h.Reason = "`calibredb` not found in PATH; install Calibre or set `dep.calibre.binary_path`"
			return h
		}
		h.Healthy = true
		h.Reason = ""
		return h
	default:
		h.Healthy = false
		h.Reason = fmt.Sprintf("unsupported mode %q", mode)
		return h
	}
}

// Endpoint returns the address callers should use to reach Calibre.
// ModeExternal returns the empty URL because Calibre is invoked via
// local binary, not HTTP — Phase 6's API interprets that as "no URL
// needed". Endpoint MUST NOT block on network I/O per the Manager
// contract; HealthCheck is the seam for that.
func (m *Manager) Endpoint() (string, bool, string) {
	mode := m.configuredMode(context.Background())
	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			return "", false, "supervisor RPC client is not configured; cannot resolve auto-host calibre endpoint"
		}
		if endpoint := m.cachedAutoEndpoint(); endpoint != "" {
			return endpoint, true, ""
		}
		return AutoEndpoint, true, ""
	case deps.ModeExternal:
		return "", false, "Calibre is invoked via local binary, not HTTP"
	default:
		return "", false, fmt.Sprintf("unsupported mode %q", mode)
	}
}

func (m *Manager) setAutoEndpoint(endpoint string) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.autoEndpoint = endpoint
}

func (m *Manager) cachedAutoEndpoint() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.autoEndpoint
}

// Stop releases ModeAuto resources by asking the supervisor to stop
// the calibre container; ModeExternal is a no-op (the operator owns
// the binary's lifetime).
func (m *Manager) Stop(ctx context.Context) error {
	mode := m.configuredMode(ctx)
	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			// Without a supervisor wired we never started anything, so
			// Stop is a no-op rather than an error.
			return nil
		}
		resp, err := m.sup.Stop(ctx, DepID)
		if err != nil {
			return fmt.Errorf("deps/calibre: supervisor Stop: %w", err)
		}
		if resp.Error != "" {
			return fmt.Errorf("deps/calibre: supervisor Stop reported error: %s", resp.Error)
		}
		return nil
	case deps.ModeExternal:
		return nil
	default:
		return fmt.Errorf("deps/calibre: unsupported mode %q", mode)
	}
}

// readEnabled returns true if dep.calibre.enabled is "true" or unset
// (the registered default is true). A non-bool value returns an error
// rather than silently treating the dep as enabled.
func (m *Manager) readEnabled(ctx context.Context) (bool, error) {
	value, found, err := m.settings.Get(ctx, EnabledKey)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("setting %q has non-bool value %q", EnabledKey, value)
	}
}

// readMode returns the canonical Mode, falling back to DefaultMode
// when the row is absent.
func (m *Manager) readMode(ctx context.Context) (deps.Mode, error) {
	value, found, err := m.settings.Get(ctx, ModeKey)
	if err != nil {
		return "", err
	}
	if !found || value == "" {
		return m.DefaultMode(), nil
	}
	mode, err := deps.ParseMode(value)
	if err != nil {
		return "", err
	}
	return mode, nil
}

// configuredMode is the non-erroring variant of readMode for callers
// (Endpoint, String, HealthCheck-unhealthy branch) where surfacing an
// error provides no productive recovery. Falls back to DefaultMode
// when the stored value is unparseable.
func (m *Manager) configuredMode(ctx context.Context) deps.Mode {
	mode, err := m.readMode(ctx)
	if err != nil {
		return m.DefaultMode()
	}
	return mode
}

// wrapSupervisorRPCReason normalises a supervisor-RPC failure into a
// Health.Reason string. When the underlying error mentions a unix-socket
// dial failure, the wrapper prefixes the message with the auto-host
// remediation hook the API surface keys off
// (`auto-host enabled but supervisor RPC unreachable`). The inner error
// is preserved verbatim so operators can see the original transport
// detail. Non-dial errors (timeouts, protocol errors) flow through
// unchanged with the original `prefix: <err>` shape.
func wrapSupervisorRPCReason(prefix string, err error) string {
	msg := err.Error()
	if strings.Contains(msg, "dial unix") {
		return fmt.Sprintf("auto-host enabled but supervisor RPC unreachable: %s: %s", prefix, msg)
	}
	return fmt.Sprintf("%s: %s", prefix, msg)
}
