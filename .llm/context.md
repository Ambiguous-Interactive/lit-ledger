# LLM Agent Instructions

Procedural skills are in the [skills/](./skills/) directory.

---

## Repository Overview

**Project**: `lit-ledger`
**Repository**: <https://github.com/wallstop/lit-ledger>
**Languages**: Go, Python, Shell, SQL, Markdown
**License**: MIT

**Description**: Library management software for Alex — manages books,
digital media, and physical collections.

**Design Principles**: Clean architecture, comprehensive testing,
minimal dependencies, self-documenting code (descriptive names over
comments), DRY patterns.

---

## Project Structure

```text
.devcontainer/             # Dev container configuration
.github/                   # GitHub workflows, issue templates
  workflows/               # CI/CD pipelines
.githooks/                 # Git hooks (pre-commit, pre-push)
.llm/                      # LLM agent instructions and skills
  skills/                  # Procedural skill files
scripts/                   # Build, lint, and automation scripts
```

**Frontend**: Tailwind CSS-based web UI (skills: ui-ux-patterns, web-design-systems, web-accessibility)

---

## Skills Reference

Invoke these skills for specific tasks.

**Regenerate with**: `make generate-skills-index`

See [skills-index.md](./skills-index.md) for the generated index.

---

## Principles

### Complete the Work

When the marginal cost of completeness is low, do the complete thing.
Fix a bug? Fix all similar occurrences. Add a function? Add its test.
Update a pattern? Update all instances. Do not leave `TODO` comments
for trivial remaining work. See
[apply-completeness](./skills/apply-completeness.md).

### Research Before Building

Check existing solutions before writing new code. Search the codebase,
the Go standard library, and well-known libraries before implementing
from scratch. Duplication is a maintenance burden; reuse is a feature.
See [scope-before-building](./skills/scope-before-building.md).

### Human Decides

AI recommends, humans approve directional changes. For any change that
alters architecture, removes functionality, modifies security
boundaries, or changes user-facing behavior, present the options and
let the user choose. See [Agent-Specific Rules](#agent-specific-rules).

---

## Quality Gates

All code must pass mandatory quality gates before landing. Gates are
tiered (pre-commit, pre-push, pre-merge, post-deploy) and
non-negotiable. See [mandatory-gates](./skills/mandatory-gates.md) for
the full gate definitions and commands.

Before running commit/push workflows for user-visible or reliability-sensitive
changes, run early preflights first:

```bash
npm run preflight:all-early
```

Preferred staging automation:

```bash
npm run stage:safe -- <paths>
```

`stage:safe` runs `preflight:all-early` before invoking `git add`.

Before running full reliability checks, run this dependency preflight first:

```bash
make check-dev-reliability-deps
```

Reliability-sensitive paths include any shell script under `scripts/*.sh`,
plus `scripts/dev.ps1`, `scripts/dev.ps1.test.ps1`, `web/vite.config.ts`,
`.githooks/pre-commit`, `.githooks/pre-push`, `Makefile`, `package.json`,
and `.github/workflows/ci.yml`. If the preflight fails, stop and fix the
environment before continuing.

For agent-authored guardrail changes (`.llm/`, `.githooks/`, `Makefile`,
and reliability/lint scripts), run this before completion:

```bash
make check-agent-workflow-preflights
make agent-workflow-checks
```

`make check-agent-workflow-preflights` is the fast shift-left preflight for
guardrail work; it runs the five dependency checks used by hook automation:
dev reliability, LLM lint, workflow lint, backend test, and backend lint.

Quick reference:

- **Pre-commit**: early staged changelog gate, then `gofmt`, `goimports`, `go vet`, `go build`
  - Also runs staged frontend ESLint for `web/src/**/*.ts(x)` via `npx --no-install eslint`
- **Pre-push**: `make check-backend-test-deps`, `make check-backend-lint-deps`, `make test-backend-after-preflight` (runs `go test -race -tags fts5 $(go list ./... | grep -v node_modules)`), `make lint-backend-after-preflight`, plus LLM/skill lint checks and scoped `make dev-reliability` for reliability-sensitive changes
- **Pre-merge**: full review, coverage threshold, clean diff
- **Dev-script reliability gate**: for reliability-sensitive paths, run `make dev-reliability`.
  - Includes `shellcheck`, `bash scripts/dev.test.sh`, PowerShell parse checks for `scripts/dev.ps1` and `scripts/dev.ps1.test.ps1`, plus `make test-dev-ps1`.
  - Fast preflight: `npm run preflight:dev-reliability`
  - Hook orchestration uses `make dev-reliability-after-preflight` after Step 0 so dependency checks are not duplicated in the same hook run.
- **LLM lint preflight**: run `make check-llm-lint-deps` (or `npm run preflight:llm-lint`).
- **Workflow lint gate**:
  - Pre-commit and pre-push both run a workflow dependency preflight before linting workflow files.
  - Manual preflight: `make check-workflow-lint-deps` (or `npm run preflight:workflow-lint`).
  - Lint execution: `make lint-workflows`.
- CI workflows force JavaScript actions onto Node 24 via
  `FORCE_JAVASCRIPT_ACTIONS_TO_NODE24=true` to avoid Node 20 runtime
  deprecation breakage.

---

## Testing Philosophy

Tests are not optional. Every behavior change needs a corresponding
test. The testing strategy covers 7 tiers: positive, negative, error
paths, edge cases, concurrency, fuzz, and property-based testing.
See [comprehensive-testing](./skills/comprehensive-testing.md) and
[go-testing-patterns](./skills/go-testing-patterns.md).

---

## Review Workflow

Significant changes go through a multi-stage review:

1. **Multi-specialist review**: correctness, security, testing,
   performance, maintainability, API contracts
   (see [review-code-changes](./skills/review-code-changes.md))
2. **Adversarial review**: red team attacks happy paths, exploits trust
   assumptions, breaks edge cases
   (see [red-team-review](./skills/red-team-review.md))
3. **Zero-knowledge handoff**: fresh-eyes review with zero prior context
   to verify clarity and correctness
   (see [zero-knowledge-handoff](./skills/zero-knowledge-handoff.md))

---

## Critical Rules Summary

### Go Code Rules

1. Use `gofmt` / `goimports` for all formatting — no exceptions
2. Error handling: check errors by default; for APIs that guarantee nil
   error by contract (for example `hash.Hash.Write`/`hmac.Write`), discard
   explicitly and keep failure reasons tied to real failure branches
3. Use `fmt.Errorf("context: %w", err)` for error wrapping
4. Exported names get doc comments (`// FuncName does X.`)
5. Prefer early returns over deep nesting
6. Use table-driven tests with `t.Run` subtests
7. No `init()` functions unless absolutely necessary
8. Use `context.Context` for cancellation and timeouts
9. Minimal comments — only explain **why**, never **what**
10. One package per directory, package name matches directory
11. Goroutines that invoke external callbacks/providers must recover panics and log diagnostics so one panic cannot crash the process
12. List endpoints must return `ListResponse[T]` (with `meta`) instead of ad-hoc `map{"data": ...}` envelopes
13. Temp-file writability probes must always attempt cleanup even when
    `Close()` fails, and should surface joined close/remove diagnostics
14. Endpoints that use bounded in-memory over-fetch pagination must enforce
    `offset + limit <= windowSize` with a structured validation error instead
    of silently clamping or returning misleading pagination metadata

### Python Code Rules

1. Use type hints for all function signatures
2. Format with `black` and lint with `ruff`
3. Use `pathlib.Path` over `os.path`
4. Scripts must have `if __name__ == "__main__":` guard

### Documentation Rules

- Update README.md for user-facing changes
- All exported Go symbols require doc comments
- Markdown code blocks require language specifiers

### Changelog Rules

- After every work item, classify whether behavior changed relative to the latest released tag.
- If any user-visible behavior changed, add or update an entry under `CHANGELOG.md` `## [Unreleased]`.
- User-visible includes API behavior, UI behavior, schema/migration behavior, runtime configuration semantics, and release/deployment behavior observed by operators.
- Internal-only changes (tests-only, docs typos, .llm policy updates without runtime impact) usually do not require changelog entries.
- Mandatory shift-left preflight before staging: run `npm run preflight:all-early` before first `git add` for any potentially user-visible or reliability-sensitive work.
- Preferred staging command: `npm run stage:safe -- <paths>` so preflight is enforced before staging.
- The `npm run preflight:changelog` working-tree check must pass before staging potentially user-visible changes.
- Mandatory completion gate: run `make changelog-check`.
- If auto range detection is ambiguous, override explicitly: `CHANGELOG_DIFF_RANGE="<base>...HEAD" make changelog-check`.
- Authoritative gate checklist: `.llm/skills/mandatory-gates.md` (keep related skills in sync).
- Policy reference: `.llm/changelog-policy.md`.

### Formatting & Validation (Run After Each Change)

Run formatters/linters **immediately after each file change**:

- **Reliability preflight** (required before commit/push when touching
  reliability-sensitive paths): `make check-dev-reliability-deps`
- **Changelog preflight** (required before commit/push when behavior is
  potentially user-visible): `npm run preflight:changelog`
- **Go**:
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`
  and
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`
- **Python**: `black <file>` and `ruff check --fix <file>`
- **Markdown/JSON/YAML**: `npx prettier --write -- <file>`
- **Shell**:
  - `make lint-dev-scripts` for changes under `scripts/` or `.githooks/` (uses shared `scripts/lint-shell-files.sh` with source-aware `shellcheck -x` semantics)
  - `shellcheck -x <file>` for one-off local checks
- **Skill/context files**: `make lint-skill-sizes`
  (300-line limit)
- **LLM instructions**:
  `make lint-llm-instructions`

See [formatting](./skills/formatting.md) and
[validate-before-commit](./skills/validate-before-commit.md) for details.

---

## Build & Development Commands

Use `Makefile` and `package.json` scripts as the source of truth.

- Setup/reliability: `npm run hooks:install`, `npm run preflight:dev-reliability`, `make dev-reliability`
- Guardrail preflights: `npm run preflight:all-early`, `npm run stage:safe -- <paths>`, `npm run check:guardrails`
- Validation: `go test ./...`, `make lint-llm-instructions`, `make lint-skill-sizes`
- Formatting quick refs:
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`,
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`,
  `npx prettier --write -- <file>`, `shellcheck -x <file>`

## Naming Conventions

- Go packages: lowercase (example: `catalog`)
- Go types/functions: PascalCase (example: `BookRecord`, `FindByISBN`)
- Go vars: camelCase (example: `bookCount`)
- Python functions: snake_case (example: `generate_index`)
- Shell scripts: kebab-case (example: `generate-skills-index`)

---

## Agent-Specific Rules

- Keep changes minimal and focused
- NEVER run `rm -rf`, `DROP TABLE`, `git push --force`, or
  `git reset --hard`
- NEVER delete files, branches, or tags without explicit user
  confirmation
- NEVER modify `.env`, secrets, or credential files without user
  approval
- NEVER run commands that bypass safety checks (e.g., `--no-verify`)
- If a destructive action is the only path forward, describe it and
  ask the user to execute it manually
- After completing a task, summarize: what changed, what was tested,
  what the user should verify

---

## Mandatory Post-Large-Work Retrospective

For any large change, run
[agentic-retrospective-loop](./skills/agentic-retrospective-loop.md)
before marking work complete.

Large work includes broad or high-risk scope (multi-file/cross-package,
security/data-integrity/performance-sensitive changes, and explicit
adversarial-review requests).

The skill is the source of truth for:

- Required sub-agent sequence and looping rules
- Consensus and escalation criteria
- Self-improvement requirements and recursion guard
