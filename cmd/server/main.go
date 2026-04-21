// Package main is the entrypoint for the lit-ledger server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"log/slog"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	litledger "github.com/wallstop/lit-ledger"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/services"
)

const defaultBodyLimitBytes = 1 * 1024 * 1024 // 1 MiB

// main starts the HTTP server with graceful shutdown support.
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// Graceful-shutdown context used both for the override peek and for the
	// HTTP server lifecycle below. Derive the override peek with its own
	// 10-second timeout so a wedged filesystem cannot block startup.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Config-override dance for data_directory_override.
	//
	// WHY this is non-obvious: the override is persisted *inside* the SQLite
	// database (app_config table), but we want it to influence where that same
	// database lives on the NEXT startup. We therefore:
	//
	//   1. If the env-derived DB file does NOT exist yet, skip the peek: the
	//      first-run wizard will create the DB at the current cfg.DBPath and
	//      there is no persisted override to honor.
	//   2. Otherwise open the DB READ-ONLY (no migrations, no writer pool,
	//      no side effects) and query app_config for the override row.
	//   3. Close the read-only handle.
	//   4. ApplyDataDirOverride(cfg, override) — if it validates successfully,
	//      cfg.DataDir (and possibly cfg.DBPath) now point to the new location.
	//   5. The authoritative DB is opened at the final path below.
	//
	// All errors from this phase are logged and swallowed: startup must not
	// fail because a persisted directory toggle temporarily resolves to an
	// unmounted drive. Migration errors are impossible here because the
	// read-only open does not run migrations.
	oldDBPath := cfg.DBPath
	peekCtx, peekCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := applyPersistedDataDirOverride(peekCtx, cfg); err != nil {
		log.Printf("warning: applying persisted data_directory_override: %v", err)
	}
	peekCancel()

	if cfg.DBPath != oldDBPath {
		if info, err := os.Stat(oldDBPath); err == nil && !info.IsDir() {
			log.Printf(
				"warning: data_directory_override applied: active DB path is now %q; previous DB file at %q has been left in place — move or delete it manually to complete migration",
				cfg.DBPath,
				oldDBPath,
			)
		}
		if _, err := os.Stat(cfg.DBPath); errors.Is(err, os.ErrNotExist) {
			log.Printf(
				"data_directory_override applied: a new DB will be created at %q on this startup",
				cfg.DBPath,
			)
		}
	}

	database, err := db.NewDB(cfg.DBPath, cfg.DBReaders)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer database.Close()

	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}

	e := echo.New()
	e.HideBanner = true
	e.HTTPErrorHandler = api.ErrorHandler

	e.Use(api.RequestID())
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogStatus:  true,
		LogURI:     true,
		LogMethod:  true,
		LogLatency: true,
		LogError:   true,
		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			errStr := ""
			if v.Error != nil {
				errStr = v.Error.Error()
			}
			log.Printf("%q %q %d %v %q", v.Method, v.URI, v.Status, v.Latency, errStr)
			return nil
		},
	}))
	e.Use(middleware.Recover())
	applyBodyLimitMiddleware(e)
	e.Use(middleware.CORSWithConfig(newCORSConfig()))

	// Calibre scheduler: loads enabled schedules from the DB, fires sync/backup
	// jobs on their configured cadence, and writes tick outcomes back to
	// calibre_schedules. Kept separate from api.RegisterRoutes because the
	// lifecycle is process-scoped, not request-scoped: Start() runs once and
	// Stop() is invoked in the graceful shutdown block below. Construction
	// mirrors the RegisterRoutes wiring so both share the same repo/service
	// shapes. The scheduler must be constructed BEFORE RegisterRoutes so the
	// schedule CRUD handlers can call into it; it is Start()ed AFTER so
	// handlers do not receive traffic before the in-process runner is ready.
	logger := slog.Default()
	calibreRepo := db.NewCalibreRepository(database)
	calibreSvc := services.NewCalibreSyncService(
		calibreRepo,
		db.NewBookRepository(database),
		db.NewAuthorRepository(database),
		db.NewTagRepository(database),
		db.NewBookFormatRepository(database),
		calibre.NewHasher(),
	).WithEditions(db.NewEditionsRepository(database))
	megaBackupRepo := db.NewMegaBackupRepository(database)
	megaBackupEngine := backup.NewMegaLibraryEngine()
	configRepo := db.NewConfigRepository(database)
	megaBackupSvc := services.NewMegaBackupService(megaBackupRepo, megaBackupEngine, configRepo)

	// Lifecycle invariant: scheduler.Stop MUST run before database.Close
	// (deferred above). Deferred functions execute in LIFO order, so as
	// long as the scheduler.Stop defer is registered AFTER database.Close
	// (which it is -- scheduler is constructed below database), LIFO
	// ordering places scheduler.Stop first at shutdown. This ordering is
	// required so in-flight tick writebacks can still hit the DB.
	//
	// We also register the Stop defer BEFORE calling Start(ctx): a Start
	// failure would otherwise leak the scheduler. SchedulerService.Stop is
	// idempotent and safe on a never-Started instance.
	scheduler, err := services.NewSchedulerService(
		calibreRepo,
		services.NewSyncRunner(calibreSvc),
		services.NewBackupRunner(megaBackupSvc),
		logger,
	)
	if err != nil {
		return fmt.Errorf("creating calibre scheduler: %w", err)
	}
	defer func() {
		if stopErr := scheduler.Stop(); stopErr != nil {
			log.Printf("warning: stopping calibre scheduler: %v", stopErr)
		}
	}()

	sourceSched := api.RegisterRoutes(e, database, cfg, scheduler)

	if err := scheduler.Start(ctx); err != nil {
		return fmt.Errorf("starting calibre scheduler: %w", err)
	}
	if sourceSched != nil {
		if err := sourceSched.Start(ctx); err != nil {
			log.Printf("warning: starting source scheduler: %v", err)
		} else {
			defer func() {
				if stopErr := sourceSched.Stop(); stopErr != nil {
					log.Printf("warning: stopping source scheduler: %v", stopErr)
				}
			}()
		}
	}

	e.GET("/api/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, api.ItemResponse[api.StatusPayload]{
			Data: api.StatusPayload{Status: "ok"},
		})
	})

	frontendFS, err := fs.Sub(litledger.FrontendDist, "web/dist")
	if err != nil {
		return fmt.Errorf("creating frontend filesystem: %w", err)
	}
	frontendHandler := newSPAStaticHandler(frontendFS)
	e.GET("/*", echo.WrapHandler(frontendHandler))

	addr := fmt.Sprintf(":%d", cfg.Port)

	errCh := make(chan error, 1)
	go func() {
		if err := e.Start(addr); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		// graceful shutdown
	case err := <-errCh:
		return fmt.Errorf("server error: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := e.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down server: %w", err)
	}

	return nil
}

func newSPAStaticHandler(frontendFS fs.FS) http.Handler {
	return http.FileServer(spaFallbackFileSystem{
		fs:           http.FS(frontendFS),
		fallbackPath: "index.html",
	})
}

type spaFallbackFileSystem struct {
	fs           http.FileSystem
	fallbackPath string
}

func (s spaFallbackFileSystem) Open(name string) (http.File, error) {
	openName := normalizeHTTPFSOpenName(name)
	fallbackOpenPath := normalizeHTTPFSOpenName(s.fallbackPath)

	file, err := s.fs.Open(openName)
	if err == nil {
		return file, nil
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if openName == "" || openName == "." || openName == fallbackOpenPath {
		return nil, err
	}
	if !isSPARoutePath(name) {
		return nil, err
	}

	fallbackFile, fallbackErr := s.fs.Open(fallbackOpenPath)
	if fallbackErr != nil {
		return nil, fmt.Errorf("opening SPA fallback %q for %q: %w", fallbackOpenPath, name, fallbackErr)
	}

	return fallbackFile, nil
}

func normalizeHTTPFSOpenName(name string) string {
	if name == "/" {
		return "."
	}
	return strings.TrimPrefix(name, "/")
}

func isSPARoutePath(requestPath string) bool {
	trimmed := strings.TrimSpace(requestPath)
	if trimmed == "" || trimmed == "/" {
		return false
	}

	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}

	if trimmed == "/api" || strings.HasPrefix(trimmed, "/api/") {
		return false
	}

	return path.Ext(path.Base(trimmed)) == ""
}

func isAllowedLocalDevOrigin(origin string) bool {
	parsedOrigin, err := url.Parse(origin)
	if err != nil {
		return false
	}

	if parsedOrigin.Scheme != "http" && parsedOrigin.Scheme != "https" {
		return false
	}

	hostname := parsedOrigin.Hostname()
	return hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
}

func applyBodyLimitMiddleware(e *echo.Echo) {
	// Keep skippers mutually exclusive so each request gets exactly one limit:
	// import uploads use the higher multipart-aware limit, everything else uses
	// the default API limit.
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		Limit: strconv.Itoa(api.ImportUploadBodyLimitBytes),
		Skipper: func(c echo.Context) bool {
			return !isImportUploadPath(c.Request().URL.Path)
		},
	}))

	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		Limit: strconv.Itoa(defaultBodyLimitBytes),
		Skipper: func(c echo.Context) bool {
			return isImportUploadPath(c.Request().URL.Path)
		},
	}))
}

func isImportUploadPath(requestPath string) bool {
	switch requestPath {
	case "/api/import/csv", "/api/import/librarything", "/api/import/json":
		return true
	}
	// Generic SourceConnector import endpoint:
	// /api/source-configs/<id>/import. The id is numeric but we accept
	// any non-empty, path-segment-safe token so routing-layer changes
	// (e.g., UUID keys) do not silently narrow the allowlist.
	const prefix = "/api/source-configs/"
	const suffix = "/import"
	if strings.HasPrefix(requestPath, prefix) && strings.HasSuffix(requestPath, suffix) {
		middle := requestPath[len(prefix) : len(requestPath)-len(suffix)]
		if middle != "" && !strings.ContainsAny(middle, "/") {
			return true
		}
	}
	return false
}

// applyPersistedDataDirOverride peeks at the persisted
// data_directory_override row via a READ-ONLY SQLite handle and, if valid,
// applies it to cfg. It is designed to have zero side effects on the
// pre-override database:
//
//   - If the DB file does not exist, it returns nil without creating it. The
//     first-run wizard will create the DB at cfg.DBPath on this startup.
//   - If the DB file exists but the app_config table is missing (pre-
//     migration DB, for example from a very old install), the missing table
//     is treated as "no override set" and nil is returned.
//   - Migrations are never run here. Migration failures at this stage used to
//     kill startup; with the read-only peek they cannot happen.
//   - All other errors (open/ping/query) are propagated; the caller logs and
//     continues with the original paths.
//
// On success with a valid override, cfg.DataDir and possibly cfg.DBPath are
// mutated in place per ApplyDataDirOverride's rules.
func applyPersistedDataDirOverride(ctx context.Context, cfg *config.Config) error {
	if cfg == nil {
		return errors.New("applyPersistedDataDirOverride: cfg must not be nil")
	}

	info, err := os.Stat(cfg.DBPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// No DB yet: nothing persisted can exist. First-run wizard will
			// create the DB on this startup at cfg.DBPath.
			return nil
		}
		return fmt.Errorf("statting pre-override database at %q: %w", cfg.DBPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("pre-override database path %q is a directory", cfg.DBPath)
	}

	conn, err := db.OpenReadOnly(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("opening pre-override database: %w", err)
	}
	override, readErr := readPersistedOverrideFromConn(ctx, conn)
	closeErr := conn.Close()
	if readErr != nil {
		if closeErr != nil {
			return fmt.Errorf("%w (additionally, closing pre-override database: %v)", readErr, closeErr)
		}
		return readErr
	}
	if closeErr != nil {
		return fmt.Errorf("closing pre-override database: %w", closeErr)
	}
	if override == "" {
		return nil
	}

	if err := config.ApplyDataDirOverride(cfg, override); err != nil {
		return fmt.Errorf("applying data_directory_override %q: %w", override, err)
	}
	log.Printf("data_directory_override applied: DataDir=%q DBPath=%q", cfg.DataDir, cfg.DBPath)
	return nil
}

// readPersistedOverrideFromConn reads the data_directory_override value
// directly from app_config via a read-only SQL connection, trimming
// whitespace. A missing row (sql.ErrNoRows) or missing app_config table
// (pre-migration DB) is treated as "unset" and returns "".
func readPersistedOverrideFromConn(ctx context.Context, conn *sql.DB) (string, error) {
	var value string
	err := conn.QueryRowContext(
		ctx,
		`SELECT value FROM app_config WHERE key = ?`,
		config.AppConfigKeyDataDirectoryOverride,
	).Scan(&value)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		// A pre-migration DB will report "no such table: app_config". Treat
		// this as "no override set" rather than a fatal error: the caller's
		// subsequent NewDB + RunMigrations will create the table.
		if strings.Contains(err.Error(), "no such table: app_config") {
			return "", nil
		}
		return "", fmt.Errorf("reading %s: %w", config.AppConfigKeyDataDirectoryOverride, err)
	}
	return strings.TrimSpace(value), nil
}

func newCORSConfig() middleware.CORSConfig {
	return middleware.CORSConfig{
		AllowOriginFunc: func(origin string) (bool, error) {
			// Allow localhost and 127.0.0.1 origins over HTTP or HTTPS (any port).
			return isAllowedLocalDevOrigin(origin), nil
		},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{
			echo.HeaderContentType,
			echo.HeaderAccept,
			echo.HeaderAuthorization,
			"X-Requested-With",
			"X-Admin-Token",
			"X-Signature-256",
		},
	}
}
