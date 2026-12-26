.PHONY: build dev doctor test lint docker migrate generate generate-settings-registry generate-postgres-contract-step lint-postgres-contract-step-mirror test-mirror-contracts clean clean-node-modules help quick-launch test-scripts check-coverage lint-dev-scripts lint-path-inputs lint-safe-html lint-source-coverage lint-media-type-coverage lint-design-system-contracts test-design-system-contracts lint-settings-registry-mirror lint-no-docker-socket-in-main lint-deps-yaml-services check-dep-images lint-runtime-gid-shared lint-ensure-running-callers lint-provider-tagged-clients lint-frontend check-db-portability-policy check-dev-reliability-deps check-llm-lint-deps check-workflow-lint-deps check-golangci-lint-deps check-staticcheck-deps check-goimports-deps check-backend-test-deps check-backend-lint-deps check-runtime-contracts-early check-agent-contracts-early check-agent-shell-guardrails-early check-agent-workflow-preflights check-dev-ps1 test-dev-ps1 dev-reliability dev-reliability-after-preflight test-backend-after-preflight lint-backend-after-preflight lint-workflows changelog-check test-ci-workflow-guards test-live-required-check test-workflow-contracts test-dependabot-contracts test-release-contracts test-changelog-contracts test-docker-workspace-manifests test-db-portability-policy test-preflight-agent-contracts test-contract-assertions-lib test-hook-preflight-contracts test-hook-change-categories test-shell-lint-contracts test-npmrc-workspace-contracts test-sqlite-driver-registration-contract test-pgx-driver-registration-contract test-actionlint-install-contracts test-devcontainer-contracts test-install-hooks-contracts test-eslint-major-guard test-supervisor-dockerfile-gid-contract test-ruleset-contracts test-ruleset-status-checks test-apply-rulesets test-publish-public-repo test-ci-select-export-context release-snapshot lint-llm-instructions lint-llm-instructions-fix lint-skill-sizes lint-plan-checkboxes test-plan-checkbox-linter lint-plan-aws-lowcost test-plan-aws-lowcost lint-plan-leanness test-plan-leanness generate-skills-index test-pwsh-wrapper-contract agent-workflow-checks supervisor-doctor supervisor-reset check-vuln check-licenses test-licenses scan-secrets test-secret-scan check-nil fuzz-smoke test-shuffle test-line-endings-contracts test-exec-bit-contracts test-public-export-contracts test-export-public-tree test-export-docker-image test-ps1-array-unrolling-contracts test-ps1-getcontent-null-safety-contracts test-tool-dispatch-contracts test-hook-output-encoding-contracts test-editor-safety-contracts test-esm-entrypoint-contracts lint-tool-registry

# The public-export context signal (O6a, #373; wired for O7, #376): inside
# the PUBLIC repo (the export tree), .public-export.json is tracked, so
# every make recipe — the agent-workflow-checks lane included — must run
# with LIT_LEDGER_PUBLIC_EXPORT=1 for the guardrails that read the files
# the export excludes (PLAN.md, GOAL.md, progress/). The signal requires
# the file to be TRACKED, and in the source repository it never is, so
# this block is inert here and deleting PLAN.md stays a hard error. CI's
# copy of the decision additionally pins the export root commit
# (scripts/ci-select-export-context.sh), because a tracked file alone
# could arrive through a merged PR.
ifneq ($(shell git ls-files .public-export.json),)
export LIT_LEDGER_PUBLIC_EXPORT=1
endif

# Default target
help: ## Show this help
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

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
	npm run dev --workspace web

doctor: ## Full developer-environment health check with auto-recovery
	@echo "[doctor] Running cross-platform tool-dispatch warmup..."
	@bash scripts/tools/tool-dispatch.sh warm actionlint yamllint
	@echo "[doctor] Running dev reliability preflight..."
	@$(MAKE) check-dev-reliability-deps
	@echo "[doctor] Running LLM lint preflight..."
	@$(MAKE) check-llm-lint-deps
	@echo "[doctor] Running workflow lint preflight..."
	@$(MAKE) check-workflow-lint-deps
	@echo "[doctor] All preflight checks passed. Run 'make agent-workflow-checks' before pushing significant changes."

test: test-backend test-frontend test-scripts ## Run all tests

test-backend: check-backend-test-deps ## Run backend tests on the PR CI cadence
	go test -timeout=10m -shuffle=on -count=1 -tags fts5 $$(bash scripts/list-backend-packages.sh)

test-shuffle: check-backend-test-deps ## Run randomized backend tests with the race detector
	go test -timeout=20m -race -shuffle=on -count=1 -tags fts5 $$(bash scripts/list-backend-packages.sh)

fuzz-smoke: ## Run a 5s smoke pass over every Go fuzz target (mirrors the weekly CI fuzz-smoke job, shorter budget)
	bash scripts/run-fuzz-smoke.sh -fuzztime=5s

check-coverage: check-backend-test-deps ## Run backend tests with coverage and fail if below the ratchet threshold
	go test -timeout=20m -shuffle=on -count=1 -tags fts5 -coverprofile=/tmp/lit-ledger-coverage.out $$(bash scripts/list-backend-packages.sh)
	bash scripts/check-coverage.sh /tmp/lit-ledger-coverage.out

test-frontend: ## Run frontend tests
	npm run test --workspace web

lint: lint-workflows lint-backend lint-frontend lint-design-system-contracts ## Run all linters

check-workflow-lint-deps: ## Verify dependencies required by workflow lint checks
	# Pinned install contract references (enforced by scripts/actionlint-install-contracts.test.sh).
	# Tools resolve through scripts/tools/tool-dispatch.sh (downloads pinned release
	# binary for actionlint, runs yamllint via `<python> -m yamllint`); these
	# literals stay here as the documented manual recovery if dispatch fails:
	#   actionlint: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
	#   yamllint: python3 -m pip install --user yamllint==1.38.0
	@bash scripts/tools/tool-dispatch.sh warm actionlint yamllint

lint-workflows: check-workflow-lint-deps ## Run GitHub workflow/action YAML linters
	bash scripts/check-workflows.sh

test-ci-workflow-guards: ## Verify CI workflow trigger/cancellation/job-if policy and platform test scope
	node scripts/check-ci-workflow-guards.mjs
	node --test scripts/check-ci-workflow-guards.test.mjs
	node --test scripts/check-shrink-gate-wiring.test.mjs
	node --test scripts/ci-platform-scope.test.mjs

test-live-required-check: ## Verify live required-check analyzer behavior without network access
	node --test scripts/check-live-required-check.test.mjs

lint-backend: check-backend-lint-deps lint-ensure-running-callers lint-provider-tagged-clients ## Run Go linters
	bash scripts/check-go-format.sh
	bash scripts/check-go-imports.sh
	bash scripts/run-backend-ci-check.sh vet
	bash scripts/run-backend-ci-check.sh staticcheck
	bash scripts/run-backend-ci-check.sh golangci-lint

lint-frontend: lint-path-inputs lint-safe-html lint-source-coverage lint-media-type-coverage lint-stat-card-link ## Run frontend linters
	npm run lint --workspace web

lint-design-system-contracts: ## Lint Claude Design prototype behavior contracts
	node scripts/check-design-system-contracts.mjs

test-design-system-contracts: ## Verify design-system contract checker behavior
	node --test scripts/check-design-system-contracts.test.mjs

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

generate-dep-image-tags: ## Regenerate dependency image anchors from supervisor defaults
	go run ./cmd/generate-dep-image-tags -write

lint-dep-image-tags-mirror: ## Verify dependency image anchors match supervisor defaults
	@bash scripts/lint-dep-image-tags-mirror.sh

lint-settings-registry-mirror: ## Lint that web/src/lib/settings-registry.ts is byte-equal to a fresh generation.
	@bash scripts/lint-settings-registry-mirror.sh

generate-postgres-contract-step: ## Regenerate the ci.yml Postgres migration-up/repository-contracts step run body from internal/db tests (Go is the source of truth)
	go run ./cmd/generate-postgres-contract-step -write

lint-postgres-contract-step-mirror: ## Lint that the ci.yml Postgres contract step run body is byte-equal to a fresh generation.
	@bash scripts/lint-postgres-contract-step-mirror.sh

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

check-licenses: ## Fail when a shipped Go binary or npm workspace depends on a license outside scripts/license-policy.json. Needs the npm version pinned in package.json packageManager; go-licenses is installed at a pinned commit into .cache/tools.
	node scripts/check-licenses.mjs

test-licenses: ## Run unit tests for the dependency license gate
	node --test scripts/check-licenses.test.mjs

scan-secrets: ## Fail when gitleaks finds a credential in a HEAD export or in commits not yet on origin/main. gitleaks is pinned in scripts/tools/registry.json; reasoned exceptions live in .gitleaks.toml.
	node scripts/scan-secrets.mjs --tree=HEAD --commits=origin/main..HEAD

test-secret-scan: ## Run tests for the secret scan gate (downloads the pinned gitleaks on first use)
	node --test scripts/scan-secrets.test.mjs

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

lint-plan-aws-lowcost: ## Run PLAN.md low-cost AWS deployment contract
	node scripts/check-plan-aws-lowcost.mjs

test-plan-aws-lowcost: ## Run unit tests for the PLAN.md low-cost AWS deployment contract
	node --test scripts/check-plan-aws-lowcost.test.mjs

lint-plan-leanness: ## Run PLAN.md leanness contract (no completed work, size budget)
	node scripts/check-plan-leanness.mjs

test-plan-leanness: ## Run unit tests for the PLAN.md leanness contract
	node --test scripts/check-plan-leanness.test.mjs

generate-skills-index: ## Regenerate .llm/skills-index.md
	bash scripts/run-pwsh.sh -NoProfile -File scripts/generate-skills-index.ps1

test-pwsh-wrapper-contract: ## Verify orchestration files use hardened pwsh execution paths
	bash scripts/pwsh-wrapper-contract.test.sh

check-runtime-contracts-early: ## Run runtime contract guards in explicit full gates
	bash scripts/private-dir-permissions.test.sh
	bash scripts/webhook-auth-order.test.sh
	bash scripts/byte-size-units.test.sh
	bash scripts/api-logger-usage.test.sh
	bash scripts/api-response-write-errors.test.sh
	bash scripts/error-format-pointer-contract.test.sh
	bash scripts/sqlite-driver-registration-contract.test.sh
	bash scripts/pgx-driver-registration-contract.test.sh
	bash scripts/check-db-portability-policy.sh
	$(MAKE) lint-tool-registry

check-agent-contracts-early: ## Run diff-scoped guardrail contract tests before staging
	bash scripts/preflight-agent-contracts.sh

check-agent-shell-guardrails-early: ## Run diff-scoped shell lint for staged/unstaged/untracked shell and hook files before staging
	bash scripts/preflight-shell-lint.sh

check-agent-workflow-preflights: check-dev-reliability-deps check-llm-lint-deps check-workflow-lint-deps check-backend-test-deps check-backend-lint-deps check-agent-contracts-early check-agent-shell-guardrails-early ## Verify guardrail preflight dependencies and changed-path agent workflow checks

agent-workflow-checks: check-agent-workflow-preflights check-runtime-contracts-early changelog-check lint-llm-instructions lint-skill-sizes lint-workflows lint-frontend lint-design-system-contracts test-design-system-contracts lint-plan-aws-lowcost test-plan-aws-lowcost test-licenses test-secret-scan lint-plan-leanness test-plan-leanness test-export-public-tree test-export-docker-image test-hook-preflight-contracts lint-settings-registry-mirror lint-postgres-contract-step-mirror lint-dep-image-tags-mirror test-mirror-contracts lint-no-docker-socket-in-main lint-deps-yaml-services lint-runtime-gid-shared lint-backend-after-preflight test-backend-after-preflight dev-reliability-after-preflight test-pwsh-wrapper-contract test-ci-workflow-guards test-live-required-check test-ruleset-contracts test-ruleset-status-checks test-apply-rulesets test-publish-public-repo test-ci-select-export-context test-line-endings-contracts test-exec-bit-contracts test-public-export-contracts test-ps1-array-unrolling-contracts test-ps1-getcontent-null-safety-contracts test-tool-dispatch-contracts test-hook-output-encoding-contracts test-editor-safety-contracts test-esm-entrypoint-contracts ## Run guardrail and backend checks that agents should run before handoff
	@echo "Agent workflow checks passed"

quick-launch: ## Start dev servers with auto-port selection (Bash)
	bash scripts/dev.sh

.PHONY: test-scripts-launcher test-scripts-backend test-scripts-shell dev-reliability-launcher dev-reliability-backend dev-reliability-shell

test-scripts: test-scripts-launcher test-scripts-backend test-scripts-shell ## Run script self-tests

test-scripts-launcher: test-ci-workflow-guards test-live-required-check test-design-system-contracts test-plan-aws-lowcost
	bash scripts/dev.test.sh
	bash scripts/dev-deps.test.sh
	bash scripts/dev-deps-otel-required.test.sh
	bash scripts/makefile.test.sh
	bash scripts/docker-compose.test.sh
	bash scripts/docker-workspace-manifests.test.sh
	bash scripts/npmrc-workspace-contracts.test.sh
	bash scripts/clean-node-modules-contracts.test.sh
	bash scripts/clean-node-modules-behavior.test.sh
	bash scripts/workspace-dep-spec-contracts.test.sh
	bash scripts/dev-launcher-workspace-resolution-contracts.test.sh
	bash scripts/release-contracts.test.sh
	bash scripts/pwsh-wrapper-contract.test.sh
	bash scripts/eslint-major-guard.test.sh
	bash scripts/supervisor-dockerfile-gid-contract.test.sh
	bash scripts/lint-path-inputs.test.sh
	bash scripts/lint-media-type-coverage.test.sh
	bash scripts/lint-stat-card-link.test.sh
	node scripts/check-design-system-contracts.mjs
	node scripts/check-plan-aws-lowcost.mjs
	bash scripts/ruleset-contracts.test.sh
	bash scripts/ruleset-status-checks.test.sh
	bash scripts/apply-rulesets.test.sh
	bash scripts/line-endings-contracts.test.sh
	bash scripts/ps1-array-unrolling-contracts.test.sh
	bash scripts/ps1-getcontent-null-safety-contracts.test.sh
	bash scripts/editor-safety-contracts.test.sh
	node --test scripts/esm-entrypoint-contracts.test.mjs

test-scripts-backend:
	bash scripts/go-format-scope.test.sh
	bash scripts/build-artifacts.test.sh
	bash scripts/go-mod-version.test.sh
	bash scripts/private-dir-permissions.test.sh
	bash scripts/webhook-auth-order.test.sh
	bash scripts/byte-size-units.test.sh
	bash scripts/byte-size-units-lib.test.sh
	bash scripts/sqlite-dsn-contracts.test.sh
	bash scripts/sqlite-driver-registration-contract.test.sh
	bash scripts/pgx-driver-registration-contract.test.sh
	bash scripts/error-format-pointer-contract.test.sh
	bash scripts/api-logger-usage.test.sh
	bash scripts/api-response-write-errors.test.sh
	bash scripts/check-db-portability-policy.test.sh
	bash scripts/workflow-contracts.test.sh
	bash scripts/mirror-contracts.test.sh
	bash scripts/dependabot-contracts.test.sh
	bash scripts/actionlint-install-contracts.test.sh
	$(MAKE) test-devcontainer-contracts
	bash scripts/lint-source-coverage.test.sh

test-scripts-shell:
	bash scripts/install-hooks-contracts.test.sh
	bash scripts/hook-change-categories.test.sh
	bash scripts/hook-preflight-contracts.test.sh
	bash scripts/shell-lint-contracts.test.sh
	bash scripts/changelog-contracts.test.sh
	bash scripts/preflight-agent-contracts.test.sh
	bash scripts/contract-assertions-lib.test.sh
	bash scripts/exec-bit-contracts.test.sh
	bash scripts/exec-bit-contracts-unit.test.sh
	bash scripts/public-export-contracts.test.sh
	bash scripts/public-export-contracts-unit.test.sh
	bash scripts/export-public-tree.test.sh
	bash scripts/assemble-docs-site.test.sh
	bash scripts/run-site-link-check.test.sh
	bash scripts/build-mobile-preview-apk.test.sh
	bash scripts/install-maestro.test.sh
	bash scripts/install-govulncheck.test.sh
	bash scripts/install-shellcheck.test.sh
	bash scripts/prepare-release.test.sh
	bash scripts/run-test-repeat.test.sh
	bash scripts/record-export-provenance.test.sh
	bash scripts/weekly-review/browser-specs.test.sh
	bash scripts/check-mcp-secrets.test.sh
	bash scripts/aws-login.test.sh

test-line-endings-contracts: ## Verify tracked text files have LF endings in the git index
	bash scripts/line-endings-contracts.test.sh

test-exec-bit-contracts: ## Verify tracked shebang-bearing scripts have +x git mode
	bash scripts/exec-bit-contracts.test.sh
	bash scripts/exec-bit-contracts-unit.test.sh

test-public-export-contracts: ## Verify the public-export large-file allowlist and exclusion manifest
	bash scripts/public-export-contracts.test.sh
	bash scripts/public-export-contracts-unit.test.sh

test-export-public-tree: ## Verify the public export tree builder behavior
	bash scripts/export-public-tree.test.sh

test-export-docker-image: ## Verify the public export Docker image builder behavior
	bash scripts/build-export-docker-image.test.sh

test-ps1-array-unrolling-contracts: ## Verify .ps1 array returns and call sites avoid PowerShell scalar unrolling
	bash scripts/ps1-array-unrolling-contracts.test.sh

test-ps1-getcontent-null-safety-contracts: ## Verify .ps1 Get-Content -Raw reads guard $null before method calls (empty-file footgun)
	bash scripts/ps1-getcontent-null-safety-contracts.test.sh

test-tool-dispatch-contracts: ## Verify tool-dispatch invariants and behavioral parity
	bash scripts/tool-dispatch-contracts.test.sh

test-hook-output-encoding-contracts: ## Verify hooks emit ASCII-only output (no UTF-8 mojibake risk)
	bash scripts/hook-output-encoding-contracts.test.sh

test-editor-safety-contracts: ## Verify tracked editor/AI config does not weaken contributor safety prompts
	bash scripts/editor-safety-contracts.test.sh

test-esm-entrypoint-contracts: ## Verify ESM CLI entrypoint guards handle relative and Windows-style invocations
	node --test scripts/esm-entrypoint-contracts.test.mjs

lint-tool-registry: ## Validate scripts/tools/registry.json shape
	go run ./cmd/check-tool-registry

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

test-mirror-contracts: ## Verify every registered generate/mirror contract is wired into explicit gates and agent preflight
	bash scripts/mirror-contracts.test.sh

test-ruleset-contracts: ## Verify the committed branch ruleset's required check matches the CI gate job name
	bash scripts/ruleset-contracts.test.sh

test-ruleset-status-checks: ## Verify required-status-check ruleset parser diagnostics
	bash scripts/ruleset-status-checks.test.sh

test-apply-rulesets: ## Verify apply-rulesets.sh repo auto-detection and stale-check audit behavior
	bash scripts/apply-rulesets.test.sh

test-publish-public-repo: ## Verify the O7 cutover script's dry-run plan and phase behavior
	bash scripts/cutover/publish-public-repo.test.sh

test-ci-select-export-context: ## Verify the CI export-context selection guard
	bash scripts/ci-select-export-context.test.sh

test-dependabot-contracts: ## Verify dependabot ignore-rule and pre-release drift invariants
	bash scripts/dependabot-contracts.test.sh

test-sqlite-driver-registration-contract: ## Verify sqlite driver registration is centralized
	bash scripts/sqlite-driver-registration-contract.test.sh

test-pgx-driver-registration-contract: ## Verify pgx (Postgres) driver registration is centralized
	bash scripts/pgx-driver-registration-contract.test.sh

test-actionlint-install-contracts: ## Verify actionlint install guidance avoids remote script execution
	bash scripts/actionlint-install-contracts.test.sh

test-devcontainer-contracts: ## Verify devcontainer configuration contracts
	node --test scripts/lib/jsonc.test.mjs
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
	@bash scripts/check-dev-reliability-deps.sh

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
		echo "Install with: go install golang.org/x/tools/cmd/goimports@v0.53.0" >&2; \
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
		echo "Install with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0" >&2; \
		echo "If you are in a dev container, rebuild/reopen so .devcontainer/on-create.sh runs" >&2; \
		exit 1; \
	fi; \
	echo "golangci-lint is available"

check-staticcheck-deps: ## Verify staticcheck is available for backend lint checks
	@if ! command -v staticcheck >/dev/null 2>&1; then \
		echo "staticcheck is required for backend lint checks" >&2; \
		echo "Install with: go install honnef.co/go/tools/cmd/staticcheck@v0.8.2" >&2; \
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

test-npmrc-workspace-contracts: ## Verify npm config policy stays at repo root
	bash scripts/npmrc-workspace-contracts.test.sh

check-dev-ps1: ## Parse-check PowerShell dev startup script
	bash scripts/run-pwsh.sh -NoProfile -Command '$$files = @("scripts/dev.ps1", "scripts/dev.ps1.test.ps1"); foreach ($$file in $$files) { $$tokens = $$null; $$errors = $$null; [void][System.Management.Automation.Language.Parser]::ParseFile($$file, [ref]$$tokens, [ref]$$errors); if ($$errors.Count -gt 0) { $$errors | ForEach-Object { Write-Error ("{0}: {1}" -f $$file, $$_.Message) }; exit 1 } }'

test-dev-ps1: ## Run non-interactive PowerShell behavior test for dev.ps1
	bash scripts/run-pwsh.sh -NoProfile -File scripts/dev.ps1.test.ps1

dev-reliability: dev-reliability-launcher dev-reliability-backend dev-reliability-shell ## Run dev startup reliability checks

dev-reliability-launcher: check-dev-reliability-deps test-scripts-launcher check-dev-ps1 test-dev-ps1

dev-reliability-backend: check-dev-reliability-deps test-scripts-backend

dev-reliability-shell: check-dev-reliability-deps test-scripts-shell

dev-reliability-after-preflight: SKIP_DEV_RELIABILITY_DEPS=1
dev-reliability-after-preflight: dev-reliability ## Run dev startup reliability checks after dependency preflight already passed

clean: ## Remove build artifacts
	rm -rf bin/ web/dist/

# Windows users without make+bash can run this recipe directly with:
#   pwsh scripts/clean-node-modules.ps1
clean-node-modules: ## Remove every node_modules/ (root + workspaces); recovery for cross-platform install state
	bash scripts/clean-node-modules.sh
