// Package ollama provides the deps.Manager for the Ollama dependency.
// The Manager bridges dep.ollama.* settings and the supervisor RPC so
// the rest of lit-ledger can reach Ollama uniformly across auto-host
// (Docker) and external (HTTP server) modes.
package ollama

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
	// DepID is the canonical identifier for the Ollama dependency.
	DepID = "ollama"
	// AutoEndpoint is the in-cluster address the supervisor exposes the
	// Ollama auto-host container at. Fixed by docker/docker-compose.dependencies.yml
	// (Phase 6).
	AutoEndpoint = "http://lit-ledger-ollama:11434"

	EnabledKey = "dep.ollama.enabled"
	ModeKey    = "dep.ollama.mode"
	URLKey     = "dep.ollama.url"
)

// ConfigReader is the narrow adapter the Manager uses to read settings.
// See internal/deps/calibre.ConfigReader for the contract.
type ConfigReader interface {
	Get(ctx context.Context, key string) (value string, found bool, err error)
}

// HTTPProbe verifies an Ollama HTTP server is reachable. baseURL is the
// fully-qualified URL stored in dep.ollama.url; the probe MUST NOT
// mutate it.
type HTTPProbe interface {
	IsAvailable(ctx context.Context, baseURL string) (available bool, err error)
}

// Manager owns the Ollama dependency lifecycle, configuration, and
// health reporting. See deps.Manager for the contract.
type Manager struct {
	settings ConfigReader
	sup      *supervisor.Client
	probe    HTTPProbe

	mu           sync.RWMutex
	autoEndpoint string
}

// New constructs an Ollama Manager. Passing nil for sup is supported
// only when no ollama Setting has Mode=auto; production wiring in
// cmd/server/main.go MUST always pass a real Client because the user
// can flip dep.ollama.mode to "auto" at any time. Passing nil for cfg
// or probe panics.
func New(cfg ConfigReader, sup *supervisor.Client, probe HTTPProbe) *Manager {
	if cfg == nil {
		panic("deps/ollama: New called with nil ConfigReader")
	}
	if probe == nil {
		panic("deps/ollama: New called with nil HTTPProbe")
	}
	return &Manager{
		settings: cfg,
		sup:      sup,
		probe:    probe,
	}
}

// DependencyID returns "ollama".
func (m *Manager) DependencyID() string { return DepID }

// DefaultMode returns deps.ModeAuto: friction-free first-run for users
// without a local Ollama install.
func (m *Manager) DefaultMode() deps.Mode { return deps.ModeAuto }

// SupportedModes returns both modes in canonical order.
func (m *Manager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}

// SettingKeys returns the dep.ollama.* keys this Manager owns. URLKey
// is OptionalKey: only consulted in ModeExternal.
func (m *Manager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{
		EnabledKey:   EnabledKey,
		ModeKey:      ModeKey,
		OptionalKeys: []string{URLKey},
	}
}

// String returns "<DepID>@<configured-mode>" for log lines.
func (m *Manager) String() string {
	mode := m.configuredMode(context.Background())
	return fmt.Sprintf("%s@%s", DepID, mode)
}

// EnsureRunning starts Ollama in ModeAuto via the supervisor RPC, or
// is a no-op in ModeExternal. Defensively re-reads the enabled flag
// (the registry's AllEnabled filter is the primary short-circuit).
func (m *Manager) EnsureRunning(ctx context.Context) error {
	enabled, err := m.readEnabled(ctx)
	if err != nil {
		return fmt.Errorf("deps/ollama: reading %q: %w", EnabledKey, err)
	}
	if !enabled {
		return nil
	}

	mode, err := m.readMode(ctx)
	if err != nil {
		return fmt.Errorf("deps/ollama: reading %q: %w", ModeKey, err)
	}

	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			return errors.New("deps/ollama: supervisor RPC client is not configured but mode=auto; wire a *supervisor.Client in cmd/server/main.go or set dep.ollama.mode=external")
		}
		resp, err := m.sup.Ensure(ctx, DepID)
		if err != nil {
			return fmt.Errorf("deps/ollama: supervisor Ensure: %w", err)
		}
		if resp.Error != "" {
			return fmt.Errorf("deps/ollama: supervisor Ensure reported error: %s", resp.Error)
		}
		m.setAutoEndpoint(resp.Endpoint)
		return nil
	case deps.ModeExternal:
		// Nothing to start: the operator runs Ollama out-of-band.
		return nil
	default:
		return fmt.Errorf("deps/ollama: unsupported mode %q", mode)
	}
}

// HealthCheck reports current health. Always populates Reported and
// Effective. ModeExternal reads dep.ollama.url and probes it;
// ModeAuto delegates to the supervisor.
func (m *Manager) HealthCheck(ctx context.Context) deps.Health {
	mode := m.configuredMode(ctx)
	h := deps.Health{Reported: mode, Effective: mode}

	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			h.Healthy = false
			h.Reason = "supervisor RPC client is not configured; cannot reach auto-host ollama"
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
				h.Reason = "supervisor reports ollama is not running"
			}
			return h
		}
		m.setAutoEndpoint(resp.Endpoint)
		h.Healthy = true
		h.Reason = ""
		return h
	case deps.ModeExternal:
		url, err := m.readURL(ctx)
		if err != nil {
			h.Healthy = false
			h.Reason = fmt.Sprintf("reading %q: %v", URLKey, err)
			return h
		}
		if url == "" {
			h.Healthy = false
			h.Reason = fmt.Sprintf("setting %q is empty; configure the URL or switch to mode=auto", URLKey)
			return h
		}
		ok, err := m.probe.IsAvailable(ctx, url)
		if err != nil || !ok {
			h.Healthy = false
			if err != nil {
				h.Reason = fmt.Sprintf("ollama at %q unreachable: %v", url, err)
			} else {
				h.Reason = fmt.Sprintf("ollama at %q unreachable", url)
			}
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

// Endpoint returns the URL callers should use to reach Ollama. Unlike
// Calibre, both modes return a meaningful URL — the difference is who
// owns the listening process.
func (m *Manager) Endpoint() (string, bool, string) {
	ctx := context.Background()
	mode := m.configuredMode(ctx)
	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			return "", false, "supervisor RPC client is not configured; cannot resolve auto-host ollama endpoint"
		}
		if endpoint := m.cachedAutoEndpoint(); endpoint != "" {
			return endpoint, true, ""
		}
		return AutoEndpoint, true, ""
	case deps.ModeExternal:
		url, err := m.readURL(ctx)
		if err != nil {
			return "", false, fmt.Sprintf("reading %q: %v", URLKey, err)
		}
		if url == "" {
			return "", false, fmt.Sprintf("setting %q is empty; configure the URL or switch to mode=auto", URLKey)
		}
		return url, true, ""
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
// the ollama container; ModeExternal is a no-op.
func (m *Manager) Stop(ctx context.Context) error {
	mode := m.configuredMode(ctx)
	switch mode {
	case deps.ModeAuto:
		if m.sup == nil {
			return nil
		}
		resp, err := m.sup.Stop(ctx, DepID)
		if err != nil {
			return fmt.Errorf("deps/ollama: supervisor Stop: %w", err)
		}
		if resp.Error != "" {
			return fmt.Errorf("deps/ollama: supervisor Stop reported error: %s", resp.Error)
		}
		return nil
	case deps.ModeExternal:
		return nil
	default:
		return fmt.Errorf("deps/ollama: unsupported mode %q", mode)
	}
}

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

func (m *Manager) configuredMode(ctx context.Context) deps.Mode {
	mode, err := m.readMode(ctx)
	if err != nil {
		return m.DefaultMode()
	}
	return mode
}

func (m *Manager) readURL(ctx context.Context) (string, error) {
	value, found, err := m.settings.Get(ctx, URLKey)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	return value, nil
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
