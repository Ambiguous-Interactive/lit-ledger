package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	depscalibre "github.com/Ambiguous-Interactive/lit-ledger/internal/deps/calibre"
	depsollama "github.com/Ambiguous-Interactive/lit-ledger/internal/deps/ollama"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
)

// supervisorSocketEnv is the operator-controllable env var for the
// supervisor's unix socket. Mirrors cmd/supervisor/main.go's default.
const supervisorSocketEnv = "SUPERVISOR_SOCKET_PATH"

// defaultSupervisorSocketPath is the canonical location matching
// docker/docker-compose.yml's shared socket mount.
const defaultSupervisorSocketPath = supervisor.DefaultSocketPath

// depsDevFallbackEnv is the dev-only escape hatch the dev launcher sets
// when it cannot bring up the supervisor stack (no Docker daemon, or
// `--no-deps` was passed). When set to a truthy value the wiring layer
// flips every auto-mode dep manager's effective resolution to external
// for the running process only. The override is purely runtime — no
// settings row is written, so the operator's persistent configuration is
// never silently mutated. See `scripts/dev.sh` and the dev fallback
// design notes in `.llm/skills/quick-launch-dev/SKILL.md`.
const depsDevFallbackEnv = "LIT_LEDGER_DEPS_DEV_FALLBACK"

// devFallbackEnabled returns true when LIT_LEDGER_DEPS_DEV_FALLBACK is set
// to one of the canonical truthy literals ("1", "true", "yes",
// case-insensitive). The byte-for-byte truthy table mirrors the bash
// `_is_truthy_env` helper (NOT `_is_truthy_env_default_on`) in
// scripts/dev.sh so an operator who exports `=true` from their shell
// gets the same behavior the script's gates observe. The distinction
// matters: `_is_truthy_env_default_on` defaults to true on unset, but
// the dev-fallback override must default to OFF so production processes
// (which never set this env var) preserve the operator's persisted
// auto-mode configuration.
//
// Callers should NOT invoke this on a hot path — read it once at
// construction and cache the result, or use the wrapper struct's
// captured value (devFallbackConfigReader.enabled). Per-Get reads create
// an inconsistency window if the env var is mutated mid-flight AND add
// an unnecessary syscall to every dep status request.
func devFallbackEnabled() bool {
	raw := os.Getenv(depsDevFallbackEnv)
	if raw == "" {
		return false
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// configReader is the narrow surface devFallbackConfigReader wraps. We
// expose Set on the interface so the wrapper's compile-time type asserts
// "we never delegate writes from the dev-fallback path" — any future
// refactor that accidentally adds a write delegate will produce a
// breaking compile error rather than silently bleed runtime overrides
// into persistent storage. The interface alias also avoids importing the
// per-dep ConfigReader interfaces (which would pin the wrapper to one
// dep) and keeps the wiring layer free of an import cycle.
type configReader interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
}

// devFallbackConfigReader is a thin decorator around configReader that
// rewrites reads of `dep.<id>.mode` from "auto" to "external" when
// LIT_LEDGER_DEPS_DEV_FALLBACK is truthy. All other keys (including
// dep.<id>.enabled and the per-mode optional keys like
// dep.calibre.binary_path) flow through untouched. The wrapper never
// writes to the underlying repository — this is a runtime-only override
// so the operator's persisted configuration stays whatever they chose.
//
// `enabled` is captured ONCE at construction (in newDevFallbackConfigReader)
// from LIT_LEDGER_DEPS_DEV_FALLBACK. The per-Get path consults the
// captured field, NOT os.Getenv. This avoids:
//   - a per-request syscall on the hot /api/deps path,
//   - an inconsistency window if the env var is mutated mid-flight by a
//     misbehaving caller,
//   - a half-toggled state where some Gets see the override and some don't.
//
// The list of mode keys is held inline so the wrapper has no compile-time
// dependency on the dep packages (avoiding an import cycle with
// internal/deps/{calibre,ollama}). Adding a new dep means appending its
// mode key to the slice passed to newDevFallbackConfigReader AND updating
// the package skill notes.
type devFallbackConfigReader struct {
	inner    configReader
	modeKeys map[string]struct{}
	enabled  bool
	logger   *slog.Logger
}

// newDevFallbackConfigReader wraps inner. The modeKeys slice is the set
// of `dep.<id>.mode` keys whose values are subject to the auto→external
// override. Passing an empty list is allowed (the wrapper becomes a
// pass-through) but defeats the purpose; production wiring always
// includes the live calibre and ollama keys.
//
// The dev-fallback flag is read ONCE here (via devFallbackEnabled) and
// captured on the struct; subsequent env var mutations have no effect on
// this wrapper's behavior. Callers who want a refreshed value must
// construct a new wrapper.
func newDevFallbackConfigReader(inner configReader, modeKeys []string, logger *slog.Logger) *devFallbackConfigReader {
	keys := make(map[string]struct{}, len(modeKeys))
	for _, k := range modeKeys {
		keys[k] = struct{}{}
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &devFallbackConfigReader{
		inner:    inner,
		modeKeys: keys,
		enabled:  devFallbackEnabled(),
		logger:   logger,
	}
}

// Get satisfies configReader. When the requested key is one of the
// tracked dep mode keys AND the dev fallback flag was truthy at wrapper
// construction time AND the stored (or default) value is auto, the
// wrapper synthesises a found=true result with value="external". The
// override never persists — the inner repository is never asked to write
// — and never escapes the process; on next start with the env var unset,
// the operator's stored configuration takes over again.
func (r *devFallbackConfigReader) Get(ctx context.Context, key string) (string, bool, error) {
	value, found, err := r.inner.Get(ctx, key)
	if err != nil {
		return value, found, err
	}
	if _, tracked := r.modeKeys[key]; !tracked {
		return value, found, nil
	}
	if !r.enabled {
		return value, found, nil
	}
	// When the row is absent or empty the manager falls back to its
	// DefaultMode (auto for both Calibre and Ollama today). We synthesise
	// the override result so the manager observes external instead of
	// auto without us needing to know each manager's default.
	if !found || strings.TrimSpace(value) == "" {
		return string(deps.ModeExternal), true, nil
	}
	parsed, perr := deps.ParseMode(value)
	if perr != nil {
		// Non-canonical stored value — let the manager surface the parse
		// error itself. Synthesising a value here would mask the bug.
		// Log a warning so the offending value surfaces in operator logs;
		// the manager's own error path tells them WHICH dep, this tells
		// them WHAT the bad value was.
		r.logger.Warn(
			"deps: dev-fallback wrapper saw non-canonical stored mode value (passing through to manager)",
			"key", key,
			"value", value,
			"error", perr.Error(),
		)
		return value, found, nil
	}
	if parsed != deps.ModeAuto {
		return value, found, nil
	}
	return string(deps.ModeExternal), true, nil
}

// dbConfigReader adapts *db.ConfigRepository to deps/{calibre,ollama}'s
// narrow ConfigReader interface. ErrNotFound from the repo translates to
// found=false; any other error propagates so the manager surfaces a
// clear Health.Reason instead of silently misreporting.
type dbConfigReader struct {
	repo *db.ConfigRepository
}

func newDBConfigReader(repo *db.ConfigRepository) *dbConfigReader {
	return &dbConfigReader{repo: repo}
}

func (r *dbConfigReader) Get(ctx context.Context, key string) (string, bool, error) {
	row, err := r.repo.Get(ctx, key)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading config %q: %w", key, err)
	}
	if row == nil {
		return "", false, nil
	}
	return row.Value, true, nil
}

// Set exists to satisfy the configReader interface. The dev fallback
// path never invokes it (the override is purely runtime); production
// writers go through *db.ConfigRepository directly via dedicated
// admin handlers, never through the per-dep manager wiring.
func (r *dbConfigReader) Set(ctx context.Context, key, value string) error {
	return r.repo.Set(ctx, key, value)
}

// calibreBinaryProbe satisfies deps/calibre.BinaryProbe by spawning
// `calibredb version` against the operator-configured path. The path is
// resolved per-probe via dep.calibre.binary_path so changes from the
// Settings UI take effect without a restart.
type calibreBinaryProbe struct {
	read func(ctx context.Context, key string) (string, bool, error)
}

func newCalibreBinaryProbe(read func(ctx context.Context, key string) (string, bool, error)) *calibreBinaryProbe {
	return &calibreBinaryProbe{read: read}
}

// IsAvailable runs `calibredb version` against the configured binary
// path (or PATH if unset). The bool reports availability; the version
// string is unused by this probe and is always empty.
func (p *calibreBinaryProbe) IsAvailable(ctx context.Context) (bool, string, error) {
	binPath := ""
	if p.read != nil {
		v, found, err := p.read(ctx, depscalibre.BinaryPathKey)
		if err != nil {
			return false, "", err
		}
		if found {
			binPath = strings.TrimSpace(v)
		}
	}
	w := calibre.NewWriter("")
	if binPath != "" {
		w.SetBinaryPath(binPath)
	}
	ok, err := w.IsAvailable(ctx)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "", nil
	}
	return true, "", nil
}

// ollamaHTTPProbe satisfies deps/ollama.HTTPProbe via a stateless GET
// against {baseURL}/api/tags. The probe never reuses an *llm.Client (the
// existing client binds baseURL at construction; the manager hands us a
// per-request URL).
type ollamaHTTPProbe struct {
	httpClient *http.Client
}

func newOllamaHTTPProbe(timeout time.Duration) *ollamaHTTPProbe {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &ollamaHTTPProbe{
		// Tag this probe's outbound spans with provider="ollama" so the
		// availability check shows up alongside the regular llm/ollama.go
		// client traffic in the dashboard's per-provider drill-down. The
		// llm package already adopts NewProviderClient with the same name;
		// keeping the tag consistent here means the probe's GET /api/tags
		// pings join the same provider bucket as the inference traffic.
		httpClient: observability.NewProviderClientWithTimeout("ollama", nil, timeout),
	}
}

// IsAvailable does a one-shot GET on /api/tags and returns true on 2xx.
// The endpoint is the cheapest "is Ollama running" probe; full-model-list
// payloads are discarded.
func (p *ollamaHTTPProbe) IsAvailable(ctx context.Context, baseURL string) (bool, error) {
	if strings.TrimSpace(baseURL) == "" {
		return false, errors.New("baseURL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/tags", nil)
	if err != nil {
		return false, fmt.Errorf("building Ollama probe request: %w", err)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("ollama probe to %q: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("ollama probe to %q returned status %d", baseURL, resp.StatusCode)
	}
	return true, nil
}

// supervisorSocketPath returns the operator-configured socket path or
// the canonical default. Centralized here so the wiring code, the wizard
// pre-flight surface, and any future RPC client share one source.
func supervisorSocketPath() string {
	if v := strings.TrimSpace(os.Getenv(supervisorSocketEnv)); v != "" {
		return v
	}
	return defaultSupervisorSocketPath
}

func ollamaBaseURLResolver(fallback string, readConfigValue func(key string) (string, bool)) func(context.Context) string {
	devFallback := devFallbackEnabled()
	return func(ctx context.Context) string {
		if readConfigValue != nil {
			if raw, ok := readConfigValue(depsollama.EnabledKey); ok && !strings.EqualFold(strings.TrimSpace(raw), "true") {
				return fallback
			}
		}
		mode := deps.ModeAuto
		if readConfigValue != nil {
			if raw, ok := readConfigValue(depsollama.ModeKey); ok && strings.TrimSpace(raw) != "" {
				parsed, err := deps.ParseMode(raw)
				if err != nil {
					return fallback
				}
				mode = parsed
			} else if devFallback {
				mode = deps.ModeExternal
			}
		}
		if devFallback && mode == deps.ModeAuto {
			mode = deps.ModeExternal
		}
		if mode == deps.ModeExternal {
			if readConfigValue != nil {
				if url, ok := readConfigValue(depsollama.URLKey); ok && strings.TrimSpace(url) != "" {
					return url
				}
			}
			return fallback
		}
		client := supervisor.NewClient(supervisorSocketPath(), 5*time.Second)
		resp, err := client.Status(ctx, depsollama.DepID)
		if err != nil || !resp.Running || strings.TrimSpace(resp.Endpoint) == "" {
			return fallback
		}
		return resp.Endpoint
	}
}

// registerDependencyManagers builds the supervisor.Client and registers
// the Calibre + Ollama managers on reg. Errors are wrapped per dep so
// startup logs identify which manager failed; the caller is expected to
// log-and-continue since dep failures must not abort server boot
// (per the plan: "each dep failure is non-fatal").
//
// When LIT_LEDGER_DEPS_DEV_FALLBACK is truthy the registered managers
// see auto-mode reads rewritten to external (see devFallbackConfigReader).
// The override is purely runtime — the underlying app_config table is
// never mutated, so the operator's persisted configuration is preserved
// across the dev session.
func registerDependencyManagers(reg *deps.Registry, configRepo *db.ConfigRepository, logger *slog.Logger) []error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	baseReader := newDBConfigReader(configRepo)
	cfgReader := newDevFallbackConfigReader(baseReader, []string{
		depscalibre.ModeKey,
		depsollama.ModeKey,
	}, logger)
	if cfgReader.enabled {
		// Operator-visible breadcrumb: a structured log line at startup
		// is the difference between a baffled "why is auto-mode broken"
		// debug session and an obvious "oh, my dev script set the env
		// var". slog ensures OTLP routing — fmt.Fprintf to stderr would
		// bypass the structured pipeline and never reach trace context.
		logger.Info(
			"deps: dev fallback active — forcing dep.<id>.mode=external for this process (no persistence)",
			"env", depsDevFallbackEnv,
		)
	}
	// Match the reconciler's cold-pull budget. A first-run Ollama or
	// Calibre image pull can legitimately exceed the historical 30s RPC
	// timeout; using a shorter client timeout defeats the reconciler's
	// 5-minute EnsureRunning deadline before Docker can finish pulling.
	supClient := supervisor.NewClient(supervisorSocketPath(), 5*time.Minute)

	calibreMgr := depscalibre.New(
		cfgReader,
		supClient,
		newCalibreBinaryProbe(cfgReader.Get),
	)
	ollamaMgr := depsollama.New(
		cfgReader,
		supClient,
		newOllamaHTTPProbe(2*time.Second),
	)

	var errs []error
	if err := reg.Register(calibreMgr); err != nil {
		errs = append(errs, fmt.Errorf("registering calibre dep manager: %w", err))
	}
	if err := reg.Register(ollamaMgr); err != nil {
		errs = append(errs, fmt.Errorf("registering ollama dep manager: %w", err))
	}
	return errs
}
