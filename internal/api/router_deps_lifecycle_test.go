package api_test

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/labstack/echo/v5"
)

// LOAD-BEARING TEST: see .llm/skills/dependency-autohost/SKILL.md
// "Lifecycle invariant".
//
// The reconciler is the SOLE production caller of Manager.EnsureRunning
// in the dep lifecycle path. A regression that deletes Reconciler.Start
// from cmd/server/main.go (or otherwise stops invoking it) would leave
// every auto-mode dep stuck in PhaseIdle forever. This test pins the
// invariant: a real Registry with an enabled fake Manager, wrapped in a
// real Reconciler, must invoke EnsureRunning at least once within 2s.
//
// The test mirrors the wiring shape that internal/api/router.go's
// RegisterRoutes builds (Registry + HealthCache + Reconciler) without
// spinning up the full Echo router — the lifecycle invariant lives at
// the Registry/Reconciler layer, not at the HTTP route layer.

// Compile-time assertion: keeps countingManager honest if deps.Manager
// evolves. Without this, an interface change leaves this load-bearing
// test compiling but mismatched against the production interface, and
// the lifecycle invariant goes silently unchecked.
var _ deps.Manager = (*countingManager)(nil)

// countingManager implements deps.Manager and increments a counter on
// every EnsureRunning call. Health stays Unhealthy so the reconciler's
// retry loop continues firing EnsureRunning until the test cancels.
type countingManager struct {
	id          string
	ensureCalls atomic.Int32
}

func (c *countingManager) DependencyID() string   { return c.id }
func (c *countingManager) DefaultMode() deps.Mode { return deps.ModeAuto }
func (c *countingManager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}
func (c *countingManager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{EnabledKey: "dep." + c.id + ".enabled", ModeKey: "dep." + c.id + ".mode"}
}
func (c *countingManager) EnsureRunning(_ context.Context) error {
	c.ensureCalls.Add(1)
	return nil
}
func (c *countingManager) HealthCheck(_ context.Context) deps.Health {
	return deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   false,
		Reason:    "fake unhealthy (test)",
	}
}
func (c *countingManager) Endpoint() (string, bool, string) { return "", false, "fake" }
func (c *countingManager) Stop(_ context.Context) error     { return nil }
func (c *countingManager) String() string                   { return c.id + "@counting" }

// TestRouterServices_DepsReconcilerInvokesEnsure asserts the
// load-bearing lifecycle invariant: a Reconciler started against a
// Registry containing an enabled Manager invokes EnsureRunning at
// least once within a tight timeout.
//
// LOAD-BEARING TEST: see .llm/skills/dependency-autohost/SKILL.md
// "Lifecycle invariant".
func TestRouterServices_DepsReconcilerInvokesEnsure(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	mgr := &countingManager{id: "counting"}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := deps.NewHealthCache(0)
	rec := deps.NewReconciler(reg, cache, nil, nil, nil,
		// Tight tick interval so the test does not need to wait the
		// production 30s cadence; the load-bearing invariant is "the
		// supervising goroutine ticks", not the specific cadence.
		deps.WithReconcilerTickInterval(20*time.Millisecond),
		deps.WithReconcilerEnsureDeadline(time.Second),
	)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(rec.Stop)

	go func() {
		_ = rec.Start(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.ensureCalls.Load() >= 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("EnsureRunning was never invoked within 2s; "+
		"this is the load-bearing invariant — see .llm/skills/dependency-autohost/SKILL.md "+
		"\"Lifecycle invariant\". Calls=%d", mgr.ensureCalls.Load())
}

// TestRouterServices_ReconcilerWiredByRegisterRoutes is the
// production-wiring assertion: a regression that drops the Reconciler
// construction from RegisterRoutes (or zeros the field on the returned
// RouterServices) leaves every dep without a lifecycle reconciler. The
// test above proves the Reconciler+Registry pair works in isolation;
// this test proves RegisterRoutes actually constructs and returns one.
//
// LOAD-BEARING TEST: see .llm/skills/dependency-autohost/SKILL.md
// "Lifecycle invariant".
func TestRouterServices_ReconcilerWiredByRegisterRoutes(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	cfg := &config.Config{
		DBPath:  dbPath,
		DataDir: t.TempDir(),
	}
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, nil, nil)
	if svcs == nil {
		t.Fatal("RegisterRoutes returned nil RouterServices")
	}
	t.Cleanup(svcs.StopBackground)
	if svcs.DepsRegistry == nil {
		t.Fatal("RouterServices.DepsRegistry is nil; the deps lifecycle path is unwired")
	}
	if svcs.Reconciler == nil {
		t.Fatal("RouterServices.Reconciler is nil; the deps lifecycle path is unwired " +
			"(regression in RegisterRoutes — see .llm/skills/dependency-autohost/SKILL.md " +
			"\"Lifecycle invariant\")")
	}
	if svcs.HealthCache == nil {
		t.Fatal("RouterServices.HealthCache is nil; the deps lifecycle path is unwired")
	}
}

// TestRouterServices_IdentityCleanupWiredByRegisterRoutes is the
// production-wiring assertion for the identity cleanup sweeper: a regression
// that drops the IdentityCleanupService construction (or zeros the field on
// the returned RouterServices) would let the ephemeral identity tables grow
// unbounded with no one noticing because the sweeper "exists" only as dead
// code. The sweeper must always run, regardless of whether OIDC is
// configured, so this asserts the field is non-nil.
func TestRouterServices_IdentityCleanupWiredByRegisterRoutes(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	cfg := &config.Config{
		DBPath:  dbPath,
		DataDir: t.TempDir(),
	}
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, nil, nil)
	if svcs == nil {
		t.Fatal("RegisterRoutes returned nil RouterServices")
	}
	t.Cleanup(svcs.StopBackground)
	if svcs.IdentityCleanup == nil {
		t.Fatal("RouterServices.IdentityCleanup is nil; the identity-retention sweeper is unwired " +
			"(regression in RegisterRoutes) — the ephemeral identity tables would grow unbounded")
	}

	// The sweeper must be startable and cleanly stoppable through the same
	// lifecycle main.go uses, so a wiring regression surfaces here too.
	if err := svcs.IdentityCleanup.Start(context.Background()); err != nil {
		t.Fatalf("IdentityCleanup.Start returned error: %v", err)
	}
	if err := svcs.IdentityCleanup.Stop(context.Background()); err != nil {
		t.Fatalf("IdentityCleanup.Stop returned error: %v", err)
	}
}
