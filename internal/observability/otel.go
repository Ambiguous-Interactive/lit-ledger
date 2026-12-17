// Package observability initializes OpenTelemetry providers (traces, metrics,
// and logs) with two parallel exporters: OTLP HTTP shipping to the bundled
// Grafana LGTM collector and an in-memory ring buffer powering the in-app
// observability dashboard.
//
// The package is self-contained: nothing here reads slog.Default(), no
// init() functions run, and Init can succeed even when the OTLP endpoint is
// unreachable by degrading to ring-buffer-only mode (or when
// Config.OTLPEnabled=false). Callers obtain a [*Providers] bundle plus a
// single shutdown function that flushes and closes every component
// idempotently.
//
// # Environment variables
//
//   - LIT_LEDGER_OTEL_SERVICE_NAME — overrides the service.name resource
//     attribute (default: "lit-ledger").
//   - LIT_LEDGER_OTEL_SERVICE_VERSION — sets the service.version resource
//     attribute when present (no default).
//   - LIT_LEDGER_ENV — sets deployment.environment (default: "production").
//   - LIT_LEDGER_OTEL_BUNDLED — "true"/"false" toggle for OTLP export
//     (default: true).
//   - LIT_LEDGER_OTEL_RING_CAPACITY — per-kind ring-buffer capacity
//     (default: 1000). Malformed values fall back to the default and emit a
//     single os.Stderr warning at config-build time.
//   - OTEL_EXPORTER_OTLP_ENDPOINT — OTLP HTTP endpoint URL. Validated by
//     Init: an empty/scheme-less/host-less value rejects Init with a wrapped
//     error. When unset, NewConfigFromEnv picks a runtime-aware default:
//     Docker/compose endpoint inside containers and localhost on host-native
//     runs.
//   - LIT_LEDGER_OTEL_TRACE_RATIO — ParentBased/TraceIDRatioBased sample
//     ratio in [0, 1] (default: 1.0). Malformed values fall back and emit a
//     warning at config-build time.
//   - LIT_LEDGER_LOG_LEVEL — minimum slog level for the bridge logger:
//     DEBUG / INFO / WARN / ERROR, or any signed integer in slog.Level
//     range (default: INFO). The level gate sits above the otelslog
//     handler so DEBUG firehose can no longer saturate the OTLP pipeline.
package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	otelmetric "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

// Default values applied by [NewConfigFromEnv] when an environment variable
// is unset, empty, or invalid. Default [Config.FlushInterval] is 5s in
// production; tests override it to 50ms via [Config.FlushInterval] to keep
// batch-flush waits short.
const (
	DefaultServiceName      = "lit-ledger"
	DefaultOTLPEndpoint     = "http://lit-ledger-otel:4318"
	DefaultHostOTLPEndpoint = "http://127.0.0.1:4318"
	DefaultEnvironment      = "production"
	DefaultRingCapacity     = 1000
	DefaultFlushInterval    = 5 * time.Second
	DefaultTraceRatio       = 1.0
	DefaultLogQueueSize     = 2048
	DefaultLogLevel         = slog.LevelInfo
)

const (
	defaultOTLPPreflightTimeout = 1 * time.Second
	defaultOTELSDKErrorCooldown = 30 * time.Second
	defaultOTELSDKErrorMaxKeys  = 256
	maxOTELSDKErrorKeyLength    = 240
)

var (
	otelSDKErrorUUIDRe = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)
	otelSDKErrorHexRe  = regexp.MustCompile(`(?i)\b0x[0-9a-f]+\b`)
	otelSDKErrorNumRe  = regexp.MustCompile(`\d+`)
)

// Environment variable names read by [NewConfigFromEnv].
const (
	envServiceName    = "LIT_LEDGER_OTEL_SERVICE_NAME"
	envServiceVersion = "LIT_LEDGER_OTEL_SERVICE_VERSION"
	envOTLPEndpoint   = "OTEL_EXPORTER_OTLP_ENDPOINT"
	envOTLPBundled    = "LIT_LEDGER_OTEL_BUNDLED"
	envRingCapacity   = "LIT_LEDGER_OTEL_RING_CAPACITY"
	envEnvironment    = "LIT_LEDGER_ENV"
	envTraceRatio     = "LIT_LEDGER_OTEL_TRACE_RATIO"
	envLogLevel       = "LIT_LEDGER_LOG_LEVEL"
)

// Config is the immutable input to [Init]. Construct it via
// [NewConfigFromEnv] for production wiring, or build one directly in tests.
//
// FlushInterval controls the batch flush cadence for traces and logs. In
// production the 5s default keeps OTLP traffic batched; tests should pass a
// short interval (e.g. 50 * time.Millisecond) so spans appear in the ring
// buffer within a single test scope.
//
// TraceRatio is the head-sampling ratio applied via ParentBased(
// TraceIDRatioBased(ratio)). 0 disables sampling entirely; 1.0 keeps
// everything (the default). LogLevel is the minimum slog level forwarded
// through the otelslog bridge handler.
type Config struct {
	ServiceName    string
	ServiceVersion string
	Environment    string
	OTLPEndpoint   string
	// RingCapacity is the legacy one-size-fits-all per-kind capacity. When
	// > 0 it overrides every per-kind capacity (set by
	// LIT_LEDGER_OTEL_RING_CAPACITY) — this is the operator's "I know what
	// I want, apply it everywhere" knob. When 0 or unset, [Init] picks the
	// per-kind defaults from [ringbuf.DefaultCapacities] which gives logs
	// a deeper ring (5000) than spans/metrics/events (1000) so the
	// dashboard's log stream retains useful incident context without
	// blowing up the trace ring's footprint.
	RingCapacity int
	OTLPEnabled  bool
	// OTLPEndpointExplicit captures whether OTLPEndpoint came from an
	// explicit OTEL_EXPORTER_OTLP_ENDPOINT env value (true) versus the
	// runtime-aware default that NewConfigFromEnv synthesises (false).
	// The flag drives the unreachable-startup log severity: an
	// operator-supplied endpoint that fails preflight stays WARN
	// (operator opted in; their collector is down), while a defaulted
	// endpoint demotes to INFO so the noise floor for opt-out
	// deployments is quiet (log noise here was the symptom of the
	// dev-startup WARN the bundled-OTEL hard-prereq fix targets).
	OTLPEndpointExplicit bool
	FlushInterval        time.Duration
	TraceRatio           float64
	LogLevel             slog.Level
}

// NewConfigFromEnv reads observability configuration from process
// environment variables, applying documented defaults for unset values and
// clamping invalid values rather than rejecting them. The returned Config is
// always usable; malformed inputs emit a single diagnostic line on
// os.Stderr and fall back to the default.
func NewConfigFromEnv() Config {
	otlpEndpoint, otlpEndpointExplicit := nonEmptyTrimmedEnv(envOTLPEndpoint)
	if !otlpEndpointExplicit {
		otlpEndpoint = DefaultOTLPEndpoint
	}
	otlpEndpoint = resolveOTLPEndpointForRuntime(otlpEndpoint, otlpEndpointExplicit, detectContainerRuntime())

	cfg := Config{
		ServiceName:    envOrDefault(envServiceName, DefaultServiceName),
		ServiceVersion: os.Getenv(envServiceVersion),
		Environment:    envOrDefault(envEnvironment, DefaultEnvironment),
		OTLPEndpoint:   otlpEndpoint,
		// RingCapacity stays 0 by default so [Init] picks the per-kind
		// defaults (logs 5000, spans/metrics/events 1000). The env var
		// below remains the override-everything escape hatch.
		RingCapacity:         0,
		OTLPEnabled:          parseLitLedgerBool(envOTLPBundled, os.Getenv(envOTLPBundled), true),
		OTLPEndpointExplicit: otlpEndpointExplicit,
		FlushInterval:        DefaultFlushInterval,
		TraceRatio:           DefaultTraceRatio,
		LogLevel:             DefaultLogLevel,
	}
	if raw := strings.TrimSpace(os.Getenv(envRingCapacity)); raw != "" {
		parsed, err := strconv.Atoi(raw)
		switch {
		case err != nil:
			warnEnv(envRingCapacity, raw, fmt.Sprintf("not an integer: %v", err))
		case parsed <= 0:
			warnEnv(envRingCapacity, raw, "must be > 0")
		default:
			cfg.RingCapacity = parsed
		}
	}
	if raw := strings.TrimSpace(os.Getenv(envTraceRatio)); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		switch {
		case err != nil:
			warnEnv(envTraceRatio, raw, fmt.Sprintf("not a float: %v", err))
		case parsed < 0 || parsed > 1:
			warnEnv(envTraceRatio, raw, "must be in [0, 1]")
		default:
			cfg.TraceRatio = parsed
		}
	}
	if raw := strings.TrimSpace(os.Getenv(envLogLevel)); raw != "" {
		if lvl, ok := parseLogLevel(raw); ok {
			cfg.LogLevel = lvl
		} else {
			warnEnv(envLogLevel, raw, "expected DEBUG/INFO/WARN/ERROR or signed integer")
		}
	}
	return cfg
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func nonEmptyTrimmedEnv(key string) (string, bool) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

func resolveOTLPEndpointForRuntime(endpoint string, explicit bool, inContainer bool) string {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		trimmed = DefaultOTLPEndpoint
	}
	if explicit {
		return trimmed
	}
	if inContainer {
		return trimmed
	}
	if trimmed == DefaultOTLPEndpoint {
		return DefaultHostOTLPEndpoint
	}
	return trimmed
}

func detectContainerRuntime() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_HOST")) != "" {
		return true
	}
	if strings.TrimSpace(os.Getenv("container")) != "" {
		return true
	}
	cgroup, err := os.ReadFile("/proc/1/cgroup")
	if err != nil {
		return false
	}
	content := strings.ToLower(string(cgroup))
	for _, marker := range []string{"docker", "containerd", "kubepods", "podman"} {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

// litLedgerBoolTruthy is the canonical truthy set accepted by every
// LIT_LEDGER_* boolean env var. Mirrored verbatim by the shell helper
// scripts/lib/otel-bundled-env.sh::is_truthy_bool so the launcher
// wrappers (scripts/dev.sh, scripts/dev-deps-up.sh) and the in-process
// observability config agree on what "yes" means. A divergence here
// caused a silent regression where shell skipped collector startup but
// the Go runtime fell back to default true and tried to export to a
// never-started collector. Bool-env contract test pins both sides.
var litLedgerBoolTruthy = []string{"1", "true", "t", "yes", "y", "on"}

// litLedgerBoolFalsy is the canonical falsy set; same divergence-pin
// rationale as litLedgerBoolTruthy.
var litLedgerBoolFalsy = []string{"0", "false", "f", "no", "n", "off"}

var litLedgerBoolWarnOnce sync.Map

// parseLitLedgerBool parses a LIT_LEDGER_* boolean env value with the
// truthy/falsy alias set documented in litLedgerBoolTruthy /
// litLedgerBoolFalsy. Whitespace-trimmed, case-insensitive. Empty
// string returns fallback. Unknown values return fallback after
// emitting one stderr WARN per (envName, raw) pair so an operator typo
// is visible without flooding logs on hot env reads.
func parseLitLedgerBool(envName, raw string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return fallback
	}
	for _, t := range litLedgerBoolTruthy {
		if v == t {
			return true
		}
	}
	for _, f := range litLedgerBoolFalsy {
		if v == f {
			return false
		}
	}
	key := envName + "=" + v
	if _, loaded := litLedgerBoolWarnOnce.LoadOrStore(key, struct{}{}); !loaded {
		warnEnv(envName, raw, "unrecognised boolean; expected one of "+
			strings.Join(litLedgerBoolTruthy, "/")+" (truthy) or "+
			strings.Join(litLedgerBoolFalsy, "/")+" (falsy)")
	}
	return fallback
}

// parseLogLevel accepts DEBUG/INFO/WARN/ERROR (case-insensitive) plus signed
// integers in slog.Level range so operators can dial below DEBUG.
func parseLogLevel(raw string) (slog.Level, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DEBUG":
		return slog.LevelDebug, true
	case "INFO":
		return slog.LevelInfo, true
	case "WARN", "WARNING":
		return slog.LevelWarn, true
	case "ERROR":
		return slog.LevelError, true
	}
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		return slog.Level(n), true
	}
	return 0, false
}

// warnEnv prints a single diagnostic line to os.Stderr at config-build time.
// The init pipeline isn't up yet, so structured logging is unavailable —
// the writer that's universally available is os.Stderr.
func warnEnv(name, raw, reason string) {
	fmt.Fprintf(os.Stderr, "observability: env %s=%q ignored (%s); using default\n", name, raw, reason)
}

// Providers bundles the OpenTelemetry provider instances configured by
// [Init] alongside the in-process ring buffer and a process-wide
// [*slog.Logger] backed by the OpenTelemetry log bridge. Callers should pass
// the providers into service constructors instead of consulting any global
// state (e.g. [slog.Default]) so logs/spans/metrics flow through the
// configured pipeline.
type Providers struct {
	Tracer oteltrace.TracerProvider
	Meter  otelmetric.MeterProvider
	Logger otellog.LoggerProvider
	Ring   *ringbuf.Ring
	Slog   *slog.Logger
}

// Init constructs OpenTelemetry providers and a shutdown function. The
// returned shutdown function flushes pending data and closes every component
// in reverse construction order. It is safe to call concurrently and is
// idempotent: subsequent calls return the same result without performing work.
//
// On any partial-init failure, Init runs the shutdown function and returns
// the joined error so callers do not have to clean up dangling resources.
//
// When cfg.OTLPEnabled is false, no network calls are attempted; the ring
// exporter alone backs every signal kind so the in-app dashboard remains
// usable in air-gapped or local-development scenarios.
//
// Init validates cfg.OTLPEndpoint when cfg.OTLPEnabled is true: a missing
// scheme or host returns a wrapped error rather than letting the OTLP
// exporters silently retry against localhost:4318 forever. If the endpoint
// is syntactically valid but unreachable at startup, Init logs one warning
// and demotes OTLP export for this process while keeping ring-buffer
// observability enabled.
func Init(ctx context.Context, cfg Config) (*Providers, func(context.Context) error, error) {
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = DefaultFlushInterval
	}
	cfg.TraceRatio = resolveTraceRatio(cfg.TraceRatio)

	otlpStartup, err := resolveOTLPStartup(ctx, cfg, preflightOTLPEndpoint)
	if err != nil {
		return nil, nil, err
	}
	cfg.OTLPEndpoint = otlpStartup.endpoint
	cfg.OTLPEnabled = otlpStartup.enabled

	res, err := newResource(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("building resource: %w", err)
	}

	ring := ringbuf.NewWithCapacities(resolveRingCapacities(cfg.RingCapacity))
	shutdownFns := newShutdownChain()

	tracerProvider, err := buildTracerProvider(ctx, cfg, res, ring, shutdownFns)
	if err != nil {
		return nil, nil, joinErrAfterShutdown(shutdownFns, err)
	}

	meterProvider, err := buildMeterProvider(ctx, cfg, res, ring, shutdownFns)
	if err != nil {
		return nil, nil, joinErrAfterShutdown(shutdownFns, err)
	}

	loggerProvider, err := buildLoggerProvider(ctx, cfg, res, ring, shutdownFns)
	if err != nil {
		return nil, nil, joinErrAfterShutdown(shutdownFns, err)
	}

	bridge := otelslog.NewHandler(
		cfg.ServiceName,
		otelslog.WithLoggerProvider(loggerProvider),
	)
	// Wrap the otelslog bridge in the activity-attribute overlay so any
	// log record emitted under a [services.WithActivity] ctx
	// automatically picks up the canonical
	// `lit_ledger.activity.{kind,id}` attribute pair. The wrap sits
	// BELOW the level gate so suppressed records skip the (cheap)
	// extractor lookup entirely.
	logger := slog.New(newLevelHandler(cfg.LogLevel, newActivityAttrHandler(bridge)))
	if otlpStartup.preflightErr != nil {
		level := otlpUnreachableSeverity(cfg)
		logger.LogAttrs(ctx, level,
			"OTLP endpoint unreachable at startup; disabling OTLP exporters for this process",
			slog.String("endpoint", cfg.OTLPEndpoint),
			slog.String("error", otlpStartup.preflightErr.Error()),
			slog.Bool("expected", level == slog.LevelInfo),
		)
	}

	// Surface async SDK errors through the configured logger so a broken
	// exporter is observable instead of being dropped on the floor.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(newOTELSDKErrorLimiter(
		logger,
		defaultOTELSDKErrorCooldown,
		defaultOTELSDKErrorMaxKeys,
		time.Now,
	).Handle))

	providers := &Providers{
		Tracer: tracerProvider,
		Meter:  meterProvider,
		Logger: loggerProvider,
		Ring:   ring,
		Slog:   logger,
	}
	return providers, shutdownFns.run, nil
}

// otlpUnreachableSeverity decides what slog.Level the "OTLP endpoint
// unreachable at startup" record emits at. When OTEL_EXPORTER_OTLP_ENDPOINT
// was set explicitly by the operator, preflight failure stays WARN (the
// operator opted in; their collector is down -- they need to know). When
// the endpoint defaulted (env unset) AND it matches one of the known
// runtime-aware defaults, the record demotes to INFO so opt-out
// deployments do not see a startup WARN. Defaulting to INFO only when
// the endpoint also matches a known default keeps the demotion
// load-bearing on "this is the synthesised default" rather than just
// "the env var was unset" -- a third party that constructs Config{}
// directly with a non-default endpoint and OTLPEndpointExplicit=false
// still gets the loud WARN.
func otlpUnreachableSeverity(cfg Config) slog.Level {
	if cfg.OTLPEndpointExplicit {
		return slog.LevelWarn
	}
	endpoint := strings.TrimSpace(cfg.OTLPEndpoint)
	if endpoint == DefaultOTLPEndpoint || endpoint == DefaultHostOTLPEndpoint {
		return slog.LevelInfo
	}
	return slog.LevelWarn
}

type otlpPreflightFunc func(context.Context, string) error

type otlpStartupState struct {
	endpoint     string
	enabled      bool
	preflightErr error
}

func resolveOTLPStartup(ctx context.Context, cfg Config, preflightFn otlpPreflightFunc) (otlpStartupState, error) {
	state := otlpStartupState{
		endpoint: strings.TrimSpace(cfg.OTLPEndpoint),
		enabled:  cfg.OTLPEnabled,
	}
	if !state.enabled {
		return state, nil
	}
	if err := validateOTLPEndpoint(state.endpoint); err != nil {
		return state, fmt.Errorf("validating OTLP endpoint: %w", err)
	}
	if preflightFn == nil {
		preflightFn = preflightOTLPEndpoint
	}
	if err := preflightFn(ctx, state.endpoint); err != nil {
		state.enabled = false
		state.preflightErr = err
	}
	return state, nil
}

// validateOTLPEndpoint requires a scheme and host so the otlp*http
// exporters cannot silently fall back to localhost:4318 on a typo.
func validateOTLPEndpoint(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("OTLP endpoint is empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("parse %q: %w", trimmed, err)
	}
	if parsed.Scheme == "" {
		return fmt.Errorf("OTLP endpoint %q is missing a scheme (e.g. http:// or https://)", trimmed)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("OTLP endpoint %q has unsupported scheme %q (expected http or https)", trimmed, parsed.Scheme)
	}
	if parsed.Host == "" {
		return fmt.Errorf("OTLP endpoint %q is missing a host", trimmed)
	}
	return nil
}

func otlpSignalEndpoint(base string, signalPath string) string {
	trimmed := strings.TrimSpace(base)
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	cleanSignal := "/" + strings.Trim(strings.TrimSpace(signalPath), "/")
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		parsed.Path = cleanSignal
	} else if strings.HasSuffix(path, cleanSignal) {
		parsed.Path = path
	} else if strings.HasSuffix(path, "/v1/traces") ||
		strings.HasSuffix(path, "/v1/metrics") ||
		strings.HasSuffix(path, "/v1/logs") {
		parsed.Path = strings.TrimSuffix(path, path[strings.LastIndex(path, "/v1/"):]) + cleanSignal
	} else {
		parsed.Path = path + cleanSignal
	}
	return parsed.String()
}

func preflightOTLPEndpoint(ctx context.Context, endpoint string) error {
	trimmed := strings.TrimSpace(endpoint)
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("parse %q: %w", endpoint, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported scheme %q", parsed.Scheme)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, defaultOTLPPreflightTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, trimmed, nil)
	if err != nil {
		return fmt.Errorf("build preflight request: %w", err)
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: defaultOTLPPreflightTimeout}).DialContext,
		TLSHandshakeTimeout:   defaultOTLPPreflightTimeout,
		ResponseHeaderTimeout: defaultOTLPPreflightTimeout,
		DisableKeepAlives:     true,
	}
	client := &http.Client{Transport: transport}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("HTTP preflight %s: %w", trimmed, err)
	}
	if resp.Body != nil {
		if err := resp.Body.Close(); err != nil {
			return fmt.Errorf("closing preflight response body: %w", err)
		}
	}
	// Any HTTP response proves transport reachability; status codes are
	// endpoint-specific and are validated by exporter retries after startup.
	return nil
}

type otelSDKErrorLimiter struct {
	logger   *slog.Logger
	cooldown time.Duration
	maxKeys  int
	nowFn    func() time.Time

	mu     sync.Mutex
	states map[string]otelSDKErrorState
}

type otelSDKErrorState struct {
	lastLogged time.Time
	lastSeen   time.Time
	suppressed int
}

func newOTELSDKErrorLimiter(logger *slog.Logger, cooldown time.Duration, maxKeys int, nowFn func() time.Time) *otelSDKErrorLimiter {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if cooldown <= 0 {
		cooldown = defaultOTELSDKErrorCooldown
	}
	if maxKeys <= 0 {
		maxKeys = defaultOTELSDKErrorMaxKeys
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &otelSDKErrorLimiter{
		logger:   logger,
		cooldown: cooldown,
		maxKeys:  maxKeys,
		nowFn:    nowFn,
		states:   make(map[string]otelSDKErrorState),
	}
}

func (l *otelSDKErrorLimiter) Handle(handlerErr error) {
	if handlerErr == nil {
		return
	}
	msg := strings.TrimSpace(handlerErr.Error())
	if msg == "" {
		msg = "unknown"
	}
	key := normalizeOTELSDKErrorKey(msg)
	now := l.nowFn()

	l.mu.Lock()
	if _, exists := l.states[key]; !exists {
		l.evictOldestIfNeededLocked()
	}
	state := l.states[key]
	if state.lastLogged.IsZero() || now.Sub(state.lastLogged) >= l.cooldown {
		suppressed := state.suppressed
		state.lastLogged = now
		state.lastSeen = now
		state.suppressed = 0
		l.states[key] = state
		l.mu.Unlock()

		attrs := []any{slog.String("error", msg)}
		if key != msg {
			attrs = append(attrs, slog.String("error_key", key))
		}
		if suppressed > 0 {
			attrs = append(attrs,
				slog.Int("suppressed", suppressed),
				slog.Duration("cooldown", l.cooldown),
			)
		}
		l.logger.Error("otel SDK error", attrs...)
		return
	}

	state.suppressed++
	state.lastSeen = now
	l.states[key] = state
	l.mu.Unlock()
}

func (l *otelSDKErrorLimiter) evictOldestIfNeededLocked() {
	if l.maxKeys <= 0 || len(l.states) < l.maxKeys {
		return
	}

	var (
		oldestKey  string
		oldestAt   time.Time
		haveOldest bool
	)
	for key, state := range l.states {
		seenAt := state.lastSeen
		if seenAt.IsZero() {
			seenAt = state.lastLogged
		}
		if !haveOldest || seenAt.Before(oldestAt) {
			haveOldest = true
			oldestKey = key
			oldestAt = seenAt
		}
	}
	if haveOldest {
		delete(l.states, oldestKey)
	}
}

func normalizeOTELSDKErrorKey(msg string) string {
	normalized := strings.ToLower(strings.TrimSpace(msg))
	if normalized == "" {
		return "unknown"
	}
	normalized = otelSDKErrorUUIDRe.ReplaceAllString(normalized, "<uuid>")
	normalized = otelSDKErrorHexRe.ReplaceAllString(normalized, "<hex>")
	normalized = otelSDKErrorNumRe.ReplaceAllString(normalized, "<num>")
	normalized = strings.Join(strings.Fields(normalized), " ")
	if normalized == "" {
		return "unknown"
	}
	if len(normalized) > maxOTELSDKErrorKeyLength {
		normalized = normalized[:maxOTELSDKErrorKeyLength]
	}
	return normalized
}

func resolveTraceRatio(raw float64) float64 {
	if raw < 0 || raw > 1 {
		return DefaultTraceRatio
	}
	return raw
}

// resolveRingCapacities folds the legacy single-knob [Config.RingCapacity]
// into the per-kind [ringbuf.Capacities] struct.
//
//   - When override > 0: every kind uses override (preserves the
//     LIT_LEDGER_OTEL_RING_CAPACITY operator escape hatch verbatim — an
//     env-set 8000 produces an 8000-deep ring for every kind, not just
//     logs).
//   - When override == 0: each kind uses its production default (logs
//     5000, spans/metrics/events 1000) so the dashboard's multi-severity
//     log stream retains five times the historical context without
//     bloating the span/metric/event rings the operator usually does NOT
//     want deeper.
func resolveRingCapacities(override int) ringbuf.Capacities {
	if override > 0 {
		return ringbuf.Capacities{
			Spans:   override,
			Logs:    override,
			Metrics: override,
			Events:  override,
		}
	}
	return ringbuf.DefaultCapacities()
}

// levelHandler gates a downstream slog.Handler by a minimum level so the
// otelslog bridge — which is unconditionally Enabled — does not flood the
// OTLP pipeline at DEBUG.
type levelHandler struct {
	level slog.Level
	inner slog.Handler
}

func newLevelHandler(level slog.Level, inner slog.Handler) *levelHandler {
	return &levelHandler{level: level, inner: inner}
}

func (h *levelHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= h.level && h.inner.Enabled(ctx, level)
}

func (h *levelHandler) Handle(ctx context.Context, record slog.Record) error {
	return h.inner.Handle(ctx, record)
}

func (h *levelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &levelHandler{level: h.level, inner: h.inner.WithAttrs(attrs)}
}

func (h *levelHandler) WithGroup(name string) slog.Handler {
	return &levelHandler{level: h.level, inner: h.inner.WithGroup(name)}
}

// shutdownChain accumulates per-component shutdown closures. They run in LIFO
// order: log/meter/trace providers shut down before any underlying exporter
// they own, matching the SDK contracts. A sync.Once guard makes [run]
// idempotent.
type shutdownChain struct {
	mu     sync.Mutex
	fns    []func(context.Context) error
	once   sync.Once
	runErr error
}

func newShutdownChain() *shutdownChain {
	return &shutdownChain{}
}

// add registers fn to be invoked by [run]. Registration order is preserved;
// [run] iterates in reverse so providers shut down before the exporters they
// own.
func (c *shutdownChain) add(fn func(context.Context) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fns = append(c.fns, fn)
}

func (c *shutdownChain) run(ctx context.Context) error {
	c.once.Do(func() {
		c.mu.Lock()
		fns := c.fns
		c.fns = nil
		c.mu.Unlock()

		var joined error
		for i := len(fns) - 1; i >= 0; i-- {
			if err := fns[i](ctx); err != nil {
				joined = errors.Join(joined, err)
			}
		}
		c.runErr = joined
	})
	return c.runErr
}

func joinErrAfterShutdown(c *shutdownChain, base error) error {
	if shutdownErr := c.run(context.Background()); shutdownErr != nil {
		return errors.Join(base, shutdownErr)
	}
	return base
}

func newResource(ctx context.Context, cfg Config) (*resource.Resource, error) {
	attrs := []attribute.KeyValue{
		attribute.String("service.name", cfg.ServiceName),
		attribute.String("deployment.environment", cfg.Environment),
	}
	if cfg.ServiceVersion != "" {
		attrs = append(attrs, attribute.String("service.version", cfg.ServiceVersion))
	}
	res, err := resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithProcess(),
		resource.WithHost(),
		resource.WithAttributes(attrs...),
	)
	// resource.ErrPartialResource means at least one detector reported a
	// partial source; the returned resource is still usable. Only fail on
	// hard errors.
	if err != nil && !errors.Is(err, resource.ErrPartialResource) {
		return nil, err
	}
	return res, nil
}

func buildTracerProvider(
	ctx context.Context,
	cfg Config,
	res *resource.Resource,
	ring *ringbuf.Ring,
	shutdown *shutdownChain,
) (*sdktrace.TracerProvider, error) {
	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.TraceRatio))),
	}

	ringExp := newRingSpanExporter(ring)
	shutdown.add(ringExp.Shutdown)
	opts = append(opts, sdktrace.WithBatcher(ringExp,
		sdktrace.WithBatchTimeout(cfg.FlushInterval),
	))

	if cfg.OTLPEnabled {
		endpoint := otlpSignalEndpoint(cfg.OTLPEndpoint, "v1/traces")
		otlpExp, err := otlptracehttp.New(ctx,
			otlptracehttp.WithEndpointURL(endpoint),
		)
		if err != nil {
			return nil, fmt.Errorf("creating OTLP trace exporter: %w", err)
		}
		shutdown.add(otlpExp.Shutdown)
		opts = append(opts, sdktrace.WithBatcher(otlpExp,
			sdktrace.WithBatchTimeout(cfg.FlushInterval),
		))
	}

	tp := sdktrace.NewTracerProvider(opts...)
	shutdown.add(tp.Shutdown)
	return tp, nil
}

func buildMeterProvider(
	ctx context.Context,
	cfg Config,
	res *resource.Resource,
	ring *ringbuf.Ring,
	shutdown *shutdownChain,
) (*sdkmetric.MeterProvider, error) {
	ringExp := newRingMetricExporter(ring)
	shutdown.add(ringExp.Shutdown)
	ringReader := sdkmetric.NewPeriodicReader(ringExp,
		sdkmetric.WithInterval(cfg.FlushInterval),
	)
	opts := []sdkmetric.Option{
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(ringReader),
	}

	if cfg.OTLPEnabled {
		endpoint := otlpSignalEndpoint(cfg.OTLPEndpoint, "v1/metrics")
		otlpExp, err := otlpmetrichttp.New(ctx,
			otlpmetrichttp.WithEndpointURL(endpoint),
		)
		if err != nil {
			return nil, fmt.Errorf("creating OTLP metric exporter: %w", err)
		}
		shutdown.add(otlpExp.Shutdown)
		opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(otlpExp,
			sdkmetric.WithInterval(cfg.FlushInterval),
		)))
	}

	mp := sdkmetric.NewMeterProvider(opts...)
	shutdown.add(mp.Shutdown)
	return mp, nil
}

func buildLoggerProvider(
	ctx context.Context,
	cfg Config,
	res *resource.Resource,
	ring *ringbuf.Ring,
	shutdown *shutdownChain,
) (*log.LoggerProvider, error) {
	// The log SDK does not yet ship a sampling processor; sampling for INFO
	// and below would attach here once available. Until then the bridge
	// handler's level gate plus the batch processor's queue limits provide
	// back-pressure protection on the hot path.
	opts := []log.LoggerProviderOption{
		log.WithResource(res),
	}

	ringExp := newRingLogExporter(ring)
	shutdown.add(ringExp.Shutdown)
	ringProc := log.NewBatchProcessor(ringExp,
		log.WithExportInterval(cfg.FlushInterval),
		log.WithMaxQueueSize(DefaultLogQueueSize),
	)
	shutdown.add(ringProc.Shutdown)
	opts = append(opts, log.WithProcessor(ringProc))

	if cfg.OTLPEnabled {
		endpoint := otlpSignalEndpoint(cfg.OTLPEndpoint, "v1/logs")
		otlpExp, err := otlploghttp.New(ctx,
			otlploghttp.WithEndpointURL(endpoint),
		)
		if err != nil {
			return nil, fmt.Errorf("creating OTLP log exporter: %w", err)
		}
		shutdown.add(otlpExp.Shutdown)
		otlpProc := log.NewBatchProcessor(otlpExp,
			log.WithExportInterval(cfg.FlushInterval),
			log.WithMaxQueueSize(DefaultLogQueueSize),
		)
		shutdown.add(otlpProc.Shutdown)
		opts = append(opts, log.WithProcessor(otlpProc))
	}

	lp := log.NewLoggerProvider(opts...)
	shutdown.add(lp.Shutdown)
	return lp, nil
}
