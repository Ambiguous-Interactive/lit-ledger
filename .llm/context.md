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

**Regenerate with**: `pwsh -NoProfile -File scripts/generate-skills-index.ps1`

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

Before running commit/push workflows for reliability-sensitive changes,
run this preflight first:

```bash
make check-dev-reliability-deps
```

Reliability-sensitive paths include `scripts/dev.sh`, `scripts/dev.ps1`,
`scripts/dev.test.sh`, `scripts/dev.ps1.test.ps1`, `web/vite.config.ts`,
`.githooks/pre-commit`, `.githooks/pre-push`, `Makefile`, `package.json`,
and `.github/workflows/ci.yml`. If the preflight fails, stop and fix the
environment before continuing.

Quick reference:

- **Pre-commit**: `gofmt`, `goimports`, `go vet`, `go build`
  - Also runs staged frontend ESLint for `web/src/**/*.ts(x)` via `npx --no-install eslint`
- **Pre-push**: `make test-backend` (currently `go test -race -tags fts5 $(go list ./... | grep -v node_modules)`), plus LLM/skill lint checks and `make dev-reliability`
- **Pre-merge**: full review, coverage threshold, clean diff
- **Dev-script reliability gate** (required when touching
  `scripts/dev.sh`, `scripts/dev.ps1`, `scripts/dev.ps1.test.ps1`,
  `scripts/dev.test.sh`, `web/vite.config.ts`, `.githooks/pre-commit`,
  `.githooks/pre-push`, `Makefile`, `package.json`, or
  `.github/workflows/ci.yml`): `make dev-reliability`
  - Includes `shellcheck` for dev scripts/hooks,
    `bash scripts/dev.test.sh`, PowerShell parse check for
    `scripts/dev.ps1`, and PowerShell behavior test
    `scripts/dev.ps1.test.ps1` (via `make test-dev-ps1`)
  - Fast preflight before commit/push: `npm run preflight:dev-reliability`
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

### Formatting & Validation (Run After Each Change)

Run formatters/linters **immediately after each file change**:

- **Reliability preflight** (required before commit/push when touching
  reliability-sensitive paths): `make check-dev-reliability-deps`
- **Go**:
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`
  and
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`
- **Python**: `black <file>` and `ruff check --fix <file>`
- **Markdown/JSON/YAML**: `npx prettier --write -- <file>`
- **Shell**: `shellcheck <file>`
- **Skill files**: `pwsh -NoProfile -File scripts/lint-skill-sizes.ps1`
  (300-line limit)
- **LLM instructions**:
  `pwsh -NoProfile -File scripts/lint-llm-instructions.ps1`

See [formatting](./skills/formatting.md) and
[validate-before-commit](./skills/validate-before-commit.md) for details.

---

## Build & Development Commands

Use `Makefile` and `package.json` scripts as the source of truth.

- Setup/reliability: `npm run hooks:install`, `npm run preflight:dev-reliability`, `make dev-reliability`
- Validation: `go test ./...`, `pwsh -NoProfile -File scripts/lint-llm-instructions.ps1`, `pwsh -NoProfile -File scripts/lint-skill-sizes.ps1`
- Formatting quick refs:
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`,
  `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`,
  `npx prettier --write -- <file>`, `shellcheck <file>`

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

### Large Work Trigger (Any Condition)

- 4+ files changed
- 150+ non-whitespace lines changed
- Cross-package or cross-language change
- Touches `.llm/`, `.github/workflows/`, `scripts/`, or `package.json`
- Touches security, auth, data integrity, or performance-critical paths
- User explicitly asks for deep review / adversarial review

### Required Sub-Agent Sequence

Use sub-agents in strict order:

1. Implementation-review sub-agent (initial pass only)
2. Adversarial-review sub-agent
3. Remediation sub-agent
4. Adversarial-recheck sub-agent

Rounds repeat steps 2-4 as needed after the initial step-1 pass.

### Loop, Consensus, and Escalation

- Max 3 remediation rounds
- `Actionable` findings: concrete, bounded, testable fix required
- `Informational` findings: no immediate code/instruction change required
- Loop only on `Actionable` findings
- After the first clean adversarial recheck, run one additional
  adversarial validation pass (no remediation unless new actionable
  findings appear)
- Consensus requires 2 consecutive adversarial rechecks (Step 4) with
  0 actionable findings
- If actionable findings remain after round 3, escalate to user with
  blockers, attempted fixes, and options

### Self-Improvement Requirement

After consensus or escalation, extract and apply learnings:

- Recurring/core issue: update or add `.llm/skills/*.md` guidance
- Stable repo-level fact: document in the PR description or commit
  message with citations and reason
- One-off trivia: include in final summary (or session memory when used)

Recursion guard: run this retrospective once per task completion scope;
do not re-trigger it from its own `.llm/` updates inside the same task.
