# Lit Ledger — Implementation Plan

> A bespoke library management engine for physical & digital books (including indie/no-ISBN),
> Calibre integration, metadata enrichment, lending tracking, LLM recommendations, theming,
> config-driven Mega Library backup, notifications, and a companion mobile app.

---

## Table of Contents

- [Architecture Overview](#architecture-overview)
- [Technology Decisions](#technology-decisions)
- [Phase 1 — Project Scaffolding & Foundation ✅ COMPLETE](#phase-1--project-scaffolding--foundation--complete)
- [Phase 1b — Quick-Launch Dev Script ✅ COMPLETE](#phase-1b--quick-launch-dev-script--complete)
- [Phase 2 — Data Model & Database Schema ✅ COMPLETE](#phase-2--data-model--database-schema--complete)
- [Phase 3 — REST API & Core CRUD ✅ COMPLETE](#phase-3--rest-api--core-crud--complete)
- [Phase 4 — Frontend Core UI ✅ COMPLETE](#phase-4--frontend-core-ui--complete)
- [Phase 5 — Metadata Enrichment ✅ COMPLETE](#phase-5--metadata-enrichment--complete)
- [Phase 6 — Calibre Integration ✅ COMPLETE](#phase-6--calibre-integration--complete)
- [Phase 7 — Ebook Builder Sync Protocol ✅ COMPLETE](#phase-7--ebook-builder-sync-protocol--complete)
- [Phase 8 — Import/Export & Data Migration ✅ COMPLETE](#phase-8--importexport--data-migration--complete)
- [Phase 9 — LLM Recommendations (Ollama) ✅ COMPLETE](#phase-9--llm-recommendations-ollama--complete)
- [Phase 10 — Backup/Restore & Admin ✅ COMPLETE](#phase-10--backuprestore--admin--complete)
- [Phase 11 — Startup Wizard ✅ COMPLETE](#phase-11--startup-wizard--complete)
- [Phase 12 — Mega Library Backup & Verified Restore ✅ COMPLETE](#phase-12--mega-library-backup--verified-restore--complete)
- [Phase 13 — Notifications & Companion App](#phase-13--notifications--companion-app)
- [Phase 14 — Extended Recommendations & User Reviews ✅ COMPLETE](#phase-14--extended-recommendations--user-reviews--complete)
- [Implementation Order & Dependencies](#implementation-order--dependencies)
- [Verification Strategy](#verification-strategy)
- [Permanent Safeguards](#permanent-safeguards)
- [Scope Boundaries](#scope-boundaries)

---

## Architecture Overview

| Layer             | Technology                                                                | Notes                                        |
| ----------------- | ------------------------------------------------------------------------- | -------------------------------------------- |
| **Backend**       | Go 1.24 + Echo v4                                                         | REST API, middleware, business logic         |
| **Frontend**      | React 19 + TypeScript + Vite + Tailwind CSS 4 + shadcn/ui                 | SPA embedded in Go binary                    |
| **Database**      | SQLite (mattn/go-sqlite3), WAL mode, STRICT tables, FTS5                  | Per repo `go-sqlite` skill                   |
| **LLM**           | Ollama (Docker sidecar)                                                   | Local-only, for recommendations & enrichment |
| **Notifications** | SSE (toasts), Web Push (VAPID), AWS SNS (mobile)                          | 4-tier progressive system                    |
| **Companion App** | React Native (Expo) — separate repo                                       | Push receiver, search, barcode scanner       |
| **Deployment**    | Single Docker image (multi-stage build)                                   | Go binary with embedded frontend assets      |
| **Protocol**      | REST (JSON) frontend↔backend; file-watch + webhook for ebook builder sync |                                              |

### Connection Pool Configuration (per `go-sqlite` skill)

- **1 writer** connection with `_txlock=immediate`
- **N reader** connections (configurable, default 4)
- **PRAGMAs** applied via `ConnectHook` on every connection:
  - `journal_mode=WAL`
  - `synchronous=NORMAL`
  - `busy_timeout=5000`
  - `cache_size=-32768`
  - `foreign_keys=ON`
  - `temp_store=MEMORY`
  - `mmap_size=268435456`

### Project Structure

```
cmd/server/               — main entrypoint
internal/
  api/                    — Echo route handlers, middleware, request/response types
  config/                 — App configuration (YAML/env), startup wizard state
  db/                     — SQLite connection management (reader/writer pools)
  db/migrations/          — Versioned SQL migration files
  models/                 — Domain structs (Book, Author, Contact, Loan, etc.)
  services/               — Business logic layer (BookService, LoanService, etc.)
  calibre/                — Calibre DB reading/writing, calibredb CLI wrapper
  metadata/               — External API clients (OpenLibrary, GoogleBooks, LoC, ISBNdb, LibraryThing)
  sync/                   — File watcher, ebook builder sync protocol
  llm/                    — Ollama client for recommendations
  recommendations/        — Multi-source recommendation engine
  backup/                 — Backup/restore + Mega Library backup
  notifications/          — Toast, Web Push, AWS SNS dispatching
web/                      — React frontend (Vite project)
  src/
    components/           — Reusable UI components
    pages/                — Route pages
    hooks/                — Custom React hooks
    lib/                  — API client, theming engine, utilities
    themes/               — Theme definitions (autumn default + custom)
docs/
  adr/                    — Architecture Decision Records
  openapi.yaml            — OpenAPI 3.1 spec (single source of truth)
docker/                   — Dockerfile, docker-compose.yml (app + Ollama)
.github/workflows/        — CI/CD (build, test, lint, release, Docker publish)
```

---

## Technology Decisions

| Decision               | Choice                                  | Rationale                                                                                                      |
| ---------------------- | --------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| App model              | Web app (browser-based)                 | Fits Docker deployment, local network access, multi-device use                                                 |
| HTTP framework         | Echo v4                                 | Uses `net/http`, more compatible with Go ecosystem than Fiber's `fasthttp`                                     |
| Frontend framework     | React 19 + shadcn/ui                    | Largest ecosystem, excellent themed components, Tailwind CSS integration                                       |
| Database               | SQLite                                  | Single-file, zero ops, embedded in binary, fits single-user/household                                          |
| LLM                    | Ollama (local Docker sidecar)           | Privacy-first, no API keys for core functionality                                                              |
| ISBN handling          | Optional identifier                     | Core data model uses internal IDs; ISBN is one of many identifier types. Fuzzy title+author matching for dedup |
| Calibre strategy       | Direct DB read + CLI write              | Read `metadata.db` directly for speed; use `calibredb` CLI for writes to avoid corruption                      |
| Ebook builder protocol | Three-tier (folder watch, webhook, RSS) | Maximum flexibility for the still-being-designed builder                                                       |
| Companion app          | React Native (Expo)                     | Shares TS/React knowledge; separate repo                                                                       |

---

## Phase 1 — Project Scaffolding & Foundation ✅ COMPLETE

**Goal**: Buildable, testable skeleton with CI/CD from day one.

**Status**: Complete (2026-04-06). See [progress/session-001-phase1-project-scaffolding.md](progress/session-001-phase1-project-scaffolding.md) for details. All 9 steps implemented, 22 unit tests passing, 4 adversarial review rounds with 0 remaining actionable findings.

### Steps

1. **Initialize Go module** — `go mod init github.com/wallstop/lit-ledger` with Go 1.24, create `cmd/server/main.go` entrypoint
2. **Create project structure** — Full directory layout per [Project Structure](#project-structure) above
3. **Scaffold frontend** — `npm create vite@latest web -- --template react-ts`, install Tailwind CSS 4, shadcn/ui, configure path aliases
4. **Go embed** — Embed built frontend assets into Go binary via `//go:embed web/dist/*`
5. **Makefile** — Targets: `build`, `dev`, `test`, `lint`, `docker`, `migrate`, `generate` (TS API client from OpenAPI)
6. **Docker multi-stage build**:
   - Stage 1: Node — build frontend (`npm ci && npm run build`)
   - Stage 2: Go — build backend with embedded frontend (`go build -o /app ./cmd/server`)
   - Stage 3: Distroless or Alpine runtime
7. **docker-compose.yml** — Services: `lit-ledger` (app), `ollama` (LLM, optional)
8. **GitHub Actions CI/CD**:
   - On push: `go vet`, `staticcheck`, `gofmt`, `goimports`, `go test -race`, `npm run lint`, `npm run test`, `npm run build`
   - On tag: Build Docker image, create GitHub Release with binaries (linux/darwin/windows, amd64+arm64)
9. **Pre-commit/pre-push hooks** — Wire into existing `package.json` scripts, extend with Go quality gates from `.llm/context.md`

### Key Files

| File                            | Purpose                                                                              |
| ------------------------------- | ------------------------------------------------------------------------------------ |
| `cmd/server/main.go`            | Echo server setup, middleware, route registration, graceful shutdown                 |
| `internal/db/db.go`             | SQLite connection pools (1 writer, N readers), PRAGMA initialization via ConnectHook |
| `internal/db/migrations/`       | Migration runner using embedded SQL files                                            |
| `web/`                          | Full Vite+React+TS project                                                           |
| `Makefile`                      | Build orchestration                                                                  |
| `docker/Dockerfile`             | Multi-stage image build                                                              |
| `docker/docker-compose.yml`     | App + Ollama services                                                                |
| `.github/workflows/ci.yml`      | Lint + test pipeline                                                                 |
| `.github/workflows/release.yml` | Docker + binary release                                                              |

---

## Phase 1b — Quick-Launch Dev Script ✅ COMPLETE

**Goal**: Zero-build-step developer script that starts Vite HMR + Go backend in parallel on auto-detected free ports, then prints a clickable terminal hyperlink to the local URL.

**Status**: Complete (2026-04-06). See [progress/session-007-phase1b-quick-launch-dev-script.md](progress/session-007-phase1b-quick-launch-dev-script.md) for details. All 8 steps implemented: Vite proxy parameterized, Bash + PowerShell dev scripts with auto-port selection, OSC-8 clickable URLs, process group cleanup (setsid), curl prerequisite check, port bounds validation, 3-case test suite, LLM skill documentation. 3 adversarial review rounds with 0 remaining actionable findings.

### Problem

`make dev` starts the Go backend serving already-built (embedded) frontend assets — no HMR. `make dev-frontend` starts Vite but it has no live backend. Developers must run two terminal windows, manually coordinate ports, and hardcode 8080/5173. If either port is in use, startup fails silently.

### Solution

Two scripts (`scripts/dev.sh` for Bash/Linux/macOS, `scripts/dev.ps1` for PowerShell/Windows) that:

1. Find free ports dynamically, starting from their defaults
2. Start the Go backend and Vite dev server concurrently in the background
3. Poll `/api/health` until the backend is ready
4. Print a **clickable OSC-8 terminal hyperlink** to the Vite URL (fallback: plain text URL, backward-compatible per ECMA-48)
5. Clean up **all** child processes on Ctrl+C, `EXIT`, `INT`, and `TERM` signals

### Steps (in priority order)

1. **Parameterize Vite proxy** (`web/vite.config.ts`) — Change `'/api': 'http://localhost:8080'` to use the template literal `` `http://localhost:${process.env.LIT_LEDGER_API_PORT ?? '8080'}` ``. This is the only required change in the existing codebase. The env var name `LIT_LEDGER_API_PORT` is project-namespaced to avoid collisions with generic `API_PORT` vars from other tools in the developer's environment.

2. **Create `scripts/dev.sh`** (Bash, `set -euo pipefail`, per `shell-scripting` skill). Four focused helper functions:
   - `find_free_port(start)` — Bash `/dev/tcp/127.0.0.1/$port` connect-probe in a `while` loop starting at `$start`, incrementing by 1, up to 100 attempts. Falls back to `python3` socket-bind probe for environments where `/dev/tcp` is disabled. Returns the first unavailable port skipped, i.e., first free port found.
   - `wait_healthy(api_port)` — Poll `http://localhost:$api_port/api/health` with `curl -sf` every 0.5 s, up to 30 attempts (15 s total timeout). Prints a `.` per attempt so the user sees progress. Exits with error if backend does not become healthy within the timeout.
   - `print_clickable_url(url)` — Emits OSC-8 escape: `printf '\e]8;;%s\e\\%s\e]8;;\e\\\n' "$url" "$url"`. Supported by VS Code terminal, Windows Terminal ≥ 1.9, iTerm2, GNOME Terminal / VTE ≥ 0.50, Kitty. Non-supporting terminals display the plain URL (ECMA-48 OSC sequences are silently discarded).
   - `cleanup()` — Iterates `$CHILD_PIDS` array and kills each PID; registered via `trap cleanup EXIT INT TERM`.

   `main()` flow:
   - Parse optional `--backend-only` flag
   - `api_port=$(find_free_port 8080)`
   - If not `--backend-only`: `vite_port=$(find_free_port 5173)`
   - Start Go backend: `PORT=$api_port go run -tags fts5 ./cmd/server &`; append PID to `$CHILD_PIDS`
   - If not `--backend-only`: Start Vite: `(cd web && LIT_LEDGER_API_PORT=$api_port npm run dev -- --port "$vite_port" --strictPort false) &`; append PID to `$CHILD_PIDS`
   - Call `wait_healthy "$api_port"`
   - Print launch URL with `print_clickable_url`:
     - With Vite: `http://localhost:$vite_port`
     - With `--backend-only`: `http://localhost:$api_port`
   - `wait` — blocks until Ctrl+C triggers cleanup

   Note: `--strictPort false` is passed to Vite so that if the selected vite_port is raced before Vite binds it, Vite self-heals by incrementing rather than exiting.

3. **Create `scripts/dev.ps1`** (PowerShell ≥ 7). Mirrors the Bash script:
   - `Find-FreePort([int]$StartPort)` — Uses `[System.Net.Sockets.TcpListener]::new([IPAddress]::Loopback, $port).Start()` then `.Stop()` inside a `try/catch` loop, incrementing `$port` on exception. This actually binds the port to probe it, making it race-condition resistant.
   - `Wait-Healthy([int]$Port)` — `Invoke-RestMethod "http://localhost:$Port/api/health"` in a loop with `Start-Sleep -Milliseconds 500`, up to 30 iterations. Throws a descriptive error on timeout.
   - `Write-ClickableUrl([string]$Url)` — `"$([char]27)]8;;$Url$([char]27)\$Url$([char]27)]8;;$([char]27)\"`. Supported by Windows Terminal ≥ 1.9, VS Code terminal, iTerm2, GNOME Terminal.
   - Cleanup: `try/finally` block around the `Start-Process` calls; `Register-EngineEvent PowerShell.Exiting -Action { ... }` for Ctrl+C.
   - Parameters: `[switch]$BackendOnly`, `[int]$ApiStartPort = 8080`, `[int]$ViteStartPort = 5173`.

4. **Update `Makefile`** — Add two new targets and include script tests in the existing `test` target:

   ```makefile
   quick-launch: ## Start dev servers with auto-port selection (Bash)
       bash scripts/dev.sh

   test-scripts: ## Run shell script self-tests
       bash scripts/dev.test.sh
   ```

   Also update the existing `test` target: `test: test-backend test-frontend test-scripts`.

5. **Update root `package.json`** — Add `"dev:quick": "bash scripts/dev.sh"` to the `scripts` object.

6. **Create `scripts/dev.test.sh`** — Self-contained test suite for the port-finding logic. No external framework (no bats required). Sources `scripts/dev.sh` to import `find_free_port`. Three test cases:
   - **Test 1 — Valid range**: `find_free_port 8080` returns an integer in `[1024, 65535]`.
   - **Test 2 — Actually free**: The returned port can be immediately bound — verified by `python3 -c "import socket; s=socket.socket(); s.bind(('127.0.0.1', PORT)); s.close()"` where PORT is the return value.
   - **Test 3 — Skips occupied**: Pre-occupy the start port with a Python socket server, then call `find_free_port <occupied_port>` — the result must be strictly greater than the occupied port. Releases the Python server in cleanup.

   Prints `PASS` / `FAIL` per test and exits 0 only if all tests pass. Runnable via `bash scripts/dev.test.sh`.

7. **Create `.llm/skills/quick-launch-dev.md`** — LLM skill that locks in these patterns so every future agent preserves and extends them correctly. Must include:
   - Trigger keywords: `quick-launch`, `dev script`, `port finding`, `OSC-8`, `clickable URL`, `dev server`, `Vite proxy`
   - When to use: developer convenience scripts — **not** CI/CD or production
   - Port-finding idioms: Bash `/dev/tcp` probe vs PowerShell `TcpListener` bind (and why TcpListener is more reliable)
   - OSC-8 clickable URL escape sequence — both the Bash `printf` form and the PowerShell `[char]27` form
   - `LIT_LEDGER_API_PORT` / `PORT` env var contract: `PORT` controls where the Go server binds; `LIT_LEDGER_API_PORT` is the Vite-to-backend handoff var; always project-namespace custom env vars
   - Vite `--strictPort false` flag and why it is used here
   - Health poll pattern: `curl -sf` (Bash) and `Invoke-RestMethod` (PowerShell), 30 × 0.5 s = 15 s max
   - Process cleanup pattern: PID array + `trap cleanup EXIT INT TERM`
   - Terminal compatibility notes for OSC-8 (supported: VS Code, Windows Terminal ≥ 1.9, iTerm2, GNOME Terminal/VTE ≥ 0.50, Kitty; plain text fallback in all others)
   - Future extension note: if `air` is installed, replace `go run` for instant backend hot-reload on `.go` changes

8. **Regenerate `.llm/skills-index.md`** — Run `npm run generate:skills-index` after step 7. The new skill must appear in the Feature Skills table with trigger `quick-launch, dev script, port finding, OSC-8`.

### Key Files

| File                              | Change     | Purpose                                                          |
| --------------------------------- | ---------- | ---------------------------------------------------------------- |
| `web/vite.config.ts`              | MODIFY     | `LIT_LEDGER_API_PORT` env var in Vite proxy target               |
| `scripts/dev.sh`                  | NEW        | Bash quick-launch: auto ports, HMR + backend, OSC-8 URL          |
| `scripts/dev.ps1`                 | NEW        | PowerShell quick-launch: same behavior on Windows/PS7            |
| `scripts/dev.test.sh`             | NEW        | 3-case self-contained port-finding test suite                    |
| `Makefile`                        | MODIFY     | Add `quick-launch`, `test-scripts`; add `test-scripts` to `test` |
| `package.json` (root)             | MODIFY     | Add `"dev:quick": "bash scripts/dev.sh"`                         |
| `.llm/skills/quick-launch-dev.md` | NEW        | LLM skill documenting all patterns                               |
| `.llm/skills-index.md`            | REGENERATE | via `npm run generate:skills-index`                              |

### Verification

1. `bash scripts/dev.test.sh` — All 3 port-probe tests pass, exit code 0.
2. `bash scripts/dev.sh` — Both processes start, Vite URL appears as OSC-8 hyperlink within 15 s, `curl http://localhost:<api_port>/api/health` → `{"status":"ok"}`, frontend loads in browser.
3. `pwsh -File scripts/dev.ps1` — Same behavior on PowerShell ≥ 7 (Linux or Windows).
4. `make quick-launch` — Delegates to `bash scripts/dev.sh` cleanly.
5. `make test` — Passes `test-scripts` as part of the standard test suite.
6. Ctrl+C during `dev.sh` — `ps aux | grep -E 'go run|vite'` shows no orphaned processes.
7. **Port conflict test**: Pre-occupy port 8080 with `python3 -m http.server 8080 &`; run `bash scripts/dev.sh`; confirm script selects 8081 and startup succeeds.

### Design Decisions

| Decision                   | Choice                   | Rationale                                                                                        |
| -------------------------- | ------------------------ | ------------------------------------------------------------------------------------------------ |
| Start mode                 | `go run` (no `go build`) | Zero compile step; sub-second startup for developer iteration                                    |
| Frontend entry point       | Vite HMR URL             | Matches normal dev workflow; HMR provides instant UI feedback on source change                   |
| Backend-only mode          | `--backend-only` flag    | Allows pure API / curl testing without Vite overhead                                             |
| `LIT_LEDGER_API_PORT` name | Project-namespaced       | Avoids collision with generic `API_PORT` vars from other tools                                   |
| `--strictPort false`       | Let Vite self-increment  | If vite_port is raced before Vite binds, Vite finds the next free port without crashing          |
| OSC-8 without detection    | Emit unconditionally     | ECMA-48-compliant terminals silently ignore unrecognized OSC sequences; plain URL always visible |
| Cleanup strategy           | PID array + `trap EXIT`  | Ensures no orphaned `go run` or `vite` processes after Ctrl+C or shell crash                     |
| `go run` vs `air`          | `go run` by default      | `air` is not a project dependency; skill documents how to extend once `air` is installed         |

---

## Phase 2 — Data Model & Database Schema ✅ COMPLETE

**Goal**: Complete, normalized SQLite schema with STRICT tables, proper indexing, FTS5, and migration system.

**Status**: Complete (2026-04-06). See [progress/session-002-phase2-data-model-schema.md](progress/session-002-phase2-data-model-schema.md) for details. All 5 steps implemented: 2 SQL migrations (21 STRICT tables, 8 indexes, FTS5 with content-sync triggers, 8 seed categories), 6 model files (17 Go structs with UnixTime Scanner/Valuer), 6 repository files with full CRUD, sentinel error pattern, FTS5 search sanitization, window-function pagination. 71+ tests passing with race detector. 2 consecutive clean adversarial rechecks with 0 actionable findings.

### Core Tables (21)

| #   | Table              | Purpose                      | Key Columns                                                                                                                                                 |
| --- | ------------------ | ---------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `books`            | Central entity               | `id` INTEGER PK, `title`, `subtitle`, `description`, `page_count`, `language`, `publication_date`, `cover_image_path`, `created_at`, `updated_at` (Unix ms) |
| 2   | `authors`          | Author records               | `id`, `name`, `sort_name`, `bio`, `external_ids` (JSON)                                                                                                     |
| 3   | `book_authors`     | Many-to-many join            | `book_id`, `author_id`, `role` (author/editor/illustrator/translator)                                                                                       |
| 4   | `publishers`       | Publisher records            | `id`, `name`                                                                                                                                                |
| 5   | `book_publishers`  | Join table                   | `book_id`, `publisher_id`                                                                                                                                   |
| 6   | `identifiers`      | External IDs                 | `id`, `book_id`, `type` (isbn10/isbn13/lccn/oclc/openlibrary/google/asin/librarything/custom), `value`. UNIQUE(book_id, type, value)                        |
| 7   | `categories`       | Hierarchical categories      | `id`, `name`, `parent_id`, `slug`. System: book, comic, graphic_novel, zine, manga, art_book, magazine                                                      |
| 8   | `book_categories`  | Join table                   | `book_id`, `category_id`                                                                                                                                    |
| 9   | `tags`             | User-defined                 | `id`, `name`, `color`                                                                                                                                       |
| 10  | `book_tags`        | Join table                   | `book_id`, `tag_id`                                                                                                                                         |
| 11  | `series`           | Book series                  | `id`, `name`, `description`                                                                                                                                 |
| 12  | `book_series`      | Join table                   | `book_id`, `series_id`, `position` (REAL for "3.5" numbering)                                                                                               |
| 13  | `editions`         | Format info                  | `id`, `book_id`, `format` (hardcover/paperback/epub/pdf/mobi/cbz/cbr/…), `is_physical`, `isbn`, `pages`, `dimensions`, `weight`, `notes`                    |
| 14  | `book_instances`   | Owned copies                 | `id`, `edition_id`, `condition`, `acquisition_date`, `acquisition_source`, `acquisition_price`, `location` (shelf/room/box), `notes`, `is_active`           |
| 15  | `digital_files`    | File paths for digital books | `id`, `edition_id`, `file_path`, `file_size`, `file_hash` (SHA-256), `calibre_id`, `last_synced_at`                                                         |
| 16  | `contacts`         | People for lending           | `id`, `name`, `email`, `phone`, `address`, `notes`, `created_at`                                                                                            |
| 17  | `loans`            | Lending/giving tracking      | `id`, `book_instance_id`, `contact_id`, `type` (lend/give/borrow), `date_out`, `expected_return_date`, `actual_return_date`, `notes`, `created_at`          |
| 18  | `custom_metadata`  | Arbitrary key-value per book | `id`, `book_id`, `key`, `value_text`, `value_number`, `value_date`, `value_type` (text/number/date/boolean)                                                 |
| 19  | `metadata_sources` | Provenance tracking          | `id`, `book_id`, `source` (openlibrary/google/isbndb/loc/manual/import), `external_id`, `fetched_at`, `raw_data` (JSON)                                     |
| 20  | `app_config`       | App settings                 | `key` (PK), `value` (JSON TEXT)                                                                                                                             |
| 21  | `import_history`   | Import tracking              | `id`, `source`, `filename`, `record_count`, `imported_at`, `status`, `errors` (JSON)                                                                        |

### Indexes

| Target            | Type               | Columns                                  | Purpose                    |
| ----------------- | ------------------ | ---------------------------------------- | -------------------------- |
| `books`           | FTS5 virtual table | `title`, `subtitle`, `description`       | Full-text search           |
| `identifiers`     | INDEX              | `(type, value)`                          | ISBN / external ID lookups |
| `book_authors`    | INDEX              | `author_id`                              | Author-based queries       |
| `loans`           | INDEX              | `(contact_id, actual_return_date)`       | "Who has my books"         |
| `loans`           | INDEX              | `(book_instance_id, actual_return_date)` | "Is this book lent out"    |
| `digital_files`   | INDEX              | `calibre_id`                             | Calibre sync               |
| `custom_metadata` | INDEX              | `(book_id, key)`                         | Custom field lookups       |
| `categories`      | INDEX              | `parent_id`                              | Hierarchy traversal        |

### Steps

1. Write migration `001_initial_schema.sql` — All tables (STRICT mode, foreign keys, CHECK constraints)
2. Write migration `002_seed_categories.sql` — Default categories: book, comic, graphic_novel, zine, manga, art_book, magazine, audiobook
3. Implement migration runner using `embed` + versioning table
4. Implement `models/` Go structs with `Scanner`/`Valuer` for timestamps (per `go-sqlite` skill)
5. Implement repository layer (`internal/db/`) with parameterized queries, `IMMEDIATE` write transactions

### Key Files

- `internal/db/migrations/001_initial_schema.sql`
- `internal/db/migrations/002_seed_categories.sql`
- `internal/db/migrate.go`
- `internal/models/*.go`
- `internal/db/books.go`, `internal/db/contacts.go`, `internal/db/loans.go`, etc.

---

## Phase 3 — REST API & Core CRUD ✅ COMPLETE

**Goal**: Full CRUD for all entities, search, and pagination. OpenAPI spec as single source of truth.

**Status**: Complete (2026-04-06). See [progress/session-003-phase3-rest-api.md](progress/session-003-phase3-rest-api.md) for details. Core CRUD endpoints for all 6 resource groups (books, authors, contacts, loans, categories, tags) implemented with service layer validation, structured error responses, pagination, FTS5 search, and 17 integration tests. 3 adversarial review rounds with 0 remaining actionable findings.

### Implemented API Endpoints

| Resource Group | Endpoints                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------- |
| **Books**      | `GET/POST /api/books`, `GET/PUT/DELETE /api/books/:id`                                      |
| **Authors**    | `GET/POST /api/authors`, `GET/PUT/DELETE /api/authors/:id`                                  |
| **Categories** | `GET/POST /api/categories`, `GET/DELETE /api/categories/:id`                                |
| **Tags**       | `GET/POST /api/tags`, `GET/PUT/DELETE /api/tags/:id`                                        |
| **Contacts**   | `GET/POST /api/contacts`, `GET/PUT/DELETE /api/contacts/:id`, `GET /api/contacts/:id/loans` |
| **Loans**      | `GET/POST /api/loans`, `GET /api/loans/:id`, `POST /api/loans/:id/return`                   |
| **Search**     | `GET /api/search?q=` — Full-text search (FTS5)                                              |
| **Health**     | `GET /api/health`                                                                           |

### Deferred to Later Phases

| Endpoint                                                                                                | Phase                                      |
| ------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| `GET /api/books/:id/editions`, `GET/POST /api/books/:id/instances`, `GET/PUT/DELETE /api/instances/:id` | Phase 3b (editions/instances repos needed) |
| `POST /api/books/:id/enrich`                                                                            | Phase 5 (metadata enrichment)              |
| `GET /api/authors/:id/books`                                                                            | Phase 3b                                   |
| `PUT /api/loans/:id`                                                                                    | Phase 3b                                   |
| `GET /api/search` filters (`type=&category=&tag=&format=&lent=`)                                        | Phase 3b                                   |
| `POST /api/import/*`, `GET /api/export/*`                                                               | Phase 8                                    |
| `POST /api/backup`, `POST /api/restore`, `GET /api/backups`                                             | Phase 10                                   |
| `GET/PUT /api/config`, `GET /api/config/wizard`                                                         | Phase 11                                   |
| `GET /api/metadata/search`                                                                              | Phase 5                                    |
| OpenAPI 3.1 spec (`docs/openapi.yaml`)                                                                  | Phase 3b                                   |
| TypeScript API client generation                                                                        | Phase 3b (blocked on OpenAPI spec)         |
| Structured JSON logging (`slog`/`zerolog`)                                                              | Phase 3b                                   |
| Rate limiting middleware                                                                                | Phase 3b                                   |

### Implemented Steps

1. ~~Define OpenAPI 3.1 spec~~ — Deferred to Phase 3b
2. ✅ Implement Echo route handlers in `internal/api/` — one file per resource group
3. ✅ Implement service layer (`internal/services/`) — business validation, orchestration
4. ✅ Implement middleware: error handling (structured JSON errors), CORS (localhost-restricted), request ID, body size limit (1MB)
5. ~~Generate TypeScript API client~~ — Deferred to Phase 3b
6. ✅ Write integration tests for all endpoints (table-driven, 17 tests)

### Key Files

- `internal/api/router.go` — Route registration
- `internal/api/errors.go` — Structured error responses, error-to-HTTP mapping
- `internal/api/middleware.go` — RequestID, ErrorHandler
- `internal/api/response.go` — Generic ListResponse/ItemResponse envelopes, pagination
- `internal/api/books.go`, `internal/api/authors.go`, `internal/api/contacts.go`, `internal/api/loans.go`, `internal/api/categories.go`, `internal/api/tags.go`
- `internal/services/book_service.go`, `internal/services/loan_service.go`, etc.
- `internal/api/api_test.go` — 17 integration tests

---

## Phase 4 — Frontend Core UI ✅ COMPLETE

**Goal**: Clean, minimal, themed UI for browsing and managing the entire library.

**Status**: Complete (2026-04-06). See progress notes for details:

- [progress/session-004-phase4-frontend-core-ui.md](progress/session-004-phase4-frontend-core-ui.md) — Initial UI delivery (Dashboard, Library, Contacts, Loans, Settings placeholder)
- [progress/session-005-phase4-book-detail-search.md](progress/session-005-phase4-book-detail-search.md) — Book Detail, Add/Edit Book, Search page, component extraction
- [progress/session-006-phase4-settings-filters-metadata.md](progress/session-006-phase4-settings-filters-metadata.md) — Settings theme editor, FilterPanel, MetadataEditor, config API, filter/sort API, relationships API

### Theming Engine

- CSS custom properties for all 28 color variables + 4 radius variables
- **Default theme: "Autumn"** — warm oranges (`#D2691E`, `#CD853F`), tans (`#DEB887`, `#F5DEB3`), cream (`#FFF8DC`), dark brown (`#3E2723`) for text
- 4 built-in themes: Autumn, Ocean, Forest, Midnight (dark)
- Theme stored in `app_config` table via config API, loaded on startup via `ThemeInitializer`, switchable at runtime
- Theme definitions in `web/src/lib/themes.ts` — TypeScript objects mapped to CSS variables via `applyTheme()`
- Theme editor page in Settings: theme picker cards + custom color editor with hex validation

### Key Pages (10)

| #   | Page               | Description                                                                              | Status                      |
| --- | ------------------ | ---------------------------------------------------------------------------------------- | --------------------------- |
| 1   | **Dashboard**      | Quick stats (total books, currently lent, recently added), search bar                    | **Done**                    |
| 2   | **Library Browse** | Grid/list view with covers, filterable by category/tag/language, sortable, paginated     | **Done** (with FilterPanel) |
| 3   | **Book Detail**    | Full metadata, linked authors/categories/tags, editions/loans stubs, delete with confirm | **Done**                    |
| 4   | **Add/Edit Book**  | Form with MetadataEditor for linking authors/categories/tags (no ISBN scan yet)          | **Done**                    |
| 5   | **Contacts**       | List/detail of people, their loan history                                                | **Done**                    |
| 6   | **Loans**          | Active loans dashboard, overdue highlights, return button                                | **Done**                    |
| 7   | **Search**         | Full-text search results with pagination                                                 | **Done** (dedicated page)   |
| 8   | **Import/Export**  | Wizards for CSV, LibraryThing, Calibre import; export to various formats                 | Deferred (Phase 8)          |
| 9   | **Settings**       | Theme picker + custom color editor. Calibre/API/backup sections deferred                 | **Done** (theme section)    |
| 10  | **Startup Wizard** | Multi-step onboarding (see Phase 11)                                                     | Deferred (Phase 11)         |

### Steps

1. ✅ Set up shadcn/ui with custom Autumn theme (10 UI components, CSS custom properties)
2. ✅ Implement layout shell: sidebar navigation, top search bar, responsive (mobile slide-out menu)
3. ✅ Build pages: Dashboard, Browse, Book Detail, Add/Edit Book, Search, Contacts, Contact Detail, Loans, Settings
4. ✅ Implement React Query (TanStack Query) for server state, caching, mutations with invalidation
5. ✅ Implement React Router v7 for navigation (all routes wired)
6. ✅ Reusable components: `BookCard`, `BookGrid`, `NoSearchResults`, `FilterPanel`, `MetadataEditor`
7. Not started — Barcode/ISBN scanning via browser camera API (`quagga2` library) — depends on Phase 5

### Deferred to Later Phases (Phase 4)

| Item                                  | Phase                                 |
| ------------------------------------- | ------------------------------------- |
| Barcode/ISBN scanning (quagga2)       | Phase 5 (metadata enrichment)         |
| Frontend unit tests                   | Phase 4b (blocked by FTS5 test infra) |
| React Query optimistic updates (full) | Partially done (MetadataEditor)       |

### Additional API Endpoints (Session 006)

| Endpoint                                        | Purpose                                     |
| ----------------------------------------------- | ------------------------------------------- |
| `GET /api/config`                               | List all config entries                     |
| `GET /api/config/:key`                          | Read config entry                           |
| `PUT /api/config/:key`                          | Write/update config entry                   |
| `DELETE /api/config/:key`                       | Delete config entry                         |
| `GET /api/books/:id/relationships`              | Get book's authors/categories/tags          |
| `PUT /api/books/:id/relationships`              | Set book's authors/categories/tags (atomic) |
| `GET /api/books?category=&tag=&language=&sort=` | Filter and sort books listing               |

### Implemented Key Files

| File                                     | Purpose                                                                         |
| ---------------------------------------- | ------------------------------------------------------------------------------- |
| `web/src/lib/types.ts`                   | TypeScript interfaces matching Go backend models                                |
| `web/src/lib/api.ts`                     | Typed API client for all CRUD + config + relationships endpoints                |
| `web/src/lib/themes.ts`                  | 4 built-in theme definitions, applyTheme(), parseTheme(), getDefaultTheme()     |
| `web/src/lib/format.ts`                  | Shared date formatting, loan utility functions, coverColor helper               |
| `web/src/lib/utils.ts`                   | cn() class merging utility                                                      |
| `web/src/components/ui/*.tsx`            | 10 shadcn/ui-style components (Button, Card, Input, Badge, Table, Dialog, etc.) |
| `web/src/components/Layout.tsx`          | Responsive layout shell with sidebar + top bar                                  |
| `web/src/components/BookCard.tsx`        | Reusable book card with cover placeholder, links to detail page                 |
| `web/src/components/BookGrid.tsx`        | Grid layout wrapper for book cards                                              |
| `web/src/components/NoSearchResults.tsx` | Shared empty state for search results                                           |
| `web/src/components/FilterPanel.tsx`     | Category/tag/language filters + sort with debounced input                       |
| `web/src/components/MetadataEditor.tsx`  | Manage book-author/category/tag links with optimistic updates                   |
| `web/src/pages/Dashboard.tsx`            | Stats cards, recent books (linked to detail), recent loans                      |
| `web/src/pages/Library.tsx`              | Grid/list browse, FilterPanel, URL-persisted filters, pagination                |
| `web/src/pages/BookDetail.tsx`           | Full metadata, relationships display, delete, stubs for editions/loans          |
| `web/src/pages/BookForm.tsx`             | Add/Edit book form + MetadataEditor for edit mode                               |
| `web/src/pages/SearchPage.tsx`           | Dedicated search with pagination, empty states                                  |
| `web/src/pages/Contacts.tsx`             | Contact cards, pagination, add contact dialog                                   |
| `web/src/pages/ContactDetail.tsx`        | Contact info, edit dialog, loan history with return                             |
| `web/src/pages/Loans.tsx`                | Active loans table with overdue highlighting                                    |
| `web/src/pages/Settings.tsx`             | Theme picker + custom color editor with hex validation                          |
| `web/src/App.tsx`                        | Router setup + ThemeInitializer                                                 |
| `internal/db/config.go`                  | ConfigRepository (CRUD for app_config table)                                    |
| `internal/services/config_service.go`    | ConfigService with key validation                                               |
| `internal/api/config.go`                 | ConfigHandler (GET/PUT/DELETE endpoints)                                        |

---

## Phase 5 — Metadata Enrichment ✅ COMPLETE

**Goal**: Automatically enrich book records from multiple external APIs.

**Status**: Complete (2026-04-06). Backend: see [progress/session-008-phase5-metadata-enrichment.md](progress/session-008-phase5-metadata-enrichment.md). Frontend: see [progress/session-009-phase5-frontend-enrichment-ui.md](progress/session-009-phase5-frontend-enrichment-ui.md). Steps 1-3, 5-7 implemented: 3 API clients (OpenLibrary, Google Books, Library of Congress), parallel enrichment orchestrator, in-memory TTL cache, MetadataRepository, EnrichmentService, MetadataHandler, frontend EnrichmentPanel with merged metadata display, per-source results, and selective "Apply to Book" feature. 3 adversarial review rounds (backend) + 3 adversarial review rounds (frontend) with 0 remaining actionable findings.

### Data Sources (Priority Order)

| #   | Source                  | Cost                | Rate Limit                  | Best For                                       | Status   |
| --- | ----------------------- | ------------------- | --------------------------- | ---------------------------------------------- | -------- |
| 1   | **Open Library API**    | Free                | 1 req/s (3 with User-Agent) | General metadata, covers, subjects             | **Done** |
| 2   | **Google Books API**    | Free (with API key) | Standard quota              | Descriptions, covers, categories, ISBN lookups | **Done** |
| 3   | **Library of Congress** | Free                | Generous                    | Authoritative bibliographic data, LCCN lookups | **Done** |
| 4   | **ISBNdb**              | Paid (optional)     | Per plan                    | Comprehensive ISBN data, publisher info        | Deferred |
| 5   | **LibraryThing API**    | Limited             | Limited                     | Cross-referencing, importing existing data     | Deferred |

### Enrichment Flow

1. User adds a book (manual entry or ISBN scan)
2. System queries all configured sources **in parallel** (with rate limiting + retry)
3. Results merged using priority-based conflict resolution:
   - User-entered data > most-complete source > most-recent source
4. Conflicts shown in UI for manual resolution ("Google says X, Open Library says Y — which is correct?")
5. Cover images — download and store locally (never hotlink)
6. Source attribution stored in `metadata_sources` table

### Enrichment API Endpoints

| Endpoint                                    | Method | Purpose                                 |
| ------------------------------------------- | ------ | --------------------------------------- |
| `/api/books/:id/enrich`                     | POST   | Trigger enrichment for a book           |
| `/api/books/:id/metadata-sources`           | GET    | List stored metadata sources for a book |
| `/api/metadata/search?isbn=&title=&author=` | GET    | Preview metadata search without storage |

### Steps

1. ✅ Implement `internal/metadata/openlibrary.go` — Client with rate limiting (1 req/s ticker), ISBN lookup with work-following, title search, SSRF-safe work key validation
2. ✅ Implement `internal/metadata/googlebooks.go` — Client with optional API key from config, ISBN sanitization, search DSL injection prevention
3. ✅ Implement `internal/metadata/loc.go` — Library of Congress client with 15s timeout
4. Not started — Implement `internal/metadata/isbndb.go` — Optional, gated on API key presence (deferred: paid API)
5. ✅ Implement `internal/metadata/enricher.go` — Orchestrator: parallel goroutines + WaitGroup, priority-based merge, provider name uniqueness enforcement
6. ✅ Implement `internal/metadata/cache.go` — In-memory TTL cache with CachedProvider wrapper, periodic cleanup, TOCTOU-safe double-check locking
7. ✅ Frontend: EnrichmentPanel on Book Detail page — merged metadata display, per-source results, selective "Apply to Book" with field toggles

### Security Measures

- Response body size limits (10 MB) via `io.LimitReader` on all providers
- SSRF protection: OpenLibrary work key validated against `/works/` prefix
- Input sanitization: ISBN stripped to digits/X; title/author quoted for Google Books DSL
- Error messages exclude request URLs to prevent information disclosure
- All database queries use parameterized placeholders

### Key Files

| File                                      | Purpose                                                                         |
| ----------------------------------------- | ------------------------------------------------------------------------------- |
| `internal/metadata/metadata.go`           | Types: `BookMetadata`, `SourceResult`, `EnrichmentResult`, `Provider` interface |
| `internal/metadata/openlibrary.go`        | OpenLibrary client with rate limiting, work-following                           |
| `internal/metadata/googlebooks.go`        | Google Books client with optional API key                                       |
| `internal/metadata/loc.go`                | Library of Congress client                                                      |
| `internal/metadata/enricher.go`           | Parallel orchestrator + priority merge                                          |
| `internal/metadata/cache.go`              | TTL cache + `CachedProvider` wrapper                                            |
| `internal/db/metadata.go`                 | `MetadataRepository` for metadata_sources + identifiers                         |
| `internal/db/metadata_test.go`            | 8 tests for MetadataRepository                                                  |
| `internal/services/enrichment_service.go` | `EnrichmentService`                                                             |
| `internal/api/metadata.go`                | `MetadataHandler` with 3 endpoints                                              |
| `web/src/components/EnrichmentPanel.tsx`  | Frontend enrichment UI component                                                |
| `web/src/lib/types.ts`                    | Added BookMetadata, SourceResult, EnrichmentResult, MetadataSource types        |
| `web/src/lib/api.ts`                      | Added enrichBook, getBookMetadataSources, searchMetadata functions              |

### Deferred to Phase 5b

| Item                                                       | Phase/Reason                                               |
| ---------------------------------------------------------- | ---------------------------------------------------------- |
| ISBNdb client                                              | Paid API, optional — Phase 5b                              |
| LibraryThing API client                                    | Limited API — Phase 5b                                     |
| Conflict resolution modal (side-by-side source comparison) | Future enhancement for power users — Phase 5b              |
| Cover image download + local storage                       | Requires file storage infrastructure — Phase 5b            |
| Applying enriched authors/categories to book relationships | Requires wiring relationships API in apply flow — Phase 5b |
| Google API key runtime refresh                             | Acceptable for now; key read at startup                    |

---

## Phase 6 — Calibre Integration ✅ COMPLETE

**Goal**: Two-way sync between the app and a Calibre library (the "Mega Library" on OneDrive).

**Status**: Complete (2026-04-06). See [progress/session-011-phase6-calibre-integration.md](progress/session-011-phase6-calibre-integration.md) for details. All 6 steps implemented: Calibre metadata.db reader, calibredb CLI writer, schema mapper, fsnotify watcher, async sync service with concurrency guard, frontend Calibre settings section. 45+ tests across 6 test files. 3 adversarial review rounds with 0 remaining actionable findings.

### Approach

Calibre stores its database as `metadata.db` (SQLite) in the library root folder:

1. **Read directly** from the Calibre SQLite DB (read-only connection) for importing metadata
2. **Use `calibredb` CLI** for writes (`add`, `remove`, `set_metadata`) to avoid corruption
3. **Watch the Calibre folder** (via `fsnotify`) for changes made by Calibre itself

### Sync Protocol

| Direction               | Method                | Details                                                                                                        |
| ----------------------- | --------------------- | -------------------------------------------------------------------------------------------------------------- |
| **Import from Calibre** | Direct DB read        | Read `metadata.db`, map Calibre books to our schema, import missing books, link `digital_files` to Calibre IDs |
| **Export to Calibre**   | `calibredb` CLI       | When a new digital book is added, use `calibredb add` to push to Calibre                                       |
| **Change detection**    | `fsnotify` watcher    | Watch Calibre library folder, detect new/modified books, trigger re-import                                     |
| **Conflict resolution** | Source-of-truth split | Our DB = source of truth for metadata; Calibre = source of truth for file locations                            |

### Implemented Steps

1. ✅ Implement `internal/calibre/reader.go` — Read-only Calibre metadata.db access (books, authors, tags, series, formats, identifiers, publishers, count, last-modified)
2. ✅ Implement `internal/calibre/writer.go` — Safe `calibredb` CLI wrapper (add, set_metadata, add_format, remove) with field allowlist and input validation
3. ✅ Implement `internal/calibre/mapper.go` — Calibre-to-domain mapping (Book, Author, Identifier), ISBN classification, pub date normalization, path traversal protection
4. ✅ Implement `internal/calibre/watcher.go` — `fsnotify` watcher on metadata.db with configurable debouncing, thread-safe stop
5. ✅ Implement `internal/services/calibre_sync_service.go` — Async sync with per-library concurrency guard, partial failure tolerance, find-or-create author pattern
6. ✅ Frontend: Calibre settings section in Settings page (library management, sync trigger, sync history, status polling)

### Implemented API Endpoints (Phase 6)

| Endpoint                                  | Method | Purpose                               |
| ----------------------------------------- | ------ | ------------------------------------- |
| `/api/calibre/libraries`                  | GET    | List all configured Calibre libraries |
| `/api/calibre/libraries`                  | POST   | Add a new Calibre library             |
| `/api/calibre/libraries/:id`              | GET    | Get a specific library                |
| `/api/calibre/libraries/:id`              | PUT    | Update a library                      |
| `/api/calibre/libraries/:id`              | DELETE | Delete a library                      |
| `/api/calibre/libraries/:id/sync`         | POST   | Trigger async sync (returns 202)      |
| `/api/calibre/libraries/:id/sync/history` | GET    | Get paginated sync history            |

### Deferred to Phase 6b (Calibre)

| Item                                     | Reason                                            |
| ---------------------------------------- | ------------------------------------------------- |
| Book update on re-sync                   | Requires metadata diff logic; V1 is add-only      |
| Tag/identifier/series import during sync | Requires additional repo wiring in sync service   |
| Cover image download from Calibre        | Requires file storage infrastructure              |
| Watcher-triggered auto-sync              | Watcher implemented but not wired to auto-trigger |
| Export to Calibre via UI                 | Writer implemented but not exposed via frontend   |

### Key Files (Phase 6)

| File                                          | Purpose                                                   |
| --------------------------------------------- | --------------------------------------------------------- |
| `internal/calibre/reader.go`                  | Read-only Calibre metadata.db access                      |
| `internal/calibre/writer.go`                  | Safe calibredb CLI wrapper                                |
| `internal/calibre/mapper.go`                  | Calibre-to-domain schema mapping                          |
| `internal/calibre/watcher.go`                 | fsnotify file watcher with debouncing                     |
| `internal/models/calibre.go`                  | CalibreLibrary, CalibreSyncLog, CalibreBookMapping models |
| `internal/db/migrations/004_calibre_sync.sql` | STRICT-mode tables for Calibre integration                |
| `internal/db/calibre.go`                      | CalibreRepository (16 CRUD methods)                       |
| `internal/services/calibre_sync_service.go`   | Async sync service with concurrency guard                 |
| `internal/api/calibre.go`                     | CalibreHandler (7 HTTP endpoints)                         |
| `web/src/pages/Settings.tsx`                  | Calibre integration UI section                            |

---

## Phase 7 — Ebook Builder Sync Protocol ✅ COMPLETE

**Goal**: Design and implement a sync protocol for the external ebook builder software (still being designed).

**Status**: Complete (2026-04-07). See [progress/session-015-phase7-ebook-sync.md](progress/session-015-phase7-ebook-sync.md) for details. All 5 steps implemented: folder watcher with fsnotify + debouncing, webhook endpoint with HMAC-SHA256 verification, Atom feed generation, common ingest service, full frontend sync configuration page. 3 adversarial review rounds with 0 remaining actionable findings.

### Protocol Design (three mechanisms, user configures which)

| Mechanism         | How It Works                                                                                                                                                            |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Folder watch**  | Builder writes completed ebooks to a designated "output" folder. Our app watches with `fsnotify`, auto-imports new files into the library (and optionally into Calibre) |
| **Webhook**       | Builder sends `POST /api/webhooks/ebook-ready` with JSON payload `{title, author, format, file_path, metadata}`. HMAC signature verification for security               |
| **RSS/Atom feed** | Our app exposes `GET /api/feeds/recent.xml` listing recently added books. Builder (or any tool) can subscribe                                                           |

### Steps

1. Implement `internal/sync/folder_watcher.go` — Configurable watched directories with file pattern matching (`*.epub`, `*.pdf`, `*.mobi`, `*.cbz`, etc.)
2. Implement `internal/api/webhooks.go` — Webhook endpoint with HMAC signature verification
3. Implement `internal/api/feeds.go` — Atom feed generation for recent additions
4. Implement `internal/services/ingest_service.go` — Common ingestion pipeline: detect format, extract metadata (from epub/pdf if possible), create book record, push to Calibre if configured
5. Frontend: sync configuration page (watched folders, webhook URL/secret display)

### Key Files

- `internal/sync/folder_watcher.go`
- `internal/api/webhooks.go`, `internal/api/feeds.go`, `internal/api/sync.go`
- `internal/services/ingest_service.go`, `internal/services/sync_service.go`
- `internal/db/sync.go`, `internal/db/migrations/006_ebook_sync.sql`
- `internal/models/sync.go`
- `web/src/pages/EbookSync.tsx`

---

## Phase 8 — Import/Export & Data Migration ✅ COMPLETE

**Goal**: Import existing data from LibraryThing, CSV spreadsheets, and other sources. Export for backup and interoperability.

**Status**: Complete (2026-04-06). See [progress/session-012-phase8-import-export.md](progress/session-012-phase8-import-export.md) for details. All 4 steps implemented: 3 import formats (LibraryThing TSV, CSV with column mapping, JSON), 2 export formats (JSON, CSV), import history tracking, full frontend Import/Export page with drag-and-drop uploads and interactive column mapping. 4 adversarial review rounds with 0 remaining actionable findings.

### Import Sources

| Source                      | Details                                                                                          | Status       |
| --------------------------- | ------------------------------------------------------------------------------------------------ | ------------ |
| **LibraryThing TSV export** | Parse export format, map fields (title, author, ISBN, tags, rating, review, date acquired, etc.) | **Done**     |
| **LibraryThing API**        | Supplement TSV data with additional metadata                                                     | Deferred     |
| **CSV/TSV (generic)**       | Configurable column mapping UI ("which column is title? which is ISBN?")                         | **Done**     |
| **Calibre**                 | See Phase 6                                                                                      | **Done** (6) |
| **JSON**                    | Import our own export format for backup/restore                                                  | **Done**     |

### Export Formats

| Format   | Details                                                                      | Status   |
| -------- | ---------------------------------------------------------------------------- | -------- |
| **JSON** | Full library dump (our native format)                                        | **Done** |
| **CSV**  | Configurable columns                                                         | **Done** |
| **OPDS** | Open Publication Distribution System catalog feed (for e-reader integration) | Deferred |

### Implemented Steps

1. ✅ Implement `internal/services/import_service.go` — Import orchestrator with CSV, LibraryThing TSV, and JSON parsers, plus JSON and CSV exporters
2. ✅ Implement `internal/db/import_history.go` — ImportHistoryRepository with full CRUD + pagination
3. ✅ Implement `internal/api/import_export.go` — 8 API endpoints (3 import, 2 export, 3 history CRUD)
4. ✅ Frontend: Import/Export page (`web/src/pages/ImportExport.tsx`) with file upload, column mapping UI, export downloads, import history table

### Implemented API Endpoints

| Endpoint                   | Method | Purpose                             |
| -------------------------- | ------ | ----------------------------------- |
| `/api/import/csv`          | POST   | Import CSV with column mapping      |
| `/api/import/librarything` | POST   | Import LibraryThing TSV export      |
| `/api/import/json`         | POST   | Import JSON backup                  |
| `/api/import/history`      | GET    | List import history with pagination |
| `/api/import/history/:id`  | GET    | Get single import history record    |
| `/api/import/history/:id`  | DELETE | Delete import history record        |
| `/api/export/json`         | GET    | Download full library as JSON       |
| `/api/export/csv`          | GET    | Download library as CSV             |

### Key Files

- `internal/db/import_history.go` — ImportHistoryRepository
- `internal/services/import_service.go` — ImportService (import/export logic)
- `internal/api/import_export.go` — HTTP handlers
- `web/src/pages/ImportExport.tsx` — Frontend Import/Export page

---

## Phase 9 — LLM Recommendations (Ollama) ✅ COMPLETE

**Goal**: Local LLM-powered book recommendations and search enhancement. No cloud APIs — privacy-first.

**Status**: Complete (2026-04-07). See [progress/session-013-phase9-llm-recommendations.md](progress/session-013-phase9-llm-recommendations.md) for details. All 5 steps implemented: Ollama API client, embedding storage with cosine similarity, recommendation service with LLM generation + embedding-based similarity, full frontend Recommendations page, Docker Ollama configuration. 1 adversarial review round with 14 fixes applied, 2 consecutive adversarial rechecks with 0 remaining actionable findings.

### Features

1. **Recommendations** — "Based on your library, you might enjoy…" using embeddings of book descriptions + user tags/ratings
2. **Natural language search** — "Find me a sci-fi comic about robots" → query embedding → semantic search over book descriptions
3. **Metadata enhancement** — Generate missing descriptions, suggest categories/tags for uncategorized books

### Architecture

- Ollama runs as a Docker sidecar service
- Go client talks to Ollama API (`POST http://ollama:11434/api/generate`, `/api/embed`)
- Embeddings stored in a dedicated SQLite table for vector similarity (cosine similarity function)
- Recommendations generated on-demand per book, with concurrency protection on bulk operations

### Implemented Steps

1. ✅ Implement `internal/llm/ollama.go` — Ollama API client (generate, embed, list models, ping) with size-limited responses
2. ✅ Implement `internal/llm/embeddings.go` — Cosine similarity, embedding encode/decode, book text builder
3. ✅ Implement `internal/services/recommendation_service.go` — Generate recommendations, find similar books, embed books, LLM metadata enhancement
4. ✅ Frontend: Recommendations page (AI (LLM) provider tab) with LLM status, embedding stats, paginated recommendations, dismiss functionality
5. ✅ Docker: Ollama service configured with `OLLAMA_URL` env var linking app to sidecar

### Implemented API Endpoints

| Endpoint                           | Method | Purpose                              |
| ---------------------------------- | ------ | ------------------------------------ |
| `/api/llm/status`                  | GET    | LLM connection status and model info |
| `/api/llm/stats`                   | GET    | Embedding statistics                 |
| `/api/llm/embed-all`               | POST   | Embed all books (paginated, guarded) |
| `/api/recommendations`             | GET    | List recent recommendations          |
| `/api/books/:id/recommendations`   | GET    | Get recommendations for a book       |
| `/api/books/:id/recommendations`   | POST   | Generate LLM recommendations         |
| `/api/books/:id/similar`           | POST   | Find similar books via embeddings    |
| `/api/books/:id/embed`             | POST   | Embed a single book                  |
| `/api/books/:id/enhance-llm`       | POST   | LLM metadata enhancement             |
| `/api/recommendations/:id/dismiss` | POST   | Dismiss a recommendation             |

### Key Files

- `internal/llm/ollama.go` — Ollama HTTP client
- `internal/llm/embeddings.go` — Embedding math utilities
- `internal/models/recommendation.go` — Domain models
- `internal/db/migrations/005_llm_embeddings.sql` — Schema migration
- `internal/db/embeddings.go` — EmbeddingRepository
- `internal/db/recommendations.go` — RecommendationRepository
- `internal/services/recommendation_service.go` — Business logic
- `internal/api/recommendations.go` — HTTP handlers
- `web/src/pages/Recommendations.tsx` — Frontend page

---

## Phase 10 — Backup/Restore & Admin ✅ COMPLETE

**Goal**: Robust data safety from day one. This is the **app-level** backup (for the Lit Ledger database itself), distinct from Phase 12's Mega Library backup.

**Status**: Complete (2026-04-06). See [progress/session-010-phase10-backup-restore.md](progress/session-010-phase10-backup-restore.md) for details. Hot backup via `VACUUM INTO`, tar.gz archive creation, restore with integrity verification, 6 API endpoints, frontend Backup & Restore section in Settings, 14+ tests. 3 adversarial review rounds with 0 remaining actionable findings.

### Backup Strategy

| Method                | Details                                                                          | Status                                   |
| --------------------- | -------------------------------------------------------------------------------- | ---------------------------------------- |
| **SQLite hot backup** | `VACUUM INTO ?` for consistent, point-in-time backup without stopping the server | **Done**                                 |
| **Full backup**       | SQLite DB → single `.tar.gz` archive with integrity verification                 | **Done**                                 |
| **Scheduled backups** | Configurable automatic backups (daily/weekly) to a specified directory           | Deferred (10b)                           |
| **Restore**           | Extract archive, integrity check, WAL/SHM cleanup, database swap                 | **Done** (engine only, no HTTP endpoint) |

### Implemented API Endpoints

| Endpoint                    | Method | Purpose                             |
| --------------------------- | ------ | ----------------------------------- |
| `/api/backups`              | POST   | Trigger a new backup                |
| `/api/backups`              | GET    | List backup history with pagination |
| `/api/backups/:id`          | GET    | Get single backup record            |
| `/api/backups/:id`          | DELETE | Delete backup file and record       |
| `/api/backups/:id/verify`   | POST   | Verify backup integrity             |
| `/api/backups/:id/download` | GET    | Download backup archive             |

### Implemented Steps

1. ✅ Implement `internal/backup/backup.go` — Hot backup via VACUUM INTO, tar.gz archive, restore with integrity check
2. ✅ Implement `internal/db/backup.go` — BackupRepository with CRUD + pagination
3. ✅ Implement `internal/services/backup_service.go` — BackupService orchestrating engine + repo
4. ✅ API endpoints: 6 endpoints (create, list, get, delete, verify, download)
5. ✅ Frontend: Backup & Restore section in Settings with create, list, download, verify, delete

### Deferred to Phase 10b

| Item                            | Reason                                        |
| ------------------------------- | --------------------------------------------- |
| Scheduled automatic backups     | Requires background scheduler goroutine       |
| Restore via HTTP API endpoint   | Requires DB close/reopen lifecycle management |
| Upload-based restore            | Requires streaming upload + large body limit  |
| Backup retention policy         | Requires scheduler                            |
| Cover image inclusion in backup | Requires file storage infrastructure          |

### Security Measures

- 5-layer path traversal protection (empty, slash/backslash, `..`, filepath.Clean, regex)
- `sync.Mutex` serializing backup creation (TOCTOU + concurrency protection)
- `maxExtractSize` (10 GiB) with overflow probe detection
- Explicit tar/gzip/file close with error checking
- `Sync()` before close on all critical write paths
- WAL/SHM cleanup before restore
- `PRAGMA integrity_check` before restore

### Key Files

| File                                            | Purpose                                               |
| ----------------------------------------------- | ----------------------------------------------------- |
| `internal/db/migrations/003_backup_history.sql` | Backup history table                                  |
| `internal/backup/backup.go`                     | Backup engine (create, restore, list, delete, verify) |
| `internal/backup/backup_test.go`                | Engine tests (6 functions, 11+ subtests)              |
| `internal/db/backup.go`                         | BackupRepository (CRUD + pagination)                  |
| `internal/db/backup_test.go`                    | Repository tests (8 subtests)                         |
| `internal/services/backup_service.go`           | BackupService orchestration                           |
| `internal/api/backup.go`                        | BackupHandler (6 endpoints)                           |
| `internal/models/metadata.go`                   | BackupRecord struct                                   |
| `web/src/pages/Settings.tsx`                    | Frontend Backup & Restore section                     |

---

## Phase 11 — Startup Wizard ✅ COMPLETE

**Goal**: Guide new users through initial setup on first launch.

**Status**: Complete (2026-04-07). See [progress/session-014-phase11-startup-wizard.md](progress/session-014-phase11-startup-wizard.md) for details. All 4 steps implemented: wizard state machine with 8-step flow, REST API endpoints (`GET /api/wizard`, `PUT /api/wizard/:step`), full-screen React wizard with progress stepper, skip/back navigation, theme preview, and WizardGuard auto-redirect on first launch. 4 adversarial review rounds with 0 remaining actionable findings.

### Wizard Steps (8)

| Step                    | Required | Description                                            | Status   |
| ----------------------- | -------- | ------------------------------------------------------ | -------- |
| 1. Welcome              | Yes      | App introduction, what it does                         | **Done** |
| 2. Data Directory       | Yes      | Shows data path, explains DATA_DIR env var             | **Done** |
| 3. Calibre Integration  | No       | Point to Calibre library folder, register library      | **Done** |
| 4. Import Existing Data | No       | Import from LibraryThing, CSV, or JSON                 | **Done** |
| 5. External APIs        | No       | Configure Google Books API key                         | **Done** |
| 6. LLM Setup            | No       | Configure Ollama connection, select model              | **Done** |
| 7. Theme Selection      | Yes      | Pick from 4 preset themes with live preview            | **Done** |
| 8. Complete             | Yes      | Summary with completed/skipped badges, go to Dashboard | **Done** |

### Implemented Steps (4)

1. ✅ Implement wizard state machine in `internal/config/wizard.go`
2. ✅ API: `GET /api/wizard` (get state), `PUT /api/wizard/:step` (save step)
3. ✅ Frontend: multi-step wizard component with progress indicator, skip options, back navigation
4. ✅ On first launch (no `wizard_completed` in app_config), WizardGuard auto-redirects to `/setup`

### Key Files

- `internal/config/wizard.go` — Wizard state machine and step definitions
- `internal/api/wizard.go` — HTTP handlers for wizard API
- `web/src/pages/SetupWizard.tsx` — Full-screen multi-step wizard UI
- `web/src/App.tsx` — WizardGuard auto-redirect component

---

## Phase 12 — Mega Library Backup & Verified Restore ✅ COMPLETE

**Goal**: Config-driven backup of the entire Calibre "Mega Library" (metadata.db + all book files/folders on OneDrive) to a local NAS, with verified restore.

**Status**: Complete (2026-04-07). See [progress/session-016-phase12-mega-library-backup.md](progress/session-016-phase12-mega-library-backup.md) for details. All 8 steps implemented: incremental file sync with manifest tracking, VACUUM INTO for metadata.db, post-backup verification (integrity check + SHA-256 spot-check), full/selective restore with dry-run, async HTTP execution with panic recovery, timestamped snapshot directories, retention policy, and full frontend page. 22 new tests. 3 adversarial review rounds with 0 remaining actionable findings.

### Problem

The Calibre DB and all exported ebook files live on OneDrive. OneDrive sync can corrupt `metadata.db`, files can be accidentally deleted, and OneDrive's version history has limited retention. A proper backup to the large local NAS ensures high availability of this critical data.

### Architecture

- The Mega Library path and NAS backup destination are both configurable (could be SMB/NFS mount, SSH/rsync path, or local folder)
- Backup engine runs inside the Go backend as a scheduled background service
- All behavior is config-driven: enable/disable, frequency, verification toggle, retention policy, notification on success/failure

### Backup Strategy

| Component                   | Method                   | Details                                                                                                                   |
| --------------------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| **Calibre `metadata.db`**   | SQLite online backup API | `sqlite3_backup_*` for crash-consistent copy (not file copy — WAL-mode DBs can corrupt mid-write)                         |
| **Book files & folders**    | Incremental sync         | Track file modification times + sizes; only copy changed/new files. File manifest stored in app SQLite for diff detection |
| **Full archive (optional)** | `tar.gz`                 | Optionally compress the entire backup set for archival (config-driven)                                                    |
| **Verification**            | Post-backup checks       | `PRAGMA integrity_check` on backed-up metadata.db, file count/size match, SHA-256 spot-check of random sample             |

### Restore Strategy

1. **Full restore** — Copy all backed-up files to a target directory (configurable — original OneDrive path or new location)
2. **Selective restore** — Restore specific books/folders by ID or path pattern
3. **Verification after restore** — Same integrity checks as post-backup
4. **Dry-run mode** — Show what would be restored without actually doing it
5. **Restore to Calibre** — Optionally run `calibredb add` for each restored book to rebuild a fresh Calibre library from backup

### Configuration Schema

```yaml
mega_library_backup:
  enabled: true
  source_path: "/mnt/onedrive/Mega Library" # Calibre library on OneDrive
  destination_path: "/mnt/nas/backups/mega-library" # NAS target
  frequency: "daily" # hourly | daily | weekly | manual
  time: "02:00" # When to run (for daily/weekly)
  day_of_week: "sunday" # For weekly
  verify_after_backup: true # Run integrity checks
  verify_file_hashes: true # SHA-256 spot-check (slower but thorough)
  hash_sample_percentage: 10 # % of files to hash-verify
  retention_count: 30 # Keep last N backups
  retention_days: 90 # Or keep backups for N days
  compression: false # tar.gz the backup
  notify_on_success: true
  notify_on_failure: true
  max_bandwidth_mbps: 0 # 0 = unlimited
```

### Steps

1. Implement `internal/backup/mega_library.go` — Core backup engine: SQLite online backup for metadata.db, incremental file sync with manifest tracking
2. Implement `internal/backup/verify.go` — Post-backup/restore verification: `integrity_check`, file count/size, SHA-256 sampling
3. Implement `internal/backup/restore.go` — Full and selective restore with dry-run support (extend from Phase 10)
4. Implement `internal/backup/scheduler.go` — Extend scheduler (from Phase 10) with configurable frequency/time
5. Implement `internal/backup/manifest.go` — File manifest: path, size, mtime, sha256 hash — stored in app SQLite for incremental diff
6. API endpoints: `POST /api/mega-backup/run` (manual trigger), `GET /api/mega-backup/status`, `GET /api/mega-backup/history`, `POST /api/mega-backup/verify/:id`, `POST /api/mega-backup/restore` (with `dry_run` param), `GET/PUT /api/mega-backup/config`
7. Frontend: Mega Library Backup page in Settings — config form, run now button, history table with status/size/duration, verification results, restore wizard
8. Write integration tests: backup → corrupt source → verify detects corruption; backup → restore → verify files match; incremental backup only copies changed files

### Additional Tables

| Table             | Purpose                                                                      |
| ----------------- | ---------------------------------------------------------------------------- |
| `backup_manifest` | File manifest: path, size, mtime, sha256 hash                                |
| `backup_history`  | Backup run log: timestamp, type, status, size, duration, verification result |

### Key Files

- `internal/backup/mega_library.go`, `internal/backup/verify.go`, `internal/backup/restore.go`, `internal/backup/manifest.go`, `internal/backup/scheduler.go`
- `internal/api/mega_backup.go`
- `web/src/pages/MegaLibraryBackup.tsx`
- `internal/db/migrations/003_backup_manifest.sql`

---

## Phase 13 — Notifications & Companion App

**Goal**: Progressive notification system — in-app toasts, browser-native Web Push, mobile push via AWS SNS, and a companion React Native app.

**Status — Tier 1**: Complete (2026-04-07). See [progress/session-017-phase13-tier1-notifications.md](progress/session-017-phase13-tier1-notifications.md) for details. Implemented: notification DB schema (migration 008), NotificationRepository CRUD, NotificationService with SSE pub/sub, REST + SSE API endpoints, frontend NotificationCenter component (bell icon + dropdown). 2 adversarial review rounds with 0 remaining actionable findings.

**Status — Tier 2**: Complete (2026-04-07). See [progress/session-019-phase13-tier2-webpush-phase14-external-recs.md](progress/session-019-phase13-tier2-webpush-phase14-external-recs.md) for details. Implemented: push_subscriptions DB migration (010), VAPID key generation with mutex protection, PushSubscriptionRepository CRUD, WebPushService with webpush-go integration, REST API endpoints (subscribe/unsubscribe/VAPID key/test), Service Worker (sw.js), frontend PushNotificationSettings component. 1 adversarial review round (17 actionable findings), all remediated, 2 consecutive clean rechecks.

**Status — Tier 3**: Complete (2026-04-07). See [progress/session-021-phase13-tier3-sns-mobile-push.md](progress/session-021-phase13-tier3-sns-mobile-push.md) for details. Implemented: device_registrations DB migration (011), DeviceRegistration model, DeviceRegistrationRepository CRUD with GetByID/GetByToken/ListByPlatform, SNSService with minimal AWS SigV4 signing (no SDK dependency), SNSHandler with 4 REST endpoints (register/list/delete/test), config-gated integration with NotificationService, platform-specific payloads (GCM + APNS + APNS_SANDBOX), companion app architecture docs. 1 adversarial review round (10 actionable findings), all remediated, 2 consecutive clean rechecks.

### Tier 1: In-App Toasts ✅ COMPLETE

- ~~Use `sonner` (the toast library integrated with shadcn/ui) for all in-app notifications~~
- Toast categories: success (green), error (red), warning (orange), info (blue)
- Toasts fire for: API errors, successful saves, background task completion, sync status changes
- **Persistent notification center** (bell icon in header): unread count badge, dropdown list of recent notifications stored in DB ✅

### Tier 2: Web Push Notifications (browser-native) ✅ COMPLETE

- ~~**VAPID keys**: Generated on first startup, stored in `app_config`. Public key shared with frontend for `PushManager.subscribe()`~~ ✅
- ~~**Service Worker**: `web/public/sw.js` handles `push` events, displays OS-level notifications~~ ✅
- ~~**Go push server**: Uses `github.com/SherClockHolmes/webpush-go` to send encrypted web push messages~~ ✅
- ~~**Subscription management**: Frontend subscribes → sends `PushSubscription` JSON to `POST /api/push/subscribe` → stored in DB per browser/device~~ ✅
- **Works on**: Desktop Chrome/Firefox/Edge/Safari, Android Chrome/Firefox. iOS Safari does NOT support web push (see Tier 3).

### Tier 3: Mobile Push via AWS SNS (optional, config-driven) ✅ COMPLETE

- ~~**AWS SNS** sends push via FCM (Android) and APNs (iOS)~~ ✅
- ~~Config: AWS region, SNS topic/platform ARN, credentials (from environment or IAM role)~~ ✅
- ~~Backend publishes to SNS topic → SNS routes to registered device endpoints~~ ✅
- Useful for: overdue loan reminders, backup failure alerts, new recommendations

### Tier 4: Companion Mobile App (optional, separate repo)

- **React Native (Expo)** — shares TypeScript/React knowledge from web frontend
- Minimal feature set: push notification receiver, quick search, ISBN barcode scanner, loan status dashboard
- Registers device token with FCM/APNs → sends to backend `POST /api/push/register-device`
- Publishable to Google Play and Apple App Store
- **Separate repo**: `lit-ledger-mobile`, references same OpenAPI spec for type-safe API client

#### Trust Boundaries & Distribution (Tier 3/4)

> **Open question**: The companion app and AWS SNS infrastructure are intended for personal/trusted use.
> Distribution options to evaluate:
>
> 1. **Invite-only** — App published to stores but requires a server URL + invitation token to activate. Only people you explicitly trust get a token.
> 2. **Self-hosted only** — Users must run their own Lit Ledger server instance. The companion app connects to whatever server URL is configured. No shared infrastructure.
> 3. **Pay-for-infrastructure** — Charge a small fee that covers the AWS SNS/hosting costs. Payment acts as a trust gate. Users who pay get credentials to use the hosted infrastructure.
> 4. **Private distribution** — Skip public app stores entirely. Distribute via TestFlight (iOS) and internal testing track (Google Play), or sideload APKs. Limits audience to people you directly share with.
>
> This decision should be made before implementing Tier 3/4. It affects API authentication design, infrastructure provisioning, and app store listing strategy.

### Notification Triggers

| Event                                 | Toast |    Web Push    |  Mobile Push   |
| ------------------------------------- | :---: | :------------: | :------------: |
| Book saved/updated                    |   ✓   |                |                |
| Import completed                      |   ✓   |       ✓        |                |
| Loan overdue (configurable threshold) |   ✓   |       ✓        |       ✓        |
| Loan returned                         |   ✓   |       ✓        |                |
| Backup completed                      |   ✓   | ✓ (if enabled) | ✓ (if enabled) |
| Backup failed                         |   ✓   |       ✓        |       ✓        |
| Calibre sync completed                |   ✓   |                |                |
| New recommendations available         |   ✓   |       ✓        |       ✓        |
| Ebook builder: new book ingested      |   ✓   |       ✓        |                |

### Configuration Schema

```yaml
notifications:
  toasts_enabled: true
  web_push_enabled: true
  mobile_push_enabled: false
  aws_sns:
    region: "us-east-1"
    topic_arn: ""
    platform_application_arn_android: ""
    platform_application_arn_ios: ""
  overdue_reminder_days: [7, 14, 30] # Send reminders at these intervals
  quiet_hours:
    enabled: true
    start: "22:00"
    end: "08:00"
```

### Steps

1. ~~Implement `internal/services/notification_service.go` — Central notification dispatcher with SSE pub/sub~~ ✅
2. ~~Implement `internal/api/notifications.go` — SSE endpoint `GET /api/notifications/stream`; `GET /api/notifications` for history; `PUT /api/notifications/:id/read`; `GET /api/notifications/unread-count`~~ ✅
3. ~~Implement `internal/notifications/webpush.go` — VAPID key generation, subscription CRUD, web push sending via `webpush-go`~~ ✅
4. ~~Implement `internal/notifications/sns.go` — AWS SNS client for mobile push (optional, gated on config)~~ ✅
5. ~~Add `notifications` table to DB schema (migration 008)~~ ✅ ~~(`push_subscriptions` deferred to Tier 2)~~ — `push_subscriptions` table added in migration 010 ✅
6. ~~Frontend: notification center component (bell icon + dropdown)~~ ✅ — ~~push permission request flow and notification preferences in Settings remaining~~ PushNotificationSettings component added ✅
7. ~~Service Worker: `web/public/sw.js` for receiving and displaying push notifications~~ ✅
8. ~~Document companion app architecture (separate repo, Expo setup, OpenAPI client generation)~~ ✅

### Additional Tables

| Table                  | Purpose                                                                  |
| ---------------------- | ------------------------------------------------------------------------ |
| `notifications`        | Notification history: type, title, body, read status, created_at         |
| `push_subscriptions`   | Web Push / device subscriptions: endpoint, keys, device_type, created_at |
| `device_registrations` | Mobile device tokens for AWS SNS push: token, platform, SNS endpoint ARN |

### Key Files

- `internal/notifications/*.go` — WebPushService ✅, SNSService ✅
- `internal/api/notifications.go` ✅, `internal/api/push.go` ✅, `internal/api/sns.go` ✅
- `web/public/sw.js` — Service worker ✅
- `web/src/components/NotificationCenter.tsx` ✅
- `web/src/pages/Settings.tsx` — Notification preferences section
- `internal/db/migrations/008_notifications.sql` ✅, `010_push_subscriptions.sql` ✅, `011_device_registrations.sql` ✅
- `docs/companion-app-architecture.md` ✅

---

## Phase 14 — Extended Recommendations & User Reviews ✅ COMPLETE

**Goal**: Plug into external recommendation engines and support user-driven recommendations, ratings, and reviews. The focus is around the data.

**Status — User-Driven Features**: Complete (2026-04-07). See [progress/session-018-phase14-user-ratings-reviews-status.md](progress/session-018-phase14-user-ratings-reviews-status.md) for details. Implemented: migration 009 (5 new tables), Go models, repository CRUD with ON CONFLICT upserts, service layer with validation, 18 REST API endpoints, frontend TypeScript types + API client + 3 UI components (RatingWidget, ReviewEditor, ReadingStatusBadge). 3 adversarial review rounds with 0 remaining actionable findings.

**Status — External Recommendations**: Complete (2026-04-07). See [progress/session-019-phase13-tier2-webpush-phase14-external-recs.md](progress/session-019-phase13-tier2-webpush-phase14-external-recs.md) for details. Implemented: TasteDive API client, 5 embedded award lists (50 books), multi-source engine orchestrator with dedup/scoring/caching, 4 REST API endpoints, recommendation_engine API handler. 1 adversarial review round (17 actionable findings), all remediated, 2 consecutive clean rechecks.

**Status — UI Integration**: Complete (2026-04-07). See [progress/session-020-phase14-recommendations-ui-reading-status-integration.md](progress/session-020-phase14-recommendations-ui-reading-status-integration.md) for details. Implemented: Recommendations page overhaul with tabbed interface (AI/Awards/Friend), AwardWinnersTab with award discovery, ARIA tab semantics, reading status filter on Library Browse (backend JOIN + frontend dropdown), Dashboard "Currently Reading" and "Want to Read" shelves with count badges. 3 adversarial review rounds with 0 remaining actionable findings.

### External Recommendation Sources

| #   | Source                       | Cost            | Rate Limit | Best For                                                                 |
| --- | ---------------------------- | --------------- | ---------- | ------------------------------------------------------------------------ |
| 1   | **TasteDive API**            | Free (with key) | 300 req/hr | General-purpose "similar to" recommendations                             |
| 2   | **LibraryThing** (feeds/API) | Free (limited)  | Limited    | "Based on your whole library" multi-recommendations                      |
| 3   | **Open Library Subjects**    | Free            | Generous   | "More books in this subject" discovery                                   |
| 4   | **Google Books**             | Free (with key) | Standard   | Related volumes via shared subjects/authors                              |
| 5   | **Ollama (local LLM)**       | Free (local)    | N/A        | Natural language "tell me something like X", recommendation explanations |
| 6   | **Curated award lists**      | Free (embedded) | N/A        | Hugo, Nebula, Pulitzer, Eisner, etc. — discovery from established lists  |

### User-Driven Features

| Feature                      | Details                                                                               |
| ---------------------------- | ------------------------------------------------------------------------------------- |
| **Ratings**                  | 1–5 star rating per book. Feeds into recommendation weighting                         |
| **Reviews**                  | Free-text review per book with optional spoiler flag. Personal reference (not social) |
| **Reading status**           | Want to read / Currently reading / Read / Abandoned. Per book instance                |
| **Personal recommendations** | "I recommend this to {contact}" — links book → contact with optional note             |
| **Recommendation requests**  | Contact can request "recommend me something" (via companion app or shared link)       |

### Recommendation Engine Architecture

`internal/recommendations/engine.go` — Orchestrator combining signals:

1. User ratings + reading history (strongest signal)
2. TasteDive similar books
3. LibraryThing multi-recommendations
4. Open Library subject overlap
5. Ollama semantic similarity (embeddings from Phase 9)
6. Award list matching

Results are scored, deduplicated (against owned books), ranked, and cached. Background job refreshes weekly or on significant library changes.

**API**: `GET /api/recommendations?limit=20&source=all|tastedive|librarything|ollama|awards`

### Additional Tables

| Table                      | Key Columns                                                                                                |
| -------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `user_ratings`             | `id`, `book_id`, `rating` (INTEGER 1–5), `created_at`, `updated_at`                                        |
| `user_reviews`             | `id`, `book_id`, `review_text`, `contains_spoilers` (BOOLEAN), `created_at`, `updated_at`                  |
| `reading_status`           | `id`, `book_id`, `status` (want_to_read/reading/read/abandoned), `started_at`, `finished_at`, `updated_at` |
| `personal_recommendations` | `id`, `book_id`, `contact_id`, `note`, `created_at`                                                        |
| `recommendation_cache`     | `id`, `book_id` (recommended), `source`, `score`, `reason`, `fetched_at`                                   |

### Steps

1. ~~Implement external API clients: `internal/recommendations/tastedive.go`~~ ✅ (`librarything.go` deferred — requires API access investigation)
2. ~~Implement `internal/recommendations/engine.go` — Multi-source orchestrator with scoring and dedup~~ ✅
3. ~~Implement `internal/recommendations/awards.go` — Embedded award list data (Hugo, Nebula, Pulitzer, National Book Award, Booker)~~ ✅
4. ~~Add `user_ratings`, `user_reviews`, `reading_status`, `personal_recommendations`, `recommendation_cache` tables~~ ✅
5. ~~API endpoints: `GET/PUT /api/books/:id/rating`, `GET/PUT /api/books/:id/review`, `PUT /api/books/:id/reading-status`, `POST /api/books/:id/recommend` (to contact), `GET /api/ratings`, `GET /api/reviews`, `GET /api/reading-status`, `GET /api/reading-status/counts`, `GET /api/personal-recommendations/:id`, `GET /api/books/:id/personal-recommendations`, `GET /api/contacts/:id/personal-recommendations`~~ ✅
6. ~~Frontend: star rating widget (`RatingWidget.tsx`), review editor (`ReviewEditor.tsx`), reading status selector (`ReadingStatusBadge.tsx`), TypeScript types + API client + Recommendations page with source filter tabs (AI/Awards/Friend) and "Recommend to a friend" guidance~~ ✅
7. ~~Integrate reading status into Library Browse (filter by status) and Dashboard (currently reading shelf, want-to-read shelf)~~ ✅

### Key Files

- `internal/recommendations/tastedive.go` ✅, `internal/recommendations/engine.go` ✅, `internal/recommendations/awards.go` ✅
- `internal/api/recommendation_engine.go` ✅
- `internal/api/user_content.go` ✅
- `internal/services/user_content_service.go` ✅
- `internal/db/user_content.go` ✅
- `internal/models/user_content.go` ✅
- `internal/db/migrations/009_user_reviews_ratings.sql` ✅
- `web/src/components/RatingWidget.tsx` ✅, `web/src/components/ReviewEditor.tsx` ✅, `web/src/components/ReadingStatusBadge.tsx` ✅
- `web/src/pages/Recommendations.tsx` ✅

---

## Implementation Order & Dependencies

```
Phase 1  (Scaffolding)          ────────────────────→ Required by all
Phase 1b (Quick-Launch Script)  ── depends on 1 ────→ No blockers; implement any time after Phase 1
Phase 2  (Data Model)           ── depends on 1 ────→ Required by 3+
Phase 3  (REST API)             ── depends on 2 ────→ Required by 4+
Phase 4  (Frontend UI)          ── depends on 3 ────→ Can start layout during Phase 3
Phase 5  (Enrichment)           ── depends on 3, parallel with 4
Phase 6  (Calibre)              ── depends on 3, parallel with 4, 5
Phase 7  (Ebook Sync)           ── depends on 3, parallel with 4, 5, 6
Phase 8  (Import/Export)        ── depends on 3, parallel with 5, 6, 7
Phase 9  (LLM)                  ── depends on 3 + Docker, parallel with others
Phase 10 (App Backup)           ── depends on 2, can start early
Phase 11 (Wizard)               ── depends on 4 + configured features
Phase 12 (Mega Library Backup)  ── depends on 6 (Calibre), parallel with 7+
Phase 13 (Notifications)        ── depends on 4 (frontend), parallel with 5+
Phase 14 (Recommendations)      ── depends on 5 (metadata) + 9 (LLM), parallel with 12, 13
```

Phases 5–9 are largely independent and can be developed in parallel after Phase 3 is complete.

### Suggested Build Order (serial, if not parallelizing)

1. Phase 1 → 2 → 3 → 4 (core loop — get CRUD working end-to-end first)
2. ~~**Phase 1b** (quick-launch script)~~ ✅ COMPLETE
3. ~~**Phase 10** (backup early — data safety before adding more data)~~ ✅ COMPLETE
4. ~~**Phase 5** (enrichment makes books useful)~~ ✅ COMPLETE
5. ~~**Phase 6** (Calibre integration — connects to the existing library)~~ ✅ COMPLETE
6. ~~**Phase 8** (import — bring in LibraryThing and other data)~~ ✅ COMPLETE
7. ~~**Phase 9** (LLM recommendations)~~ ✅ COMPLETE
8. ~~**Phase 7** (ebook builder — once the protocol stabilizes)~~ ✅ COMPLETE
9. ~~**Phase 11** (wizard — polish the onboarding)~~ ✅ COMPLETE
10. ~~**Phase 12** (Mega Library backup — after Calibre is integrated)~~ ✅ COMPLETE
11. Phase 13 Tier 1 ✅ COMPLETE (notifications — in-app toasts + notification center)
12. Phase 13 Tier 2 ✅ COMPLETE (web push — VAPID keys, subscriptions, service worker, webpush-go)
13. Phase 14 user-driven features ✅ COMPLETE (ratings, reviews, reading status, personal recommendations)
14. Phase 14 external recommendations ✅ COMPLETE (TasteDive, awards, engine orchestrator)
15. Phase 13 Tier 3 ✅ COMPLETE (AWS SNS mobile push backend — config-gated, SigV4 signing, device registration, companion app architecture docs)
16. Phase 13 Tier 4 (companion React Native app — separate repo, deferred pending architecture decision)
17. Phase 14 UI integration ✅ COMPLETE (Recommendations page tabs, reading status in Library Browse/Dashboard)
18. Phase 14 deferred: LibraryThing API client (requires API access investigation)

---

## Verification Strategy

| Level                        | Tool                                     | Scope                                                                                                               |
| ---------------------------- | ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| **Unit tests**               | `go test` (table-driven)                 | Repository functions, service logic, metadata parsers, import/export                                                |
| **Integration tests**        | `go test` with test SQLite DB            | Full API endpoint tests, metadata API mocking                                                                       |
| **Frontend unit tests**      | Vitest + React Testing Library           | Component behavior tests                                                                                            |
| **Frontend E2E tests**       | Playwright                               | Full user flow tests                                                                                                |
| **CI pipeline**              | GitHub Actions                           | `go vet`, `staticcheck`, `gofmt`, `goimports`, `go test -race`, `npm run lint`, `npm run test`, `npm run build`     |
| **Docker verification**      | CI smoke test                            | Multi-stage build produces working image                                                                            |
| **Manual verification**      | Checklist                                | Startup wizard flow, LibraryThing import, ISBN scan, lending, search, Calibre sync round-trip, backup/restore cycle |
| **Post-phase retrospective** | Mandatory multi-round adversarial review | Per `agentic-retrospective-loop` skill after each phase                                                             |

---

## Permanent Safeguards

To ensure decisions and patterns are enforced long-term:

1. **Update `.llm/context.md`** — Add project-specific architecture notes, API conventions, frontend patterns
2. **Create `.llm/skills/library-data-model.md`** — Skill describing the domain model, relationships, and conventions (e.g., "ISBNs are optional, use identifiers table")
3. **Create `.llm/skills/calibre-integration.md`** — Skill for Calibre-specific patterns (read from metadata.db, write via CLI)
4. **Create `.llm/skills/quick-launch-dev.md`** — Skill documenting port-finding idioms, OSC-8 hyperlink patterns, LIT_LEDGER_API_PORT/PORT env var contract, Vite proxy parameterization, health-poll pattern, and process cleanup strategy (see Phase 1b for full spec)
5. **Schema tests** — Go tests that verify migration output matches expected table structure
6. **API contract tests** — Tests generated from OpenAPI spec, fail if API diverges from spec
7. **Import round-trip tests** — Export data, reimport, verify equality
8. **CI enforcement** — All of the above runs on every push

---

## Scope Boundaries

### In Scope (v1)

- Full CRUD for books, authors, editions, instances, contacts, loans
- Full-text search (FTS5) with faceted filtering
- Metadata enrichment from 5 external APIs
- Calibre two-way sync (read DB / write CLI)
- Ebook builder three-tier sync protocol
- Import from LibraryThing TSV/API, CSV, Calibre, JSON
- Export to JSON, CSV, OPDS
- App-level backup/restore (SQLite online backup)
- Mega Library backup to NAS (config-driven, verified restore)
- Theming engine (Autumn default + custom themes)
- LLM recommendations (Ollama, local-only)
- Multi-source external recommendations (TasteDive, LibraryThing, awards)
- User ratings, reviews, reading status
- Personal recommendations to contacts
- Notifications: toasts, Web Push, AWS SNS (mobile)
- Companion app architecture (React Native / Expo, separate repo)
- Startup wizard (8-step onboarding)
- Docker deployment (single image + Ollama sidecar)
- CI/CD (GitHub Actions: lint, test, build, release)

### Out of Scope (v1)

- Multi-user authentication (single user/household assumption)
- OPAC / public-facing catalog
- Reading or viewing books in-app (file management only)
- Purchase tracking marketplace
- Social / community features beyond personal recommendations to contacts
