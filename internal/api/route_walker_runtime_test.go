package api_test

import (
	"io"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/labstack/echo/v5"
)

// TestContractWalkerMatchesRuntimeRoutes builds the real router and checks
// that the AST walker behind the route classification and OpenAPI contracts
// finds exactly the routes it registers. A registration shape the walker
// cannot parse would otherwise hide a route from every one of those
// contracts. The routers between them enable every optional route block.
func TestContractWalkerMatchesRuntimeRoutes(t *testing.T) {
	t.Parallel()

	defaultRouter, _ := setupTestServer(t)
	schedulerRouter, _, _, _ := setupSchedulerTestServer(t)
	routers := map[string]*echo.Echo{
		"default":   defaultRouter,
		"scheduler": schedulerRouter,
		"options":   setupAllOptionalRoutesServer(t),
	}

	runtime := map[string]struct{}{}
	for name, router := range routers {
		routes := router.Router().Routes()
		if len(routes) == 0 {
			t.Fatalf("%s router registered no routes", name)
		}
		for _, route := range routes {
			runtime[route.Method+" "+route.Path] = struct{}{}
		}
	}

	walked := api.ExportRegisteredServerRoutes(t)
	// cmd/server/main.go registers these two, outside RegisterRoutes.
	for _, key := range []string{"GET /api/health", "GET /*"} {
		if _, ok := walked[key]; !ok {
			t.Fatalf("walker no longer finds %s in cmd/server/main.go", key)
		}
		runtime[key] = struct{}{}
	}

	missedByWalker := sortedRouteDifference(runtime, walked)
	if len(missedByWalker) > 0 {
		t.Errorf("RegisterRoutes registers routes the contract walker misses (%d): %s\n"+
			"Register them with a direct e.<METHOD>(\"/path\", ...) call, or teach "+
			"walkRoutesIntoRegistry in route_classification_contract_test.go the new shape.",
			len(missedByWalker), strings.Join(missedByWalker, ", "))
	}
	if phantoms := sortedRouteDifference(walked, runtime); len(phantoms) > 0 {
		t.Errorf("the contract walker reports routes no router registers (%d): %s",
			len(phantoms), strings.Join(phantoms, ", "))
	}
}

// setupAllOptionalRoutesServer wires the event bus, the telemetry ring,
// unsafe admin endpoints and SNS push, which each gate a block of routes.
func setupAllOptionalRoutesServer(t *testing.T) *echo.Echo {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database := openAPITestDB(t, dbPath)
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	providers := &observability.Providers{
		Ring: ringbuf.New(16),
		Slog: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	cfg := &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
		SNSEnabled:           true,
	}

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, bus, providers)
	t.Cleanup(svcs.StopBackground)
	return e
}

func sortedRouteDifference(from, without map[string]struct{}) []string {
	var out []string
	for key := range from {
		if _, ok := without[key]; !ok {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}
