# Session 001 — Phase 1: Project Scaffolding & Foundation

**Date**: 2026-04-06
**Phase**: 1 — Project Scaffolding & Foundation
**Status**: Complete
**Quality Rating**: 90/100 (4 adversarial review rounds, 0 actionable findings at consensus)

---

## Summary

Implemented the complete Phase 1 scaffolding for the lit-ledger project, taking it from an empty repository (LLM config files only) to a fully buildable, testable, and CI-ready Go + React application skeleton.

---

## Files Created

### Go Backend

| File | Purpose |
|------|---------|
| `go.mod`, `go.sum` | Go 1.24.5 module with Echo v4.15.1 and go-sqlite3 v1.14.40 |
| `cmd/server/main.go` | Echo server entrypoint with health check, embedded frontend serving (SPA fallback), graceful shutdown via signal handling, request logging |
| `internal/config/config.go` | Environment-based configuration with validation (PORT 1-65535, DB_READERS >= 1) |
| `internal/config/config_test.go` | 5 table-driven test functions covering defaults, custom values, invalid inputs, and directory creation |
| `internal/db/db.go` | SQLite connection management with separate writer (1 conn, IMMEDIATE transactions) and reader (N conns, query-only) pools, PRAGMA initialization via ConnectHook |
| `internal/db/db_test.go` | 6 test functions covering pool creation, connection limits, PRAGMA verification, error paths |
| `internal/db/migrate.go` | Context-aware migration runner with embedded SQL files, schema_migrations tracking (STRICT table), mutex for concurrency safety |
| `internal/db/migrate_test.go` | 4 test functions covering schema table creation, idempotency, empty migrations |
| `frontend.go` | Root-level `//go:embed web/dist` for frontend asset embedding |
| `internal/api/doc.go` | Package documentation |
| `internal/models/doc.go` | Package documentation |
| `internal/services/doc.go` | Package documentation |

### Frontend

| File | Purpose |
|------|---------|
| `web/` | Full Vite + React 19 + TypeScript + Tailwind CSS 4 project |
| `web/src/index.css` | Autumn theme via CSS custom properties (`@theme` block) |
| `web/src/App.tsx` | App shell with React Router and TanStack Query provider |
| `web/src/components/Layout.tsx` | Sidebar navigation layout (Dashboard, Library, Contacts, Loans, Settings) |
| `web/src/pages/Dashboard.tsx` | Welcome page placeholder |
| `web/src/pages/NotFound.tsx` | 404 page |
| `web/src/lib/api.ts` | Fetch wrapper with `/api` base URL and `healthCheck()` function |
| `web/src/themes/autumn.ts` | Autumn theme as TypeScript const (for future runtime theme switching) |

### Build Infrastructure

| File | Purpose |
|------|---------|
| `Makefile` | Build targets: build, dev, test, lint, docker, clean (with proper dependency ordering) |
| `docker/Dockerfile` | Multi-stage build: Node 22 (frontend) -> Go 1.24 + CGO (backend) -> Alpine 3.21 (runtime with non-root user) |
| `docker/docker-compose.yml` | App service (port 8080, persistent SQLite) + Ollama sidecar (optional, behind `llm` profile) |
| `.dockerignore` | Excludes .git, node_modules, bin/, data/, etc. |
| `.editorconfig` | Formatting rules for Go (tabs), JS/TS (2 spaces), Markdown |

### CI/CD

| File | Purpose |
|------|---------|
| `.github/workflows/ci.yml` | Lint (gofmt, goimports, go vet, staticcheck) -> Test (race detector, coverage) -> Build; frontend lint/test in parallel |
| `.github/workflows/release.yml` | Tag-triggered: build linux/amd64 binary, push Docker image to ghcr.io, create GitHub Release |
| `.github/dependabot.yml` | Updated with gomod ecosystem and web/ npm directory |

### Directory Scaffolding

Empty packages with `.gitkeep` files: `internal/calibre/`, `internal/metadata/`, `internal/sync/`, `internal/llm/`, `internal/recommendations/`, `internal/backup/`, `internal/notifications/`, `internal/db/migrations/`, `docs/`, `docs/adr/`, `web/src/hooks/`

---

## Adversarial Review Summary

| Round | Findings | Key Issues |
|-------|----------|------------|
| 1 — Initial review | 22 actionable | .gitignore blocking package-lock.json, Docker permissions, Makefile broken targets, config validation, SPA fallback leaking HTML for API routes, deprecated Logger middleware, migration concurrency, missing STRICT |
| 2 — Recheck | 2 actionable | Deprecated `middleware.Logger()`, uncommitted package-lock.json |
| 3 — Validation | 1 actionable | `staticcheck@latest` incompatible with Go 1.24 |
| 4 — Consensus | 0 actionable | Clean. Quality: 90/100 |

---

## Key Design Decisions

1. **Root-level `frontend.go`**: Go's `embed` package doesn't allow `..` in paths, so the embed directive lives at the project root rather than in `cmd/server/`
2. **`sync.Once` driver registration**: Replaced `init()` (forbidden by project rules) with lazy driver registration in `NewDB()`
3. **Separate reader/writer pools**: Writer capped at 1 connection with `_txlock=immediate`, readers configurable with `_query_only=true`
4. **SPA fallback with API guard**: `e.Any("/api/*")` returns JSON 404 before the `e.GET("/*")` SPA handler, preventing API consumers from receiving HTML
5. **Error channel for server startup**: Replaced `log.Fatalf` in goroutine (which bypasses defers) with an error channel + select

---

## What's Next

Phase 2 — Data Model & Database Schema:
- Write `001_initial_schema.sql` with all 21 STRICT tables
- Write `002_seed_categories.sql` with default categories
- Implement Go model structs with `Scanner`/`Valuer` for timestamps
- Implement repository layer with parameterized queries
