// Package main is the entrypoint for the lit-ledger server.
package main

import (
	"context"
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

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	litledger "github.com/wallstop/lit-ledger"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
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
			log.Printf("%s %s %d %v %s", v.Method, v.URI, v.Status, v.Latency, errStr)
			return nil
		},
	}))
	e.Use(middleware.Recover())
	applyBodyLimitMiddleware(e)
	e.Use(middleware.CORSWithConfig(newCORSConfig()))

	api.RegisterRoutes(e, database, cfg)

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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
	default:
		return false
	}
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
