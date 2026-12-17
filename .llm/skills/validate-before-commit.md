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
working tree, before hook-time staged checks. It also repairs staged shebang
script git executable modes after staging, which is required on filemode-blind
Windows and mounted filesystems.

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
bash scripts/preflight-agent-contracts.sh
npm run preflight:shell-lint
```

Default `pre-commit` and `pre-push` hooks are fast and changed-path scoped.
They do not replace the explicit gates above. Hook-fast excludes compiler,
test, type-program, full workflow-contract, and full LLM lint work.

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

When workflow lint-sensitive files are changed (`.github/workflows/*`,
`.github/dependabot.yml`, `.yamllint`, `scripts/check-workflows.sh`,
`scripts/check-workflow-lint-deps.sh`, `scripts/check-workflow-lint-deps.ps1`, `Makefile`), also run:

```bash
make lint-workflows
```

`make check-workflow-lint-deps` now auto-recovers missing `actionlint` and
`yamllint` via pinned installers before failing, so agents should invoke this
in preflight rather than waiting for hook-time failures.

### Cross-platform tool resolution

Workflow lint tools (`yamllint`, `actionlint`) and other version-pinned binaries are resolved through `scripts/tools/tool-dispatch.sh`. It downloads checksum-verified release binaries to a repo-local cache (`.cache/tools/`) and invokes Python modules directly (`<python> -m yamllint`) to bypass PATH-based discovery (the original Windows hook failure). If a workflow lint failure says "yamllint not found" or similar:

1. Run `make doctor` (or `npm run doctor`) — auto-installs/warms everything.
2. If that fails, see `scripts/tools/registry.json` for the pinned versions and install manually using the diagnostic guidance the dispatcher prints.
3. Never `pip install` or `go install` ad-hoc; always let `tool-dispatch` own version pinning.

See [cross-platform-tools](./cross-platform-tools.md) for the full pipeline (auto-warm sites, adding a new pinned tool, cache hygiene).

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
ruff format <files>
ruff check --fix <files>
python -m pytest
```

### Markdown/JSON/YAML Changed

```bash
npx prettier --write -- <files>
```

### Frontend (TypeScript/React) Changed

```bash
npm run lint --workspace web
npm run test --workspace web
npm run tsc -- --noEmit -p web/tsconfig.app.json
```

`npm run lint` chains `guard:eslint-major` + `guard:peer-deps`, then
`oxlint`, then `eslint . --max-warnings=0`. Which tool owns which rule, the
suppression comment each tool reads, and the perf budget live in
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

The pre-commit hook automatically runs fast staged guards and guidance:

1. Staged shebang executable-bit auto-repair
2. Go formatting/import organization guidance (`gofmt`, `goimports`)
3. Fast changed-path source/text guardrail guidance
4. Workflow YAML/action lint guidance when workflow files are staged
5. Prettier formatting guidance for staged Markdown, JSON, and YAML
6. Fast shell syntax checks when shell files are staged
7. Fast staged-blob skill/context size checks when `.llm` files are staged

The hook deliberately does not run `go vet`, Go tests, type-aware frontend
ESLint, workflow lint/contract tests, full ShellCheck, full skill-size scans, or
full LLM lint. Those are preflight/full-verify gates through
`npm run preflight:all-early`, `npm run check:agent-workflow`, focused Make
targets, and CI.

If any remaining check fails, the commit is blocked.

Pre-push stays fast and reminds users to run agent-workflow checks for
workflow/LLM/dev/backend-sensitive changes instead of rerunning those heavy
gates directly.

When backend-sensitive files changed, run:

```bash
npm run check:agent-workflow
```

Full dev reliability, runtime contracts, backend lint/test, and broad
guardrails run through `make agent-workflow-checks` and CI gates.

---

## Related Skills

- [formatting](./formatting.md)
- [static-analysis-gates](./static-analysis-gates.md) — Go and frontend
  static-analysis lint gates (`errcheck`, `gosec`, `govulncheck`,
  `nilaway`, ESLint security + type-aware rules).
- [manage-skills](./manage-skills.md)
