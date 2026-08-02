# Session 189: Settings Shell And Inline-Status Banner Unification

## Scope

- Closed the last unmigrated Phase 6.5 deferred admin surface group by moving
  the Settings route onto the production design system (shell, search
  zero-results, empty bodies, inline status).
- Swept the whole web app for the same class of problem — hand-rolled
  tone-tinted status callouts — and eliminated every instance behind a
  regression guard.

## Changes

### Settings surface

- `web/src/pages/Settings.tsx` now renders through the shared `PageShell`
  contract (`kind="settings"`, `ll-eyebrow` administration label, token-scale
  `ll-serif` title, shell description, Reset-all in the action slot).
- Removed the duplicated "Application Settings" title card; its copy became the
  page-shell description, so the page no longer states its own title twice.
- Search zero-results now renders through the shared compact `EmptyState` with
  a Reset filter command action, replacing a one-off dashed box.
- Empty backups, empty Calibre backup history, and empty per-library sync
  history now use `EmptyState`.
- Every Settings inline status message now renders through `Banner`: theme
  save, backup create/verify, Calibre backup run/verify/config-save, Calibre
  restore (including the per-run error list, now a semantic `ul`), library
  add/sync-trigger, data-directory validation and restart notices, and the
  Calibre enable toggle.

### Repo-wide callout unification

Production carried three drifting spellings of the same surface
(`border-destructive/50`, `border-destructive/30`, and borderless), with
inconsistent icons and inconsistent live-region roles. All now route through
`Banner`:

- `pages/ImportExport.tsx` (import error + import success outcomes)
- `pages/CalibreLibraries.tsx`, `pages/CalibreLibraryDetail.tsx`
- `pages/Recommendations.tsx` (provider status error, dismiss failure)
- `pages/EbookSync.tsx` (mutation error, library-admin gate notice)
- `pages/settings/Sources.tsx` (library-admin gate notice)
- `components/EnrichmentFilterDialog.tsx`, `components/DependencyModeToggle.tsx`
- `components/DependencyStatusCard.tsx` (host-bind, runbook, dev-no-supervisor,
  mode-mismatch), preserving each site's explicit `role` and `data-testid`
- `components/filesystem/DirectoryBrowser.tsx` (truncated-listing strip)

### Guardrail

- `web/src/__tests__/no-handrolled-status-callouts.test.ts` fails the build on
  any class-name literal outside `components/ui/` that carries both a
  tone-tinted background (`bg-<tone>-bg` / `bg-<tone>/<n>`) and its own padding.
  Padding is the discriminator that separates a callout _surface_ from the
  legitimate non-callout tints: `Badge`/`Pill` variant overrides carry the tint
  without padding, hover affordances are variant-prefixed, and solid `bg-<tone>`
  fills are badges/dots rather than tinted surfaces.
- `.llm/design-system.md` gained the matching component-pattern rule.

## Red-Green

- Red: the guard's self-check asserts detection of the six exact callout
  literals that were in production before this session, and non-detection of
  the badge-tint, hover-affordance, solid-fill, neutral-surface, and
  Banner-call-site shapes. The first guard run failed on a real false positive
  (`NotificationCenter` solid `bg-destructive` count badge), which is why the
  detector requires a _tinted_ background rather than any tone background.
- Red: `Settings.shell.test.tsx` asserts the page-shell marker, the absent
  duplicate title card, and the empty-state search body — all three fail
  against the pre-change Settings header.
- Green: full web suite passes.

## Verification

- `npx tsc --noEmit -p web/tsconfig.app.json` passed after each migration batch.
- `npm run test --workspace web -- --run src/pages/__tests__/Settings.test.tsx
src/pages/__tests__/Settings.reset-dialog.test.tsx
src/pages/__tests__/Settings.shell.test.tsx
src/__tests__/settings-coverage.test.tsx` passed (32 tests).
- `npm run test --workspace web -- --run` passed: 182 files, 1449 tests.
- `npm run lint --workspace web` passed with `--max-warnings=0`.
- `golangci-lint` passes across the full backend package list with a clean
  `GOLANGCI_LINT_CACHE`; standalone `staticcheck -tags fts5` also passed.
- `npx playwright test --project=chromium` passed: 30/30 e2e, including the
  seven-route four-theme visual contract at both viewports.
- `scripts/npmrc-workspace-contracts.test.sh` red-green: a temporary
  `web/.npmrc` is still reported; the nested-worktree copy is not.
- `make lint-plan-checkboxes` passed.
- `npx prettier --check` passed for `PLAN.md`, `CHANGELOG.md`, and
  `.llm/design-system.md`.

### Visual route coverage

- `/settings` joined the four-theme Playwright visual route contract (Warm,
  Paper, Dusk, Dispatch × mobile 390px and desktop 1280px), asserting applied
  theme tokens, a visible shell, no unexpected API calls, and no document
  overflow.
- Wiring it up exposed four shared-fixture gaps, all fixed with real envelopes:
  `/api/backup/calibre/history` was inheriting the item envelope of the
  `/api/backup/calibre/**` catch-all (an object where the page iterates an
  array — it threw during render and blanked the whole route),
  `/api/backup/calibre/status` had no nested `config`, and `/api/fs/roots` plus
  `/api/fs/stat` were unstubbed.
- Confirmed not a production defect: `fetchApi` throws on any non-2xx, so a real
  error response can never reach a component as a mis-shaped payload. The crash
  needed a 200 with the wrong envelope, which only the fixture produced.

### Contract scanner fix

- `scripts/npmrc-workspace-contracts.test.sh` walked the entire repo root and
  pruned only `node_modules`, so it descended into nested git worktrees. An
  agent worktree under `.claude/worktrees/` holding a pre-policy `web/.npmrc`
  failed `make agent-workflow-checks` on a file that is not part of this
  checkout. The scanner now prunes nested worktrees enumerated from
  `git worktree list --porcelain`, which handles a worktree created anywhere
  rather than hardcoding `.claude/`.

### Retracted: the "red main CI" SA5011 finding was a stale-cache artifact

Recorded because the wrong conclusion cost real time and the right one is a
reusable diagnostic.

`make lint-backend` failed locally with six `SA5011: possible nil pointer
dereference` findings across `internal/notifications` and
`internal/observability` test files that no recent change touched. Every one was
the safe `if x == nil { t.Fatal(...) }`-then-deref idiom. Standalone
`staticcheck` v0.7.0 passed the same files. Local tool versions matched the CI
pins exactly, so the failure was ruled reproducible in CI, and `.golangci.yml`
was given an SA5011 exclusion for `_test.go`.

That was wrong. Once `gh` was authenticated, the CI run for `main` at `fccb691`
showed `Lint Backend` — including its `Run golangci-lint` step — **succeeded**.
The controlled experiment: on pristine `origin/main`, same commit and same
binary, `golangci-lint` reports **0 issues** with an empty
`GOLANGCI_LINT_CACHE` and **3 SA5011 issues** with the repo-local
`.cache/golangci-lint`. That cache was 450 MB dating from 2026-05-23. CI creates
its cache fresh on every run (only `~/go/bin` is restored from the Actions
cache), so CI could never see this.

The `.golangci.yml` exclusion has been reverted — it suppressed a real check
across every test file on a false premise. Backend lint passes on this branch
with a clean cache.

Diagnostic worth keeping: a lint finding on code nobody touched, which the other
gate disagrees with, is a cache artifact until proven otherwise. Re-run against
an empty `GOLANGCI_LINT_CACHE` and check CI before changing config or code.
`.llm/context.md` rule 40 now says this instead of the incorrect
gate-asymmetry claim.

### Open dependency triage (PR #112 incorporated)

`gh` is unauthenticated here, but GitHub publishes every PR as
`refs/pull/N/head` on the ordinary remote, so the open set was recoverable over
SSH: a PR is open when its head SHA is also a live remote branch tip (a merged
or closed PR keeps its ref forever, and squash merges mean the head is never an
ancestor of `main`). Six open PRs, all Dependabot, all current with `main`.
Each was merged onto `main` locally and put through its relevant gate:

| PR   | Change                            | Local gate result                           |
| ---- | --------------------------------- | ------------------------------------------- |
| #89  | devcontainer node feature 2.0→2.1 | green — devcontainer contracts pass         |
| #112 | Calibre/Ollama/OTel image tags    | **RED** — rule 28 tag drift (fixed here)    |
| #117 | npm web dev-deps (3)              | not run — needs a full `npm ci`             |
| #118 | github-actions (5)                | green — workflow contracts + CI guards pass |
| #119 | go modules (6)                    | green — `go build` and `go vet` pass        |
| #120 | npm root (36, 3159-line lockfile) | not run — needs a full `npm ci`             |

#112 is red because Dependabot only edits the two compose files it watches. Rule
28 requires seven anchors to move together, so the bump left
`internal/supervisor/dockerspecs.go` (the canonical source),
`dockerdriver.go` and `cmd/supervisor/main.go` docstrings,
`docker-compose.dev-deps.yml`, and the baked `Dockerfile.supervisor` ENV
defaults on the old tags. `TestImageTagConsistencyContract` fails on the merge.
This is structural, not a one-off: Dependabot cannot satisfy rule 28 for these
images, so every future dep-image PR from it arrives red the same way.

Incorporated here per the bump checklist in
[dep-image-pinning](../.llm/skills/dep-image-pinning.md): Docker Hub probed
first (all three tags HTTP 200), all seven anchors moved, contract test green,
`make check-dep-images` green, compose and deps-yaml contracts green, CHANGELOG
updated. #112 should close as superseded once this lands.

### Nightly race workflow: timeout, not a race

`CI Nightly (Race)` was red on `main` — the only genuinely failing workflow.

- Not a data race and not a hang. Both `internal/api` and `internal/db` were
  killed by `panic: test timed out after 25m0s` at ~1500s. The panic dumps show
  the tests in flight had been running 3-9s, so the suites were progressing and
  simply ran out of wall clock.
- Failure is leg-specific and near-deterministic: the ubuntu leg failed 4 of 5
  consecutive nightlies on an unchanged `main` (30345659516, 30254105504,
  30195723643, 30081360527; 30151991195 squeaked through). The macos leg passed
  the same commit every time in ~21m. GitHub's macOS runners are Apple Silicon
  with more cores; the 4-core ubuntu runner is CPU starved under race
  instrumentation, which is the whole reason rule 53 moved `-race` off the PR
  path in the first place.
- Fix: per-package `-timeout` 25m to 50m, job `timeout-minutes` 60 to 120 (kept
  above the per-package guard so the per-package timeout is what fires on a real
  deadlock). The rationale and the run IDs are recorded in the workflow comment
  so the next person sizing this has the evidence rather than a bare number.

### Red CI Success: three called vulnerabilities

The `govulncheck` job failed the `CI Success` gate on the PR while every other
check passed. Not caused by the PR — no Go module was touched. These are newly
published advisories against already-present dependencies, so `main` is equally
affected; its last green CI predates them.

| Advisory     | Module                   | Fixed in  |
| ------------ | ------------------------ | --------- |
| GO-2026-5856 | stdlib `crypto/tls`      | Go 1.26.5 |
| GO-2026-5970 | `golang.org/x/text`      | v0.39.0   |
| GO-2026-6061 | `google.golang.org/grpc` | v1.82.1   |

Bumped toolchain `go1.26.4` → `go1.26.5`, `x/text` → v0.40.0 (matching
Dependabot #119 so that PR stays mergeable rather than conflicting), grpc →
v1.82.1; `go mod tidy` carried `x/sync` to v0.22.0.

The go.mod toolchain is itself a multi-anchor pin, and the repo's toolchain-pin
contract caught it during staging: `docker/Dockerfile` and
`docker/Dockerfile.supervisor` both pin `golang:1.26.4-alpine` and must match
go.mod. Same failure mode as rule 28's dep images, and the guardrail fired
exactly as designed. The `go.mod` inside
`scripts/preflight-agent-contracts.test.sh` is a synthetic fixture, not a real
pin, and was correctly left alone.

Removed two suppressions the wrapper reported as matching no called finding
(GO-2026-5617, GO-2026-5746), per the suppress file's own removal procedure. A
finding that becomes called again fails closed rather than passing silently.

Left alone deliberately: GO-2026-5668 is still actively suppressed and its
`review_by` lapsed on 2026-07-26. It only warns inside the 90-day grace window,
but extending that date is accepting security risk, and upstream was not
re-verified here. Owner decision. GO-2026-4883 and GO-2026-4887 come due
2026-08-01.

## Follow-ups

- Settings section bodies still render legacy layouts: theme picker/custom-color
  grid, backup and Calibre history tables, mega-backup schedule controls, and
  the restore/delete dialogs. Tracked as an open Phase 6.5 sub-item.
- Dependabot cannot satisfy rule 28 for the auto-host dep images, so its
  dep-image PRs will keep arriving red. Worth deciding whether to teach the
  bump to a repo-side generator (the rule-54 mirror-contract pattern already
  exists for exactly this shape) or to ignore `/docker` in the Dependabot
  config and bump these by hand.
- PR #120 was evaluated and is red for two independent reasons, written up on
  the PR and (for the TypeScript half) on issue #124: TypeScript 7's npm package
  is the Go-native rewrite and exposes only 3 symbols, so the compiler API three
  source-parsing contract tests depend on is gone; and a Radix slider bump trips
  a jsdom computed-style path that breaks any `getByRole` query. PR #117 remains
  unevaluated.
- `GO-2026-5668`'s suppression `review_by` is overdue and needs an owner
  decision (re-verify upstream, or accept and extend).
- Screenshot-baseline visual-regression coverage and four-theme route coverage
  for the remaining routes remain open Phase 6.6 items.
- `web/dist/index.html` is tracked (`web/.gitignore` un-ignores it with
  `!dist/index.html`) while `dist/*` assets stay ignored, so the committed
  entrypoint references hashed bundles that are never committed and any local
  `npm run build` dirties it. It was restored rather than committed here.
  Removing a tracked file needs owner approval, so this is left as a decision:
  either stop tracking `web/dist/index.html` or start tracking the assets it
  references.

## Environment Note

`gh` is unauthenticated in this container and the repository is private, so open
issues, CI status, and PR creation could not be queried or performed from here.
Branch push over SSH works. The branch is pushed; PR creation needs a session
with GitHub credentials.
