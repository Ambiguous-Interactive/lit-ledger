package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewConfigFromEnv_Defaults(t *testing.T) {
	t.Setenv(envServiceName, "")
	t.Setenv(envServiceVersion, "")
	t.Setenv(envOTLPEndpoint, "")
	t.Setenv(envOTLPBundled, "")
	t.Setenv(envRingCapacity, "")
	t.Setenv(envEnvironment, "")

	cfg := NewConfigFromEnv()
	if cfg.ServiceName != DefaultServiceName {
		t.Fatalf("ServiceName = %q, want %q", cfg.ServiceName, DefaultServiceName)
	}
	wantEndpoint := resolveOTLPEndpointForRuntime(DefaultOTLPEndpoint, false, detectContainerRuntime())
	if cfg.OTLPEndpoint != wantEndpoint {
		t.Fatalf("OTLPEndpoint = %q, want %q", cfg.OTLPEndpoint, wantEndpoint)
	}
	if cfg.Environment != DefaultEnvironment {
		t.Fatalf("Environment = %q, want %q", cfg.Environment, DefaultEnvironment)
	}
	// With per-kind capacities (Wave 2 stream C), the default Config has
	// RingCapacity=0 — Init reads that as "use the per-kind defaults"
	// (logs 5000, spans/metrics/events 1000) instead of forcing every
	// kind to share one number.
	if cfg.RingCapacity != 0 {
		t.Fatalf("RingCapacity = %d, want 0 (per-kind defaults applied at Init time)", cfg.RingCapacity)
	}
	if !cfg.OTLPEnabled {
		t.Fatalf("OTLPEnabled = false, want true (default)")
	}
	if cfg.FlushInterval != DefaultFlushInterval {
		t.Fatalf("FlushInterval = %v, want %v", cfg.FlushInterval, DefaultFlushInterval)
	}
	if cfg.TraceRatio != DefaultTraceRatio {
		t.Fatalf("TraceRatio = %v, want %v", cfg.TraceRatio, DefaultTraceRatio)
	}
}

func TestNewConfigFromEnv_OverridesAndClamps(t *testing.T) {
	t.Setenv(envServiceName, "custom-svc")
	t.Setenv(envServiceVersion, "1.2.3")
	t.Setenv(envOTLPEndpoint, "http://example:4318")
	t.Setenv(envOTLPBundled, "false")
	t.Setenv(envRingCapacity, "garbage")
	t.Setenv(envEnvironment, "staging")

	cfg := NewConfigFromEnv()
	if cfg.ServiceName != "custom-svc" {
		t.Fatalf("ServiceName = %q", cfg.ServiceName)
	}
	if cfg.ServiceVersion != "1.2.3" {
		t.Fatalf("ServiceVersion = %q", cfg.ServiceVersion)
	}
	if cfg.OTLPEnabled {
		t.Fatalf("OTLPEnabled = true, want false")
	}
	// Garbage env input falls back to the zero-default (Init applies the
	// per-kind defaults). See TestNewConfigFromEnv_Defaults for the
	// rationale.
	if cfg.RingCapacity != 0 {
		t.Fatalf("RingCapacity = %d, want 0 (garbage input falls back to per-kind defaults)", cfg.RingCapacity)
	}
	if cfg.Environment != "staging" {
		t.Fatalf("Environment = %q", cfg.Environment)
	}
}

func TestNewConfigFromEnv_TraceRatioZeroIsExplicit(t *testing.T) {
	t.Setenv(envTraceRatio, "0")

	cfg := NewConfigFromEnv()
	if cfg.TraceRatio != 0 {
		t.Fatalf("TraceRatio = %v, want 0", cfg.TraceRatio)
	}
}

func TestResolveTraceRatio(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  float64
		want float64
	}{
		{name: "zero is preserved", raw: 0, want: 0},
		{name: "valid literal is preserved", raw: 0.25, want: 0.25},
		{name: "negative clamps to default", raw: -1, want: DefaultTraceRatio},
		{name: "greater than one clamps to default", raw: 2, want: DefaultTraceRatio},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveTraceRatio(tc.raw)
			if got != tc.want {
				t.Fatalf("resolveTraceRatio(%v) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestInit_DefaultConfig(t *testing.T) {
	cfg := Config{
		ServiceName:    "test",
		ServiceVersion: "0.0.0",
		Environment:    "test",
		OTLPEndpoint:   "http://127.0.0.1:1",
		RingCapacity:   200,
		OTLPEnabled:    false,
		FlushInterval:  50 * time.Millisecond,
	}
	providers, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init error: %v", err)
	}
	if providers == nil || providers.Tracer == nil || providers.Meter == nil || providers.Logger == nil {
		t.Fatal("Init returned nil providers")
	}
	if providers.Ring == nil {
		t.Fatal("Init returned nil ring")
	}
	if providers.Slog == nil {
		t.Fatal("Init returned nil slog logger")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		t.Fatalf("first shutdown error: %v", err)
	}
	// idempotent
	if err := shutdown(ctx); err != nil {
		t.Fatalf("second shutdown error: %v", err)
	}
}

func TestInit_OTLPDisabledStillRecordsToRing(t *testing.T) {
	cfg := Config{
		ServiceName:   "test",
		Environment:   "test",
		RingCapacity:  200,
		OTLPEnabled:   false,
		FlushInterval: 50 * time.Millisecond,
		TraceRatio:    DefaultTraceRatio,
	}
	providers, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init error: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdown(ctx)
	})

	tracer := providers.Tracer.Tracer("ring-test")
	_, span := tracer.Start(context.Background(), "demo-span")
	span.End()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		spans := providers.Ring.Spans(time.Time{}, 0)
		for _, sp := range spans {
			if sp.Name == "demo-span" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("demo-span never appeared in ring buffer within 3s")
}

func TestInit_DirectConfigTraceRatioZeroDisablesSampling(t *testing.T) {
	cfg := Config{
		ServiceName:   "test",
		Environment:   "test",
		RingCapacity:  200,
		OTLPEnabled:   false,
		FlushInterval: 50 * time.Millisecond,
		TraceRatio:    0,
	}
	providers, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init error: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdown(ctx)
	})

	tracer := providers.Tracer.Tracer("trace-ratio-zero-test")
	_, span := tracer.Start(context.Background(), "suppressed-span")
	span.End()

	deadline := time.Now().Add(600 * time.Millisecond)
	for time.Now().Before(deadline) {
		spans := providers.Ring.Spans(time.Time{}, 0)
		for _, sp := range spans {
			if sp.Name == "suppressed-span" {
				t.Fatal("suppressed-span appeared in ring buffer with TraceRatio=0")
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestInit_ShutdownIsIdempotent(t *testing.T) {
	cfg := Config{
		ServiceName:   "test",
		Environment:   "test",
		RingCapacity:  200,
		OTLPEnabled:   false,
		FlushInterval: 50 * time.Millisecond,
	}
	_, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init error: %v", err)
	}
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := shutdown(ctx); err != nil {
			cancel()
			t.Fatalf("shutdown call %d error: %v", i, err)
		}
		cancel()
	}
}

func TestShutdownChain_RunConcurrentReturnsSameError(t *testing.T) {
	t.Parallel()

	chain := newShutdownChain()
	wantErr := errors.New("shutdown failed")
	release := make(chan struct{})
	var calls atomic.Int32

	chain.add(func(context.Context) error {
		calls.Add(1)
		<-release
		return wantErr
	})

	const workers = 8
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			errs <- chain.run(context.Background())
		}()
	}

	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, wantErr) {
			t.Fatalf("run error = %v, want %v", err, wantErr)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("shutdown function calls = %d, want 1", got)
	}

	if err := chain.run(context.Background()); !errors.Is(err, wantErr) {
		t.Fatalf("subsequent run error = %v, want %v", err, wantErr)
	}
}

func TestResolveOTLPEndpointForRuntimeMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		endpoint    string
		explicit    bool
		inContainer bool
		want        string
	}{
		{
			name:        "host-native with implicit default falls back to localhost",
			endpoint:    DefaultOTLPEndpoint,
			explicit:    false,
			inContainer: false,
			want:        DefaultHostOTLPEndpoint,
		},
		{
			name:        "container runtime keeps compose default endpoint",
			endpoint:    DefaultOTLPEndpoint,
			explicit:    false,
			inContainer: true,
			want:        DefaultOTLPEndpoint,
		},
		{
			name:        "explicit endpoint is never rewritten",
			endpoint:    DefaultOTLPEndpoint,
			explicit:    true,
			inContainer: false,
			want:        DefaultOTLPEndpoint,
		},
		{
			name:        "custom implicit endpoint is preserved",
			endpoint:    "http://collector.internal:4318",
			explicit:    false,
			inContainer: false,
			want:        "http://collector.internal:4318",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveOTLPEndpointForRuntime(tc.endpoint, tc.explicit, tc.inContainer)
			if got != tc.want {
				t.Fatalf("resolveOTLPEndpointForRuntime() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOTLPSignalEndpointAppendsHTTPSignalPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		base       string
		signalPath string
		want       string
	}{
		{
			name:       "root collector endpoint appends logs path",
			base:       "http://127.0.0.1:4318",
			signalPath: "v1/logs",
			want:       "http://127.0.0.1:4318/v1/logs",
		},
		{
			name:       "custom base path appends signal path",
			base:       "https://collector.example.com/otlp",
			signalPath: "/v1/traces",
			want:       "https://collector.example.com/otlp/v1/traces",
		},
		{
			name:       "signal endpoint is preserved",
			base:       "http://collector:4318/v1/metrics",
			signalPath: "v1/metrics",
			want:       "http://collector:4318/v1/metrics",
		},
		{
			name:       "different signal endpoint is rewritten",
			base:       "http://collector:4318/v1/traces",
			signalPath: "v1/logs",
			want:       "http://collector:4318/v1/logs",
		},
		{
			name:       "different signal endpoint under base path is rewritten",
			base:       "http://collector:4318/otel/v1/traces",
			signalPath: "v1/metrics",
			want:       "http://collector:4318/otel/v1/metrics",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := otlpSignalEndpoint(tc.base, tc.signalPath); got != tc.want {
				t.Fatalf("otlpSignalEndpoint() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveOTLPStartup_PreflightFailureDisablesOTLP(t *testing.T) {
	t.Parallel()

	cfg := Config{
		OTLPEnabled:  true,
		OTLPEndpoint: "http://127.0.0.1:4318",
	}
	wantErr := errors.New("dial tcp: no route to host")

	state, err := resolveOTLPStartup(context.Background(), cfg, func(context.Context, string) error {
		return wantErr
	})
	if err != nil {
		t.Fatalf("resolveOTLPStartup error: %v", err)
	}
	if state.enabled {
		t.Fatal("state.enabled = true, want false after preflight failure")
	}
	if !errors.Is(state.preflightErr, wantErr) {
		t.Fatalf("state.preflightErr = %v, want wrapped %v", state.preflightErr, wantErr)
	}
	if state.endpoint != cfg.OTLPEndpoint {
		t.Fatalf("state.endpoint = %q, want %q", state.endpoint, cfg.OTLPEndpoint)
	}
}

func TestInit_OTLPPreflightUnreachableDoesNotFailStartup(t *testing.T) {
	t.Parallel()

	cfg := Config{
		ServiceName:   "test",
		Environment:   "test",
		OTLPEndpoint:  "http://127.0.0.1:1",
		RingCapacity:  200,
		OTLPEnabled:   true,
		FlushInterval: 50 * time.Millisecond,
	}

	providers, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init with unreachable OTLP endpoint should not fail startup, got: %v", err)
	}
	if providers == nil || providers.Ring == nil || providers.Slog == nil {
		t.Fatal("Init returned nil providers for degraded OTLP startup")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		t.Fatalf("shutdown error: %v", err)
	}
}

func TestPreflightOTLPEndpoint_HTTPResponseMeansReachable(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Fatalf("preflight method = %q, want %q", r.Method, http.MethodHead)
		}
		if r.URL.Path != "/v1/traces" {
			t.Fatalf("preflight path = %q, want %q", r.URL.Path, "/v1/traces")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	if err := preflightOTLPEndpoint(context.Background(), server.URL+"/v1/traces"); err != nil {
		t.Fatalf("preflightOTLPEndpoint error: %v", err)
	}
}

func TestPreflightOTLPEndpoint_RespectsCallerTimeout(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := preflightOTLPEndpoint(ctx, server.URL)
	if err == nil {
		t.Fatal("preflightOTLPEndpoint error = nil, want timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("preflight error = %v, want deadline exceeded", err)
	}
}

func TestInit_RejectsMalformedOTLPEndpoint(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
	}{
		{name: "empty", endpoint: ""},
		{name: "scheme-less host", endpoint: "lit-ledger-otel:4318"},
		{name: "unsupported scheme", endpoint: "ftp://collector:4318"},
		{name: "scheme only", endpoint: "http://"},
		{name: "control characters", endpoint: "http://host\x7f"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				ServiceName:   "test",
				Environment:   "test",
				OTLPEndpoint:  tc.endpoint,
				RingCapacity:  200,
				OTLPEnabled:   true,
				FlushInterval: 50 * time.Millisecond,
			}
			_, shutdown, err := Init(context.Background(), cfg)
			if err == nil {
				if shutdown != nil {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					_ = shutdown(ctx)
					cancel()
				}
				t.Fatalf("expected validation error for endpoint %q", tc.endpoint)
			}
			if !strings.Contains(err.Error(), "OTLP endpoint") &&
				!strings.Contains(err.Error(), "validating OTLP endpoint") {
				t.Errorf("error should mention OTLP endpoint; got: %v", err)
			}
		})
	}
}

func TestInit_OTLPEndpointValidationSkippedWhenDisabled(t *testing.T) {
	cfg := Config{
		ServiceName:   "test",
		Environment:   "test",
		OTLPEndpoint:  "not a url",
		RingCapacity:  200,
		OTLPEnabled:   false,
		FlushInterval: 50 * time.Millisecond,
	}
	_, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init with disabled OTLP should ignore endpoint, got: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestOTELSDKErrorLimiter_DedupesWithinCooldown(t *testing.T) {
	t.Parallel()

	captured := &captureHandler{}
	logger := slog.New(captured)
	now := time.Unix(1_700_000_000, 0)
	limiter := newOTELSDKErrorLimiter(logger, time.Second, defaultOTELSDKErrorMaxKeys, func() time.Time {
		return now
	})

	limiter.Handle(errors.New("boom"))
	now = now.Add(100 * time.Millisecond)
	limiter.Handle(errors.New("boom"))
	limiter.Handle(errors.New("other"))
	now = now.Add(2 * time.Second)
	limiter.Handle(errors.New("boom"))

	if len(captured.records) != 3 {
		t.Fatalf("captured %d records, want 3", len(captured.records))
	}
	if captured.records[0].Message != "otel SDK error" || captured.records[2].Message != "otel SDK error" {
		t.Fatalf("unexpected record messages: %q, %q", captured.records[0].Message, captured.records[2].Message)
	}

	firstErr, ok := slogAttrString(captured.records[0], "error")
	if !ok || firstErr != "boom" {
		t.Fatalf("first record error attr = %q (ok=%v), want boom", firstErr, ok)
	}
	if _, ok := slogAttrInt64(captured.records[0], "suppressed"); ok {
		t.Fatal("first record unexpectedly has suppressed attr")
	}

	thirdErr, ok := slogAttrString(captured.records[2], "error")
	if !ok || thirdErr != "boom" {
		t.Fatalf("third record error attr = %q (ok=%v), want boom", thirdErr, ok)
	}
	suppressed, ok := slogAttrInt64(captured.records[2], "suppressed")
	if !ok || suppressed != 1 {
		t.Fatalf("third record suppressed attr = %d (ok=%v), want 1", suppressed, ok)
	}
	cooldown, ok := slogAttrDuration(captured.records[2], "cooldown")
	if !ok || cooldown != time.Second {
		t.Fatalf("third record cooldown attr = %v (ok=%v), want %v", cooldown, ok, time.Second)
	}
}

func TestNormalizeOTELSDKErrorKey_CollapsesDynamicSegments(t *testing.T) {
	t.Parallel()

	a := normalizeOTELSDKErrorKey("Dial tcp 10.10.0.3:4318 request 123e4567-e89b-12d3-a456-426614174000 failed at 0xdeadbeef")
	b := normalizeOTELSDKErrorKey("dial tcp 10.11.0.9:4318 request 123e4567-e89b-12d3-a456-426614174999 failed at 0xfeedcafe")

	if a != b {
		t.Fatalf("normalized keys differ:\nA: %q\nB: %q", a, b)
	}
}

func TestOTELSDKErrorLimiter_BoundsHighCardinalityState(t *testing.T) {
	t.Parallel()

	limiter := newOTELSDKErrorLimiter(slog.New(&captureHandler{}), time.Hour, 4, func() time.Time {
		return time.Unix(1_700_000_000, 0)
	})

	for i := 0; i < 32; i++ {
		kind := string(rune('a' + (i % 26)))
		limiter.Handle(fmt.Errorf("otel exporter %s failure id=%d", kind, i))
	}

	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if got := len(limiter.states); got > 4 {
		t.Fatalf("limiter tracked %d keys, want <= 4", got)
	}
}

func TestOTELSDKErrorLimiter_NormalizedKeyDedupesDifferentIDs(t *testing.T) {
	t.Parallel()

	captured := &captureHandler{}
	now := time.Unix(1_700_000_000, 0)
	limiter := newOTELSDKErrorLimiter(slog.New(captured), time.Second, defaultOTELSDKErrorMaxKeys, func() time.Time {
		return now
	})

	limiter.Handle(errors.New("dial tcp 10.10.0.1:4318: i/o timeout req=12345"))
	limiter.Handle(errors.New("dial tcp 10.10.0.2:4318: i/o timeout req=98765"))
	if len(captured.records) != 1 {
		t.Fatalf("captured %d records, want 1 before cooldown", len(captured.records))
	}

	now = now.Add(2 * time.Second)
	limiter.Handle(errors.New("dial tcp 10.10.0.3:4318: i/o timeout req=67890"))
	if len(captured.records) != 2 {
		t.Fatalf("captured %d records, want 2 after cooldown", len(captured.records))
	}
	suppressed, ok := slogAttrInt64(captured.records[1], "suppressed")
	if !ok || suppressed != 1 {
		t.Fatalf("suppressed = %d (ok=%v), want 1", suppressed, ok)
	}
}

func TestParseLogLevel(t *testing.T) {
	cases := []struct {
		raw    string
		want   slog.Level
		wantOK bool
	}{
		{raw: "DEBUG", want: slog.LevelDebug, wantOK: true},
		{raw: "info", want: slog.LevelInfo, wantOK: true},
		{raw: "Warn", want: slog.LevelWarn, wantOK: true},
		{raw: "warning", want: slog.LevelWarn, wantOK: true},
		{raw: "error", want: slog.LevelError, wantOK: true},
		{raw: "-4", want: slog.LevelDebug, wantOK: true},
		{raw: "8", want: slog.LevelError, wantOK: true},
		{raw: "garbage", wantOK: false},
		{raw: "", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, ok := parseLogLevel(tc.raw)
			if ok != tc.wantOK {
				t.Fatalf("parseLogLevel(%q) ok = %v, want %v", tc.raw, ok, tc.wantOK)
			}
			if ok && got != tc.want {
				t.Fatalf("parseLogLevel(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

// TestLevelHandlerGatesByLevel verifies the wrapper rejects records below
// the configured minimum so the otelslog bridge can no longer flood OTLP
// at DEBUG.
func TestLevelHandlerGatesByLevel(t *testing.T) {
	captured := &captureHandler{}
	gate := newLevelHandler(slog.LevelWarn, captured)

	logger := slog.New(gate)
	logger.Debug("debug-msg")
	logger.Info("info-msg")
	logger.Warn("warn-msg")
	logger.Error("error-msg")

	if len(captured.records) != 2 {
		t.Fatalf("captured %d records, want 2 (warn+error)", len(captured.records))
	}
	if captured.records[0].Message != "warn-msg" || captured.records[1].Message != "error-msg" {
		t.Errorf("captured wrong records: %+v", captured.records)
	}
	if !gate.Enabled(context.Background(), slog.LevelWarn) {
		t.Error("gate.Enabled(WARN) = false, want true")
	}
	if gate.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("gate.Enabled(INFO) = true, want false")
	}
}

func TestLevelHandlerWithAttrsAndGroupPropagate(t *testing.T) {
	captured := &captureHandler{}
	gate := newLevelHandler(slog.LevelInfo, captured)

	withAttr := gate.WithAttrs([]slog.Attr{slog.String("svc", "api")})
	if _, ok := withAttr.(*levelHandler); !ok {
		t.Fatalf("WithAttrs must return *levelHandler, got %T", withAttr)
	}
	withGroup := gate.WithGroup("g")
	if _, ok := withGroup.(*levelHandler); !ok {
		t.Fatalf("WithGroup must return *levelHandler, got %T", withGroup)
	}
}

// captureHandler records every Handle call so tests can inspect what made
// it past the level gate. It always reports Enabled(true) so the gate's
// decision is the only thing under test.
type captureHandler struct {
	records []slog.Record
	attrs   []slog.Attr
	group   string
}

func (h *captureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.records = append(h.records, r)
	return nil
}
func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := *h
	clone.attrs = append([]slog.Attr{}, h.attrs...)
	clone.attrs = append(clone.attrs, attrs...)
	return &clone
}
func (h *captureHandler) WithGroup(name string) slog.Handler {
	clone := *h
	clone.group = name
	return &clone
}

func slogAttrString(record slog.Record, key string) (string, bool) {
	var (
		got   string
		found bool
	)
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != key {
			return true
		}
		found = true
		got = attr.Value.String()
		return false
	})
	return got, found
}

func slogAttrInt64(record slog.Record, key string) (int64, bool) {
	var (
		got   int64
		found bool
	)
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != key {
			return true
		}
		found = true
		got = attr.Value.Int64()
		return false
	})
	return got, found
}

func slogAttrDuration(record slog.Record, key string) (time.Duration, bool) {
	var (
		got   time.Duration
		found bool
	)
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != key {
			return true
		}
		found = true
		got = attr.Value.Duration()
		return false
	})
	return got, found
}
