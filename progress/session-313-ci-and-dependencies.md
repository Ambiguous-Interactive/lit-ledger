# Session 313 · Backend coverage caching and CI timing

The working branch started at `cc6c254`. GitHub's API confirmed that this
was still the main head and that its `CI Success` job had passed. SSH and
`gh` could not authenticate, so the session checked main through the GitHub
app connector. [Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47058372436/job/144089938687)

## Backend coverage cache

The coverage job restores a cache keyed by `go.mod`, `go.sum`, and the backend
test script. Previously it could restore the same cache as the uninstrumented
jobs. On an exact restore, setup-go skips the save step, so one of those
jobs could reserve the key before coverage stored its compiled objects.
[setup-go save behavior](https://github.com/actions/setup-go/blob/v7.1.0/src/cache-save.ts#L75)

The new workflow contract failed on the shared cache configuration and passed
with the dedicated key. All 88 workflow and entrypoint tests passed. The
coverage entrypoint ran 46 packages, and `scripts/check-coverage.sh` passed at
76.5% statements and 87.2% functions. The earlier local candidate measured
59.2 seconds against a cache primed with plain test builds and 48.3 and 46.2
seconds with coverage objects present. The hosted restore cost and net change
in gate latency still need measurement. [Five-minute gate #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

## Timing report

The README command now uses `--full-window`. The latest 20 distinct green
PRs determine verdict latency. All completed runs in the requested date
range contribute to outcomes, failure latency, and runner-minutes. The
reporter also recognizes the cache-miss message emitted by setup-go.

The timing tests first failed against the previous code and passed after
the changes. Replaying 46 recorded runs produced a green PR p50 of 395.5
seconds and p95 of 663 seconds. A fixture added one older failed run. In
default mode the report counted 46 runs and 3,467.9 runner-minutes. With
`--full-window` it counted 47 runs and 3,544.9 runner-minutes with the same
20 green PRs. The live GitHub run is pending access.

## Ubuntu backend test sharding experiment

In the same recording, Ubuntu backend tests finished last on five of the
20 green PRs. Replaying the recorded completion timestamps with that job
removed from the gate's wait saves 7–39 seconds across those five PRs. This
optimistic bound lowers the median from 395.5 to 394.5 seconds. The p95 stays
at 663 seconds because other jobs and retries determine it.

Two warm Linux ARM64 trials used `GOMAXPROCS=4` and `taskset -c 8-11` to run
the existing `scripts/run-backend-ci-tests.sh shard` entrypoint. Full runs took
78.2 and 72.9 seconds. Isolated shards took 46.4 plus 34.1 seconds and 59.1 plus
34.5 seconds, respectively. This estimates the latency and runner-time
trade-off before hosted setup and queue overhead. The Ubuntu job stays
unsharded based on the small observed effect on the workflow median and p95.
[Five-minute gate #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

## Dependency refresh

Prettier moved from 3.10.1 to 3.10.2 in both manifests. The lockfile also
updates `baseline-browser-mapping` to 2.11.42 and `electron-to-chromium`
to 1.5.499. A clean install passed the root workspace peer guard, and
`npm audit` reported zero vulnerabilities. The web build passed asset
verification and matched the build before the browser-data updates.
[Prettier release](https://github.com/prettier/prettier/releases/tag/3.10.2)

The public Go proxy showed no updates for modules used by the FTS5 build
and test graph on Linux amd64 and ARM64, Windows amd64 and ARM64, and
macOS ARM64. Public Actions release metadata matched the checked pinned
SHAs and release lines. Public registry queries matched the base and
dependency image tags to releases in their pinned lines and matched both
devcontainer feature digests to their locks.

Mobile React and React DOM remain on the Expo-validated 19.3.0. Web and
mobile still require the 6.0.3 TypeScript JavaScript API. The native build
compiler already uses stable 7.0.2. The installed TypeScript ESLint stack
requires TypeScript below 6.1 and offers an experimental native backend
with a separate TypeScript 7.1 prerelease peer. Recharts 3.11.3 pins
Reselect 5.2.0, and Testing Library DOM pins `aria-query` 5.3.0.

On an isolated copy, a blanket npm 12.2.3 lockfile refresh reproduced
`EALLOWREMOTE` while resolving Tailwind's bundled WASM tarball. A second
trial that explicitly allowed the registry tarball recreated the invalid
Expo `minimatch` edge and reported three moderate audit findings. The
targeted lockfile passed cleanly under the existing npm settings.
[Workspace refresh #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334) · [TypeScript #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124)

GitHub showed two open Dependabot PRs. The latest head of #203 fails the
Expo SDK compatibility check. The latest head of #236 fails the workspace
install on Linux, macOS, and Windows. Both required `CI Success` jobs failed.
[Dependabot #203 CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47058906289) · [Dependabot #236 CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47058794174)

## Local verification

Web lint, 1,639 web tests, mobile type checking, 37 mobile tests, and the
live Expo compatibility check passed. Chromium passed 47 regular journeys
and the three opt-in SQLite persistence journeys against a freshly built
server. The Python suites passed all 27 tests. An ARM64 install using musl
dependency selection passed `npm ls --all` and `npm audit`. A clean
checkout produced Android and iOS Hermes exports.

`make agent-workflow-checks` and
`go test -race -timeout=50m -count=1 -tags fts5 ./...` passed. The candidate
still requires its own successful hosted `CI Success` before merge.

## Mobile bundling from an active checkout

Expo SDK 58 already discovers workspace packages and the root dependency
directory. Removing the manual Metro overrides narrows the watch from the
entire checkout to those inputs. The CI API Contracts job now runs the
mobile suite, including a regression test that checks the shared packages
and hoisted dependencies remain visible. [Expo monorepo configuration](https://docs.expo.dev/guides/monorepos/#automatic-configuration-migrating-to-sdk-52)

```bash
npm run test:mobile
npm exec --workspace @lit-ledger/mobile -- expo export --max-workers 2 \
  --output-dir "$EXPORT_DIR" --platform android --platform ios
```

The regression test failed when Metro watched the repository root and
passed with Expo's defaults. From the same checkout with cached worktrees,
the old export reached the 45-second cutoff during Metro startup. The
updated export produced iOS and Android Hermes bundles in 11.2 seconds.
In a separate clean checkout, JavaScript exports before and after the fix
contained identical module factories and dependency graphs, with 1,143
modules on iOS and 1,137 on Android. Metro assigned different module IDs.
Mobile typechecking, all 38 mobile tests, and all 88 workflow and entrypoint
tests passed. Hosted CI remains unverified.

## OPDS device revocation during media requests

The published-media lookup now uses the same current credential and library
grant as the OPDS catalog. It checks both against the copy in a single query.
Web downloads still use the reader's web session and library grant.
[Family-library workflow #183](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183)

The regression test publishes an EPUB, authenticates two reading devices,
revokes the first, and then tries to open media using the first device's
previously authenticated scope. Before the change the stale scope opened
the EPUB and returned 742 cover bytes. Afterward both lookups return
`ErrNotFound` and the active device can still fetch the cover. The repository
contract also exercises revocation of the library grant and confirms that
the same reader can still download from the web after device revocation.

```bash
go test -tags fts5 ./internal/api -run '^TestOPDSCoverFollowsPublishedCopyAccess$' -count=1
go test -tags fts5 ./internal/db -run '^TestOPDSRepositoryContract$' -count=1
```

The contract passed on SQLite and PostgreSQL 15. The API test exercised
100% of the statements in the new media lookup. The focused acquisition,
cover, and reading-progress race tests, `make agent-workflow-checks`, and
the full Go race suite passed.

## Required CI artifact retries

Every upload in `ci.yml` includes the run attempt in its name. Reports from
earlier attempts remain available. The frontend build publishes its artifact
ID as a job output. The binary matrix, Playwright job, and release snapshot
download that exact ID. On a partial retry they can use the output of the
previously successful build. The downloader rejects a missing ID before the
action can fall back to downloading every artifact.
[GitHub rerun semantics](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs) · [Download action source](https://github.com/actions/download-artifact/blob/9000827ccba6bdab643e8b6fd33ac0654aef8333/src/download-artifact.ts)

The workflow regression initially failed because the producer exposed no ID
and the staticcheck upload reused a name. All 90 workflow and entrypoint tests
then passed, including a downloader check for one valid ID, an empty ID, zero,
a list, and a malformed ID. Release contracts, actionlint, and yamllint also
passed. A hosted full retry and partial retry remain to be verified.

## OPDS alphabetical order for mixed-case names

Before the change, SQLite sorted `To shelve` ahead of `family & friends` in
the OPDS collection browser. The lowercase collection even moved to the
second page in the HTTP test. EPUBs with lowercase titles also sorted after
uppercase titles, including ties in the recently added feed. OPDS now uses
the web catalog's lowercase title sort for EPUBs and the same approach for
collection names. Original spelling and IDs provide consistent tie-breaks
both when selecting a page and when returning its results.
[Reader catalog workflow #188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188)

```bash
go test -tags fts5 ./internal/db -run '^TestOPDSRepositoryContract$' -count=1
go test -tags fts5 ./internal/api -run '^TestOPDSScopedEPUBAcquisition$' -count=1
```

Both tests passed after the change. The repository contract passed on SQLite
and PostgreSQL 15. The focused OPDS and KOReader race tests, the full Go race
suite, and `make agent-workflow-checks` passed.

## Calibre restore dialog keeps results with their backup

A Settings regression test returned a failed preview, reopened the restore
dialog, and found the old error on the new request. The revised dialog clears
that error when it opens. While a preview or restore is running, its options
and dismiss controls are disabled. Keyboard focus stays in the dialog.

In Chromium at 1280 × 900 using the Warm theme, start a preview from backup
#42, press Escape, and try to switch to backup #41. Before the fix, the first
request's dry-run result appeared under backup #41. After the fix the dialog
stayed on backup #42 through Escape and Tab, and its result appeared there.
Four PNG captures are available locally under
`.cache/session-313-restore-evidence/` for the PR description.

```bash
npm -w web exec -- vitest run src/pages/__tests__/Settings.test.tsx -t 'keeps the submitted Calibre restore'
```

## Settings shows rejected deletions

A rejected deletion of a database backup, Calibre backup record, or Calibre
library previously left the user at the same confirmation with no error.
The three dialogs now use one confirmation component. It shows the server's
reason, preserves the selected item while deletion is in flight, and clears
the old error when the user opens a new confirmation.

The table-driven test first failed to find an alert in all three dialogs.
It then passed rejection, reopen, retry, Escape during the request, and
successful removal for each route. A Chromium capture at 1280 × 900 with
the Warm theme shows the same rejected database-backup deletion before and
after the change. The PNGs are under `.cache/session-313-delete-evidence/`.

```bash
npm -w web exec -- vitest run src/pages/__tests__/Settings.test.tsx -t 'shows deletion failures'
```

Web lint, test type checking, all 1,642 web tests, the production build,
47 regular Chromium journeys, and `make agent-workflow-checks` passed.
The SQLite loan journey timed out when all browser journeys ran together
with two workers. All three SQLite journeys passed on one worker against
the same build.

## Backup history distinguishes failures from empty lists

A failed database or Calibre backup history request previously displayed the
empty-library message. Both histories now show a retryable error. If a refresh
fails while a history is visible, its last loaded records stay available.
After deleting the only record on the last page, Settings returns to the
last available page instead of displaying an empty-state message on the old
offset.

The four focused cases first failed for misleading empty states and for
remaining on offset 10 after deleting the eleventh backup. All four passed
after the fixes. Chromium captures of the same failed database history load
are under `.cache/session-313-history-evidence/`. The browser also retried
the failed request and displayed the loaded backup.

```bash
npm -w web exec -- vitest run src/pages/__tests__/Settings.test.tsx -t 'operator retry|returns to existing backups'
```

Web lint, test type checking, all 1,646 web tests, the production build,
and 47 regular Chromium journeys passed.

The Calibre backup status request also used a missing-configuration message
after a failed load. The focused test reproduced that state with a 503.
Settings now offers a status retry. After the retry loads the saved paths,
the status summary appears and Run Backup Now becomes available. The focused
test and Chromium reproduction passed. Comparable captures are under
`.cache/session-313-status-evidence/`.

## Settings follows Calibre backup job events

Settings previously missed Calibre job events. Its timer only ran while the
visible history page already contained a pending or running backup, so a
backup started by another tab or the scheduler could stay invisible on an
older page. Settings now subscribes to job events and refreshes the current
history page and status using the keys the backend publishes. The status
summary reflects the latest backup even when its row is on another page.

The focused test first found no job subscription. It now passes with an older
history page open and checks for a refetch on both the start and finish event.
In Chromium, a fixture job event previously left Run Backup Now enabled. The
same event now changes the button to Backup Running, then the completion event
re-enables it. Captures are under `.cache/session-313-live-backup-evidence/`.
An independent configuration test reproduced a stale source path after a
config event. Using the backend's configuration key refreshes that field.

## Review and hosted CI follow-up

The first hosted Windows backend run reached the OPDS access assertions and
then failed to remove the test's media directory. The stale-credential test
had opened a second local storage provider without closing it. The fixture
now closes that directory handle before the temporary directory is removed.
[Windows backend job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47185739791/job/144537063676)

The OPDS collection pagination contract now uses its own library and records
the starter collection before inserting the mixed-case fixtures. Adding
the starter collection made the original offset assertions fail on SQLite.
The baseline-relative assertions then passed on SQLite and PostgreSQL.
[Pagination review](https://github.com/Ambiguous-Interactive/lit-ledger/pull/339#discussion_r4792572819)

Review also found that Calibre's deletion confirmation described removing
snapshot files when the action removes the history entry. The corrected
confirmation was verified in Chromium. A deletion event now refreshes status
as well as history. Settings checks status every 30 seconds while a backup is
active so a missed completion event cannot keep the backup button disabled.

The timing report rejects a run or job page scan if the reported total
changes or an ID appears twice. Full-window mode validates run pagination
before requesting job data. Exactly 1,000 unique runs are accepted. A
reported larger window is rejected with guidance to choose a narrower date
range. Metrics include jobs through the sampled attempt, so a later retry
cannot change the sample's time or verdict. The overlapping, retry, and
boundary fixtures failed before the fixes and passed afterward. [GitHub workflow-run API](https://docs.github.com/en/rest/actions/workflow-runs#list-workflow-runs-for-a-workflow)

## Hosted selective retry

An explicit rerun of the Chromium job downloaded `frontend-dist-attempt-1`
by artifact ID `15765898776` and passed. The producer's original start and
finish timestamps were preserved in the second attempt. Its `CI Success`
also passed. [Chromium rerun](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47188109775/job/144655693927) · [Retry CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47188109775/job/144656808303)

The same hosted retry exposed another timing-report edge case. GitHub
returned 70 job records for 37 executions. Thirty-three records duplicated
the first attempt's jobs with a new ID and attempt number. They reused the
original name, timestamps, and conclusion. The old report counted 9,349
runner-seconds for 4,804 seconds of executions. The timing script now counts
reused execution records once while keeping genuine retries. In the expanded
47-run replay, this corrects the previous 3,544.9 runner-minutes to 3,319.6.
The green p50 and p95 remain 395.5 and 663 seconds.
