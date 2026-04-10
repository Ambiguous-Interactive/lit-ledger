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

## Environment Preflight

Run this before commit/push when touching reliability-sensitive files:

- `scripts/dev.sh`
- `scripts/dev.ps1`
- `scripts/dev.ps1.test.ps1`
- `scripts/dev.test.sh`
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

---

## Validation Checklist

### Go Code Changed

```bash
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w
git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w
go vet ./...
go test ./...
```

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

### Shell Scripts Changed

```bash
shellcheck <files>
```

### LLM/Skill Files Changed

```bash
pwsh -NoProfile -File scripts/lint-skill-sizes.ps1
pwsh -NoProfile -File scripts/lint-llm-instructions.ps1
```

## Pre-Commit Hook Coverage

The pre-commit hook automatically runs:

1. Go formatting and import organization (`gofmt`, `goimports`)
2. Go linting (`go vet`)
3. Prettier formatting (Markdown, JSON, YAML)
4. Shell script linting (`shellcheck`) when shell files are staged
5. Staged frontend linting (`npx --no-install eslint`) for `web/src/**/*.ts(x)`
6. LLM instruction validation
7. Skill file size enforcement
8. Dev startup reliability checks (`make dev-reliability`) when related files are staged

If LLM validation fails only because .llm/skills-index.md is stale, the hook
attempts `lint-llm-instructions.ps1 -Fix`, re-stages the regenerated
`.llm/skills-index.md`, and continues.

If any remaining check fails, the commit is blocked.

If dev reliability files are staged, missing dependencies are surfaced via
`make check-dev-reliability-deps` with installation guidance.

Pre-push intentionally enforces `make dev-reliability` as a final
always-on safety gate, even when pre-commit conditionally skips this
gate for unrelated staged files.

---

## Related Skills

- [formatting](./formatting.md)
- [manage-skills](./manage-skills.md)
