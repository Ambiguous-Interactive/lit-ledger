# Session 347 · Scope the macOS and Windows test legs to their inputs (CI1a)

Focus item CI1 ([#314](https://github.com/Ambiguous-Interactive/lit-ledger/issues/314)) was split.
CI1a scopes the backend and frontend test matrices. CI1b (#417) covers the
Windows ARM64 jobs, routine release snapshots and the rest of #314's plan.
It waits on an owner decision about rule 55.

## Outcome

`test-backend` and `test-frontend` read their matrices from a new
`platform-scope` job. `scripts/ci-platform-scope.mjs` always selects the
Ubuntu leg. It adds the macOS leg and both Windows shards when the change
touches a file that the suite compiles, reads or runs. The job tests the
selector before it selects. A failed selector leaves both test jobs skipped,
and `CI Success` turns red. The guard rejects a static matrix and a test
job that does not wait for the selector. It also rejects a skippable or
untested selection step, and an inventory other than the four legs.

## Baseline: 30 days of `ci.yml`

There were 415 runs from 2026-11-06 to 2026-12-06: 280 for pull requests and
135 for pushes. No merge queue ran. Each job's minutes are rounded up, as
GitHub bills them, and priced at the
[published rates](https://docs.github.com/en/billing/reference/actions-runner-pricing).

| Runner      | Minutes | Rate   |    Cost |
| ----------- | ------: | ------ | ------: |
| Linux       |  27,173 | $0.006 | $163.04 |
| macOS       |   1,533 | $0.062 |  $95.05 |
| Windows     |   6,917 | $0.010 |  $69.17 |
| Windows ARM |     825 | $0.010 |   $8.25 |
| Total       |         |        | $335.50 |

All macOS and Windows x64 minutes came from the two test matrices.

## Input sets from strace

The input sets come from what the Linux suites opened, not from a guess.
Both runs passed. The Go suite run matched CI: `CGO_ENABLED=0`, FTS5,
shuffle on, and `count=1`.

```bash
strace -f --seccomp-bpf -qq -y -e trace=openat,newfstatat,execve -e signal=none \
  -o go.strace go test -json -timeout=10m -shuffle=on -count=1 -tags fts5 \
  $(bash scripts/list-backend-packages.sh 1/1)
strace -f --seccomp-bpf -qq -y -e trace=openat,newfstatat,execve -e signal=none \
  -o web.strace bash -c 'npm run build:packages && npm run typecheck:test --workspace web && npm run test --workspace web'
```

Read every `openat` and `<... openat resumed>` line whose returned file
descriptor names a path under the checkout. A pipe such as `-o '|grep …'`
dropped most of those lines, so write the trace to a file.

- **Go tests** read these files besides Go sources: `ci.yml`,
  `.llm/context.md`, two `.llm/skills` files, compose files,
  `docs/openapi.yaml`, `docs/permissions/*`, `go.mod`, `go.sum`,
  Go `testdata`, migrations, `scripts/lib/otel-bundled-env.sh`,
  `scripts/tools/registry.json`, the root `testdata/*.json` and `web/dist`.
- **Frontend steps** read `web/src`, `web/eslint-rules`, `web/public`, the
  web tsconfig and Vite configs, `packages/*`, `package.json`, `.npmrc`,
  `apps/mobile/package.json`, `scripts/tsc.mjs`, the root `testdata/*.json`
  and `internal/services/eventbus/topics.go`.
- **Not read** by either suite: `web/e2e`, Playwright configs, `progress/`,
  root Markdown and `apps/mobile` sources.

The Go and Vitest code paths that branch on the OS touch only temporary
files. `.gitattributes` decides line endings on the Windows checkout, so
it is an input to both suites.

## Replay

`selectMatrices` was replayed on every run. A pull request run used the
files changed since the PR branched from main. A push run used the files
changed since the last successful push run. When `ci.yml` changed, the
replay compared everything outside the other jobs' blocks in both
versions. It treated the 35 runs whose commit was gone as full runs.

| Platform minutes | Before | After | Change |
| ---------------- | -----: | ----: | -----: |
| macOS            |  1,533 |   997 |   −35% |
| Windows          |  6,917 | 4,506 |   −35% |

The saving is $57.34 per 30 days, 17.1% of the gross `ci.yml` cost. The
selector adds about one Linux minute per run, or $2.49. Pull request runs
split like this:

- 138 runs selected both suites.
- 67 runs selected the backend only.
- 43 runs selected the frontend only.
- 32 runs selected Ubuntu only.

On merged PRs, #406 (docs only) and #414 (Android emulator) select Ubuntu
only. #413 (OIDC issuer and Playwright compose spec) selects both suites.
#408 (mobile data layer) selects the frontend legs because it changed
`apps/mobile/package.json`.

The hypothesis said scoping would cut most of the bill. It cuts about a
third of the macOS and Windows minutes. Most of the rest is PRs that change
Go or web code. Reusing a PR's earlier passing legs when a later push
changes no platform input would save $7.31 more per 30 days. A larger cut
would move platform legs off the PR path, which is an owner decision. After
the public cutover (O7, #376), standard runners are free.

## Live check

PR #415 changes both test jobs. The selector diffed the merge commit
against base `526eea5` and counted 13 changed files. It selected every leg
of both suites because `ci.yml` changed outside the other jobs.
[Run 47614291107](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47614291107)
shows these timings:

- The selector job, which ran its 19 tests first, took 9 seconds.
- The eight test legs started 10 to 14 seconds after the run began.
- All eight legs passed.
- `CI Success` passed 5m31s after the run started. The session 327 baseline
  was 5m23s.

After the merge, the push run on main
([47615297445](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47615297445))
diffed `bf36b13` against `526eea5`, the head of the last successful push run
`47609585030`. It selected every leg for the `ci.yml` change and passed. That
run used the `actions: read` token and a depth-one fetch of the base commit.

The pull request that adds this paragraph changes only this note, so it is
the docs-only check.
