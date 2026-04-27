package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOllamaHTTPProbeIsAvailable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		baseURL    string
		server     func(t *testing.T) *httptest.Server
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
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			probe := newOllamaHTTPProbe(250 * time.Millisecond)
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
