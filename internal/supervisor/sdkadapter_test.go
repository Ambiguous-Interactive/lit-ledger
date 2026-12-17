package supervisor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/moby/moby/api/types/container"
	networktypes "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func TestSDKAdapterCreateUsesNegotiatedVersionAndPreservesHostBinding(t *testing.T) {
	t.Parallel()

	port := networktypes.MustParsePort("8181/tcp")
	binding := networktypes.PortBinding{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "18081"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.48")
		case r.Method == http.MethodPost && r.URL.Path == "/v1.48/containers/create":
			if got := r.URL.Query().Get("name"); got != "lit-ledger-calibre" {
				t.Errorf("container name = %q, want lit-ledger-calibre", got)
			}
			var req container.CreateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode create request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Config == nil || req.Config.Image != "example.com/calibre:test" {
				t.Errorf("create config = %#v, want configured image", req.Config)
			}
			if req.HostConfig == nil {
				t.Error("create request is missing host config")
			} else if bindings := req.HostConfig.PortBindings[port]; len(bindings) != 1 || bindings[0] != binding {
				t.Errorf("host bindings = %v, want [%v]", bindings, binding)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			if _, err := fmt.Fprint(w, `{"Id":"created-calibre","Warnings":["fixture warning"]}`); err != nil {
				t.Errorf("write create response: %v", err)
			}
		default:
			t.Errorf("unexpected engine request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	cli, err := client.New(client.WithHost(server.URL))
	if err != nil {
		t.Fatalf("create Moby client: %v", err)
	}
	adapter := sdkAdapter{cli: cli}
	defer func() {
		if err := adapter.Close(); err != nil {
			t.Errorf("close Moby client: %v", err)
		}
	}()

	created, err := adapter.ContainerCreate(t.Context(), &container.Config{
		Image:        "example.com/calibre:test",
		ExposedPorts: networktypes.PortSet{port: {}},
	}, &container.HostConfig{
		PortBindings: networktypes.PortMap{port: {binding}},
	}, nil, nil, "lit-ledger-calibre")
	if err != nil {
		t.Fatalf("create container: %v", err)
	}
	if created.ID != "created-calibre" || len(created.Warnings) != 1 || created.Warnings[0] != "fixture warning" {
		t.Fatalf("create result = %#v, want engine ID and warning", created)
	}
}
