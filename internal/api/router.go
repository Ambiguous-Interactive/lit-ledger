package api

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/llm"
	"github.com/wallstop/lit-ledger/internal/metadata"
	webpushpkg "github.com/wallstop/lit-ledger/internal/notifications"
	"github.com/wallstop/lit-ledger/internal/recommendations"
	"github.com/wallstop/lit-ledger/internal/services"
)

// RegisterRoutes creates all repositories, services, and handlers, then
// registers every API route on the given Echo instance.
func RegisterRoutes(e *echo.Echo, database *db.DB, cfg *config.Config) {
	// Repositories
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	contactRepo := db.NewContactRepository(database)
	loanRepo := db.NewLoanRepository(database)
	categoryRepo := db.NewCategoryRepository(database)
	tagRepo := db.NewTagRepository(database)
	configRepo := db.NewConfigRepository(database)

	// Services
	bookSvc := services.NewBookService(bookRepo)
	authorSvc := services.NewAuthorService(authorRepo)
	contactSvc := services.NewContactService(contactRepo)
	loanSvc := services.NewLoanService(loanRepo, contactRepo)
	categorySvc := services.NewCategoryService(categoryRepo)
	tagSvc := services.NewTagService(tagRepo)
	configSvc := services.NewConfigService(configRepo)

	// Handlers
	books := NewBookHandler(bookSvc)
	authors := NewAuthorHandler(authorSvc)
	contacts := NewContactHandler(contactSvc)
	loans := NewLoanHandler(loanSvc)
	categories := NewCategoryHandler(categorySvc)
	tags := NewTagHandler(tagSvc)
	config := NewConfigHandler(configSvc)

	// Book routes
	e.GET("/api/books", books.List)
	e.POST("/api/books", books.Create)
	e.GET("/api/books/:id", books.GetByID)
	e.PUT("/api/books/:id", books.Update)
	e.DELETE("/api/books/:id", books.Delete)
	e.GET("/api/books/:id/relationships", books.GetRelationships)
	e.PUT("/api/books/:id/relationships", books.SetRelationships)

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

	// Wizard routes
	wizard := NewWizardHandler(configSvc)
	e.GET("/api/wizard", wizard.GetState)
	e.PUT("/api/wizard/:step", wizard.UpdateStep)

	// Search
	e.GET("/api/search", books.Search)

	// Metadata enrichment
	metadataRepo := db.NewMetadataRepository(database)

	// The OpenLibrary provider's rate-limit ticker lives for the process lifetime,
	// which is acceptable since the server runs until shutdown. Call
	// olProvider.Close() if you ever need to release it (e.g. in tests).
	olProvider := metadata.NewOpenLibraryProvider()
	var googleAPIKey string
	if cfg, err := configRepo.Get(context.Background(), "google_books_api_key"); err == nil {
		googleAPIKey = cfg.Value
	}
	gbProvider := metadata.NewGoogleBooksProvider(googleAPIKey)
	locProvider := metadata.NewLOCProvider()

	metadataCache := metadata.NewCache(24 * time.Hour)
	metadataCache.StartCleanup(time.Hour)
	cachedOL := metadata.NewCachedProvider(olProvider, metadataCache)
	cachedGB := metadata.NewCachedProvider(gbProvider, metadataCache)
	cachedLOC := metadata.NewCachedProvider(locProvider, metadataCache)

	enricher := metadata.NewEnricher(cachedOL, cachedGB, cachedLOC)
	enrichmentSvc := services.NewEnrichmentService(enricher, metadataRepo, bookRepo, authorRepo)
	metadataHandler := NewMetadataHandler(enrichmentSvc)

	e.POST("/api/books/:id/enrich", metadataHandler.EnrichBook)
	e.GET("/api/books/:id/metadata-sources", metadataHandler.GetSources)
	e.GET("/api/metadata/search", metadataHandler.SearchMetadata)

	// Backup routes
	backupRepo := db.NewBackupRepository(database)
	backupEngine := backup.NewEngine(cfg.DBPath, filepath.Join(cfg.DataDir, "backups"))
	backupSvc := services.NewBackupService(backupRepo, backupEngine, database)
	backupHandler := NewBackupHandler(backupSvc)

	e.POST("/api/backups", backupHandler.Create)
	e.GET("/api/backups", backupHandler.List)
	e.GET("/api/backups/:id", backupHandler.GetByID)
	e.DELETE("/api/backups/:id", backupHandler.Delete)
	e.POST("/api/backups/:id/verify", backupHandler.Verify)
	e.GET("/api/backups/:id/download", backupHandler.Download)

	// Import/Export routes
	importHistoryRepo := db.NewImportHistoryRepository(database)
	importSvc := services.NewImportService(importHistoryRepo, bookRepo, authorRepo, tagRepo, categoryRepo, metadataRepo)
	importExport := NewImportExportHandler(importSvc)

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
	calibreSvc := services.NewCalibreSyncService(calibreRepo, bookRepo, authorRepo)
	calibreHandler := NewCalibreHandler(calibreSvc)

	e.GET("/api/calibre/libraries", calibreHandler.ListLibraries)
	e.POST("/api/calibre/libraries", calibreHandler.CreateLibrary)
	e.GET("/api/calibre/libraries/:id", calibreHandler.GetLibrary)
	e.PUT("/api/calibre/libraries/:id", calibreHandler.UpdateLibrary)
	e.DELETE("/api/calibre/libraries/:id", calibreHandler.DeleteLibrary)
	e.POST("/api/calibre/libraries/:id/sync", calibreHandler.TriggerSync)
	e.GET("/api/calibre/libraries/:id/sync/history", calibreHandler.GetSyncHistory)

	// LLM Recommendation routes
	embRepo := db.NewEmbeddingRepository(database)
	recRepo := db.NewRecommendationRepository(database)
	llmClient := llm.NewClient(cfg.OllamaURL, cfg.OllamaModel, cfg.OllamaEmbedModel)
	recSvc := services.NewRecommendationService(recRepo, embRepo, bookRepo, authorRepo, tagRepo, llmClient)
	recHandler := NewRecommendationHandler(recSvc)

	e.GET("/api/llm/status", recHandler.Status)
	e.GET("/api/llm/stats", recHandler.EmbeddingStats)
	e.POST("/api/llm/embed-all", recHandler.EmbedAllBooks)
	e.GET("/api/recommendations", recHandler.ListRecent)
	e.GET("/api/books/:id/recommendations", recHandler.GetRecommendations)
	e.POST("/api/books/:id/recommendations", recHandler.GenerateRecommendations)
	e.POST("/api/books/:id/similar", recHandler.FindSimilar)
	e.POST("/api/books/:id/embed", recHandler.EmbedBook)
	e.POST("/api/books/:id/enhance-llm", recHandler.EnhanceBook)
	e.POST("/api/recommendations/:id/dismiss", recHandler.DismissRecommendation)

	// External recommendation engine routes
	recCacheRepo := db.NewRecommendationCacheRepository(database)
	var tasteDiveAPIKey string
	if cfg, err := configRepo.Get(context.Background(), "tastedive_api_key"); err == nil {
		tasteDiveAPIKey = cfg.Value
	}
	tasteDiveClient := recommendations.NewTasteDiveClient(tasteDiveAPIKey)
	recEngine := recommendations.NewEngine(tasteDiveClient, recCacheRepo, bookRepo, authorRepo)
	engineHandler := NewRecommendationEngineHandler(recEngine)

	e.GET("/api/books/:id/discover", engineHandler.Recommend)
	e.GET("/api/books/:id/discover/cached", engineHandler.GetCachedRecommendations)
	e.GET("/api/discover/awards", engineHandler.DiscoverAwards)
	e.GET("/api/discover/awards/lists", engineHandler.ListAwards)

	// Mega Library Backup routes
	megaBackupRepo := db.NewMegaBackupRepository(database)
	megaBackupEngine := backup.NewMegaLibraryEngine()
	megaBackupSvc := services.NewMegaBackupService(megaBackupRepo, megaBackupEngine, configRepo)
	megaBackupHandler := NewMegaBackupHandler(megaBackupSvc)

	e.POST("/api/mega-backup/run", megaBackupHandler.RunBackup)
	e.GET("/api/mega-backup/status", megaBackupHandler.GetStatus)
	e.GET("/api/mega-backup/history", megaBackupHandler.ListHistory)
	e.GET("/api/mega-backup/history/:id", megaBackupHandler.GetHistory)
	e.DELETE("/api/mega-backup/history/:id", megaBackupHandler.DeleteHistory)
	e.POST("/api/mega-backup/verify/:id", megaBackupHandler.Verify)
	e.POST("/api/mega-backup/restore", megaBackupHandler.Restore)
	e.GET("/api/mega-backup/config", megaBackupHandler.GetConfig)
	e.PUT("/api/mega-backup/config", megaBackupHandler.SaveConfig)

	// Ebook sync routes
	syncRepo := db.NewSyncRepository(database)
	syncSvc := services.NewSyncService(syncRepo)
	ingestSvc := services.NewIngestService(syncRepo, bookRepo, authorRepo)
	syncHandler := NewSyncHandler(ingestSvc, syncSvc, e.Logger)
	webhookHandler := NewWebhookHandler(ingestSvc, syncSvc)
	feedHandler := NewFeedHandler(bookRepo, cfg.TrustProxyHeaders)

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
		IdentifierExtractor: func(c echo.Context) (string, error) {
			return requestRateLimitIdentifier(c.Request(), cfg.TrustProxyHeaders, cfg.TrustedProxyCIDRs), nil
		},
		DenyHandler: func(c echo.Context, identifier string, err error) error {
			c.Logger().Warnf("rate limited unsafe admin endpoint request: identifier=%q", identifier)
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
	notificationSvc := services.NewNotificationService(notificationRepo, webPushSvc, snsSvc)
	notifications := NewNotificationHandler(notificationSvc)

	e.GET("/api/notifications", notifications.List)
	e.GET("/api/notifications/stream", notifications.Stream)
	e.GET("/api/notifications/unread-count", notifications.UnreadCount)
	e.GET("/api/notifications/:id", notifications.GetByID)
	e.PUT("/api/notifications/:id/read", notifications.MarkAsRead)
	e.PUT("/api/notifications/read-all", notifications.MarkAllAsRead)
	e.DELETE("/api/notifications/:id", notifications.Delete)

	// User content routes (ratings, reviews, reading status, personal recommendations)
	ratingRepo := db.NewUserRatingRepository(database)
	reviewRepo := db.NewUserReviewRepository(database)
	statusRepo := db.NewReadingStatusRepository(database)
	personalRecRepo := db.NewPersonalRecommendationRepository(database)
	userContentSvc := services.NewUserContentService(ratingRepo, reviewRepo, statusRepo, personalRecRepo)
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

	e.POST("/api/books/:id/recommend", userContent.RecommendToContact)
	e.GET("/api/personal-recommendations/:id", userContent.GetPersonalRecommendation)
	e.GET("/api/books/:id/personal-recommendations", userContent.ListBookRecommendations)
	e.GET("/api/contacts/:id/personal-recommendations", userContent.ListContactRecommendations)
	e.DELETE("/api/personal-recommendations/:id", userContent.DeletePersonalRecommendation)

	// Auto-start active folder_watch watchers
	syncHandler.AutoStartWatchers()
}
