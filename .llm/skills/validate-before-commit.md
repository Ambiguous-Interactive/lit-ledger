# Skill: Validate Before Commit

<!-- trigger: validate, commit, pre-commit, lint, check | Before completing any task (run linters!) | Core -->

**Trigger**: Before completing any task, run all relevant validators.

---

## When to Use

- Before marking any task as complete
- Before committing changes
- After any set of file modifications

## When NOT to Use

- Never skip validation

---

## Critical First Step

Before first `git add` for any potentially user-visible or reliability-sensitive
work, run:

```bash
npm run preflight:all-early
```

Do not run plain `git add` before this gate passes.

Required first staging action for agents:

```bash
npm run stage:safe -- <paths>
```

This command is required for agent workflows.

This catches changelog and dependency gaps while changes are still in the
working tree, before hook-time staged checks.

Important: `preflight:changelog` runs against the working tree, while
pre-commit re-checks staged changes. Stage `CHANGELOG.md` together with
user-visible files before commit.

---

## Environment Preflight

Run this early gate stack before commit/push when behavior might be user-visible
or reliability-sensitive:

```bash
npm run preflight:all-early
```

Equivalent manual sequence:

```bash
npm run preflight:changelog
make check-dev-reliability-deps
make check-llm-lint-deps
make check-workflow-lint-deps
make check-backend-test-deps
make check-backend-lint-deps
make check-runtime-contracts-early
bash scripts/preflight-agent-contracts.sh
npm run preflight:shell-lint
```

Run this before commit/push when touching reliability-sensitive files:

- `scripts/*.sh`
- `.devcontainer/*`
- `scripts/dev.ps1`
- `scripts/dev.ps1.test.ps1`
- `web/vite.config.ts`
- `.githooks/pre-commit`
- `.githooks/pre-push`
- `Makefile`
- `package.json`
- `.github/workflows/ci.yml`

```bash
make check-dev-reliability-deps
# Equivalent shortcut:
npm run preflight:dev-reliability
```

If preflight fails, stop and fix the environment before continuing.

For potentially user-visible changes, run:

```bash
npm run preflight:changelog
make changelog-check
```

When `.llm/*` files are changed, run:

```bash
make check-llm-lint-deps
# Equivalent shortcut:
npm run preflight:llm-lint
```

When workflow files are changed (`.github/workflows/*`,
`.github/dependabot.yml`, `.yamllint`), also run:

```bash
make check-workflow-lint-deps
# Equivalent shortcut:
npm run preflight:workflow-lint
```

When changing guardrail orchestration files (`.llm/`, `.githooks/`,
`Makefile`, and lint/dev reliability scripts), run:

```bash
make check-agent-workflow-preflights
make agent-workflow-checks
```

`make check-agent-workflow-preflights` is the fast preflight pass for
guardrail work (dependency checks, `preflight-shell-lint` coverage for
staged/unstaged/untracked shell files, plus diff-scoped guardrail
contract tests).

`make agent-workflow-checks` is intentionally strict and includes workflow
lint, `make lint-backend-after-preflight`, `make test-backend-after-preflight`,
plus `make dev-reliability-after-preflight` to catch reliability regressions before hook-time.

---

## Validation Checklist

### Go Code Changed

```bash
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w
go vet ./...
go test ./...
make check-coverage  # gate on backend coverage ratchet (mirrors frontend floor)
```

`golangci-lint run ./...` plus `make check-vuln` (govulncheck) and the
gosec-via-golangci gate also block lint failures. `make check-nil`
(nilaway) is an opt-in advisory pass for risky refactors. Full policy,
exclusion lists, and triage guidance live in
[static-analysis-gates](./static-analysis-gates.md).

### Python Code Changed

```bash
black <files>
ruff check --fix <files>
python -m pytest
```

### Markdown/JSON/YAML Changed

```bash
npx prettier --write -- <files>
```

### Frontend (TypeScript/React) Changed

```bash
cd web && npm run lint
cd web && npm run test
cd web && npx tsc --noEmit -p tsconfig.app.json
```

`npm run lint` chains `guard:eslint-major` + `guard:peer-deps` then
`eslint . --max-warnings=0`. The security plugin scope, type-aware rule
set, parser-project list, and the perf budget rationale live in
[static-analysis-gates](./static-analysis-gates.md).

### Shell Scripts Changed

```bash
make lint-dev-scripts
# One-off local checks:
shellcheck -x <file>
```

Use this for shell changes under `scripts/`, `.devcontainer/`, or `.githooks/`.

### LLM/Skill Files Changed

```bash
make lint-skill-sizes
make lint-llm-instructions
```

## Pre-Commit Hook Coverage

The pre-commit hook automatically runs:

1. Early staged changelog gate (`bash scripts/check-changelog.sh --staged`)
2. Go formatting and import organization (`gofmt`, `goimports`)
3. Go linting (`go vet`)
4. Prettier formatting (Markdown, JSON, YAML)
5. Shell script linting (`shellcheck -x` via `scripts/lint-shell-files.sh`) when shell files are staged
6. Staged frontend linting (`npx --no-install eslint`) for `web/src/**/*.ts(x)`
7. LLM instruction validation
8. Skill/context file size enforcement
9. Workflow lint dependency preflight (`make check-workflow-lint-deps`) when workflow files are staged
10. Dev startup reliability checks (`make dev-reliability-after-preflight`) when related files are staged

If LLM validation fails only because .llm/skills-index.md is stale, the hook
attempts `make lint-llm-instructions-fix`, re-stages the regenerated
`.llm/skills-index.md`, and continues.

If any remaining check fails, the commit is blocked.

If dev reliability files are staged, missing dependencies are surfaced via
`make check-dev-reliability-deps` with installation guidance.

If workflow files are staged, missing dependencies are surfaced early via
`make check-workflow-lint-deps` before workflow linting runs.

Pre-push stays fast and reminds users to run agent-workflow checks for
workflow/LLM/dev/backend-sensitive changes instead of rerunning those heavy
gates directly.

When backend-sensitive files changed, run:

```bash
npm run check:agent-workflow
```

Pre-commit still calls `make dev-reliability-after-preflight` when relevant
files are staged, so dependency checks are not duplicated in the same hook run.

---

## Related Skills

- [formatting](./formatting.md)
- [static-analysis-gates](./static-analysis-gates.md) — Go and frontend
  static-analysis lint gates (`errcheck`, `gosec`, `govulncheck`,
  `nilaway`, ESLint security + type-aware rules).
- [manage-skills](./manage-skills.md)
