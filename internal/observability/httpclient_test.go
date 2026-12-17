package observability

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// globalTracerLock serialises tests that mutate the global TracerProvider.
// captureProviderAttribute relies on the production NewProviderClient code
// path (which reads otel.GetTracerProvider() under the hood via
// otelhttp.NewTransport's default), so two parallel tests installing
// different test providers would race. Tests that need the real production
// constructor invoke captureProviderAttribute, which acquires this lock for
// the duration of one request — sub-tests still run in parallel up to the
// lock, then serialise across the SetTracerProvider window.
var globalTracerLock sync.Mutex

// TestNewProviderClient_NonNil sanity-checks the basic shape: a non-nil
// client whose Transport is the otelhttp wrapper.
func TestNewProviderClient_NonNil(t *testing.T) {
	t.Parallel()
	client := NewProviderClient("foo", nil)
	if client == nil {
		t.Fatal("NewProviderClient returned nil")
	}
	if client.Transport == nil {
		t.Fatal("client.Transport is nil; expected otelhttp transport wrapper")
	}
	// otelhttp.NewTransport returns an unexported *otelhttp.Transport.
	// Compare the type name to confirm we wrapped through otelhttp rather
	// than passing the base transport through verbatim.
	got := reflect.TypeOf(client.Transport).String()
	if !strings.Contains(got, "otelhttp") {
		t.Fatalf("client.Transport type = %q, want a type from otelhttp; otelhttp.NewTransport returns *otelhttp.Transport", got)
	}
}

// TestNewProviderClient_NormalizesName covers the contract that empty /
// whitespace names default to "unknown" and mixed-case names are
// lower-cased so the dashboard's per-provider drill-down does not split a
// single provider across "GoogleBooks", "googlebooks", and "google_books".
func TestNewProviderClient_NormalizesName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty defaults to unknown", "", "unknown"},
		{"whitespace defaults to unknown", "   ", "unknown"},
		{"lowercased", "TasteDive", "tastedive"},
		{"trimmed", "  google_books  ", "google_books"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider := captureProviderAttribute(t, tc.in)
			if provider != tc.want {
				t.Fatalf("provider attribute = %q, want %q", provider, tc.want)
			}
		})
	}
}

// TestNewProviderClient_TagsSpanWithProvider runs an end-to-end request
// through an httptest server and asserts the recorded span carries the
// `provider=<name>` attribute. This is the load-bearing contract — the
// dashboard's `?scope=external` filter and per-provider drill-down both
// rely on this attribute being present on every outbound span produced by
// a NewProviderClient.
func TestNewProviderClient_TagsSpanWithProvider(t *testing.T) {
	t.Parallel()
	provider := captureProviderAttribute(t, "tastedive")
	if provider != "tastedive" {
		t.Fatalf("provider attribute = %q, want %q", provider, "tastedive")
	}
}

// TestNewProviderClientWithTimeout_PreservesTimeout asserts the
// convenience wrapper retains caller-supplied Client.Timeout — adoption
// sites that previously set Timeout at construction MUST not silently
// lose it after the migration to NewProviderClient.
func TestNewProviderClientWithTimeout_PreservesTimeout(t *testing.T) {
	t.Parallel()
	client := NewProviderClientWithTimeout("foo", nil, 7*time.Second)
	if client.Timeout != 7*time.Second {
		t.Fatalf("Client.Timeout = %v, want 7s", client.Timeout)
	}
}

// captureProviderAttribute issues one GET against an httptest server with
// a NewProviderClient(name) — the production constructor verbatim — and
// returns the value of the recorded span's `provider` attribute, or the
// empty string if no provider attribute was captured.
//
// The test installs a fresh in-memory exporter as the GLOBAL OTel
// TracerProvider for the duration of one request, then restores the
// previous global. NewProviderClient reads the global provider via
// otelhttp.NewTransport's default, so this exercises the exact code path
// production runs — a future refactor that drops the
// WithSpanOptions(WithAttributes(...)) call from NewProviderClient will
// fail this test (which was the gap that motivated this rewrite).
//
// globalTracerLock serialises the SetTracerProvider window so two parallel
// callers don't observe each other's exporter.
func captureProviderAttribute(t *testing.T, name string) string {
	t.Helper()

	// Lock + restore happen inside a single critical section so the
	// previous global TracerProvider is restored BEFORE another waiting
	// caller sees the unlock and installs its own provider. Using
	// t.Cleanup for the restore would run AFTER the lock release and
	// race with the next test's SetTracerProvider call.
	globalTracerLock.Lock()
	defer globalTracerLock.Unlock()

	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(prevTP)
		_ = tp.Shutdown(context.Background())
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	// Production constructor — no test-specific transport options. The
	// global TracerProvider installed above is what otelhttp.NewTransport
	// will reach for when it records the span.
	client := NewProviderClient(name, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do: %v", err)
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	// Force-flush so the in-memory exporter has the span before we look.
	if err := tp.ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}

	for _, span := range exporter.GetSpans() {
		for _, kv := range span.Attributes {
			if string(kv.Key) == providerAttributeName {
				return kv.Value.AsString()
			}
		}
	}
	return ""
}
