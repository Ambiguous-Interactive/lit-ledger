.PHONY: build dev test lint docker migrate generate generate-settings-registry clean help quick-launch test-scripts check-coverage lint-dev-scripts lint-path-inputs lint-safe-html lint-source-coverage lint-media-type-coverage lint-settings-registry-mirror lint-no-docker-socket-in-main lint-deps-yaml-services check-dep-images lint-runtime-gid-shared lint-ensure-running-callers lint-provider-tagged-clients lint-frontend check-db-portability-policy check-dev-reliability-deps check-llm-lint-deps check-workflow-lint-deps check-golangci-lint-deps check-staticcheck-deps check-goimports-deps check-backend-test-deps check-backend-lint-deps check-runtime-contracts-early check-agent-contracts-early check-agent-shell-guardrails-early check-agent-workflow-preflights check-dev-ps1 test-dev-ps1 dev-reliability dev-reliability-after-preflight test-backend-after-preflight lint-backend-after-preflight lint-workflows changelog-check test-ci-workflow-guards test-live-required-check test-workflow-contracts test-dependabot-contracts test-release-contracts test-changelog-contracts test-docker-workspace-manifests test-db-portability-policy test-preflight-agent-contracts test-contract-assertions-lib test-hook-preflight-contracts test-hook-change-categories test-shell-lint-contracts test-sqlite-driver-registration-contract test-pgx-driver-registration-contract test-actionlint-install-contracts test-devcontainer-contracts test-install-hooks-contracts test-eslint-major-guard test-supervisor-dockerfile-gid-contract test-ruleset-contracts test-ruleset-status-checks test-apply-rulesets release-snapshot lint-llm-instructions lint-llm-instructions-fix lint-skill-sizes lint-plan-checkboxes test-plan-checkbox-linter generate-skills-index test-pwsh-wrapper-contract agent-workflow-checks supervisor-doctor supervisor-reset check-vuln check-nil fuzz-smoke test-shuffle

# Default target
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: build-backend ## Build everything

build-frontend: ## Build frontend assets
	npm ci
	npm run build:packages
	npm run build --workspace web

build-backend: build-frontend ## Build Go backend with embedded frontend
	mkdir -p bin
	go build -tags fts5 -o bin/lit-ledger ./cmd/server

dev: ## Run development server with hot reload
	bash scripts/dev.sh --backend-only

dev-frontend: ## Run frontend dev server
	cd web && npm run dev

test: test-backend test-frontend test-scripts ## Run all tests

test-backend: check-backend-test-deps ## Run Go tests with race detector
	go test -race -tags fts5 $$(go list ./... | grep -v node_modules)

test-shuffle: check-backend-test-deps ## Run Go tests with race + randomized order (mirrors CI; faster than test-backend's coverage path)
	go test -tags fts5 -shuffle=on -race -count=1 ./...

fuzz-smoke: ## Run a 5s smoke pass over every Go fuzz target (mirrors the weekly CI fuzz-smoke job, shorter budget)
	bash scripts/run-fuzz-smoke.sh -fuzztime=5s

check-coverage: ## Run backend tests with coverage and fail if below the ratchet threshold
	go test -tags fts5 -coverprofile=/tmp/lit-ledger-coverage.out ./... > /dev/null 2>&1 || true
	bash scripts/check-coverage.sh /tmp/lit-ledger-coverage.out

test-frontend: ## Run frontend tests
	cd web && npm run test

lint: lint-workflows lint-backend lint-frontend ## Run all linters

check-workflow-lint-deps: ## Verify dependencies required by workflow lint checks
	@missing=""; \
	for tool in actionlint yamllint; do \
		if ! command -v $$tool >/dev/null 2>&1; then \
			missing="$$missing $$tool"; \
		fi; \
	done; \
	if [ -n "$$missing" ]; then \
		echo "Missing required tools for workflow lint checks:$$missing" >&2; \
		echo "Install guidance:" >&2; \
		echo "  actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12" >&2; \
		echo "  actionlint PATH: export PATH=\"$$(go env GOPATH)/bin:$$PATH\"" >&2; \
		echo "  yamllint: python3 -m pip install --user yamllint" >&2; \
		echo "If you are in a dev container, rebuild/reopen so .devcontainer/on-create.sh runs" >&2; \
		exit 1; \
	fi; \
	echo "Workflow lint dependencies are present"

lint-workflows: check-workflow-lint-deps ## Run GitHub workflow/action YAML linters
	bash scripts/check-workflows.sh

test-ci-workflow-guards: ## Verify CI workflow trigger/cancellation/job-if policy
	node scripts/check-ci-workflow-guards.mjs
	node --test scripts/check-ci-workflow-guards.test.mjs

test-live-required-check: ## Verify live required-check analyzer behavior without network access
	node --test scripts/check-live-required-check.test.mjs

lint-backend: check-backend-lint-deps lint-ensure-running-callers lint-provider-tagged-clients ## Run Go linters
	bash scripts/check-go-format.sh
	bash scripts/check-go-imports.sh
	go vet -tags fts5 $$(go list ./... | grep -v node_modules)
	mkdir -p .cache/staticcheck
	mkdir -p .cache/golangci-lint
	@backend_packages_raw="$$(bash scripts/list-backend-packages.sh)" || { \
		echo "Failed to list backend Go packages for golangci-lint" >&2; \
		exit 1; \
	}; \
	backend_packages="$$(printf '%s\n' "$$backend_packages_raw" | sed '/^$$/d')"; \
	if [ -z "$$backend_packages" ]; then \
		echo "No backend Go packages found for staticcheck" >&2; \
		exit 1; \
	fi; \
	package_count="$$(printf '%s\n' "$$backend_packages" | wc -l | tr -d '[:space:]')"; \
	echo "staticcheck diagnostics: package_count=$$package_count"; \
	printf '%s\n' "$$backend_packages"; \
	set -- $$backend_packages; \
	XDG_CACHE_HOME="$$(pwd)/.cache/staticcheck" staticcheck -tags fts5 "$$@" || exit $$?; \
	module_path="$$(go list -m -f '{{.Path}}')"; \
	backend_targets="$$(printf '%s\n' "$$backend_packages" | awk -v m="$$module_path" '{ if ($$0 == m) { print "." } else { sub("^" m "/", "./", $$0); print $$0 } }')"; \
	if [ -z "$$backend_targets" ]; then \
		echo "No backend Go packages found for golangci-lint" >&2; \
		exit 1; \
	fi; \
	echo "golangci-lint diagnostics:"; \
	printf '%s\n' "$$backend_targets"; \
	set -- $$backend_targets; \
	GOLANGCI_LINT_CACHE="$$(pwd)/.cache/golangci-lint" golangci-lint run --timeout=5m "$$@"

lint-frontend: lint-path-inputs lint-safe-html lint-source-coverage lint-media-type-coverage lint-stat-card-link ## Run frontend linters
	cd web && npm run lint

lint-path-inputs: ## Lint against bare <Input> path fields (use PathInputWithBrowser).
	@bash scripts/lint-path-inputs.sh

lint-safe-html: ## Lint against raw dangerouslySetInnerHTML outside SafeHtml.tsx.
	@bash scripts/lint-safe-html.sh

lint-source-coverage: ## Lint that every surfaced source in the registry is wired through UI + ingestion.
	@bash scripts/lint-source-coverage.sh

lint-media-type-coverage: ## Lint that every canonical MediaType is wired through UI + backend + migration.
	@bash scripts/lint-media-type-coverage.sh

lint-stat-card-link: ## Lint that every <StatCard> has a link wrapper / prop / as="static" opt-out.
	@bash scripts/lint-stat-card-link.sh

changelog-check: ## Enforce changelog updates for user-visible changes
	bash scripts/check-changelog.sh

docker: ## Build Docker image
	docker build -f docker/Dockerfile -t lit-ledger .

migrate: ## Run database migrations (migrations run automatically on server start)
	@echo "Migrations run automatically when the server starts."
	@echo "To run migrations only, use: go run -tags fts5 ./cmd/server"

generate: ## Generate TypeScript API client from OpenAPI spec (requires openapi.yaml)
	npm run generate:api-client

generate-settings-registry: ## Regenerate web/src/lib/settings-registry.ts from internal/settings (Go is the source of truth)
	go run ./cmd/generate-settings-registry -output web/src/lib/settings-registry.ts

lint-settings-registry-mirror: ## Lint that web/src/lib/settings-registry.ts is byte-equal to a fresh generation.
	@bash scripts/lint-settings-registry-mirror.sh

lint-no-docker-socket-in-main: ## Verify lit-ledger main image never mounts the Docker socket.
	@bash scripts/lint-no-docker-socket-in-main.sh

lint-deps-yaml-services: ## Verify every registered Manager has a docker/docker-compose.dependencies.yml service.
	@bash scripts/lint-deps-yaml-services.sh

check-dep-images: ## Probe Docker Hub for every dep image tag pinned in docker/docker-compose.dependencies.yml.
	@bash scripts/check-dep-images.sh

lint-runtime-gid-shared: ## Verify both lit-ledger images share the runtime gid used to chown the supervisor socket.
	@bash scripts/lint-runtime-gid-shared.sh

lint-ensure-running-callers: ## Verify a production-code caller of deps.Manager.EnsureRunning exists (lifecycle invariant).
	@bash scripts/lint-ensure-running-callers.sh

lint-provider-tagged-clients: ## Verify outbound *http.Client construction in provider-facing packages goes through observability.NewProviderClient.
	@bash scripts/lint-provider-tagged-clients.sh

check-db-portability-policy: ## Verify Phase 3 database portability ADR and migration markers stay aligned.
	@bash scripts/check-db-portability-policy.sh

check-vuln: ## Run govulncheck against the backend and fail on any un-suppressed called vulnerability (see scripts/govulncheck-suppress.yaml). Honours GOTOOLCHAIN_OVERRIDE=1 to scan against the host stdlib instead of go.mod's pinned toolchain, and GOVULNCHECK_STALE_FAIL_DAYS (default 90) to tighten/loosen the review_by hard-fail window.
	@bash scripts/run-govulncheck.sh

check-nil:  ## Run nilaway advisory-only static analysis (not CI-gated; many false positives)
	@command -v nilaway >/dev/null 2>&1 || { \
		echo "nilaway not installed; run: go install go.uber.org/nilaway/cmd/nilaway@latest" >&2; \
		exit 1; \
	}
	@nilaway -tags fts5 -test=false -pretty-print=true ./internal/... ./cmd/... 2>&1 || true
	@echo "[check-nil] advisory only — review findings manually"

supervisor-doctor: ## Diagnose the lit-ledger supervisor sidecar socket (read-only; always safe).
	@bash scripts/supervisor-doctor.sh

# Without CONFIRM=1, supervisor-reset.sh prints a "REFUSAL:" banner and exits 0
# (intentional UX choice — see the script's header comment). Make therefore
# does NOT wrap a benign dry-run as `make: *** Error 1`. With CONFIRM=1, the
# destructive path runs and any real failure surfaces a non-zero exit normally.
supervisor-reset: ## Reset the supervisor socket volume (destructive; requires CONFIRM=1; without CONFIRM=1 prints a refusal banner and exits 0).
	@CONFIRM=$(CONFIRM) bash scripts/supervisor-reset.sh

lint-llm-instructions: ## Validate .llm instruction and skills index contracts
	bash scripts/run-pwsh.sh -NoProfile -File scripts/lint-llm-instructions.ps1

lint-llm-instructions-fix: ## Auto-fix .llm instruction index drift
	bash scripts/run-pwsh.sh -NoProfile -File scripts/lint-llm-instructions.ps1 -Fix

lint-skill-sizes: ## Enforce .llm skill/context size limits
	bash scripts/run-pwsh.sh -NoProfile -File scripts/lint-skill-sizes.ps1

lint-plan-checkboxes: ## Run PLAN.md checkbox-consistency linter (warning-only)
	node scripts/check-plan-checkbox-consistency.mjs

test-plan-checkbox-linter: ## Run unit tests for the PLAN.md checkbox-consistency linter
	node --test scripts/check-plan-checkbox-consistency.test.mjs

generate-skills-index: ## Regenerate .llm/skills-index.md
	bash scripts/run-pwsh.sh -NoProfile -File scripts/generate-skills-index.ps1

test-pwsh-wrapper-contract: ## Verify orchestration files use hardened pwsh execution paths
	bash scripts/pwsh-wrapper-contract.test.sh

check-runtime-contracts-early: ## Run lightweight runtime contract guards before staging
	bash scripts/private-dir-permissions.test.sh
	bash scripts/webhook-auth-order.test.sh
	bash scripts/byte-size-units.test.sh
	bash scripts/api-logger-usage.test.sh
	bash scripts/api-response-write-errors.test.sh
	bash scripts/error-format-pointer-contract.test.sh
	bash scripts/sqlite-driver-registration-contract.test.sh
	bash scripts/pgx-driver-registration-contract.test.sh
	bash scripts/check-db-portability-policy.sh

check-agent-contracts-early: ## Run diff-scoped guardrail contract tests before staging
	bash scripts/preflight-agent-contracts.sh

check-agent-shell-guardrails-early: ## Run diff-scoped shell lint for staged/unstaged/untracked shell and hook files before staging
	bash scripts/preflight-shell-lint.sh

check-agent-workflow-preflights: check-dev-reliability-deps check-llm-lint-deps check-workflow-lint-deps check-backend-test-deps check-backend-lint-deps check-runtime-contracts-early check-agent-contracts-early check-agent-shell-guardrails-early ## Verify guardrail preflight dependencies and early runtime contracts used by agent workflows

agent-workflow-checks: check-agent-workflow-preflights changelog-check lint-llm-instructions lint-skill-sizes lint-workflows test-hook-preflight-contracts lint-settings-registry-mirror lint-no-docker-socket-in-main lint-deps-yaml-services lint-runtime-gid-shared lint-backend-after-preflight test-backend-after-preflight dev-reliability-after-preflight test-pwsh-wrapper-contract test-ci-workflow-guards test-live-required-check test-ruleset-contracts test-ruleset-status-checks test-apply-rulesets ## Run guardrail and backend checks that agents should run before handoff
	@echo "Agent workflow checks passed"

quick-launch: ## Start dev servers with auto-port selection (Bash)
	bash scripts/dev.sh

test-scripts: test-ci-workflow-guards test-live-required-check ## Run script self-tests
	bash scripts/dev.test.sh && bash scripts/dev-deps.test.sh && bash scripts/dev-deps-otel-required.test.sh && bash scripts/makefile.test.sh && bash scripts/go-format-scope.test.sh && bash scripts/docker-compose.test.sh && bash scripts/docker-workspace-manifests.test.sh && bash scripts/build-artifacts.test.sh && bash scripts/go-mod-version.test.sh && bash scripts/private-dir-permissions.test.sh && bash scripts/webhook-auth-order.test.sh && bash scripts/byte-size-units.test.sh && bash scripts/byte-size-units-lib.test.sh && bash scripts/sqlite-dsn-contracts.test.sh && bash scripts/sqlite-driver-registration-contract.test.sh && bash scripts/pgx-driver-registration-contract.test.sh && bash scripts/error-format-pointer-contract.test.sh && bash scripts/api-logger-usage.test.sh && bash scripts/api-response-write-errors.test.sh && bash scripts/check-db-portability-policy.test.sh && bash scripts/workflow-contracts.test.sh && bash scripts/dependabot-contracts.test.sh && bash scripts/actionlint-install-contracts.test.sh && bash scripts/devcontainer-contracts.test.sh && bash scripts/install-hooks-contracts.test.sh && bash scripts/hook-change-categories.test.sh && bash scripts/hook-preflight-contracts.test.sh && bash scripts/shell-lint-contracts.test.sh && bash scripts/release-contracts.test.sh && bash scripts/changelog-contracts.test.sh && bash scripts/preflight-agent-contracts.test.sh && bash scripts/contract-assertions-lib.test.sh && bash scripts/pwsh-wrapper-contract.test.sh && bash scripts/eslint-major-guard.test.sh && bash scripts/supervisor-dockerfile-gid-contract.test.sh && bash scripts/lint-path-inputs.test.sh && bash scripts/lint-source-coverage.test.sh && bash scripts/lint-media-type-coverage.test.sh && bash scripts/lint-stat-card-link.test.sh && bash scripts/ruleset-contracts.test.sh && bash scripts/ruleset-status-checks.test.sh && bash scripts/apply-rulesets.test.sh

test-eslint-major-guard: ## Verify frontend ESLint major policy and diagnostics
	bash scripts/eslint-major-guard.test.sh

test-supervisor-dockerfile-gid-contract: ## Verify supervisor image reuses existing numeric groups
	bash scripts/supervisor-dockerfile-gid-contract.test.sh

test-db-portability-policy: ## Verify database portability policy guardrail behavior
	bash scripts/check-db-portability-policy.test.sh

test-hook-preflight-contracts: ## Verify hook preflight invariants
	bash scripts/hook-preflight-contracts.test.sh

test-hook-change-categories: ## Verify shared hook file category classification
	bash scripts/hook-change-categories.test.sh

test-workflow-contracts: ## Verify workflow lint and matrix contract invariants
	bash scripts/workflow-contracts.test.sh

test-ruleset-contracts: ## Verify the committed branch ruleset's required check matches the CI gate job name
	bash scripts/ruleset-contracts.test.sh

test-ruleset-status-checks: ## Verify required-status-check ruleset parser diagnostics
	bash scripts/ruleset-status-checks.test.sh

test-apply-rulesets: ## Verify apply-rulesets.sh repo auto-detection and stale-check audit behavior
	bash scripts/apply-rulesets.test.sh

test-dependabot-contracts: ## Verify dependabot ignore-rule and pre-release drift invariants
	bash scripts/dependabot-contracts.test.sh

test-sqlite-driver-registration-contract: ## Verify sqlite driver registration is centralized
	bash scripts/sqlite-driver-registration-contract.test.sh

test-pgx-driver-registration-contract: ## Verify pgx (Postgres) driver registration is centralized
	bash scripts/pgx-driver-registration-contract.test.sh

test-actionlint-install-contracts: ## Verify actionlint install guidance avoids remote script execution
	bash scripts/actionlint-install-contracts.test.sh

test-devcontainer-contracts: ## Verify devcontainer configuration contracts
	bash scripts/devcontainer-contracts.test.sh

test-install-hooks-contracts: ## Verify install-hooks stage-safe alias and subdirectory behavior
	bash scripts/install-hooks-contracts.test.sh

test-release-contracts: ## Verify release workflow contract invariants
	bash scripts/release-contracts.test.sh

test-docker-workspace-manifests: ## Verify Docker npm install copies every workspace manifest
	bash scripts/docker-workspace-manifests.test.sh

test-changelog-contracts: ## Verify changelog contract invariants
	bash scripts/changelog-contracts.test.sh

test-preflight-agent-contracts: ## Verify early preflight guardrail contract orchestration
	bash scripts/preflight-agent-contracts.test.sh

test-contract-assertions-lib: ## Verify grep-error fail-closed behavior in contract-assertions library
	bash scripts/contract-assertions-lib.test.sh

release-snapshot: ## Build release artifacts locally without publishing
	goreleaser release --snapshot --clean --skip=publish

check-dev-reliability-deps: ## Verify dependencies required by dev startup reliability checks
	@if [ "$${SKIP_DEV_RELIABILITY_DEPS:-}" = "1" ]; then \
		echo "Dev startup reliability dependency preflight skipped (SKIP_DEV_RELIABILITY_DEPS=1)"; \
		exit 0; \
	fi; \
	missing=""; \
	for tool in shellcheck bash node npm; do \
		if ! command -v $$tool >/dev/null 2>&1; then \
			missing="$$missing $$tool"; \
		fi; \
	done; \
	if [ -n "$$missing" ]; then \
		echo "Missing required tools for dev-reliability:$$missing" >&2; \
		echo "Install guidance:" >&2; \
		echo "  Debian/Ubuntu: sudo apt-get update && sudo apt-get install -y shellcheck bash nodejs npm" >&2; \
		echo "  macOS (Homebrew): brew install shellcheck bash node" >&2; \
		echo "  PowerShell: install a working pwsh runtime (required for dev.ps1 checks)" >&2; \
		echo "    - Debian/Ubuntu: follow Microsoft PowerShell install docs" >&2; \
		echo "    - macOS (Homebrew): brew install --cask powershell" >&2; \
		echo "If you are in a dev container and tools are unexpectedly missing:" >&2; \
		echo "  1. Rebuild/reopen container so .devcontainer/on-create.sh runs" >&2; \
		echo "  2. Re-run: make check-dev-reliability-deps" >&2; \
		exit 1; \
	fi; \
	if ! node --input-type=module -e 'await import("yaml")' >/dev/null 2>&1; then \
		echo "Node workspace dependencies are missing for dev-reliability (cannot import package: yaml)" >&2; \
		echo "Run: npm ci" >&2; \
		echo "Then re-run: make check-dev-reliability-deps" >&2; \
		exit 1; \
	fi; \
	if ! bash scripts/run-pwsh.sh --check >/dev/null 2>&1; then \
		if command -v pwsh >/dev/null 2>&1; then \
			echo "PowerShell runtime is present but unusable for dev-reliability checks" >&2; \
			echo "Run: bash scripts/run-pwsh.sh --check for diagnostics" >&2; \
			echo "If you are in a dev container, rebuild/reopen the container and retry" >&2; \
		else \
			echo "PowerShell runtime is missing for dev-reliability checks" >&2; \
			echo "Install pwsh, then run: bash scripts/run-pwsh.sh --check" >&2; \
		fi; \
		exit 1; \
	fi; \
	echo "Dev startup reliability dependencies are present"

check-llm-lint-deps: ## Verify dependencies required by LLM lint checks
	@if ! bash scripts/run-pwsh.sh --check >/dev/null 2>&1; then \
		echo "PowerShell runtime is missing or unusable for LLM lint checks" >&2; \
		echo "Run: bash scripts/run-pwsh.sh --check for diagnostics" >&2; \
		echo "If you are in a dev container, rebuild/reopen the container and retry" >&2; \
		exit 1; \
	fi; \
	echo "LLM lint dependencies are present"

check-goimports-deps: ## Verify goimports is available for backend lint checks
	@if ! command -v goimports >/dev/null 2>&1; then \
		echo "goimports is required for backend lint checks" >&2; \
		echo "Install with: go install golang.org/x/tools/cmd/goimports@v0.44.0" >&2; \
		echo "If you are in a dev container, rebuild/reopen so .devcontainer/on-create.sh runs" >&2; \
		exit 1; \
	fi; \
	echo "goimports is available"

check-backend-test-deps: ## Verify dependencies required by backend tests
	@set -e; \
	if [ "$${SKIP_BACKEND_TEST_DEPS:-}" = "1" ]; then \
		echo "Backend test dependency preflight skipped (SKIP_BACKEND_TEST_DEPS=1)"; \
		exit 0; \
	fi; \
	if ! command -v go >/dev/null 2>&1; then \
		echo "go is required for backend tests" >&2; \
		exit 1; \
	fi; \
	go_cache="$$(go env GOCACHE 2>/dev/null || true)"; \
	if [ -z "$$go_cache" ]; then \
		echo "Unable to determine Go build cache path (go env GOCACHE)" >&2; \
		exit 1; \
	fi; \
	if ! mkdir -p "$$go_cache" >/dev/null 2>&1; then \
		echo "Go build cache is not writable: $$go_cache" >&2; \
		echo "Fix ownership/permissions for that path, then retry" >&2; \
		exit 1; \
	fi; \
	probe="$$(mktemp "$$go_cache/.lit-ledger-write-probe.XXXXXX" 2>/dev/null || true)"; \
	if [ -z "$$probe" ]; then \
		echo "Go build cache is not writable: $$go_cache" >&2; \
		echo "Fix ownership/permissions for that path, then retry" >&2; \
		exit 1; \
	fi; \
	rm -f "$$probe"; \
	echo "Backend test dependencies are present"

check-backend-lint-deps: ## Verify dependencies required by backend lint checks
	@set -e; \
	if [ "$${SKIP_BACKEND_LINT_DEPS:-}" = "1" ]; then \
		echo "Backend lint dependency preflight skipped (SKIP_BACKEND_LINT_DEPS=1)"; \
		exit 0; \
	fi; \
	$(MAKE) check-golangci-lint-deps; \
	$(MAKE) check-staticcheck-deps; \
	$(MAKE) check-goimports-deps; \
	echo "Backend lint dependencies are present"

test-backend-after-preflight: SKIP_BACKEND_TEST_DEPS=1
test-backend-after-preflight: test-backend ## Run backend tests after dependency preflight already passed

lint-backend-after-preflight: SKIP_BACKEND_LINT_DEPS=1
lint-backend-after-preflight: lint-backend ## Run backend lint checks after dependency preflight already passed

check-golangci-lint-deps: ## Verify golangci-lint is available for backend lint checks
	@if ! command -v golangci-lint >/dev/null 2>&1; then \
		echo "golangci-lint is required for backend lint checks" >&2; \
		echo "Install with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.11.4" >&2; \
		echo "If you are in a dev container, rebuild/reopen so .devcontainer/on-create.sh runs" >&2; \
		exit 1; \
	fi; \
	echo "golangci-lint is available"

check-staticcheck-deps: ## Verify staticcheck is available for backend lint checks
	@if ! command -v staticcheck >/dev/null 2>&1; then \
		echo "staticcheck is required for backend lint checks" >&2; \
		echo "Install with: go install honnef.co/go/tools/cmd/staticcheck@v0.7.0" >&2; \
		echo "If you are in a dev container, rebuild/reopen so .devcontainer/on-create.sh runs" >&2; \
		exit 1; \
	fi; \
	echo "staticcheck is available"

lint-dev-scripts: ## Lint dev startup scripts and hooks with source-aware shellcheck
	@if ! command -v shellcheck >/dev/null 2>&1; then \
		echo "shellcheck is required for lint-dev-scripts. Install with: sudo apt-get install -y shellcheck" >&2; \
		exit 1; \
	fi
	bash scripts/lint-shell-files.sh scripts .devcontainer .githooks/pre-commit .githooks/pre-push

test-shell-lint-contracts: ## Verify shell lint automation contracts
	bash scripts/shell-lint-contracts.test.sh

check-dev-ps1: ## Parse-check PowerShell dev startup script
	bash scripts/run-pwsh.sh -NoProfile -Command '$$files = @("scripts/dev.ps1", "scripts/dev.ps1.test.ps1"); foreach ($$file in $$files) { $$tokens = $$null; $$errors = $$null; [void][System.Management.Automation.Language.Parser]::ParseFile($$file, [ref]$$tokens, [ref]$$errors); if ($$errors.Count -gt 0) { $$errors | ForEach-Object { Write-Error ("{0}: {1}" -f $$file, $$_.Message) }; exit 1 } }'

test-dev-ps1: ## Run non-interactive PowerShell behavior test for dev.ps1
	bash scripts/run-pwsh.sh -NoProfile -File scripts/dev.ps1.test.ps1

dev-reliability: check-dev-reliability-deps lint-dev-scripts test-scripts check-dev-ps1 test-dev-ps1 ## Run dev startup reliability checks

dev-reliability-after-preflight: SKIP_DEV_RELIABILITY_DEPS=1
dev-reliability-after-preflight: dev-reliability ## Run dev startup reliability checks after dependency preflight already passed

clean: ## Remove build artifacts
	rm -rf bin/ web/dist/
