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

## File Size Limits

All `.llm/skills/*.md` and `.llm/context.md` files have a **300-line hard limit**
enforced by pre-commit hooks. Target ≤200 lines; split at 280. Run `make lint-skill-sizes`
to check. See [manage-skills](./skills/manage-skills.md) for splitting guidance.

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

Required first staging action for agents:

```bash
npm run stage:safe -- <paths>
```

`stage:safe` runs `preflight:all-early` (including `preflight:agent-contracts` for diff-scoped guardrail contracts and `preflight:shell-lint` for staged, unstaged, and untracked shell/hook files) before invoking `git add`.

Before running full reliability checks, run this dependency preflight first:

```bash
make check-dev-reliability-deps
```

Reliability-sensitive paths include any shell script under `scripts/*.sh` or `.devcontainer/*.sh`,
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

`check-agent-workflow-preflights` = fast shift-left preflight (deps + `preflight-shell-lint` for staged/unstaged/untracked shell files + diff-scoped contract tests); `agent-workflow-checks` = full pre-handoff gate (guardrails + backend lint/test). Quick reference:

- **Pre-commit**: staged Go formatting/lint/build, repository guardrails, staged frontend ESLint (changelog enforcement is shift-left via `preflight:changelog` / `stage:safe`, not in-hook)
- **Pre-push**: fast diff-scoped gate for backend/workflow/LLM/dev-sensitive changes plus frontend guardrails and `check:agent-workflow` reminders (no in-hook changelog gate)
- **Pre-merge**: full review, coverage threshold, clean diff
- **Dev-script reliability**: `make dev-reliability` (shellcheck, dev.test.sh, PowerShell parse checks); fast preflight: `npm run preflight:dev-reliability`; hooks use `make dev-reliability-after-preflight` to avoid duplicate dep checks
- **LLM lint**: `make check-llm-lint-deps` (or `npm run preflight:llm-lint`)
- **Workflow lint**: preflight `make check-workflow-lint-deps` (or `npm run preflight:workflow-lint`), execution `make lint-workflows`
- CI workflows force JS actions onto Node 24 via `FORCE_JAVASCRIPT_ACTIONS_TO_NODE24=true`

---

## Testing Philosophy

Tests are not optional. Every behavior change needs a corresponding
test. The testing strategy covers 7 tiers: positive, negative, error
paths, edge cases, concurrency, fuzz, and property-based testing.
See [comprehensive-testing](./skills/comprehensive-testing.md) and
[go-testing-patterns](./skills/go-testing-patterns.md).

---

## Review Workflow

Significant changes go through multi-stage review:

1. **Multi-specialist** ([review-code-changes](./skills/review-code-changes.md)): correctness, security, testing, performance, maintainability, API contracts
2. **Adversarial** ([red-team-review](./skills/red-team-review.md)): red team attacks happy paths, exploits trust assumptions
3. **Zero-knowledge handoff** ([zero-knowledge-handoff](./skills/zero-knowledge-handoff.md)): fresh-eyes review for clarity and correctness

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
15. Validation error messages must not leak server internals (paths, SQL state, hostnames). Put operator diagnostics in `services.ValidationError.Detail` (logged, not serialized). HTTP handlers needing caller-echo in messages wrap with `api.clientSafeMessage(...)`. Service-layer `ValidationError.Message` must be string literals. Contract tests enforce both: `internal/api/validation_error_detail_contract_test.go`, `internal/services/validation_error_message_contract_test.go`.
16. Formatted runtime logs must not use raw `%s` or non-constant format strings for dynamic values; prefer `%q` (or explicit sanitization) for string fields. Contract tests enforce this in `internal/api/log_format_contract_test.go`.
17. Source-level contract tests that inspect Go code must use `go/parser` + AST/token positions rather than lexical brace scanning, to remain robust against string-literal and formatting edge cases.
18. Any helper that calls `sql.Open` with a DSN constructed by `dbpkg.BuildFileURI` MUST first validate the input via `dbpkg.StatLocalDBPath` (or the unexported `statLocalDBPath` within `internal/db`) to guard against modernc.org/sqlite silently creating a 0-byte file. Enforced by `internal/db/stat_before_open_contract_test.go`.
19. Source-level contract tests that match calls to package-scoped APIs
    (e.g. `fmt.Sprintf`, `http.StatusForbidden`) must resolve import
    local names via `testutil.ImportLocalNames` (honor the dotImported
    flag in addition to the names map) rather than string-matching
    `ident.Name == "pkg"`. Aliased and dot-imported shapes (`f "fmt"`,
    `. "fmt"`) otherwise silently bypass the contract. A local function
    whose name shadows a dot-imported symbol (e.g. `. "fmt"` + local
    `Sprintf`) will still be flagged; that is an accepted
    false-positive class because the shape is ill-advised. Enforced by
    per-contract unit tests covering aliased/dot import regressions.
20. List endpoints that do not paginate (return the full result set with
    Meta.Offset=0) MUST reject caller-supplied `offset`/`limit` query
    params via `rejectOffsetParam` / `rejectLimitParam` /
    `rejectPaginationParams`, and MUST construct metadata via
    `unpagedListMetadata`. Author the reject guard at function entry,
    before any business logic, so control flow cannot bypass it. The
    contract test is lexical (token-pos preceded-by), not control-flow
    aware: a guard in a dead branch passes by design — runtime behavior
    is covered by the handler integration tests in
    `pagination_reject_integration_test.go`. Enforced by
    `internal/api/pagination_contract_test.go`.
21. Lexical path containment (is `child` under `root`?) MUST use
    `internal/pathutil.HasPathPrefix`, not `filepath.Rel` + `"."`/`".."`
    inspection. `filepath.Rel` errors on mixed abs/rel pairs and code
    that treats that error as "not contained" silently returns wrong
    answers. `HasPathPrefix` Abs-normalizes and case-folds on NTFS/APFS.
22. PATH-style values MUST use `filepath.SplitList`, not `strings.Split` (Windows quoted-path escapes).
23. Source-level contract tests MUST walk via `testutil.WalkGoSourceFiles` (canonical skip list + dotfile dirs; non-Go scans pass `Extensions`). Rules 22+23 enforced by `internal/testutil/walker_and_splitlist_contract_test.go`.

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
- Mandatory shift-left preflight before staging: run `npm run preflight:all-early` (includes `make check-runtime-contracts-early`) before first `git add` for any potentially user-visible or reliability-sensitive work.
- Required first staging action for agents: `npm run stage:safe -- <paths>` so preflight is enforced before staging.
- The `npm run preflight:changelog` working-tree check must pass before staging potentially user-visible changes.
- Mandatory completion gate: run `make changelog-check`.
- If auto range detection is ambiguous, override explicitly: `CHANGELOG_DIFF_RANGE="<base>...HEAD" make changelog-check`.
- Authoritative gate checklist: `.llm/skills/mandatory-gates.md` (keep related skills in sync).
- Policy reference: `.llm/changelog-policy.md`.

### Formatting & Validation (Run After Each Change)

Run formatters/linters **immediately after each file change**:

- **Preflights**: `make check-dev-reliability-deps` (reliability-sensitive paths), `npm run preflight:changelog` (user-visible behavior)
- **Go**: see gofmt/goimports commands in [Build & Development Commands](#build--development-commands)
- **Python**: `black <file>` and `ruff check --fix <file>`
- **Markdown/JSON/YAML**: `npx prettier --write -- <file>`
- **Shell**: `make lint-dev-scripts` for `scripts/`, `.devcontainer/`, or `.githooks/` changes; pair `SC2317`+`SC2329` in one disable directive for trap-invoked cleanup; `npm run preflight:shell-lint` before first `git add`; `shellcheck -x <file>` for one-off checks. Contract-test grep invariant: `grep` exit 2+ MUST be treated as a hard `grep-error` contract failure, never conflated with exit 1 "no match" (enforced by `scripts/contract-assertions-lib.test.sh`; `scripts/lib/contract-assertions.sh` funnels grep through `_contract_run_grep_presence`). Awk regex patterns MUST be passed via `ENVIRON[...]` per-invocation assignment (`VAR=val awk 'BEGIN{pat=ENVIRON["VAR"]} …'`), never `-v`, because gawk strips unrecognised backslash escapes from `-v` variable assignments (e.g. `\[` → `[`, breaking regex literalisation); mawk preserves them, which is why the bug only surfaces on Ubuntu 24.04 CI (gawk 5.2.x).
- **Skill/context files**: `make lint-skill-sizes` (300-line limit)
- **LLM instructions**: `make lint-llm-instructions`

See [formatting](./skills/formatting.md) and [validate-before-commit](./skills/validate-before-commit.md).

---

## Build & Development Commands

Use `Makefile` and `package.json` scripts as the source of truth.

- Setup/reliability: `npm run hooks:install`, `npm run preflight:dev-reliability`, `make dev-reliability`
- Guardrail preflights: `npm run preflight:all-early` (includes `npm run preflight:agent-contracts`), `npm run stage:safe -- <paths>`, `npm run check:guardrails` (`make agent-workflow-checks`, including backend lint/test)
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

For any large change (multi-file/cross-package, security/data-integrity/performance-sensitive, or explicit adversarial-review requests), run [agentic-retrospective-loop](./skills/agentic-retrospective-loop.md) before marking work complete. The skill defines sub-agent sequence, consensus/escalation criteria, and recursion guards.
