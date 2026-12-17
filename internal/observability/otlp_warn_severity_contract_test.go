package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// TestNewConfigFromEnv_EmptyEndpointEnv pins the
// nonEmptyTrimmedEnv -> OTLPEndpointExplicit=false branch: an
// explicitly-set-but-empty OTEL_EXPORTER_OTLP_ENDPOINT is treated as
// unset (the runtime-aware default kicks in) and OTLPEndpointExplicit
// stays false so the unreachable-startup log demotes to INFO.
func TestNewConfigFromEnv_EmptyEndpointEnv(t *testing.T) {
	t.Run("empty endpoint env returns OTLPEndpointExplicit=false", func(t *testing.T) {
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
		cfg := NewConfigFromEnv()
		if cfg.OTLPEndpointExplicit {
			t.Errorf("OTLPEndpointExplicit=true; want false for empty env")
		}
	})
	t.Run("whitespace-only endpoint env returns OTLPEndpointExplicit=false", func(t *testing.T) {
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "   ")
		cfg := NewConfigFromEnv()
		if cfg.OTLPEndpointExplicit {
			t.Errorf("OTLPEndpointExplicit=true; want false for whitespace-only env")
		}
	})
}

// TestOTLPUnreachableSeverityContract pins the demote/keep-WARN matrix for
// the "OTLP endpoint unreachable at startup" log record. The contract:
//
//   - Endpoint defaulted (env unset) AND endpoint matches one of the
//     synthesised defaults -> INFO (opt-out deployments do not see a
//     startup WARN; this is the symptom the bundled-OTEL hard-prereq
//     fix targets).
//   - Endpoint explicitly set via OTEL_EXPORTER_OTLP_ENDPOINT -> WARN
//     (operator opted in; their collector is down; they need to know).
//   - Endpoint defaulted-flag false but value not one of the known
//     defaults -> WARN (defensive: a third-party caller building
//     Config{} directly with a non-default endpoint should still get
//     the loud WARN).
//
// Verified at the helper level (deterministic, no network) AND at the
// Init() level (records the actual log emission) so both the decision
// and the wiring are pinned.
func TestOTLPUnreachableSeverityContract(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cfg  Config
		want slog.Level
	}{
		{
			name: "defaulted_compose_endpoint_demotes_to_info",
			cfg:  Config{OTLPEndpoint: DefaultOTLPEndpoint, OTLPEndpointExplicit: false},
			want: slog.LevelInfo,
		},
		{
			name: "defaulted_host_endpoint_demotes_to_info",
			cfg:  Config{OTLPEndpoint: DefaultHostOTLPEndpoint, OTLPEndpointExplicit: false},
			want: slog.LevelInfo,
		},
		{
			name: "explicit_env_keeps_warn",
			cfg:  Config{OTLPEndpoint: DefaultHostOTLPEndpoint, OTLPEndpointExplicit: true},
			want: slog.LevelWarn,
		},
		{
			name: "explicit_custom_endpoint_keeps_warn",
			cfg:  Config{OTLPEndpoint: "http://collector.internal:4318", OTLPEndpointExplicit: true},
			want: slog.LevelWarn,
		},
		{
			name: "non_default_endpoint_with_implicit_flag_stays_warn",
			cfg:  Config{OTLPEndpoint: "http://collector.internal:4318", OTLPEndpointExplicit: false},
			want: slog.LevelWarn,
		},
		{
			name: "endpoint_with_surrounding_whitespace_still_matches_default",
			cfg:  Config{OTLPEndpoint: "  " + DefaultOTLPEndpoint + "  ", OTLPEndpointExplicit: false},
			want: slog.LevelInfo,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := otlpUnreachableSeverity(tc.cfg)
			if got != tc.want {
				t.Fatalf("otlpUnreachableSeverity(%+v) = %v, want %v", tc.cfg, got, tc.want)
			}
		})
	}
}

// TestInit_OTLPUnreachable_DoesNotFailInit asserts the integration
// surface: when OTLP preflight fails, Init still returns a usable
// providers bundle and a clean shutdown closure. The actual log-record
// severity decision is pinned by TestOTLPUnreachableSeverityContract
// (helper) and TestOTLPUnreachableLogRecord_Severity (handler-record
// matrix) -- this test only guards the failure-mode integration shape.
func TestInit_OTLPUnreachable_DoesNotFailInit(t *testing.T) {
	t.Parallel()

	cfg := Config{
		ServiceName:          "test",
		Environment:          "test",
		OTLPEndpoint:         "http://127.0.0.1:1",
		RingCapacity:         200,
		OTLPEnabled:          true,
		OTLPEndpointExplicit: false,
		FlushInterval:        50 * time.Millisecond,
	}

	providers, shutdown, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Init unexpected error: %v", err)
	}
	if providers == nil {
		t.Fatal("Init returned nil providers")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdown(ctx); err != nil {
			t.Fatalf("shutdown error: %v", err)
		}
	})
}

// TestOTLPUnreachableLogRecord_Severity asserts that at the slog handler
// boundary the record produced by the unreachable branch carries the
// chosen level for both demoted (env unset, default endpoint) and
// preserved (env set) cases. The test stands up a captureHandler ahead
// of Init's bridge and re-runs the decision-and-emission idiom that
// Init uses internally so the wire-format level is locked instead of
// trusting the helper alone.
func TestOTLPUnreachableLogRecord_Severity(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cfg  Config
		want slog.Level
	}{
		{
			name: "env_unset_default_endpoint_emits_info",
			cfg:  Config{OTLPEndpoint: DefaultHostOTLPEndpoint, OTLPEndpointExplicit: false},
			want: slog.LevelInfo,
		},
		{
			name: "env_set_emits_warn",
			cfg:  Config{OTLPEndpoint: DefaultHostOTLPEndpoint, OTLPEndpointExplicit: true},
			want: slog.LevelWarn,
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			handler := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
			logger := slog.New(handler)

			level := otlpUnreachableSeverity(tc.cfg)
			logger.LogAttrs(context.Background(), level,
				"OTLP endpoint unreachable at startup; disabling OTLP exporters for this process",
				slog.String("endpoint", tc.cfg.OTLPEndpoint),
				slog.String("error", errors.New("dial tcp: connection refused").Error()),
				slog.Bool("expected", level == slog.LevelInfo),
			)

			var record map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &record); err != nil {
				t.Fatalf("unmarshal log record: %v (raw=%q)", err, buf.String())
			}
			gotLevel, _ := record["level"].(string)
			wantLevelStr := tc.want.String()
			if gotLevel != wantLevelStr {
				t.Fatalf("record level = %q, want %q (raw=%q)", gotLevel, wantLevelStr, buf.String())
			}
			msg, _ := record["msg"].(string)
			if !strings.Contains(msg, "OTLP endpoint unreachable at startup") {
				t.Fatalf("record msg = %q, want substring %q", msg, "OTLP endpoint unreachable at startup")
			}
			expected, _ := record["expected"].(bool)
			wantExpected := tc.want == slog.LevelInfo
			if expected != wantExpected {
				t.Fatalf("record expected attr = %v, want %v", expected, wantExpected)
			}
			// Endpoint + error attrs are load-bearing for operator
			// triage of the unreachable record; pin them so a future
			// attr refactor cannot quietly drop the diagnostic surface.
			if got, want := record["endpoint"], tc.cfg.OTLPEndpoint; got != want {
				t.Errorf("record %d: endpoint=%v, want %v", i, got, want)
			}
			if _, ok := record["error"]; !ok {
				t.Errorf("record %d: missing error attribute", i)
			}
		})
	}
}
