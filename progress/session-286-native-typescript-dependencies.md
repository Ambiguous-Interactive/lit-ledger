# Session 286 · Native TypeScript and dependency refresh

This session resumed the compiler upgrade from [issue #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124)
and dependency PRs [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236). Both
PR heads failed CI. The starting main commit, `97f312562f80e`, matched
GitHub and had a successful [CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46774105623/job/143098130739).

## Compiler selection

On main, running `npm exec -- tsc --version` at the root returned 6.0.3.
The four workspace directories each returned 7.0.2 in the baseline checkout.
A clean install of Microsoft's compatibility alias still exposed the
transitive TypeScript 6 executable as the root `tsc`. The alias name
`@typescript/native` also collided with typescript-eslint's optional
peer for TypeScript 7.1 development builds. The explicit launcher resolves
one native 7.0.2 installation by package name for every build. The TypeScript
6.0.3 API remains available to lint rules, source-analysis tests, and tools
that import it. The [TypeScript 7 release notes](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/#running-side-by-side-with-typescript-60)
and [parser documentation](https://typescript-eslint.io/packages/parser/) describe the API compatibility limits.

`npm run tsc -- --version` returned 7.0.2 after a clean install. The shared
package builds, mobile type check, web test and E2E type checks, frontend
build, type-aware lint, 1,636 web tests, and 37 mobile tests passed.
Chromium passed 47 fixture-backed tests and three separate journeys using
a real SQLite-backed server, covering book persistence, loan live updates,
and queued writes during a browser login change.
An isolated build on Node 26.14.0 with npm 11.21.3 followed the Docker
frontend stage's workspace install and copy order and built the shared
packages and web app.
Metro exported Hermes bytecode for both iOS and Android after a clean
install with that Node version.

## Dependency verification

- Compared direct npm packages with the npm registry and refreshed the
  web packages with updates. The web app already uses React 19.3.1.
  Expo SDK 58.1 recommends React and React DOM 19.3.0 for the mobile
  workspace. `expo install --check` passed with those pins.
- Tailwind Merge 3.7.3 restored a legacy conflict that discarded explicit
  Tailwind 4 line-height utilities. With the app's stylesheet in Chromium,
  the Contacts heading measured 18px on main and 28px with the raw upgrade.
  The upstream Tailwind 4 configuration restored 18px. Two regression
  cases failed before the configuration change and passed after it.
  A third case confirmed that a font size with an explicit line-height
  modifier still overrides a preceding line-height class.
- Targeted compatible transitive npm upgrades preserved the existing
  ESLint 9 peer for the JSX accessibility plugin and ESLint 10 for the
  web lint command. A full `npm update` reproduced the plugin's peer conflict.
  Tailwind's bundled WASM dependencies are managed upstream. A clean install
  reported zero npm audit findings. The repository's Go vulnerability gate
  reported zero called vulnerabilities.
- The Go module proxy identified SQLite 1.64.0 and two updated Google API
  support modules used by the build. The SQLite, backup, and service suites
  passed with the `fts5` build tag. Go 1.27.4 is already the latest stable
  toolchain on its release line.
- Node 26.14.0 was verified against Node's release checksum. GitHub MCP
  Server 2.3.0 matched the upstream Linux ARM64 and AMD64 checksums. The
  ARM64 binary reported version 2.3.0 and supported the configured
  `--toolsets` option.
- The current Calibre, Ollama, and Grafana image tags matched Docker Hub's
  stable releases. The devcontainer feature digests and GitHub Actions SHA
  pins matched their release references.
- The original devcontainer MCP and CodeRabbit-policy stashes were checked
  against the changes delivered by #307 and #202. The earlier dependency
  work landed in #177. The local refs remain available for history.

## CI timing follow-up

For [#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179),
GitHub's Actions API supplied the completed PR runs from the rollout at
`2026-11-23T03:11:23Z` through `2026-12-02T00:25:00Z`. The 20 latest
distinct green PRs had a **6m45s median** and **8m04s p95** from workflow
creation to the successful gate. The historical values were 16m29s and
19m48s. The current p95 exceeds the five-minute target by 3m04s.

The full window had 109 successful, 15 failed, and 11 canceled PR runs
and consumed 9,365 unweighted runner-minutes. Dependabot accounted for
11 runs in the window, with one successful and ten failed runs. The
first-failure p95 was 10m42s across 27 runs with a failing job or step.
For the 20 green PRs, p95 job durations were 2m33s for backend vet,
3m03s for backend lint, and 3m10s, 4m31s, and 3m04s for launcher, shell,
and backend reliability. The rollout reference was 1m47s, 2m52s,
2m35s, 4m08s, and 2m59s respectively. [Rollout run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45103950415)

The first Windows backend shard finished last in 19 of the 20 green
runs. The `internal/services` package alone took 6m14s in the p95 run
and 7m04s in the slowest run. Moving whole packages between shards would
still leave one package over the budget in those runs. This narrows the
next timing investigation to tests within `internal/services`.
[p95 backend job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46348715678/job/141617028173)

All nine scheduled runs and the one manual full Windows ARM64 recovery
passed. The full job had a 17m11s median and 23m07s p95. Across those ten
logs, the medians were 7m15s from the test step start through initial npm
install, 58s for cleanup, 7m09s for reinstall, 2s for the restored
workspace and Vite probes, and 1m08s for final teardown. Running the full
job on every PR would put its installation time back on the required
path. The nightly cadence keeps that installation off the PR path and
can delay detection of full-tree failures until the next scheduled run.
The same-lockfile comparison between system temp and runner workspace
storage is still open. [Example nightly run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46607735702/job/142504706849)
