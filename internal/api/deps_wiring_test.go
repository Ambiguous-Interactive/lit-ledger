package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	depscalibre "github.com/Ambiguous-Interactive/lit-ledger/internal/deps/calibre"
	depsollama "github.com/Ambiguous-Interactive/lit-ledger/internal/deps/ollama"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// recordingConfigReader is the fake configReader used by the dev-fallback
// tests. It returns a stored value per key and records every read AND
// every (forbidden) write attempt. The test asserts that the fallback
// wrapper never invokes Set / Save / similar — the runtime override
// must not bleed into persistent storage.
//
// Set IS part of the configReader interface: the wrapper's compile-time
// type asserts "this layer can write" but its implementation never
// delegates a Set from a Get. The interface expansion (vs. inventing a
// throwaway method that the wrapper never sees) closes the loop on the
// persistence-safety claim — a future refactor that accidentally adds a
// write delegate inside Get will be caught by the existing
// "len(rec.writes) == 0" assertion AND by the type system.
type recordingConfigReader struct {
	values map[string]string
	reads  []string
	writes []string
}

type resolverSupervisorDriver struct {
	endpoint string
}

func (d resolverSupervisorDriver) Ensure(context.Context, string) (bool, string, string, error) {
	return true, "test", d.endpoint, nil
}
func (d resolverSupervisorDriver) Stop(context.Context, string) error    { return nil }
func (d resolverSupervisorDriver) Restart(context.Context, string) error { return nil }
func (d resolverSupervisorDriver) Status(context.Context, string) (bool, string, string, error) {
	return true, "test", d.endpoint, nil
}
func (d resolverSupervisorDriver) Ping(context.Context) error { return nil }

func newRecordingConfigReader(values map[string]string) *recordingConfigReader {
	return &recordingConfigReader{values: values}
}

func (r *recordingConfigReader) Get(_ context.Context, key string) (string, bool, error) {
	r.reads = append(r.reads, key)
	v, ok := r.values[key]
	if !ok {
		return "", false, nil
	}
	return v, true, nil
}

// Set satisfies configReader. Records the (forbidden) write so the
// wrapper-never-writes assertion has a concrete witness to check against.
// Returns an error so any accidental delegate would also surface as a
// non-nil err on the synthetic call path.
func (r *recordingConfigReader) Set(_ context.Context, key, value string) error {
	r.writes = append(r.writes, key+"="+value)
	return errors.New("recordingConfigReader.Set must never be called by dev fallback")
}

// TestDepsWiring_DevFallbackOverridesAuto asserts the runtime override
// behavior of devFallbackConfigReader: when LIT_LEDGER_DEPS_DEV_FALLBACK
// is truthy AND the stored mode is auto, the wrapper synthesises an
// "external" read for the manager. The underlying recordingConfigReader's
// writes slice must remain empty — the override must NEVER persist.
func TestDepsWiring_DevFallbackOverridesAuto(t *testing.T) {
	t.Setenv(depsDevFallbackEnv, "1")

	rec := newRecordingConfigReader(map[string]string{
		depscalibre.ModeKey: string(deps.ModeAuto),
		depsollama.ModeKey:  string(deps.ModeAuto),
		// A non-mode key the wrapper must NOT touch:
		"dep.calibre.enabled": "true",
	})
	wrapper := newDevFallbackConfigReader(rec, []string{depscalibre.ModeKey, depsollama.ModeKey}, nil)

	value, found, err := wrapper.Get(context.Background(), depscalibre.ModeKey)
	if err != nil {
		t.Fatalf("Get calibre mode: %v", err)
	}
	if !found {
		t.Fatalf("expected found=true for synthesised override")
	}
	if value != string(deps.ModeExternal) {
		t.Errorf("calibre mode = %q, want %q", value, string(deps.ModeExternal))
	}

	value, found, err = wrapper.Get(context.Background(), depsollama.ModeKey)
	if err != nil {
		t.Fatalf("Get ollama mode: %v", err)
	}
	if !found || value != string(deps.ModeExternal) {
		t.Errorf("ollama mode = (%q, %v), want (%q, true)", value, found, string(deps.ModeExternal))
	}

	// Untracked keys flow through.
	value, found, err = wrapper.Get(context.Background(), "dep.calibre.enabled")
	if err != nil {
		t.Fatalf("Get enabled: %v", err)
	}
	if !found || value != "true" {
		t.Errorf("enabled = (%q, %v), want (\"true\", true)", value, found)
	}

	// Confirm we never tried to mutate the inner repo.
	if len(rec.writes) != 0 {
		t.Errorf("inner repo writes = %v, want empty (the override must not persist)", rec.writes)
	}
}

func TestOllamaBaseURLResolverUsesSupervisorEndpointInAutoMode(t *testing.T) {
	socket := testutil.TempUnixSocketPath(t, "supervisor.sock")
	srv := supervisor.NewServer(resolverSupervisorDriver{endpoint: "http://127.0.0.1:18086"}, []string{depsollama.DepID})
	if err := srv.Listen(socket); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("skipping unix-socket resolver integration on %s: Listen(%q) failed: %v", runtime.GOOS, socket, err)
		}
		t.Fatalf("Listen: %v", err)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("shutdown supervisor: %v", err)
		}
		select {
		case err := <-errCh:
			if !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("serve supervisor: got %v, want %v", err, http.ErrServerClosed)
			}
		case <-ctx.Done():
			t.Errorf("supervisor did not stop: %v", ctx.Err())
		}
	})
	t.Setenv(supervisorSocketEnv, socket)

	resolver := ollamaBaseURLResolver("http://fallback.invalid:11434", func(key string) (string, bool) {
		if key == depsollama.ModeKey {
			return string(deps.ModeAuto), true
		}
		return "", false
	})
	if got := resolver(context.Background()); got != "http://127.0.0.1:18086" {
		t.Fatalf("resolver = %q, want supervisor endpoint", got)
	}
}

func TestOllamaBaseURLResolverHonorsDisabledToggle(t *testing.T) {
	t.Parallel()
	resolver := ollamaBaseURLResolver("http://fallback.invalid:11434", func(key string) (string, bool) {
		switch key {
		case depsollama.EnabledKey:
			return "false", true
		case depsollama.ModeKey:
			return string(deps.ModeAuto), true
		case depsollama.URLKey:
			return "http://external-ollama.test:11434", true
		default:
			return "", false
		}
	})
	if got := resolver(context.Background()); got != "http://fallback.invalid:11434" {
		t.Fatalf("resolver = %q, want fallback when dep.ollama.enabled=false", got)
	}
}

func TestOllamaBaseURLResolverHonorsDevFallbackExternalURL(t *testing.T) {
	t.Setenv(depsDevFallbackEnv, "1")

	resolver := ollamaBaseURLResolver("http://fallback.invalid:11434", func(key string) (string, bool) {
		switch key {
		case depsollama.ModeKey:
			return string(deps.ModeAuto), true
		case depsollama.URLKey:
			return "http://external-ollama.test:11434", true
		default:
			return "", false
		}
	})
	if got := resolver(context.Background()); got != "http://external-ollama.test:11434" {
		t.Fatalf("resolver = %q, want dev fallback external URL", got)
	}
}

// TestDepsWiring_DevFallbackOverridesAutoWhenStoredValueAbsent covers
// the synthesised-default branch: when the row is absent (manager would
// fall back to its DefaultMode of auto), the wrapper still injects
// external so the manager observes the dev fallback even on a fresh
// install with no settings rows.
func TestDepsWiring_DevFallbackOverridesAutoWhenStoredValueAbsent(t *testing.T) {
	t.Setenv(depsDevFallbackEnv, "true")

	rec := newRecordingConfigReader(map[string]string{}) // no rows at all
	wrapper := newDevFallbackConfigReader(rec, []string{depscalibre.ModeKey}, nil)

	value, found, err := wrapper.Get(context.Background(), depscalibre.ModeKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found {
		t.Fatalf("expected synthesised found=true even when the row is absent")
	}
	if value != string(deps.ModeExternal) {
		t.Errorf("value = %q, want %q", value, string(deps.ModeExternal))
	}
}

// TestDepsWiring_DevFallbackIgnoredWhenNotSet pins the no-op contract:
// with the env var unset, the wrapper is a transparent pass-through and
// the manager observes whatever the inner repo returns.
func TestDepsWiring_DevFallbackIgnoredWhenNotSet(t *testing.T) {
	// Explicitly unset the env to defend against a test harness that
	// inherits a leaked truthy value from the outer process.
	t.Setenv(depsDevFallbackEnv, "")

	rec := newRecordingConfigReader(map[string]string{
		depscalibre.ModeKey: string(deps.ModeAuto),
	})
	wrapper := newDevFallbackConfigReader(rec, []string{depscalibre.ModeKey}, nil)

	value, found, err := wrapper.Get(context.Background(), depscalibre.ModeKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found || value != string(deps.ModeAuto) {
		t.Errorf("value = (%q, %v), want (%q, true) — fallback must be off", value, found, string(deps.ModeAuto))
	}

	// And the truthy table itself: only canonical literals enable the
	// override; "false" / "0" / arbitrary strings keep it disabled.
	for _, falsy := range []string{"0", "false", "no", "off", "FaLsE", "anything-else"} {
		t.Run("falsy_"+falsy, func(t *testing.T) {
			t.Setenv(depsDevFallbackEnv, falsy)
			if devFallbackEnabled() {
				t.Errorf("devFallbackEnabled() = true for raw %q, want false", falsy)
			}
		})
	}
	for _, truthy := range []string{"1", "true", "yes", "TRUE", "Yes"} {
		t.Run("truthy_"+truthy, func(t *testing.T) {
			t.Setenv(depsDevFallbackEnv, truthy)
			if !devFallbackEnabled() {
				t.Errorf("devFallbackEnabled() = false for raw %q, want true", truthy)
			}
		})
	}
}

// TestDepsWiring_DevFallbackPreservesNonAutoStoredValue covers the
// edge case of an explicitly external-configured manager: even with
// the fallback flag set, the wrapper must not rewrite a non-auto
// stored value (operator already opted out of auto, no override needed).
func TestDepsWiring_DevFallbackPreservesNonAutoStoredValue(t *testing.T) {
	t.Setenv(depsDevFallbackEnv, "1")

	rec := newRecordingConfigReader(map[string]string{
		depscalibre.ModeKey: string(deps.ModeExternal),
	})
	wrapper := newDevFallbackConfigReader(rec, []string{depscalibre.ModeKey}, nil)

	value, found, err := wrapper.Get(context.Background(), depscalibre.ModeKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found || value != string(deps.ModeExternal) {
		t.Errorf("value = (%q, %v), want (%q, true)", value, found, string(deps.ModeExternal))
	}
}

// TestDepsWiring_FallbackStableAfterEnvMutation pins the construction-
// time capture of LIT_LEDGER_DEPS_DEV_FALLBACK. The wrapper reads the
// env var ONCE at construction; later mutations have no effect on the
// already-built wrapper. This eliminates the per-request syscall AND
// the inconsistency window where some Gets see the override and some
// don't (e.g. a misbehaving caller flipping the env mid-flight).
func TestDepsWiring_FallbackStableAfterEnvMutation(t *testing.T) {
	t.Setenv(depsDevFallbackEnv, "1")

	rec := newRecordingConfigReader(map[string]string{
		depscalibre.ModeKey: string(deps.ModeAuto),
	})
	wrapper := newDevFallbackConfigReader(rec, []string{depscalibre.ModeKey}, nil)

	// Mutate the env to a falsy literal AFTER construction. The wrapper
	// must keep returning the captured-truthy override on subsequent
	// Gets — proving the value was snapshotted at construction.
	t.Setenv(depsDevFallbackEnv, "0")

	value, found, err := wrapper.Get(context.Background(), depscalibre.ModeKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found {
		t.Fatalf("expected found=true (override should still fire after env mutation)")
	}
	if value != string(deps.ModeExternal) {
		t.Errorf("value = %q, want %q (post-construction env mutation must NOT affect the wrapper)", value, string(deps.ModeExternal))
	}
}

// TestOllamaHTTPProbe_HTTPClientGoesThroughObservability pins the
// adoption-site contract: the dep-status probe shares the same provider
// tag ("ollama") as internal/llm/ollama.go's inference client, so the
// /api/tags ping shows up in the dashboard's per-provider drill-down
// alongside actual generation traffic. A regression to a bare
// `&http.Client{Timeout: timeout}` would lose the span attribute and be
// silently invisible in the linter (the probe URL is constructed from a
// per-call baseURL parameter).
//
// The Transport's type comes from otelhttp; a bare http.Client would
// expose http.DefaultTransport (or nil), proving the construction went
// through observability.NewProviderClient*.
func TestOllamaHTTPProbe_HTTPClientGoesThroughObservability(t *testing.T) {
	t.Parallel()

	probe := newOllamaHTTPProbe(2 * time.Second)
	if probe.httpClient == nil {
		t.Fatal("probe.httpClient is nil")
	}
	if probe.httpClient.Timeout != 2*time.Second {
		t.Errorf("probe.httpClient.Timeout = %v, want 2s", probe.httpClient.Timeout)
	}
	transportType := reflect.TypeOf(probe.httpClient.Transport).String()
	if !strings.Contains(transportType, "otelhttp") {
		t.Fatalf("probe.httpClient.Transport type = %q, want a type from otelhttp; the probe must go through observability.NewProviderClient", transportType)
	}
}

func TestOllamaHTTPProbeIsAvailable(t *testing.T) {
	t.Parallel()

	// Keep the server delay an order of magnitude above the client timeout so
	// the timeout path is deterministic even on slower Windows CI runners.
	const responseDelayMultiplier = 10
	const timeoutAwaitingHeadersDuration = 150 * time.Millisecond

	tests := []struct {
		name       string
		baseURL    string
		server     func(t *testing.T) *httptest.Server
		timeout    time.Duration
		wantOK     bool
		wantErrSub string
	}{
		{
			name:       "empty base url rejected",
			baseURL:    "   ",
			wantErrSub: "baseURL is empty",
		},
		{
			name: "success on 2xx tags endpoint",
			server: func(t *testing.T) *httptest.Server {
				t.Helper()
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/api/tags" {
						t.Fatalf("path = %q, want %q", r.URL.Path, "/api/tags")
					}
					w.WriteHeader(http.StatusNoContent)
				}))
			},
			wantOK: true,
		},
		{
			name: "non-2xx status reports status code",
			server: func(t *testing.T) *httptest.Server {
				t.Helper()
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
			},
			wantErrSub: "returned status 503",
		},
		{
			name: "transport error is wrapped with base url",
			server: func(t *testing.T) *httptest.Server {
				t.Helper()
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatalf("Listen: %v", err)
				}
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
				server.Listener = listener
				server.Start()
				server.Close()
				return server
			},
			wantErrSub: "ollama probe to",
		},
		{
			name:    "timeout awaiting headers is wrapped with base url",
			timeout: timeoutAwaitingHeadersDuration,
			server: func(t *testing.T) *httptest.Server {
				t.Helper()
				responseDelay := timeoutAwaitingHeadersDuration * responseDelayMultiplier
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(responseDelay)
					w.WriteHeader(http.StatusNoContent)
				}))
			},
			wantOK:     false,
			wantErrSub: "ollama probe to",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			timeout := 2 * time.Second
			if tc.timeout > 0 {
				timeout = tc.timeout
			}
			probe := newOllamaHTTPProbe(timeout)
			baseURL := tc.baseURL
			if tc.server != nil {
				server := tc.server(t)
				if server != nil {
					t.Cleanup(server.Close)
					baseURL = server.URL
				}
			}

			gotOK, err := probe.IsAvailable(context.Background(), baseURL)
			if gotOK != tc.wantOK {
				t.Fatalf("IsAvailable() ok = %v, want %v", gotOK, tc.wantOK)
			}
			if tc.wantErrSub == "" {
				if err != nil {
					t.Fatalf("IsAvailable() unexpected error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("IsAvailable() error = nil, want substring %q", tc.wantErrSub)
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("IsAvailable() error = %q, want substring %q", err.Error(), tc.wantErrSub)
			}
		})
	}
}
