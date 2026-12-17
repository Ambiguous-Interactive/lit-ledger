// Package main is the entrypoint for the lit-ledger server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	echootel "github.com/labstack/echo-otel/v5"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	litledger "github.com/Ambiguous-Interactive/lit-ledger"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/oidcurl"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

const defaultBodyLimitBytes = 1 * 1024 * 1024 // 1 MiB

// main runs an operator command or starts the HTTP server.
func main() {
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "recover-calibre-cover":
		err = runCalibreCoverRecovery(os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "migrate":
		err = runMigrate(os.Args[2:], os.Stdout)
	default:
		err = run()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// Bootstrap logger used until [observability.Init] returns the
	// OTEL-bridged logger. Keeps pre-init diagnostics on stderr without
	// reaching for the global slog default.
	bootLogger := slog.New(slog.NewTextHandler(os.Stderr, nil))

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
	//
	// The override only relocates a SQLite file, so Postgres skips the peek.
	if cfg.DBDialect == config.DBDialectSQLite {
		oldDBPath := cfg.DBPath
		peekCtx, peekCancel := context.WithTimeout(ctx, 10*time.Second)
		if err := applyPersistedDataDirOverride(peekCtx, cfg, bootLogger); err != nil {
			bootLogger.Warn("applying persisted data_directory_override", slog.Any("err", err))
		}
		peekCancel()

		if cfg.DBPath != oldDBPath {
			logDataDirOverrideDBTransition(bootLogger, oldDBPath, cfg.DBPath)
		}
	}

	// Initialize OpenTelemetry providers BEFORE constructing the database
	// or the router so every downstream component sees a fully-wired
	// pipeline. Init never panics; it returns a usable shutdown closure on
	// any partial-init failure path. Defer ordering is critical: the
	// shutdown defer is registered BEFORE database.Close so Go's LIFO
	// guarantee runs OTEL flush AFTER database.Close completes.
	otelProviders, otelShutdown, err := observability.Init(ctx, observability.NewConfigFromEnv())
	if err != nil {
		return fmt.Errorf("initializing observability: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if shutdownErr := otelShutdown(shutdownCtx); shutdownErr != nil {
			otelProviders.Slog.Warn("shutting down observability", slog.Any("err", shutdownErr))
		}
	}()

	database, applied, err := openMigratedDatabase(context.Background(), cfg)
	if err != nil {
		return err
	}
	defer database.Close()
	otelProviders.Slog.Info("database ready",
		slog.String("dialect", cfg.DBDialect),
		slog.Int("migrations_applied", len(applied)),
	)

	// Construct the in-process eventbus spine. The ringer adapter wires
	// the bus into the OTEL ring buffer so every published event also
	// shows up under /api/otel/events. main.go owns the bus lifetime so
	// shutdown drains every subscriber's channel.
	bus := eventbus.New(
		eventbus.WithLogger(otelProviders.Slog),
		eventbus.WithRing(eventBusRingAdapter{ring: otelProviders.Ring}),
	)
	defer func() {
		// Best-effort TopicSystem stopping event so the dashboard's
		// system panel surfaces the transition before the bus drains.
		// Ignore publish failures — Close() is the next call regardless.
		bus.Publish(context.Background(), eventbus.MustNewEvent(
			eventbus.TopicSystem,
			eventbus.ActionStatus,
			eventbus.WithPayload(map[string]any{"event": "server.stopping"}),
			eventbus.WithInvalidate([]string{"system", "status"}),
		))
		bus.Close()
	}()
	// Announce a startup event on TopicSystem after observability has
	// initialized so dashboard subscribers learn the process came up.
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicSystem,
		eventbus.ActionStatus,
		eventbus.WithPayload(map[string]any{"event": "server.started"}),
		eventbus.WithInvalidate([]string{"system", "status"}),
	))
	// Emit a parallel TopicOTEL frame so the observability dashboard's
	// otel-topic subscribers (the in-app event tail) observe pipeline
	// startup. The OTEL ring sink already replays bus events into
	// /api/otel/events; this addition gives the otel topic a first-class
	// producer for pipeline-level state changes.
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicOTEL,
		eventbus.ActionStatus,
		eventbus.WithPayload(map[string]any{"event": "otel.pipeline.started"}),
		eventbus.WithInvalidate([]string{"otel"}),
	))

	e := echo.New()
	e.Logger = otelProviders.Slog
	e.HTTPErrorHandler = api.ErrorHandler

	e.Use(api.RequestID())
	// Replace the legacy log.Printf request logger with the OTEL semantic-
	// convention echo middleware. echootel records the canonical
	// `http.server.request.duration` histogram (with `http.route`,
	// `http.request.method`, and `http.response.status_code` attributes)
	// and starts a server span per request, plumbed through to the OTLP
	// exporter and the in-app ring buffer. The histogram's `_count` doubles
	// as the request counter so no separate counter is needed; running a
	// second middleware that recorded the same histogram would double-count
	// every request and break dashboard `_count` math.
	e.Use(echootel.NewMiddlewareWithConfig(echootel.Config{
		ServerName:     observability.DefaultServiceName,
		TracerProvider: otelProviders.Tracer,
		MeterProvider:  otelProviders.Meter,
	}))
	e.Use(middleware.Recover())
	applyBodyLimitMiddleware(e)
	e.Use(middleware.CORSWithConfig(newCORSConfig()))

	// Calibre scheduler: loads enabled schedules from the DB, fires sync/backup
	// jobs on their configured cadence, and writes tick outcomes back to
	// calibre_schedules. Kept separate from api.RegisterRoutes because the
	// lifecycle is process-scoped, not request-scoped: Start() runs once and
	// Stop() is invoked in the graceful shutdown block below. Construction
	// shares the sync service with RegisterRoutes so scheduled and manual
	// runs cannot overlap. The scheduler is constructed before RegisterRoutes so the
	// schedule CRUD handlers can call into it; it is Start()ed AFTER so
	// handlers do not receive traffic before the in-process runner is ready.
	logger := otelProviders.Slog
	calibreRepo := db.NewCalibreRepository(database)
	mainOpts := []services.Option{services.WithBus(bus), services.WithLogger(logger)}
	calibreSvc := services.NewCalibreSyncService(
		calibreRepo,
		db.NewBookRepository(database),
		db.NewAuthorRepository(database),
		db.NewTagRepository(database),
		db.NewBookFormatRepository(database),
		calibre.NewHasher(),
		mainOpts...,
	).WithEditions(db.NewEditionsRepository(database))
	megaBackupRepo := db.NewMegaBackupRepository(database)
	megaBackupEngine := backup.NewMegaLibraryEngine()
	configRepo := db.NewConfigRepository(database)
	megaBackupSvc := services.NewMegaBackupService(megaBackupRepo, megaBackupEngine, configRepo, mainOpts...)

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
	// Wire the eventbus into the scheduler so schedule create/update/
	// delete + tick state changes publish on TopicSchedules. The
	// scheduler does not accept ...Option in its constructor; the
	// shared services.WithBus option still applies via the setter.
	for _, opt := range mainOpts {
		opt(scheduler)
	}
	defer func() {
		if stopErr := scheduler.Stop(); stopErr != nil {
			logger.Warn("stopping calibre scheduler", slog.Any("err", stopErr))
		}
	}()

	routerSvcs := api.RegisterRoutes(e, database, cfg, scheduler, calibreSvc, bus, otelProviders)
	// Release the router's process-scoped background resources (metadata
	// cache cleanup goroutine + OpenLibrary rate-limit ticker) at the
	// process boundary. StopBackground only halts a self-contained TTL
	// eviction loop plus an inline-consumed ticker — Get/Set keep working
	// after Stop and nothing else in-process depends on the eviction loop
	// running — so its position in the LIFO defer chain is immaterial. It is
	// registered here, beside RegisterRoutes, purely for locality.
	defer routerSvcs.StopBackground()
	sourceSched := routerSvcs.SourceScheduler

	if err := scheduler.Start(ctx); err != nil {
		return fmt.Errorf("starting calibre scheduler: %w", err)
	}
	if sourceSched != nil {
		if err := sourceSched.Start(ctx); err != nil {
			logger.Warn("starting source scheduler", slog.Any("err", err))
		} else {
			defer func() {
				if stopErr := sourceSched.Stop(); stopErr != nil {
					logger.Warn("stopping source scheduler", slog.Any("err", stopErr))
				}
			}()
		}
	}

	// Stop the enrichment worker before the Calibre scheduler and database,
	// including when the worker is still retrying orphan repair.
	if enrichJobs := routerSvcs.EnrichmentJobs; enrichJobs != nil {
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if stopErr := enrichJobs.Stop(stopCtx); stopErr != nil {
				logger.Warn("stopping enrichment job service", slog.Any("err", stopErr))
			}
		}()
		if err := enrichJobs.Start(ctx); err != nil {
			logger.Warn("enrichment job service startup repair failed, will retry", slog.Any("err", err))
		}
	}

	// Shut down identity cleanup and the local upload workers before closing
	// their storage and database.
	if identityCleanup := routerSvcs.IdentityCleanup; identityCleanup != nil {
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if stopErr := identityCleanup.Stop(stopCtx); stopErr != nil {
				logger.Warn("stopping identity cleanup service", slog.Any("err", stopErr))
			}
		}()
		if err := identityCleanup.Start(ctx); err != nil {
			logger.Warn("starting identity cleanup service", slog.Any("err", err))
		}
	}

	// Dep registry + reconciler lifecycle.
	//
	// The reconciler is the SOLE production caller of Manager.EnsureRunning:
	// the boot-time goroutine fan-out that previously lived here was a
	// fire-and-forget retry-less loop, and a transient image-pull blip or
	// supervisor warmup race left the dep stuck in "not running" until the
	// process restarted. The reconciler ticks every 30s, retries with
	// exponential backoff, publishes phase transitions, and exposes a
	// synchronous TriggerEnsure path for the operator-facing
	// POST /api/deps/:id/ensure route.
	//
	// Defer order matters (LIFO): the reconciler's Stop runs first so the
	// supervising goroutine exits before the registry's Stop begins
	// running each Manager.Stop. See
	// .llm/skills/dependency-autohost.md "Lifecycle invariant" for the
	// regression context and load-bearing test.
	if depsReg := routerSvcs.DepsRegistry; depsReg != nil {
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := depsReg.Stop(stopCtx); err != nil {
				logger.Warn("supervisor: dep stop returned", slog.Any("err", err))
			}
		}()
		if rec := routerSvcs.Reconciler; rec != nil {
			defer rec.Stop()
			go func() {
				if err := rec.Start(ctx); err != nil {
					logger.Warn("deps reconciler exited", slog.Any("err", err))
				}
			}()
		}
	}

	e.GET("/api/health", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, api.ItemResponse[api.StatusPayload]{
			Data: api.StatusPayload{Status: "ok"},
		})
	})

	// /api/system/status is registered inside RegisterRoutes alongside
	// every other API route — the only side door retained at this scope
	// is /api/health, which is the boot-readiness probe. RegisterRoutes
	// constructs the SyncService and the SystemStatusHandler from the
	// shared *db.DB, so this scope no longer double-constructs either.

	frontendFS, err := fs.Sub(litledger.FrontendDist, "web/dist")
	if err != nil {
		return fmt.Errorf("creating frontend filesystem: %w", err)
	}
	frontendHandler := newSPAStaticHandler(frontendFS, cfg.OIDCRedirectURL)
	e.GET("/*", echo.WrapHandler(frontendHandler))

	var shutdownErr error
	server := echo.StartConfig{
		Address:         fmt.Sprintf(":%d", cfg.Port),
		HideBanner:      true,
		HidePort:        true,
		GracefulTimeout: 10 * time.Second,
		ListenerAddrFunc: func(addr net.Addr) {
			bootLogger.Info("http server started on", slog.String("address", addr.String()))
		},
		BeforeServeFunc: func(server *http.Server) error {
			// Bound the headers independently of slow, multipart uploads.
			server.ReadHeaderTimeout = 30 * time.Second
			server.ReadTimeout = 0
			return nil
		},
		OnShutdownError: func(err error) {
			shutdownErr = err
		},
	}
	if err := server.Start(ctx, e); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("server error: %w", err)
	}
	if shutdownErr != nil {
		return fmt.Errorf("shutting down server: %w", shutdownErr)
	}

	return nil
}

func newSPAStaticHandler(frontendFS fs.FS, oidcRedirectURL string) http.Handler {
	frontend := http.FileServer(spaFallbackFileSystem{
		fs:           http.FS(frontendFS),
		fallbackPath: "index.html",
	})
	const callbackPath = "/auth/callback"
	redirect, err := oidcurl.Setting(oidcRedirectURL, true)
	if err != nil || redirect.Path == callbackPath {
		return frontend
	}
	alias := redirect.Path
	if alias == "" {
		alias = "/"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == alias {
			query := r.URL.Query()
			if query.Has("state") && (query.Has("code") || query.Has("error")) {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Referrer-Policy", "no-referrer")
				target := callbackPath + "?" + r.URL.RawQuery
				//#nosec G710 -- the path is fixed and same-origin; request data only supplies the query.
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}
		frontend.ServeHTTP(w, r)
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
	isStagedUpload := func(c *echo.Context) bool {
		return c.Request().Method == http.MethodPut && c.Request().URL.Path == "/api/upload-session-content"
	}
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		LimitBytes: api.MaxStagedUploadBodyBytes,
		Skipper: func(c *echo.Context) bool {
			return !isStagedUpload(c)
		},
	}))
	// Keep the route-specific limits mutually exclusive.
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		LimitBytes: api.ImportUploadBodyLimitBytes,
		Skipper: func(c *echo.Context) bool {
			return !isImportUploadPath(c.Request().URL.Path)
		},
	}))

	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		LimitBytes: defaultBodyLimitBytes,
		Skipper: func(c *echo.Context) bool {
			return isImportUploadPath(c.Request().URL.Path) || isStagedUpload(c)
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
func applyPersistedDataDirOverride(ctx context.Context, cfg *config.Config, logger *slog.Logger) error {
	if cfg == nil {
		return errors.New("applyPersistedDataDirOverride: cfg must not be nil")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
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
	logger.Info("data_directory_override applied",
		slog.String("data_dir", cfg.DataDir),
		slog.String("db_path", cfg.DBPath),
	)
	return nil
}

// logDataDirOverrideDBTransition emits the post-apply diagnostics that
// accompany a data_directory_override that moved the active DB path. It is
// only meaningful when newDBPath != oldDBPath; callers gate on that.
//
//   - If a real (non-directory) file still sits at oldDBPath, warn that the
//     previous DB was left in place and must be moved/deleted manually.
//   - If nothing exists yet at newDBPath, note that a fresh DB will be
//     created on this startup.
//
// Extracted from run() so the warning emission is exercised by tests against
// a captured *slog.Logger instead of a stand-in stdlib log writer. A nil
// logger is tolerated (logs are discarded) so the helper is safe to call
// defensively.
func logDataDirOverrideDBTransition(logger *slog.Logger, oldDBPath, newDBPath string) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if info, err := os.Stat(oldDBPath); err == nil && !info.IsDir() {
		logger.Warn("data_directory_override applied: previous DB file left in place; move or delete it manually to complete migration",
			slog.String("active_db_path", newDBPath),
			slog.String("previous_db_path", oldDBPath),
		)
	}
	if _, err := os.Stat(newDBPath); errors.Is(err, os.ErrNotExist) {
		logger.Info("data_directory_override applied: a new DB will be created on this startup",
			slog.String("db_path", newDBPath),
		)
	}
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

// eventBusRingAdapter bridges the [eventbus.Bus]'s Ringer interface to the
// observability ring buffer without dragging the ring import into the
// eventbus package (which would create an import cycle).
type eventBusRingAdapter struct {
	ring *ringbuf.Ring
}

// RecordEvent forwards the bus's slim record into the per-process ring
// buffer so /api/otel/events serves the latest realtime events alongside
// spans / metrics / logs.
func (a eventBusRingAdapter) RecordEvent(rec eventbus.EventRecord) {
	if a.ring == nil {
		return
	}
	a.ring.RecordEvent(rec)
}

// newCORSConfig builds the Echo CORS configuration shared by every API
// route. AllowCredentials is enabled because the dashboard opens
// `EventSource(url, { withCredentials: true })` and the dev split-origin
// case (Vite on :5173 → API on :8080) sends cookies cross-origin. The
// browser refuses credentialed requests against `Access-Control-Allow-
// Origin: *`. The origin callback returns the specific origin only
// after it passes isAllowedLocalDevOrigin.
func newCORSConfig() middleware.CORSConfig {
	return middleware.CORSConfig{
		UnsafeAllowOriginFunc: func(_ *echo.Context, origin string) (string, bool, error) {
			if !isAllowedLocalDevOrigin(origin) {
				return "", false, nil
			}
			return origin, true, nil
		},
		AllowCredentials: true,
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{
			echo.HeaderContentType,
			echo.HeaderAccept,
			echo.HeaderAuthorization,
			"Range",
			"If-Range",
			"If-Match",
			"If-None-Match",
			"X-Requested-With",
			"X-Admin-Token",
			"X-Recovery-Token",
			"X-Signature-256",
		},
		ExposeHeaders: []string{"ETag", "Content-Range", "Accept-Ranges", echo.HeaderContentDisposition},
	}
}
