---
name: "mandatory-gates"
description: "Mandatory quality gates for pre-commit, pre-push, pre-merge, and post-deploy"
metadata:
  trigger: "gates, checks, pre-commit, pre-push, pre-merge, post-deploy, quality"
  category: "core"
---

# Skill: Mandatory Gates

**Trigger**: Before committing, pushing, or merging code. These gates
are non-negotiable quality checks that must pass.

---

## When to Use

- Before every commit, push, or merge
- When setting up CI/CD pipelines
- When reviewing whether a change is ready to land

## When NOT to Use

- WIP commits on feature branches (pre-commit gates still apply)
- Documentation-only changes (skip test gates, keep format gates)

**Prerequisites**: These gates require `go.mod` to exist. Until the Go project is initialized (`go mod init`), gates referencing `go` commands are documentation of the intended pipeline.

> Important: Changelog validation is a two-stage guardrail. Run `npm run preflight:all-early`
> before first `git add` when changes might be user-visible or reliability-sensitive.
> Required first staging action for agents: `npm run stage:safe -- <paths>` to enforce preflight
> before staging. If using plain `git add`, do not stage until preflight passes in the current
> working tree. Ensure `make changelog-check` passes before handoff/merge — this avoids finding
> changelog drift only at commit hook time. For agent-authored guardrail changes, also run
> `make check-agent-workflow-preflights` and `make agent-workflow-checks` before handoff.

---

## Gate Tiers

### Tier 1: Hook-Fast / Pre-Commit

Default hooks are fast and changed-path scoped with a strict <1s warm SLO:
they run staged shebang exec-bit repair, fast staged shell syntax checks,
fast staged skill/context size checks, and guidance for heavier gates:

- [ ] `npm run preflight:all-early` passes for potentially user-visible or reliability-sensitive changes (run before first `git add`; `preflight:agent-workflow` runs changed-path agent contracts and shell lint for staged, unstaged, and untracked shell/hook files)
- [ ] First staging action in agent workflows is `npm run stage:safe -- <paths>`; if plain `git add` is used, `npm run preflight:all-early` must pass first
- [ ] `npm run preflight:changelog` passes for potentially user-visible changes (working-tree preflight before staging; non-negotiable in agent workflows)
- [ ] `bash scripts/check-go-format.sh` passes (all tracked Go files formatted)
- [ ] `bash scripts/check-go-imports.sh` passes (tracked Go imports organized)
- [ ] `make changelog-check` passes before handoff for user-visible changes
- [ ] No `TODO(hack)`, `FIXME`, or `XXX` in staged diff
- [ ] No secrets in staged diff (`.env`, API keys, passwords)
- [ ] Skill file lint: `make lint-skill-sizes`
- [ ] Explicit hook-fast-adjacent run: `npm run preflight:all-early && bash scripts/check-go-format.sh && bash scripts/check-go-imports.sh`

### Tier 2: Preflight-Fast / Pre-Push

The hook itself stays diff-scoped and lightweight — no relevant changed files should finish in <5s warm. Use the checks below before pushing meaningful backend, workflow, LLM, or dev-sensitive changes. Use the [nightly race workflow](../../../.github/workflows/ci-nightly-race.yml) as the reference for the FTS5 build tag and the 50-minute per-package timeout (the default Go timeout is ten minutes, and `internal/api`, `internal/db`, and `internal/services` can exceed it under the race detector).

- [ ] All Tier 1 checks pass
- [ ] `npm run check:agent-workflow` passes for backend-sensitive changes
- [ ] `go test -race -timeout=50m -count=1 -tags fts5 ./...` passes (full tests with race detector)
- [ ] `staticcheck ./...` passes (advanced static analysis)
- [ ] `golangci-lint run` passes (if configured)
- [ ] No new `TODO`/`FIXME` without linked issue number
- [ ] All new exported symbols have doc comments
- [ ] Test coverage does not decrease for changed packages
- [ ] Explicit pre-push run: `npm run check:agent-workflow && go test -race -timeout=50m -count=1 -tags fts5 ./... && staticcheck ./...`

### Tier 3: Full-Verify / Pre-Merge

These are the final quality bar:

- [ ] All Tier 1 and Tier 2 checks pass
- [ ] Code review complete (multi-specialist per [review-code-changes](../review-code-changes/SKILL.md))
- [ ] No unresolved review comments
- [ ] No `TODO`/`FIXME` in the diff (fix or file an issue)
- [ ] Test coverage meets threshold (>=80% for new code) — verify output >= 80 for new packages: `go test -coverprofile=cover.out ./... && go tool cover -func=cover.out | grep total | awk '{print $3}' | sed 's/%//'`
- [ ] All jobs in the CI workflow passed for the current PR revision, with an explicit successful `CI Success` and every other required check
- [ ] Commit history is clean (no "fix typo" chains)
- [ ] CHANGELOG updated for user-facing changes (validated earlier with `npm run preflight:changelog` + `make changelog-check`)
- [ ] Architecture Decision Record filed for significant changes
- [ ] Scan for secrets: `make scan-secrets` (gitleaks over the HEAD export and the commits not yet on `origin/main`; CI runs it as `Secret Scan`)

Once all applicable Tier 3 gates pass and GitHub accepts the current PR
revision for merging, squash-merge it without waiting for separate owner
approval. Recheck the gates if the revision changes. Verify the merge through
[GitHub Access Order](../github-access-order-pr-workflows/SKILL.md#merge-a-green-pr).

### Tier 4: Post-Deploy (After Release)

- [ ] Health check endpoint returns 200
- [ ] Smoke tests pass against deployed environment
- [ ] Error rate baseline not exceeded
- [ ] Database migrations completed successfully
- [ ] Rollback plan verified (migration down path works)

---

## Go-Specific Gates

| Gate        | Command                                                | When        |
| ----------- | ------------------------------------------------------ | ----------- |
| Format      | `bash scripts/check-go-format.sh`                      | Pre-commit  |
| Imports     | `bash scripts/check-go-imports.sh`                     | Pre-commit  |
| Vet         | `go vet ./...`                                         | Full-verify |
| Build       | `go build ./...`                                       | Full-verify |
| Test        | `go test -race -timeout=50m -count=1 -tags fts5 ./...` | Full-verify |
| Staticcheck | `staticcheck ./...`                                    | Full-verify |
| Lint        | `golangci-lint run`                                    | Full-verify |
| Coverage    | `go test -coverprofile=cover.out ./...`                | Pre-merge   |

## SQLite-Specific Gates

- [ ] Migration up/down both succeed on a fresh database
- [ ] Migration is idempotent (running twice does not error)
- [ ] `PRAGMA integrity_check` passes after migration
- [ ] Backup verification: can restore from backup after migration
- [ ] No `ALTER TABLE` that drops data without explicit backup step
- [ ] Foreign key constraints validated: `PRAGMA foreign_key_check`

---

## Gate Override Policy

Gates can only be skipped when:

1. The user explicitly requests it with a documented reason
2. The skip is temporary and tracked (linked issue)
3. CI still enforces the gate even if local is skipped

Never skip in full-verify: race detector, `go vet`, format checks, secret scanning.

---

## Related Skills

- [validate-before-commit](../validate-before-commit/SKILL.md)
- [review-code-changes](../review-code-changes/SKILL.md)
- [formatting](../formatting/SKILL.md)
- [go-testing-patterns](../go-testing-patterns/SKILL.md)
