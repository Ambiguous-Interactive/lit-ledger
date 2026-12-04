# Session 318 · Run PostgreSQL service contracts from a checkout

The GitHub app confirmed `83fda5e9a85cb7a2098a8ff9339ac8326af28a25`
as the main revision. All 35 jobs in its push CI run passed, including the
required gate. [Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47248311709/job/144763396546)

## PostgreSQL service contracts

[Issue #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)
tracks moving workflow logic into checkout commands. Run the same service
contracts as CI with `bash scripts/run-postgres-service-contracts.sh` after
setting `LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable `lit_ledger_test`
database. The workflow supplies the mapped port through the step environment.

The original inline Go command and the new script ran the same 25 service
tests against disposable PostgreSQL 15 fixtures. Comparing the sorted
passing test and subtest names produced no differences. The original Go
command also returned success with the DSN unset after skipping the
PostgreSQL subtest. The new script exits 1 for empty and whitespace-only
values. Both new regression checks failed before the extraction and passed
afterward. All 92 workflow guard tests passed.

## Dependency refresh

The default Ollama image moved from 0.40.19 to 0.40.20 in the supervisor and
generated Compose and image definitions. Docker Hub lists active Linux AMD64
and ARM64 images. The devcontainer now installs shfmt 3.15.0. A fresh Go
install reported `v3.15.0` and parsed the devcontainer setup script.
[Ollama release](https://github.com/ollama/ollama/releases/tag/v0.40.20) ·
[shfmt release](https://github.com/mvdan/sh/releases/tag/v3.15.0)

A strict npm 12.2.3 update in a disposable checkout resolved the same 1,000
package-version pairs. The dependency tree, workspace peer guard, audit and
live Expo check passed. The newer React pair and TypeScript JavaScript API
remain constrained by Expo and the TypeScript ESLint peer range. GitHub
reports that the earlier proposals [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) are
closed. The Go proxy showed no updates for the modules used by the FTS5 build
and tests on Linux and Windows AMD64 and ARM64, and macOS ARM64. The
public GitHub Actions major tags checked for this session resolved to the
publishers' latest patch releases in their lines.

The local environment has no Docker CLI. The hosted Compose integration job
provides runtime coverage for the new image configuration.

## Required CI timing

GitHub's job timestamps for the latest 20 green PRs from December 2 at
04:39 UTC through December 4 at 01:53 UTC gave a median of 395.5 seconds
and a p95 of 663 seconds from workflow creation to `CI Success`. Windows
backend tests finished last in eight runs, Ubuntu backend tests in five,
backend coverage and the Windows release smoke path in three each, and
Compose integration in one.

The slowest run took 1,052 seconds. Its frontend build job started 415
seconds after workflow creation and took 451 seconds. The final Windows
smoke job ran for 25 seconds. In the other two runs where the smoke path
finished last, the release archive build step took 517 and 392 seconds.
Use the upstream build and queue timestamps when investigating the five-minute
gate target. [Timing issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179) ·
[Slowest run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47241008948) ·
[517-second archive build](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47229033344) ·
[392-second archive build](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47011387733)
