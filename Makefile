.PHONY: build dev test lint docker migrate generate clean help quick-launch test-scripts lint-dev-scripts check-dev-reliability-deps check-dev-ps1 test-dev-ps1 dev-reliability

# Default target
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: build-backend ## Build everything

build-frontend: ## Build frontend assets
	cd web && npm ci && npm run build

build-backend: build-frontend ## Build Go backend with embedded frontend
	mkdir -p bin
	go build -tags fts5 -o bin/lit-ledger ./cmd/server

dev: ## Run development server with hot reload
	go run -tags fts5 ./cmd/server

dev-frontend: ## Run frontend dev server
	cd web && npm run dev

test: test-backend test-frontend test-scripts ## Run all tests

test-backend: ## Run Go tests with race detector
	go test -race -tags fts5 $$(go list ./... | grep -v node_modules)

test-frontend: ## Run frontend tests
	cd web && npm run test

lint: lint-backend lint-frontend ## Run all linters

lint-backend: ## Run Go linters
	bash scripts/check-go-format.sh
	bash scripts/check-go-imports.sh
	go vet -tags fts5 $$(go list ./... | grep -v node_modules)

lint-frontend: ## Run frontend linters
	cd web && npm run lint

docker: ## Build Docker image
	docker build -f docker/Dockerfile -t lit-ledger .

migrate: ## Run database migrations (migrations run automatically on server start)
	@echo "Migrations run automatically when the server starts."
	@echo "To run migrations only, use: go run -tags fts5 ./cmd/server"

generate: ## Generate TypeScript API client from OpenAPI spec (requires openapi.yaml)
	@echo "API client generation will be available after OpenAPI spec is created (Phase 3)."

quick-launch: ## Start dev servers with auto-port selection (Bash)
	bash scripts/dev.sh

test-scripts: ## Run shell script self-tests
	bash scripts/dev.test.sh && bash scripts/makefile.test.sh && bash scripts/go-format-scope.test.sh && bash scripts/docker-compose.test.sh && bash scripts/build-artifacts.test.sh && bash scripts/go-mod-version.test.sh && bash scripts/private-dir-permissions.test.sh && bash scripts/webhook-auth-order.test.sh && bash scripts/byte-size-units.test.sh && bash scripts/api-logger-usage.test.sh && bash scripts/api-response-write-errors.test.sh

check-dev-reliability-deps: ## Verify dependencies required by dev startup reliability checks
	@missing=""; \
	for tool in shellcheck pwsh bash; do \
		if ! command -v $$tool >/dev/null 2>&1; then \
			missing="$$missing $$tool"; \
		fi; \
	done; \
	if [ -n "$$missing" ]; then \
		echo "Missing required tools for dev-reliability:$$missing" >&2; \
		echo "Install guidance:" >&2; \
		echo "  Debian/Ubuntu: sudo apt-get update && sudo apt-get install -y shellcheck powershell bash" >&2; \
		echo "  macOS (Homebrew): brew install shellcheck bash && brew install --cask powershell" >&2; \
		echo "If you are in a dev container and tools are unexpectedly missing:" >&2; \
		echo "  1. Rebuild/reopen container so .devcontainer/on-create.sh runs" >&2; \
		echo "  2. Re-run: make check-dev-reliability-deps" >&2; \
		exit 1; \
	fi; \
	echo "Dev startup reliability dependencies are present"

lint-dev-scripts: ## Lint dev startup scripts and hooks with shellcheck
	@if ! command -v shellcheck >/dev/null 2>&1; then \
		echo "shellcheck is required for lint-dev-scripts. Install with: sudo apt-get install -y shellcheck" >&2; \
		exit 1; \
	fi
	shellcheck -x scripts/dev.sh scripts/dev.test.sh .githooks/pre-commit .githooks/pre-push

check-dev-ps1: ## Parse-check PowerShell dev startup script
	@if command -v pwsh >/dev/null 2>&1; then \
		pwsh -NoProfile -Command '$$tokens = $$null; $$errors = $$null; [void][System.Management.Automation.Language.Parser]::ParseFile("scripts/dev.ps1", [ref]$$tokens, [ref]$$errors); if ($$errors.Count -gt 0) { $$errors | ForEach-Object { Write-Error $$_.Message }; exit 1 }'; \
	else \
		echo "pwsh is required for scripts/dev.ps1 parse check"; \
		exit 1; \
	fi

test-dev-ps1: ## Run non-interactive PowerShell behavior test for dev.ps1
	@if command -v pwsh >/dev/null 2>&1; then \
		pwsh -NoProfile -File scripts/dev.ps1.test.ps1; \
	else \
		echo "pwsh is required for scripts/dev.ps1 behavior test"; \
		exit 1; \
	fi

dev-reliability: check-dev-reliability-deps lint-dev-scripts test-scripts check-dev-ps1 test-dev-ps1 ## Run dev startup reliability checks

clean: ## Remove build artifacts
	rm -rf bin/ web/dist/
