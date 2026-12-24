package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/llm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	webpushpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/notifications"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	connectorprod "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector/production"
	sourceslt "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

const (
	opdsCatalogPath = "/opds"
	opdsBrowsePath  = "/opds/browse"
	opdsSearchPath  = "/opds/search.xml"
)

// RouterServices is the bundle of process-scoped services constructed
// inside RegisterRoutes that cmd/server/main.go owns the lifecycle of.
//
// SourceScheduler is the gocron-backed scheduler for source connectors
// (LibraryThing imports, etc.); it must be Start()ed and Stop()ed at
// the process boundary. May be nil if construction failed (logged
// inside RegisterRoutes) — main.go skips lifecycle calls in that case.
//
// DepsRegistry is the per-process deps.Manager registry. EnsureRunning
// is invoked by main.go in goroutines (non-blocking startup); Stop is
// deferred at the process boundary with a 30s budget. The registry
// itself is goroutine-safe so HTTP handlers may access it via the
// DepsHandler without further synchronization.
//
// HealthCache is the shared TTL cache for dep HealthCheck results.
// /api/deps and /api/system/status both consult it so concurrent
// requests are coalesced via singleflight inside the cache.
type RouterServices struct {
	SourceScheduler *services.SourceSchedulerService
	DepsRegistry    *deps.Registry
	HealthCache     *deps.HealthCache
	// Reconciler is the dep lifecycle reconciler. main.go calls
	// Start(ctx) in a goroutine and defers Stop. The reconciler is the
	// SOLE production caller of Manager.EnsureRunning — see
	// .llm/skills/dependency-autohost/SKILL.md "Lifecycle invariant" and the
	// load-bearing test
	// internal/api/router_deps_lifecycle_test.go::TestRouterServices_DepsReconcilerInvokesEnsure.
	// May be nil when DepsRegistry is nil (router constructed without
	// dep wiring); tests can substitute a fake by zeroing this field.
	Reconciler *deps.Reconciler
	// EnrichmentJobs runs the persistent bulk metadata enrichment worker
	// loop. main.go owns its lifecycle (Start at boot — runs the orphan
	// repair sweep — Stop at shutdown so any in-flight book finishes
	// without abandoning per-book audit rows).
	EnrichmentJobs *services.EnrichmentJobService
	// IdentityCleanup periodically purges ephemeral identity rows and manages
	// local upload cleanup and validation. Main owns its Start/Stop lifecycle.
	IdentityCleanup *services.IdentityCleanupService
	// Bus is the in-process pub/sub spine wired into every realtime
	// service. May be nil for legacy callers that constructed the router
	// without observability; new code paths SHOULD always pass a non-nil
	// bus through [RegisterRoutes].
	Bus *eventbus.Bus
	// Providers exposes the OpenTelemetry providers + ring buffer wired
	// into the router. May be nil for tests that boot a minimal router.
	Providers *observability.Providers
	// MetadataCache is the TTL cache shared by the cached metadata
	// providers. Its periodic cleanup goroutine is started inside
	// RegisterRoutes; cmd/server defers MetadataCache.Stop() at the
	// process boundary and the api test helpers register a t.Cleanup so
	// the goroutine is never leaked. Populated by RegisterRoutes (both
	// return paths set it); StopBackground still nil-checks it as
	// defense-in-depth for a future partially-constructed value.
	MetadataCache *metadata.Cache
	// MetadataProvider is the OpenLibrary provider whose 1 rps rate-limit
	// ticker is released by Close(). cmd/server defers Close() for hygiene
	// even though its ticker is consumed inline (it does not leak a
	// goroutine). Populated by RegisterRoutes (both return paths set it);
	// StopBackground nil-checks it as defense-in-depth.
	MetadataProvider *metadata.OpenLibraryProvider

	uploadScratch *storage.LocalProvider
}

// StopBackground releases the router's process-scoped background resources
// that are NOT owned by a dedicated long-running service: the metadata
// cache cleanup goroutine and the OpenLibrary rate-limit ticker. It is
// idempotent. cmd/server defers it at the process boundary; the api test
// helpers register it via t.Cleanup so a test that builds a router never
// leaks the cleanup goroutine. The nil receiver and per-field nil checks
// are defense-in-depth so a partially-constructed (or nil) RouterServices
// is always a safe no-op.
func (s *RouterServices) StopBackground() {
	if s == nil {
		return
	}
	if s.MetadataCache != nil {
		s.MetadataCache.Stop()
	}
	if s.MetadataProvider != nil {
		s.MetadataProvider.Close()
	}
	if s.uploadScratch != nil {
		_ = s.uploadScratch.Close()
	}
}

// RegisterRoutes creates all repositories, services, and handlers, then
// registers every API route on the given Echo instance.
//
// scheduler is the process-scoped Calibre scheduler whose lifecycle lives in
// cmd/server/main.go; it is threaded through here so the per-library
// schedule CRUD endpoints can upsert/delete rows and have the live gocron
// runner pick the change up without a restart. A nil scheduler is tolerated
// (the handler is simply not registered) so non-production callers --
// tests that only need the non-calibre endpoints, or tooling that boots a
// minimal Echo instance -- do not have to construct the scheduler just to
// get a working router.
// calibreSvc is shared with the process scheduler so scheduled and API syncs
// acquire the same per-library lock. A nil service is created for standalone routers.
//
// Returns *RouterServices so cmd/server/main.go can fetch the deps
// registry/health-cache it needs for goroutine-launched EnsureRunning
// and graceful Stop. Tests that don't care about deps simply ignore
// the extra fields. (Phase 6 widened the return type from
// *services.SourceSchedulerService to *RouterServices; the bundle
// keeps the source scheduler available as a field for callers that
// previously used the bare scheduler.)
//
// router_contract_test.go performs an AST audit on this function's
// body, so the route-registration logic stays inline rather than
// being delegated to a helper.
func RegisterRoutes(e *echo.Echo, database *db.DB, cfg *config.Config, scheduler *services.SchedulerService, calibreSvc *services.CalibreSyncService, bus *eventbus.Bus, providers *observability.Providers) *RouterServices {
	// Repositories
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	contactRepo := db.NewContactRepository(database)
	loanRepo := db.NewLoanRepository(database)
	categoryRepo := db.NewCategoryRepository(database)
	tagRepo := db.NewTagRepository(database)
	configRepo := db.NewConfigRepository(database)
	identityBootstrapRepo := db.NewIdentityBootstrapRepository(database)
	userRepo := db.NewUserRepository(database)
	sessionRepo := db.NewSessionRepository(database)
	instanceAdminRepo := db.NewInstanceAdminRepository(database)
	invitationRepo := db.NewInvitationRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	libraryMembershipRepo := db.NewLibraryMembershipRepository(database)
	externalIdentityRepo := db.NewExternalIdentityRepository(database)
	oidcStateRepo := db.NewOIDCAuthStateRepository(database)
	auditRepo := db.NewAuditEventRepository(database)

	// Services. Shared options wire every option-aware service into the
	// configured logger and, when present, the in-process event bus. Both
	// options are no-ops for services that do not implement the matching hook,
	// so the same slice is safe to thread through heterogeneous constructors.
	routerLogger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if providers != nil && providers.Slog != nil {
		routerLogger = providers.Slog
	}
	// DB-backed job leases: every background loop this router constructs
	// (identity cleanup, enrichment worker, source scheduler) coordinates
	// its side effects through an exclusive lease so a rolling deploy's old
	// and new containers never run the same job twice.
	jobLeaseRepo := db.NewJobLeaseRepository(database)
	commonOpts := []services.Option{services.WithLogger(routerLogger), services.WithJobLeases(jobLeaseRepo)}
	if bus != nil {
		commonOpts = append(commonOpts, services.WithBus(bus))
	}
	bookSvc := services.NewBookService(bookRepo, commonOpts...).WithLibraryMemberships(libraryMembershipRepo)
	authorSvc := services.NewAuthorService(authorRepo, commonOpts...)
	contactSvc := services.NewContactService(contactRepo, commonOpts...)
	loanSvc := services.NewLoanService(loanRepo, bookRepo, contactRepo, commonOpts...).WithBookService(bookSvc)
	categorySvc := services.NewCategoryService(categoryRepo, commonOpts...)
	tagSvc := services.NewTagService(tagRepo, commonOpts...)
	configSvc := services.NewConfigService(configRepo, commonOpts...)
	identitySvc := services.NewIdentityService(identityBootstrapRepo, userRepo, sessionRepo, instanceAdminRepo, invitationRepo).WithLibraries(libraryRepo).WithMemberships(libraryMembershipRepo)
	if strings.TrimSpace(cfg.OIDCIssuerURL) != "" {
		oidcProvider, err := services.NewHTTPClientOIDCProvider(services.HTTPClientOIDCProviderConfig{
			IssuerURL:    cfg.OIDCIssuerURL,
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret,
			Scopes:       cfg.OIDCScopes,
			Logger:       routerLogger,
		})
		if err != nil {
			routerLogger.Error("failed to configure oidc provider", slog.Any("error", err))
		} else {
			identitySvc.WithOIDC(externalIdentityRepo, oidcStateRepo, oidcProvider)
		}
	}

	// Identity cleanup sweeper: bounds the growth of the ephemeral identity
	// tables (expired OIDC auth states, terminal sessions/invitations past
	// their retention window). Always constructed so the sweeper runs
	// regardless of whether OIDC is configured; main.go owns Start/Stop.
	identityCleanupSvc := services.NewIdentityCleanupService(
		oidcStateRepo,
		sessionRepo,
		invitationRepo,
		services.IdentityCleanupConfig{},
		commonOpts...,
	)

	const configReadTimeout = 2 * time.Second
	readConfigValue := func(key string) (string, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), configReadTimeout)
		defer cancel()

		row, err := configRepo.Get(ctx, key)
		if err != nil || row == nil {
			return "", false
		}
		return row.Value, true
	}

	// Handlers
	books := NewBookHandler(bookSvc)
	// bookFormatRepo is also used by the Calibre sync service below; we
	// construct it here so the BookHandler's cover/formats/download
	// surfaces can see the same repository. The calibre library resolver
	// returns the first active Calibre library path or ("", false) when
	// none is configured; the handlers downgrade to 404 in that case.
	bookFormatRepo := db.NewBookFormatRepository(database)
	editionsRepo := db.NewEditionsRepository(database)
	authors := NewAuthorHandler(authorSvc)
	contacts := NewContactHandler(contactSvc)
	loans := NewLoanHandler(loanSvc).WithBookService(bookSvc)
	categories := NewCategoryHandler(categorySvc)
	tags := NewTagHandler(tagSvc)
	config := NewConfigHandler(configSvc)
	auth := NewAuthHandler(identitySvc, cfg).WithAudit(auditRepo)
	audit := NewAuditHandler(auditRepo)
	libraries := NewLibraryHandler(libraryRepo, libraryMembershipRepo, userRepo).WithAudit(cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs)
	collections := NewCollectionHandler(db.NewCollectionRepository(database), libraryRepo)
	// The intake's staging role stays host-local scratch on every
	// deployment: reserved uploads are ephemeral copies while validation and
	// scanning run, and an interrupted stage must leave nothing behind. The
	// durable roles — published assets and their derived covers — follow the
	// configured provider.
	var uploadScratch *storage.LocalProvider
	if scratch, err := storage.NewLocalProvider(cfg.Storage.LocalRoot); err != nil {
		routerLogger.Error("failed to configure upload staging", slog.Any("error", err))
	} else {
		uploadScratch = scratch
	}
	// The durable roles follow the configured provider: local media on a
	// single host, object storage on a deployment whose hosts keep no
	// durable state. Both variables are bare interfaces assigned only on a
	// success path, so a failed configuration disables the intake instead of
	// boxing a nil concrete provider into the role.
	var uploadAssets storage.LibraryAssetStore
	var uploadCovers storage.GeneratedCoverStore
	switch cfg.Storage.Kind {
	case storage.KindLocal:
		if uploadScratch != nil {
			uploadAssets = uploadScratch
			uploadCovers = uploadScratch
		}
	case storage.KindS3:
		if err := cfg.Storage.Validate(); err != nil {
			routerLogger.Error("failed to configure the library asset store", slog.Any("error", err))
			break
		}
		provider, err := storage.NewS3Provider(cfg.Storage)
		if err != nil {
			routerLogger.Error("failed to configure the library asset store", slog.Any("error", err))
			break
		}
		uploadAssets = storage.NewS3LibraryAssetStore(provider)
		uploadCovers = storage.NewS3GeneratedCoverStore(provider)
	}
	uploadSessionRepo := db.NewUploadSessionRepository(database)
	// Staging is a concrete variable: a failed local-root configuration must
	// leave the role unset instead of boxing a nil provider into the
	// interface, where a plain nil check cannot see it.
	uploadStores := services.UploadStores{
		Assets:        uploadAssets,
		Covers:        uploadCovers,
		AssetProvider: cfg.Storage.Kind,
	}
	if uploadScratch != nil {
		uploadStores.Staging = uploadScratch
	}
	uploadSvc := services.NewUploadService(uploadSessionRepo, uploadStores, commonOpts...).WithClamAV(cfg.Storage.ClamdSocket)
	uploads := uploadSessionHandler{
		service: uploadSvc, audit: auditRepo,
		trustProxyHeaders: cfg.TrustProxyHeaders, trustedProxyCIDRs: cfg.TrustedProxyCIDRs,
	}
	identityCleanupSvc.WithUploadStaging(uploadSvc)
	opdsRepo := db.NewOPDSRepository(database)
	identityCleanupSvc.WithKOReaderProgress(opdsRepo)
	opds := opdsHandler{repo: opdsRepo, uploads: uploads}
	if cfg.OPDSPublicOrigin != "" {
		opds.publicCatalogURL = cfg.OPDSPublicOrigin + opdsCatalogPath
	}

	e.Use(routeAuthenticationMiddleware(identitySvc))

	// Auth routes
	e.GET("/api/auth/status", auth.AuthStatus)
	e.POST("/api/auth/bootstrap", auth.BootstrapFirstAdmin)
	e.POST("/api/auth/recovery-session", auth.CreateRecoverySession)
	e.GET("/api/auth/me", auth.Me)
	e.POST("/api/auth/logout", auth.Logout)
	e.POST("/api/auth/session/refresh", auth.RefreshSession)
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)
	e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)
	e.POST("/api/auth/invitations", auth.CreateInvitation)
	e.POST("/api/auth/invitations/oidc", auth.CreateOIDCInvitation)
	e.GET("/api/auth/invitations", auth.ListInvitations)
	e.POST("/api/auth/invitations/revoke", auth.RevokeInvitation)
	e.POST("/api/auth/invitations/redeem", auth.RedeemInvitation)
	e.POST("/api/auth/invitations/oidc/start", auth.StartOIDCInvitation)

	// Discovery for clients before sign-in. The payload is fixed at startup,
	// so the limiter only bounds anonymous floods.
	serverInfo := newServerInfoHandler(serverBuildVersion(), serverInfoAuthPayload{
		OIDC:           identitySvc.OIDCEnabled(),
		NativeRedirect: auth.nativeOIDCConfigured(),
		Invitations:    true,
	}, uploadSvc.IntakeReady())
	serverInfoRateLimit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      5,
			Burst:     20,
			ExpiresIn: time.Minute,
		}),
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return requestRateLimitIdentifier(c.Request(), cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs), nil
		},
		DenyHandler: func(c *echo.Context, identifier string, err error) error {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited server info request: identifier=%q", identifier))
			return c.JSON(http.StatusTooManyRequests, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusTooManyRequests,
					Message: "too many requests",
				},
			})
		},
	})
	e.GET("/api/server-info", serverInfo.ServerInfo, serverInfoRateLimit)

	// Audit routes
	e.GET("/api/audit/events", audit.List)

	// Shared library routes
	e.GET("/api/libraries", libraries.List)
	e.POST("/api/libraries", libraries.Create)
	e.PUT("/api/libraries", libraries.Update)
	e.GET("/api/library-memberships", libraries.ListMemberships)
	e.PUT("/api/library-memberships", libraries.UpsertMembership)
	e.GET("/api/library-membership-candidates", libraries.ListMembershipCandidates)
	e.GET("/api/collections", collections.List)
	e.POST("/api/collections", collections.Create)
	e.GET("/api/collections/detail", collections.Get)
	e.PUT("/api/collections", collections.Update)
	e.DELETE("/api/collections", collections.Delete)
	e.GET("/api/collection-books", collections.ListBooks)
	e.PUT("/api/collection-books", collections.AddBook)
	e.DELETE("/api/collection-books", collections.RemoveBook)
	e.PUT("/api/upload-sessions", uploads.Reserve)
	e.GET("/api/upload-sessions", uploads.Get)
	e.DELETE("/api/upload-sessions", uploads.Discard)
	e.PUT("/api/upload-session-content", uploads.Stage)
	e.PUT("/api/upload-session-review", uploads.ReviewEdition)
	e.PUT("/api/upload-session-publication", uploads.PublishEPUB)
	e.POST("/api/upload-session-publication", uploads.PublishConfirmedEPUB)
	e.GET("/api/opds-credentials", opds.ListCredentials)
	e.POST("/api/opds-credentials", opds.IssueCredential)
	e.DELETE("/api/opds-credentials", opds.RevokeCredential)
	e.GET(opdsCatalogPath, opds.Catalog)
	e.HEAD(opdsCatalogPath, opds.Catalog)
	e.GET(opdsBrowsePath, opds.Browse)
	e.HEAD(opdsBrowsePath, opds.Browse)
	e.GET(opdsSearchPath, opds.SearchDescription)
	e.HEAD(opdsSearchPath, opds.SearchDescription)
	e.GET("/opds/epubs/:id", opds.Download)
	e.HEAD("/opds/epubs/:id", opds.Download)
	e.GET("/opds/epubs/:id/cover", opds.Cover)
	e.HEAD("/opds/epubs/:id/cover", opds.Cover)
	e.GET("/opds/kosync/users/auth", opds.AuthorizeKOReader)
	e.GET("/opds/kosync/syncs/progress/:document", opds.GetKOReaderProgress)
	e.PUT("/opds/kosync/syncs/progress", opds.PutKOReaderProgress)
	e.GET("/api/book-epub-assets", uploads.ListPublishedEPUBs)
	e.DELETE("/api/book-epub-assets", uploads.RemovePublishedEPUB)
	e.GET("/api/book-epub-asset-download", uploads.DownloadEPUB)

	// Book routes
	e.GET("/api/books", books.List)
	e.POST("/api/books", books.Create)
	e.GET("/api/books/source-counts", books.SourceCounts)
	e.GET("/api/books/media-type-counts", books.MediaTypeCounts)
	e.GET("/api/books/:id", books.GetByID)
	e.PUT("/api/books/:id", books.Update)
	e.DELETE("/api/books/:id", books.Delete)
	e.GET("/api/books/:id/relationships", books.GetRelationships)
	e.PUT("/api/books/:id/relationships", books.SetRelationships)
	e.GET("/api/books/:id/cover", books.Cover)
	e.GET("/api/books/:id/loans", loans.ListByBook)
	e.GET("/api/books/:id/formats", books.ListFormats)
	e.GET("/api/books/:id/formats/:format/download", books.DownloadFormat)

	// Sources registry
	sourcesHandler := NewSourcesHandler()
	e.GET("/api/sources", sourcesHandler.List)

	// Author routes
	e.GET("/api/authors", authors.List)
	e.POST("/api/authors", authors.Create)
	e.GET("/api/authors/:id", authors.GetByID)
	e.PUT("/api/authors/:id", authors.Update)
	e.DELETE("/api/authors/:id", authors.Delete)

	// Contact routes
	e.GET("/api/contacts", contacts.List)
	e.POST("/api/contacts", contacts.Create)
	e.GET("/api/contacts/:id", contacts.GetByID)
	e.PUT("/api/contacts/:id", contacts.Update)
	e.DELETE("/api/contacts/:id", contacts.Delete)
	e.GET("/api/contacts/:id/loans", loans.ListByContact)

	// Loan routes
	e.GET("/api/loans", loans.ListActive)
	e.POST("/api/loans", loans.Create)
	e.GET("/api/loans/:id", loans.GetByID)
	e.POST("/api/loans/:id/return", loans.Return)

	// Category routes
	e.GET("/api/categories", categories.List)
	e.POST("/api/categories", categories.Create)
	e.GET("/api/categories/:id", categories.GetByID)
	e.DELETE("/api/categories/:id", categories.Delete)

	// Tag routes
	e.GET("/api/tags", tags.List)
	e.POST("/api/tags", tags.Create)
	e.GET("/api/tags/:id", tags.GetByID)
	e.PUT("/api/tags/:id", tags.Update)
	e.DELETE("/api/tags/:id", tags.Delete)

	// Config routes
	e.GET("/api/config", config.List)
	e.GET("/api/config/:key", config.Get)
	e.PUT("/api/config/:key", config.Set)
	e.DELETE("/api/config/:key", config.Delete)
	// Phase 6: bulk + single-key reset endpoints. Both honor the
	// registry's Resetable / Sensitivity / TestOnly flags and share a
	// per-IP rate limiter (1 / 10s) defined in config_reset.go.
	e.POST("/api/config/reset", config.ResetAll)
	e.POST("/api/config/:key/reset", config.ResetKey)

	// Wizard routes
	wizard := NewWizardHandler(configSvc)
	e.GET("/api/wizard", wizard.GetState)
	e.PUT("/api/wizard/:step", wizard.UpdateStep)

	// Search
	e.GET("/api/search", books.Search)

	// Metadata enrichment
	metadataRepo := db.NewMetadataRepository(database)

	// The OpenLibrary provider's rate-limit ticker and the metadata cache
	// cleanup goroutine are released through RouterServices.StopBackground
	// (deferred by cmd/server at the process boundary; registered via
	// t.Cleanup by the api test helpers). Both are surfaced on the returned
	// RouterServices so no background work outlives the router.
	olProvider := metadata.NewOpenLibraryProvider()
	var googleAPIKey string
	if value, ok := readConfigValue("google_books_api_key"); ok {
		googleAPIKey = value
	}
	gbProvider := metadata.NewGoogleBooksProvider(googleAPIKey)
	locProvider := metadata.NewLOCProvider()

	metadataCache := metadata.NewCache(24 * time.Hour)
	metadataCache.StartCleanup(time.Hour)
	cachedOL := metadata.NewCachedProvider(olProvider, metadataCache)
	cachedGB := metadata.NewCachedProvider(gbProvider, metadataCache)
	cachedLOC := metadata.NewCachedProvider(locProvider, metadataCache)

	enricher := metadata.NewEnricher(cachedOL, cachedGB, cachedLOC)
	// EnrichmentService gets the common opts (event bus) plus a
	// dedicated config-repo wiring so BulkApplyPolicy can read the
	// per-process overrides for the bulk apply confidence floor and
	// merge strategy.
	enrichmentSvcOpts := append([]services.Option{}, commonOpts...)
	enrichmentSvcOpts = append(enrichmentSvcOpts, services.WithConfigRepo(configRepo))
	enrichmentSvc := services.NewEnrichmentService(enricher, metadataRepo, bookRepo, authorRepo, enrichmentSvcOpts...)
	metadataHandler := NewMetadataHandler(enrichmentSvc).WithBookService(bookSvc)

	e.POST("/api/books/:id/enrich", metadataHandler.EnrichBook)
	e.GET("/api/books/:id/metadata-sources", metadataHandler.GetSources)
	e.GET("/api/metadata/search", metadataHandler.SearchMetadata)

	// Bulk metadata enrichment jobs (Fix 1). The service exposes a single
	// active job at a time; main.go owns the Start/Stop lifecycle so the
	// worker goroutine and the orphan-repair sweep run inside the
	// process's request boundary.
	enrichmentJobsRepo := db.NewEnrichmentJobsRepository(database)
	enrichmentJobsLogger := routerLogger
	enrichmentJobsOpts := commonOpts
	enrichmentJobsSvc := services.NewEnrichmentJobService(enrichmentJobsRepo, enrichmentSvc, bookRepo, enrichmentJobsLogger, enrichmentJobsOpts...)
	enrichmentJobsHandler := NewEnrichmentJobsHandler(enrichmentJobsSvc, cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs)

	e.POST("/api/enrichment/jobs", enrichmentJobsHandler.Enqueue)
	e.GET("/api/enrichment/jobs", enrichmentJobsHandler.List)
	e.GET("/api/enrichment/jobs/active", enrichmentJobsHandler.GetActive)
	e.POST("/api/enrichment/jobs/preview", enrichmentJobsHandler.Preview)
	e.GET("/api/enrichment/jobs/:id", enrichmentJobsHandler.GetJob)
	e.POST("/api/enrichment/jobs/:id/cancel", enrichmentJobsHandler.CancelJob)

	// Backup routes
	backupRepo := db.NewBackupRepository(database)
	backupEngine := backup.NewEngine(cfg.DBPath, filepath.Join(cfg.DataDir, "backups"))
	backupSvc := services.NewBackupService(backupRepo, backupEngine, database, commonOpts...)
	backupHandler := NewBackupHandler(backupSvc)

	e.POST("/api/backups", backupHandler.Create)
	e.GET("/api/backups", backupHandler.List)
	e.GET("/api/backups/:id", backupHandler.GetByID)
	e.DELETE("/api/backups/:id", backupHandler.Delete)
	e.POST("/api/backups/:id/verify", backupHandler.Verify)
	e.GET("/api/backups/:id/download", backupHandler.Download)

	// Import/Export routes
	importHistoryRepo := db.NewImportHistoryRepository(database)
	importSvc := services.NewImportService(importHistoryRepo, bookRepo, authorRepo, tagRepo, categoryRepo, metadataRepo, commonOpts...).WithEditions(editionsRepo)
	importExport := NewImportExportHandler(importSvc)

	// Source connector registry — populated after calibre & import services are
	// constructed below so each connector gets its adapter. The generic
	// source_configs repository backs the non-Calibre configs (migration 017);
	// Calibre continues to use calibre_libraries via its connector adapter.
	sourceConfigRepo := db.NewSourceConfigRepository(database)
	connectorRegistry := connector.NewRegistry()

	e.POST("/api/import/csv", importExport.ImportCSV)
	e.POST("/api/import/librarything", importExport.ImportLibraryThing)
	e.POST("/api/import/json", importExport.ImportJSON)

	e.GET("/api/import/history", importExport.ListHistory)
	e.GET("/api/import/history/:id", importExport.GetHistory)
	e.DELETE("/api/import/history/:id", importExport.DeleteHistory)
	e.GET("/api/export/json", importExport.ExportJSON)
	e.GET("/api/export/csv", importExport.ExportCSV)

	// Calibre integration routes
	calibreRepo := db.NewCalibreRepository(database)
	if calibreSvc == nil {
		calibreSvc = services.NewCalibreSyncService(calibreRepo, bookRepo, authorRepo, tagRepo, bookFormatRepo, calibre.NewHasher(), commonOpts...).WithEditions(editionsRepo)
	}
	if scheduler != nil {
		calibreSvc.WithScheduler(scheduler)
	}
	calibreHandler := NewCalibreHandler(calibreSvc)

	// Wire the BookHandler's cover/formats/download endpoints now that
	// the Calibre repository exists. The resolver scopes library roots to
	// the book being served, since a format's relative path only means
	// anything under the library that book synced from.
	books.WithEditions(editionsRepo)
	books.WithAudit(auditRepo, cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs)
	books.WithLogger(routerLogger)
	books.WithFormats(bookFormatRepo, newCalibreLibraryRootResolver(calibreRepo, routerLogger)).WithCalibreAssets(calibreRepo)

	// Source connectors: register the Calibre adapter + LibraryThing import
	// adapter with the shared registry so /api/source-connectors and
	// /api/source-configs/* can dispatch generically. Calibre continues to
	// expose its rich per-library endpoints below; the connector is a
	// thin overlay that lets the frontend list Calibre as a "Source".
	//
	// H5: The Calibre connector is wired with the filesystem service so
	// Test refuses library_path values outside the FS_BROWSE_ROOTS
	// allowlist. fsSvc is constructed below (it needs cfg.DataDir /
	// cfg.FSBrowseRoots that are only resolved at this point); build it
	// here and reuse the same pointer for the filesystem-browser handler
	// registration further down.
	calibreHint := func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("not a directory")
		}
		metaInfo, err := os.Lstat(filepath.Join(path, "metadata.db"))
		if err != nil {
			return err
		}
		if metaInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("metadata.db is a symlink")
		}
		if !metaInfo.Mode().IsRegular() {
			return errors.New("metadata.db is not a regular file")
		}
		return nil
	}
	fsSvc := services.NewFilesystemService(cfg.FSBrowseRoots, cfg.DataDir, calibreHint)
	// Production connectors are enumerated in one place (internal/sources/
	// connector/production) so router.go and the cross-connector contract
	// test consume the same list. Adding a new connector there auto-wires
	// it both into the HTTP surface and the guardrail test.
	// LibraryThing REST/RSS client factory. A production API key is NOT
	// stored in config — it lives per-source-config on each row — so we
	// build a fresh client per Test / Sync call with the apiKey from
	// cfg.Settings. The base URLs are shared across every client so
	// integration tests can redirect traffic to an httptest.Server via
	// LIBRARYTHING_REST_BASE / LIBRARYTHING_RSS_BASE.
	ltBaseOpts := []ltapi.ClientOption{}
	if cfg.LibraryThingRestBase != "" {
		ltBaseOpts = append(ltBaseOpts, ltapi.WithRestBase(cfg.LibraryThingRestBase))
	}
	if cfg.LibraryThingRssBase != "" {
		ltBaseOpts = append(ltBaseOpts, ltapi.WithRssBase(cfg.LibraryThingRssBase))
	}
	prodConnectors := connectorprod.Connectors(connectorprod.Deps{
		CalibreSync:          calibreSvc,
		CalibrePathValidator: fsSvc,
		LibraryThingImport:   importSvc,
		LibraryThingAPIClient: func(settings *sourceslt.LibraryThingSettings) sourceslt.APIClient {
			if settings == nil {
				return ltapi.NewClient("", ltBaseOpts...)
			}
			return ltapi.NewClient(settings.APIKey, ltBaseOpts...)
		},
	})
	for _, conn := range prodConnectors {
		if err := connectorRegistry.Register(conn); err != nil {
			e.Logger.Error(fmt.Sprintf("registering %q connector: %v", conn.SourceID(), err))
		}
	}
	sourcesV2Handler := NewSourcesHandlerV2(connectorRegistry, sourceConfigRepo)
	e.GET("/api/source-connectors", sourcesV2Handler.ListConnectors)
	e.GET("/api/source-configs", sourcesV2Handler.ListConfigs)
	e.POST("/api/source-configs", sourcesV2Handler.CreateConfig)
	e.GET("/api/source-configs/:id", sourcesV2Handler.GetConfig)
	e.PUT("/api/source-configs/:id", sourcesV2Handler.UpdateConfig)
	e.DELETE("/api/source-configs/:id", sourcesV2Handler.DeleteConfig)
	e.POST("/api/source-configs/:id/test", sourcesV2Handler.TestConfig)
	e.POST("/api/source-configs/:id/sync", sourcesV2Handler.SyncConfig)
	e.POST("/api/source-configs/:id/import", sourcesV2Handler.ImportConfig)
	e.PUT("/api/source-configs/:id/schedule", sourcesV2Handler.SetSchedule)
	e.DELETE("/api/source-configs/:id/schedule", sourcesV2Handler.ClearSchedule)

	e.GET("/api/calibre/libraries", calibreHandler.ListLibraries)
	e.POST("/api/calibre/libraries", calibreHandler.CreateLibrary)
	e.GET("/api/calibre/libraries/:id", calibreHandler.GetLibrary)
	e.PUT("/api/calibre/libraries/:id", calibreHandler.UpdateLibrary)
	e.DELETE("/api/calibre/libraries/:id", calibreHandler.DeleteLibrary)
	e.POST("/api/calibre/libraries/:id/sync", calibreHandler.TriggerSync)
	e.GET("/api/calibre/libraries/:id/sync/history", calibreHandler.GetSyncHistory)

	// Calibre overlap (read-only) and schedule (CRUD) endpoints. Construction
	// mirrors the calibreHandler wiring above so all Calibre routes share the
	// same repository. The overlap handler is always registered; the schedule
	// handler is registered only when a scheduler was threaded in (see the
	// RegisterRoutes doc comment for why it may be nil).
	overlapSvc := services.NewOverlapService(calibreRepo)
	overlapHandler := NewCalibreOverlapHandler(overlapSvc).WithBookService(bookSvc)

	e.GET("/api/calibre/overlap", overlapHandler.ListOverlap)
	e.GET("/api/calibre/books/:bookId/presence", overlapHandler.GetBookPresence)
	e.GET("/api/calibre/books/:bookId/versions", overlapHandler.GetBookVersions)
	e.GET("/api/calibre/copy-repair", calibreHandler.InspectCopyRepair)
	e.PUT("/api/calibre/copy-repair", calibreHandler.ApplyCopyRepair)

	if scheduler != nil {
		scheduleHandler := NewCalibreScheduleHandler(scheduler, calibreRepo)
		e.GET("/api/calibre/libraries/:libraryId/schedules", scheduleHandler.ListSchedules)
		e.POST("/api/calibre/libraries/:libraryId/schedules", scheduleHandler.CreateSchedule)
		e.PUT("/api/calibre/libraries/:libraryId/schedules/:kind", scheduleHandler.UpdateSchedule)
		e.DELETE("/api/calibre/libraries/:libraryId/schedules/:id", scheduleHandler.DeleteSchedule)
	}

	// Recommendation engine (shared across the /api/recommendations/*
	// and /api/books/:id/discover surfaces). The Provider registry and
	// the legacy Source-keyed pipeline both live on this one Engine so a
	// provider registered anywhere shows up everywhere; RecommendationService
	// registers the built-in LLMProvider during its constructor.
	embRepo := db.NewEmbeddingRepository(database)
	recRepo := db.NewRecommendationRepository(database)
	recCacheRepo := db.NewRecommendationCacheRepository(database)
	llmClient := llm.NewClientWithBaseURLResolver(
		cfg.OllamaURL,
		cfg.OllamaModel,
		cfg.OllamaEmbedModel,
		ollamaBaseURLResolver(cfg.OllamaURL, readConfigValue),
	)
	var tasteDiveAPIKey string
	if value, ok := readConfigValue("tastedive_api_key"); ok {
		tasteDiveAPIKey = value
	}
	tasteDiveClient := recommendations.NewTasteDiveClient(tasteDiveAPIKey)
	recEngine := recommendations.NewEngine(tasteDiveClient, recCacheRepo, bookRepo, authorRepo)

	recSvc := services.NewRecommendationService(recEngine, recRepo, embRepo, bookRepo, authorRepo, tagRepo, llmClient, commonOpts...)
	recHandler := NewRecommendationHandler(recSvc).WithBookService(bookSvc)
	engineHandler := NewRecommendationEngineHandler(recEngine).WithBookService(bookSvc)

	e.GET("/api/llm/status", recHandler.Status)
	e.GET("/api/llm/stats", recHandler.EmbeddingStats)
	e.POST("/api/llm/embed-all", recHandler.EmbedAllBooks)
	e.GET("/api/recommendations", recHandler.ListRecent)
	e.GET("/api/recommendations/providers", recHandler.ListProviders)
	e.GET("/api/books/:id/recommendations", recHandler.GetRecommendations)
	e.POST("/api/books/:id/recommendations", recHandler.GenerateRecommendations)
	e.POST("/api/books/:id/similar", recHandler.FindSimilar)
	e.POST("/api/books/:id/embed", recHandler.EmbedBook)
	e.POST("/api/books/:id/enhance-llm", recHandler.EnhanceBook)
	e.POST("/api/recommendations/:id/dismiss", recHandler.DismissRecommendation)

	e.GET("/api/books/:id/discover", engineHandler.Recommend)
	e.GET("/api/books/:id/discover/cached", engineHandler.GetCachedRecommendations)
	e.GET("/api/discover/awards", engineHandler.DiscoverAwards)
	e.GET("/api/discover/awards/lists", engineHandler.ListAwards)

	// Calibre Library Backup routes
	//
	// The user-facing "Mega Library Backup" feature is really a Calibre
	// library directory backup; Stage 2 of the media-source rework renames
	// the external surface to `/api/backup/calibre/*`. The legacy
	// `/api/mega-backup/*` prefix continues to serve the same handlers for
	// one release with a `Deprecation: true` response header emitted by
	// `deprecatedPrefixHeader` so API clients can see the rename in the
	// wire response without breaking.
	megaBackupRepo := db.NewMegaBackupRepository(database)
	megaBackupEngine := backup.NewMegaLibraryEngine()
	megaBackupSvc := services.NewMegaBackupService(megaBackupRepo, megaBackupEngine, configRepo, commonOpts...)
	megaBackupHandler := NewMegaBackupHandler(megaBackupSvc)

	calibreBackupRoutes := []struct {
		method string
		path   string
		h      echo.HandlerFunc
	}{
		{http.MethodPost, "/run", megaBackupHandler.RunBackup},
		{http.MethodGet, "/status", megaBackupHandler.GetStatus},
		{http.MethodGet, "/history", megaBackupHandler.ListHistory},
		{http.MethodGet, "/history/:id", megaBackupHandler.GetHistory},
		{http.MethodDelete, "/history/:id", megaBackupHandler.DeleteHistory},
		{http.MethodPost, "/verify/:id", megaBackupHandler.Verify},
		{http.MethodPost, "/restore", megaBackupHandler.Restore},
		{http.MethodGet, "/config", megaBackupHandler.GetConfig},
		{http.MethodPut, "/config", megaBackupHandler.SaveConfig},
	}

	// Canonical prefix.
	for _, r := range calibreBackupRoutes {
		e.Add(r.method, "/api/backup/calibre"+r.path, r.h)
	}
	// Legacy alias with Deprecation advertisement on every response.
	deprecated := deprecatedPrefixHeader("/api/backup/calibre")
	for _, r := range calibreBackupRoutes {
		e.Add(r.method, "/api/mega-backup"+r.path, r.h, deprecated)
	}

	// Ebook sync routes
	syncRepo := db.NewSyncRepository(database)
	syncSvc := services.NewSyncService(syncRepo, commonOpts...)
	ingestSvc := services.NewIngestService(syncRepo, bookRepo, authorRepo, commonOpts...)
	syncHandler := NewSyncHandler(ingestSvc, syncSvc, e.Logger)
	webhookHandler := NewWebhookHandler(ingestSvc, syncSvc)
	feedHandler := NewFeedHandler(cfg.TrustProxyHeaders).WithBookService(bookSvc)

	e.GET("/api/sync/configs", syncHandler.ListConfigs)
	e.POST("/api/sync/configs", syncHandler.CreateConfig)
	e.GET("/api/sync/configs/:id", syncHandler.GetConfig)
	e.PUT("/api/sync/configs/:id", syncHandler.UpdateConfig)
	e.DELETE("/api/sync/configs/:id", syncHandler.DeleteConfig)
	e.POST("/api/sync/configs/:id/start", syncHandler.StartWatcher)
	e.POST("/api/sync/configs/:id/stop", syncHandler.StopWatcher)
	e.GET("/api/sync/events", syncHandler.ListEvents)
	e.GET("/api/sync/events/:id", syncHandler.GetEvent)
	e.POST("/api/webhooks/ebook-ready", webhookHandler.HandleEbookReady)
	e.GET("/api/feeds/recent.xml", feedHandler.RecentBooks)

	// Dependency registry + health cache for Phase 6 /api/deps and the
	// per-dep summary in /api/system/status. The registry is constructed
	// here so router.go owns its lifecycle alongside the rest of the
	// per-process services; cmd/server/main.go fetches it via the
	// RouterServices return value to goroutine-launch EnsureRunning and
	// defer Stop. The EnabledFunc reads dep.<id>.enabled from the config
	// repository so the registry's enabled-only views (AllEnabled, Stop,
	// Enabled) reflect operator toggles without restart.
	depsRegistry := deps.NewRegistry(
		deps.WithEnabledFunc(func(depID string) bool {
			value, ok := readConfigValue("dep." + depID + ".enabled")
			if !ok {
				// Missing row => default enabled. The wizard / settings
				// page is the only writer; absence means the user never
				// toggled. Phase 3.5's settings registration ships
				// Timeout/error also fail-open for availability.
				// dep.*.enabled with Default=true.
				return true
			}
			return strings.EqualFold(strings.TrimSpace(value), "true")
		}),
		deps.WithStopBudget(30*time.Second),
	)
	healthCache := deps.NewHealthCache(0)
	healthCache.SetOnChangePanicHandler(func(depID string, recovered any, stack []byte) {
		routerLogger.Error("dep health change hook panicked",
			slog.String("dep", depID),
			slog.Any("recovered", recovered),
			slog.String("stack", string(stack)),
		)
	})
	// Wire the dep-health change hook into the bus so a flip in any
	// Manager.HealthCheck snapshot publishes a TopicDeps frame. The hook
	// is a no-op when bus is nil (test routers without observability).
	if bus != nil {
		healthCache.SetOnChange(func(depID string, hadPrev bool, prev, next deps.Health) {
			payload := map[string]any{
				"depId":         depID,
				"healthy":       next.Healthy,
				"reason":        next.Reason,
				"reported":      string(next.Reported),
				"effective":     string(next.Effective),
				"reportedMode":  string(next.Reported),
				"effectiveMode": string(next.Effective),
			}
			data, mErr := json.Marshal(payload)
			if mErr != nil {
				return
			}
			evt := eventbus.MustNewEvent(
				eventbus.TopicDeps,
				eventbus.ActionStatus,
				eventbus.WithResource("dep", depID),
				eventbus.WithInvalidate(
					[]string{"deps"},
					[]string{"deps", depID},
					[]string{"activity"},
					[]string{"system", "status"},
				),
				eventbus.WithPayload(json.RawMessage(data)),
			)
			bus.Publish(context.Background(), evt)
		})
	}
	// Register the concrete Calibre + Ollama managers. Failure to register
	// is logged but non-fatal — a misconfigured dep must not abort boot.
	// /api/deps and /api/system/status surface the empty registry as
	// "no deps managed" until the operator fixes whatever produced the
	// registration error.
	// Lifecycle reconciler. The reconciler is the SOLE production caller
	// of Manager.EnsureRunning (the boot-time goroutine fan-out in
	// cmd/server/main.go was deleted in favor of this path). Start /
	// Stop are owned by main.go so the lifecycle nests correctly with
	// the registry's Stop fan-out (LIFO: reconciler stops first, then
	// registry's Stop runs the per-dep Stop). See
	// .llm/skills/dependency-autohost/SKILL.md "Lifecycle invariant".
	reconcilerLogger := slog.New(slog.DiscardHandler)
	if providers != nil && providers.Slog != nil {
		reconcilerLogger = providers.Slog
	}
	for _, depErr := range registerDependencyManagers(depsRegistry, configRepo, reconcilerLogger) {
		reconcilerLogger.Error("failed to register dep manager", "error", depErr)
	}
	var reconcilerBus deps.ReconcilerPublisher
	if bus != nil {
		reconcilerBus = bus
	}
	depsReconciler := deps.NewReconciler(depsRegistry, healthCache, reconcilerBus, reconcilerLogger, nil)

	// System status: per-subsystem availability for the dashboard's
	// fresh-install affordances. Wired after both calibreSvc and syncSvc
	// are constructed so the handler reuses the same singletons every
	// other route in this router shares — no double-construction of the
	// SyncService elsewhere in the boot sequence.
	systemStatusHandler := NewSystemStatusHandler(calibreSvc, syncSvc).WithDeps(depsRegistry, healthCache)
	e.GET("/api/system/status", systemStatusHandler.GetStatus)

	// Phase 6: dep status surface. Per-dep details (mode, health,
	// endpoint) for the Settings UI and operator dashboards. Health is
	// computed via the shared HealthCache so concurrent requests are
	// coalesced.
	depsHandler := NewDepsHandler(depsRegistry, healthCache).
		WithLogger(routerLogger).
		WithReconciler(depsReconciler)
	e.GET("/api/deps", depsHandler.List)
	e.GET("/api/deps/:id", depsHandler.Get)
	e.POST("/api/deps/:id/ensure", depsHandler.Ensure)
	e.POST("/api/deps/:id/restart", depsHandler.Restart)

	// Web Push routes (created before notification service so it can be injected)
	pushSubRepo := db.NewPushSubscriptionRepository(database)
	webPushSvc := webpushpkg.NewWebPushService(pushSubRepo, configRepo)
	push := NewPushHandler(webPushSvc)

	e.GET("/api/push/vapid-key", push.GetVAPIDKey)
	e.POST("/api/push/subscribe", push.Subscribe)
	e.POST("/api/push/unsubscribe", push.Unsubscribe)
	e.GET("/api/push/subscriptions", push.ListSubscriptions)

	unsafeAdmin := unsafeAdminMiddleware(cfg)
	unsafeAdminRateLimit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      5,
			Burst:     5,
			ExpiresIn: time.Minute,
		}),
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return requestRateLimitIdentifier(c.Request(), cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs), nil
		},
		DenyHandler: func(c *echo.Context, identifier string, err error) error {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited unsafe admin endpoint request: identifier=%q", identifier))
			return c.JSON(http.StatusTooManyRequests, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusTooManyRequests,
					Message: "too many requests",
				},
			})
		},
	})
	if cfg.UnsafeAdminEndpoints {
		if cfg.AdminToken == "" {
			e.Logger.Warn("ENABLE_UNSAFE_ADMIN_ENDPOINTS is true without ADMIN_TOKEN; tokenless unsafe admin access is loopback-only and ignores forwarded headers regardless of proxy trust settings")
		}
		e.POST("/api/push/test", push.TestPush, unsafeAdmin, unsafeAdminRateLimit)
		admin := NewAdminHandler(bookSvc)
		e.POST("/api/admin/reattribute-source", admin.ReattributeSource, unsafeAdmin, unsafeAdminRateLimit)
	} else {
		e.Logger.Warn("unsafe admin endpoints are disabled; set ENABLE_UNSAFE_ADMIN_ENDPOINTS=true to expose push test endpoints")
	}

	// AWS SNS mobile push routes (optional, config-gated)
	var snsSvc *webpushpkg.SNSService
	if cfg.SNSEnabled {
		deviceRegRepo := db.NewDeviceRegistrationRepository(database)
		snsCfg := webpushpkg.SNSConfig{
			Enabled:            cfg.SNSEnabled,
			Region:             cfg.SNSRegion,
			TopicARN:           cfg.SNSTopicARN,
			PlatformARNAndroid: cfg.SNSPlatformARNAndroid,
			PlatformARNiOS:     cfg.SNSPlatformARNiOS,
		}
		snsSvc = webpushpkg.NewSNSService(snsCfg, deviceRegRepo)
		snsHandler := NewSNSHandler(snsSvc)

		e.POST("/api/push/devices", snsHandler.RegisterDevice)
		e.GET("/api/push/devices", snsHandler.ListDevices)
		e.DELETE("/api/push/devices/:id", snsHandler.DeleteDevice)
		if cfg.UnsafeAdminEndpoints {
			e.POST("/api/push/devices/test", snsHandler.TestPush, unsafeAdmin, unsafeAdminRateLimit)
		}
	}

	// Notification routes
	notificationRepo := db.NewNotificationRepository(database)
	notificationSvc := services.NewNotificationService(notificationRepo, libraryMembershipRepo, webPushSvc, snsSvc, commonOpts...)
	notifications := NewNotificationHandler(notificationSvc)

	e.GET("/api/notifications", notifications.List)
	e.GET("/api/notifications/stream", notifications.Stream)
	e.GET("/api/notifications/unread-count", notifications.UnreadCount)
	e.GET("/api/notifications/:id", notifications.GetByID)
	e.PUT("/api/notifications/:id/read", notifications.MarkAsRead)
	e.PUT("/api/notifications/read-all", notifications.MarkAllAsRead)
	e.DELETE("/api/notifications/:id", notifications.Delete)

	// Universal realtime SSE + OpenTelemetry ring views. Both are
	// registered only when the corresponding dependency is present so
	// minimal test routers (no bus, no providers) keep booting; in
	// production main.go always wires both.
	if bus != nil {
		eventsHandler := NewEventsHandler(bus, notificationSvc)
		eventsHandler.identity = identitySvc
		e.GET("/api/events", eventsHandler.Stream)

		// Activity aggregator: pre-shaped /activity snapshot + SSE
		// stream so the new top-level /activity page renders in-flight
		// jobs without joining the raw event stream client-side.
		activitySvc := services.NewActivityService(
			enrichmentJobsSvc,
			calibreSvc,
			megaBackupSvc,
			depsRegistry,
			healthCache,
			depsReconciler,
			bus,
			services.WithLogger(routerLogger),
		)
		activityHandler := NewActivityHandler(activitySvc)
		e.GET("/api/activity", activityHandler.List)
		e.GET("/api/activity/stream", activityHandler.Stream)
	}
	if providers != nil && providers.Ring != nil {
		otelHandler := NewOTELHandler(providers.Ring)
		e.GET("/api/otel/spans", otelHandler.Spans)
		e.GET("/api/otel/spans/export", otelHandler.ExportSpans)
		e.GET("/api/otel/metrics", otelHandler.Metrics)
		e.GET("/api/otel/metrics/export", otelHandler.ExportMetrics)
		e.GET("/api/otel/logs", otelHandler.Logs)
		e.GET("/api/otel/logs/export", otelHandler.ExportLogs)
		e.GET("/api/otel/events", otelHandler.Events)
		e.GET("/api/otel/events/export", otelHandler.ExportEvents)
	}

	// User content routes (ratings, reviews, reading status, reading progress, personal recommendations)
	ratingRepo := db.NewUserRatingRepository(database)
	reviewRepo := db.NewUserReviewRepository(database)
	statusRepo := db.NewReadingStatusRepository(database)
	personalRecRepo := db.NewPersonalRecommendationRepository(database)
	progressRepo := db.NewReadingProgressRepository(database)
	userContentSvc := services.NewUserContentService(ratingRepo, reviewRepo, statusRepo, personalRecRepo, progressRepo, bookRepo, contactRepo)
	userContent := NewUserContentHandler(userContentSvc)

	e.GET("/api/books/:id/rating", userContent.GetRating)
	e.PUT("/api/books/:id/rating", userContent.SetRating)
	e.DELETE("/api/books/:id/rating", userContent.DeleteRating)
	e.GET("/api/ratings", userContent.ListRatings)

	e.GET("/api/books/:id/review", userContent.GetReview)
	e.PUT("/api/books/:id/review", userContent.SetReview)
	e.DELETE("/api/books/:id/review", userContent.DeleteReview)
	e.GET("/api/reviews", userContent.ListReviews)

	e.GET("/api/books/:id/reading-status", userContent.GetReadingStatus)
	e.PUT("/api/books/:id/reading-status", userContent.SetReadingStatus)
	e.DELETE("/api/books/:id/reading-status", userContent.DeleteReadingStatus)
	e.GET("/api/reading-status", userContent.ListReadingStatuses)
	e.GET("/api/reading-status/counts", userContent.ReadingStatusCounts)

	e.GET("/api/books/:id/progress", userContent.GetReadingProgress)
	e.PUT("/api/books/:id/progress", userContent.SetReadingProgress)
	e.DELETE("/api/books/:id/progress", userContent.DeleteReadingProgress)

	e.POST("/api/books/:id/recommend", userContent.RecommendToContact)
	e.GET("/api/personal-recommendations/:id", userContent.GetPersonalRecommendation)
	e.GET("/api/books/:id/personal-recommendations", userContent.ListBookRecommendations)
	e.GET("/api/contacts/:id/personal-recommendations", userContent.ListContactRecommendations)
	e.DELETE("/api/personal-recommendations/:id", userContent.DeletePersonalRecommendation)

	// Content report routes (UGC policy): members report a book or a fellow
	// member to their library admins, who review and dismiss the queue. The
	// two admin surfaces are library-admin scoped in auth_middleware.go and
	// narrowed per library by the handler.
	contentReportRepo := db.NewContentReportRepository(database)
	reportSvc := services.NewReportService(contentReportRepo, bookRepo, libraryRepo, libraryMembershipRepo)
	reports := NewReportHandler(reportSvc).WithAudit(auditRepo, cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs)

	e.POST("/api/books/:id/report", reports.CreateBookReport)
	e.POST("/api/library-memberships/report", reports.CreateMemberReport)
	e.GET("/api/reports", reports.List)
	e.POST("/api/reports/:id/dismiss", reports.Dismiss)

	// Profile / self-service routes (profile + preferences, data export,
	// account deactivation, hard data-erasure delete). Principal-scoped: every
	// handler operates on the authenticated caller's own user id. userRepo was
	// constructed at the top of RegisterRoutes; ratingRepo, reviewRepo, and
	// statusRepo are reused from the user-content block above. The last-admin
	// guard, session revocation, and full per-user content erasure are enforced
	// atomically inside userRepo, so no session or instance-admin repo
	// dependency is needed here.
	preferenceRepo := db.NewUserPreferenceRepository(database)
	profileSvc := services.NewProfileService(userRepo, preferenceRepo, ratingRepo, reviewRepo, statusRepo).
		WithUploadSessions(uploadSessionRepo)
	profile := NewProfileHandler(profileSvc)
	e.GET("/api/profile", profile.Get)
	e.PUT("/api/profile", profile.Update)
	e.GET("/api/profile/export", profile.Export)
	e.GET("/api/profile/export/storygraph", profile.ExportStoryGraph)
	e.POST("/api/profile/deactivate", profile.Deactivate)
	e.POST("/api/profile/delete", profile.Delete)

	// Filesystem browser routes (rate-limited, no admin token required).
	// fsSvc was constructed earlier (above the connector registry) so the
	// Calibre SourceConnector can share the same allowlist helper. The
	// calibreHint closure inlines the metadata.db signature check there;
	// see that construction site for the security rationale.
	fsHandler := NewFilesystemHandler(fsSvc)
	fsRateLimit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      10,
			Burst:     20,
			ExpiresIn: time.Minute,
		}),
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return requestRateLimitIdentifier(c.Request(), cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs), nil
		},
		DenyHandler: func(c *echo.Context, identifier string, err error) error {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited filesystem browser request: identifier=%q", identifier))
			return c.JSON(http.StatusTooManyRequests, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusTooManyRequests,
					Message: "too many requests",
				},
			})
		},
	})

	e.GET("/api/fs/roots", fsHandler.ListRoots, fsRateLimit)
	e.GET("/api/fs/browse", fsHandler.Browse, fsRateLimit)
	e.GET("/api/fs/stat", fsHandler.Stat, fsRateLimit)
	e.POST("/api/fs/mkdir", fsHandler.Mkdir, fsRateLimit)

	// Auto-start active folder_watch watchers
	syncHandler.AutoStartWatchers()

	// Construct the source-config scheduler now that the registry is fully
	// populated. Returning it lets cmd/server/main.go own the lifecycle
	// (Start / Stop) alongside the Calibre scheduler. A construction
	// failure is logged and nil is returned; source-config scheduling will
	// simply be absent in that degraded mode.
	//
	// Two-step handler wiring: sourcesV2Handler was constructed above
	// without a reloader (so the router's ordering constraints -- the
	// handler must exist before we register routes -- stay simple). Now
	// that the scheduler exists, inject it so SetSchedule / ClearSchedule
	// can push mutations into the live runner without a restart.
	// providers may be nil for legacy/test routers; fall back to a
	// no-op slog.Logger to keep the scheduler logger non-nil without
	// leaking output.
	sourceSchedLogger := routerLogger
	sourceSched, err := services.NewSourceSchedulerService(sourceConfigRepo, connectorRegistry, sourceSchedLogger, commonOpts...)
	if err != nil {
		e.Logger.Error(fmt.Sprintf("constructing source scheduler: %v", err))
		// Even on a scheduler construction failure, the deps registry
		// and health cache are still useful — main.go uses them to
		// invoke EnsureRunning / Stop on registered managers regardless
		// of whether the source scheduler is available.
		return &RouterServices{
			SourceScheduler:  nil,
			DepsRegistry:     depsRegistry,
			HealthCache:      healthCache,
			Reconciler:       depsReconciler,
			EnrichmentJobs:   enrichmentJobsSvc,
			IdentityCleanup:  identityCleanupSvc,
			Bus:              bus,
			Providers:        providers,
			MetadataCache:    metadataCache,
			MetadataProvider: olProvider,
			uploadScratch:    uploadScratch,
		}
	}
	sourcesV2Handler.SetReloader(sourceSched)
	return &RouterServices{
		SourceScheduler:  sourceSched,
		DepsRegistry:     depsRegistry,
		HealthCache:      healthCache,
		Reconciler:       depsReconciler,
		EnrichmentJobs:   enrichmentJobsSvc,
		IdentityCleanup:  identityCleanupSvc,
		Bus:              bus,
		Providers:        providers,
		MetadataCache:    metadataCache,
		MetadataProvider: olProvider,
		uploadScratch:    uploadScratch,
	}
}
