package api_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/labstack/echo/v5"
	"go.uber.org/goleak"
)

// TestRegisterRoutes_StopBackgroundLeaksNothing is the focused
// goroutine-leak regression for the router. Before the fix,
// RegisterRoutes unconditionally launched metadata.Cache.StartCleanup as
// a fire-and-forget goroutine with no stop mechanism; every router built
// by the api test suite leaked one, and under -race the accumulation blew
// the 10m per-package timeout. This test builds a router, tears down
// every lifecycle it owns (the cache cleanup loop + OpenLibrary ticker via
// StopBackground, the gocron source scheduler, and the DB connection
// pool), and asserts no goroutine the router introduced survives.
//
// Scope rationale: this is a focused per-router test rather than a
// package-wide goleak.VerifyTestMain. The broader internal/api suite runs
// many parallel tests whose long-running service goroutines (deps
// reconciler, enrichment worker, etc.) and the testing runtime's own
// parallel-queue waiters make a package-level gate noisy and flaky. The
// package-wide leak gate lives in internal/metadata (the owner of the
// previously-leaking goroutine); here we gate exactly the router's
// background-resource lifecycle.
//
// IgnoreCurrent snapshots the goroutines that exist before we build
// anything (the testing runtime's own), so the assertion isolates the
// router's contribution. The router's other long-lived goroutines —
// database/sql connection openers and the gocron scheduler — are owned by
// the DB and SourceScheduler respectively and are torn down explicitly
// below so this test stays precise rather than papering over them with
// broad ignores.
func TestRegisterRoutes_StopBackgroundLeaksNothing(t *testing.T) {
	baseline := goleak.IgnoreCurrent()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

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
	if svcs.MetadataCache == nil {
		t.Fatal("RouterServices.MetadataCache is nil; the cache lifecycle is unwired")
	}
	if svcs.MetadataProvider == nil {
		t.Fatal("RouterServices.MetadataProvider is nil; the OpenLibrary lifecycle is unwired")
	}

	// Tear down every router-owned lifecycle. StopBackground releases the
	// cache cleanup goroutine + the OpenLibrary ticker; the source
	// scheduler owns a gocron goroutine; the DB owns its connection-opener
	// goroutines. All three must be released for VerifyNone to pass.
	svcs.StopBackground()
	if svcs.SourceScheduler != nil {
		if err := svcs.SourceScheduler.Stop(); err != nil {
			t.Fatalf("SourceScheduler.Stop: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close: %v", err)
	}

	goleak.VerifyNone(t, baseline)
}
