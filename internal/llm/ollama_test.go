package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestClientUsesResolvedBaseURLForRequests(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/tags" {
			t.Errorf("path = %q, want /api/tags", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"llama3.2"}]}`))
	}))
	defer server.Close()

	client := NewClientWithBaseURLResolver("http://127.0.0.1:1", "gen", "embed", func(context.Context) string {
		return server.URL
	})
	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 1 || models[0] != "llama3.2" {
		t.Fatalf("models = %v, want llama3.2", models)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1", hits.Load())
	}
	if client.BaseURL() != server.URL {
		t.Fatalf("BaseURL = %q, want resolved URL", client.BaseURL())
	}
}

func TestClientBaseURLWithContextPassesCallerContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := NewClientWithBaseURLResolver("http://127.0.0.1:1", "gen", "embed", func(ctx context.Context) string {
		if ctx.Err() == context.Canceled {
			return "http://cancelled-context.test:11434"
		}
		return ""
	})
	if got := client.BaseURLWithContext(ctx); got != "http://cancelled-context.test:11434" {
		t.Fatalf("BaseURLWithContext = %q, want resolver to receive caller context", got)
	}
}
