# Session 301 · Dependency updates and frontend CI diagnostics

GitHub reported that main was at `d87e33927d00` with a successful
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46849786675/job/143354656373).
The local developer-container and CodeRabbit stashes were carried forward by
[#307](https://github.com/Ambiguous-Interactive/lit-ledger/pull/307) and
[#202](https://github.com/Ambiguous-Interactive/lit-ledger/pull/202).
The contact loan refresh, session renewal, and EPUB audit changes were also
present on main.

## Dependency updates

The clean workspace install moved from DOMPurify 3.5.0 to 3.5.1, Expo 58.1.0
to 58.1.1, and Expo Router 58.0.33 to 58.0.34. Expo 58.1.1's published
`bundledNativeModules.json` requires the newer Router patch and still
specifies React and React DOM 19.3.0. The clean install passed the SDK version
check, shared package builds, mobile typechecking, and 37 mobile and 1,639
web tests. The iOS and Android Hermes bundle exports passed. Chromium
passed 47 regular tests and all three weekly SQLite journeys against an
isolated FTS5 server. npm and govulncheck reported zero vulnerabilities.

```bash
npm ci
CI=1 EXPO_OFFLINE=1 npm exec --offline --workspace @lit-ledger/mobile -- expo install --check
npm run build:packages
npm run typecheck:mobile
npm run test:mobile
npm run test --workspace web
```

[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46842006156)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46841892909)
still fail CI. Keep the mobile React pair on Expo's supported patch
([#318](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318)).
Workspace builds already use TypeScript 7.0.2. The TypeScript 6 API remains
required by typescript-eslint and the mobile unused-exports check
([#124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124)).
Vite 8.4.1 depends on Rolldown `~1.3.4`. The web source contracts share that
version with Vite. The Go module proxy reported no direct updates, and the
modules with available updates did not provide packages in the Linux FTS5
build and test dependency graph.

The public Actions references and pinned lint tools resolved to
their latest stable releases. The deployed Calibre, Ollama, and Grafana
image tags resolved to the same digests as upstream `latest`.

## Frontend compiler diagnostics

The Build Frontend Assets job now calls a repository script to report the
compiler version and resolved application options. The previous inline
step wrote the config to a file under `RUNNER_TEMP`. The equivalent command
runs from a local checkout without that variable.

```bash
node scripts/report-frontend-compiler.mjs
npm run build --workspace web
python3 scripts/verify-frontend-dist.py web/dist
```

The report matched the original job output for TypeScript 7.0.2, target
`es2023`, and strict mode enabled. A fixture providing TypeScript 6.0.3
produced the expected version error and exit 1. This moves one workflow
step out of YAML for [#126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126).

## Five-minute CI gate follow-up

The latest 20 distinct green PRs were sampled from December 1 at 04:29 UTC
through December 2 at 09:18 UTC. GitHub Actions job records for all
attempts gave a 6m36s median and an 11m03s p95 from workflow creation to
`CI Success`. The p95 remained 6m03s over the target. First failure p95
was 5m51s. Across 43 runs within the window, including dependency PRs,
26 succeeded, 16 failed, and one was cancelled. Jobs used about 3,294
runner-minutes, counting retries.

Windows backend shards finished last on 13 of the 20 green PRs and one
of the four most recent PRs after the shard split landed. Release ARM64
smoke checks finished last twice. The Expo compatibility PR reached
the gate on its second attempt after an earlier failure. This cohort
supports continuing to track both the slowest platform work and retries.
[Timing issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179) ·
[Rerun on #330](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46847757088) ·
[Release smoke on #315](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46792925613)

Both scheduled race and recovery runs in the window passed. The full
Windows ARM64 recovery job took 22m47s on December 1 in system temp
and 2m32s on December 2 under the hosted workspace. The prior same-lockfile
experiment compared checkout, install, recovery, Vite, and teardown on
both disks. The scheduled runs used different revisions.
[December 1 recovery](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46607735702/job/142504706849) ·
[December 2 recovery](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46842037830/job/143324819918) ·
[Same-lockfile timings](./session-293-windows-recovery-placement.md)

## Delivery checks

The full Go race suite passed on Linux ARM64 with Go 1.27.4.
The API, database, and services packages took 14m35s, 12m52s, and 18m36s.

```bash
go test -race -timeout=50m -count=1 -tags fts5 ./...
```

The connector published a file tree identical to the local commits.
GitHub reported zero Actions runs and zero check runs for the initial
PR head `5ccdadc3bf83`, including after a ready-for-review transition.
Confirm a successful `CI Success` for the current head and resolve
review feedback before merging. [PR #331](https://github.com/Ambiguous-Interactive/lit-ledger/pull/331)
