# Session 241 · Edition review and reading history

The GitHub connector confirmed that [PR #235](https://github.com/Ambiguous-Interactive/lit-ledger/pull/235)
landed on main at `50aec84` and closed #232 and #234.
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45528981400/job/138921194143).
The local checkout contained the same tree. The signed commit from GitHub
reproduced the exact object ID, so the working branch could start there
despite the unavailable SSH transport.

Dependabot [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) remained
red. Web and mobile builds already use TypeScript 7.0.2 through the native
compiler alias. Root tools and web lint still use TypeScript 6.0.3.
Web has React and React DOM 19.3.1 and mobile uses React 19.3.0.
The web-only proposal changed its manifest to TypeScript 7 without a
matching lockfile update. Neither proposal was incorporated.

## Bulk edition review

Before the change, the focused service test showed that the default bulk path
filled descriptions even when the selected work differed by a meaningful title
symbol, the selected edition conflicted with a catalog date, or candidates
named different ISBNs. After the change, those books keep their catalog fields
and the job records a Skipped row with the manual review reason. A provider
that verifies the catalog ISBN still allows adjacent-year metadata variation.
An already complete book still refreshes its cached cover on a no-op apply.
Hosted review reproduced a false conflict between `Batman #1` and
`Batman 1`. Numeric issue markers now compare as the same title with either
spacing, so a verified ISBN remains eligible. Different ISBNs still send
those comparable titles to review, and C++ and C# still conflict.

```bash
go test -tags fts5 ./internal/metadata ./internal/services \
  -run 'TestBulkEdition|TestBulkEnrichmentEditionReview|TestApplyMergedToBook|TestEnrichmentJobService_EditionReview' -count=1
```

The [seven-case provider holdout](../docs/metadata-matching-evaluation.md#edition-review-on-real-records)
compares the current floor with and without explicit review. Four risky
edition selections and one correct ISBN-less match move to review.
One ISBN-less match and the verified-ISBN match remain eligible.
Provider records with identical visible evidence can still be ambiguous.
[Follow-up #237](https://github.com/Ambiguous-Interactive/lit-ledger/issues/237)

## Reading history transfer

StoryGraph's [official import template](https://thestorygraph.freshdesk.com/support/solutions/articles/79000146300-bulk-import-template)
supports a Goodreads CSV for data from other libraries. Its
[public API is on the long-term roadmap](https://roadmap.thestorygraph.com/features/posts/an-api).
In Lit Ledger, a reader can open Import / Export and download a StoryGraph
CSV with their reading statuses, reviews, and ratings for books marked read.
The file includes books from their currently accessible libraries and stays
on the device until the reader chooses to upload it. An unread book's rating
exports as zero per the template. A valid ISBN-10 and its corresponding
ISBN-13 resolve to the same edition. Conflicting identifiers leave the
edition column empty.

```bash
go test -tags fts5 ./internal/api -run '^TestStoryGraphReadingHistoryExport$' -count=1
go test -race -tags fts5 ./internal/db -run '^TestReadingStatusRepositoryContract$' -count=1
npm run test --workspace web -- src/pages/__tests__/ImportExport.test.tsx
npm run check:api-client
```

Before the change, the authenticated export request returned 404 and Import /
Export had no StoryGraph download. The API test checks the official header,
dates, CSV escaping, peer isolation, and a library after access is revoked.
The web test exercises the button and bearer-authenticated download. The
file shape was checked locally against StoryGraph's published template.
A production frontend build embedded in the Go server served a disposable
SQLite account. In Chromium at 390 and 1,440 pixels, the keyboard activated
the download and saved the expected filename and seeded reading entry.

Captured before and after PNGs at matching desktop and mobile viewports and
a PNG of the pending export. The PR description embeds the two comparisons
from commit `587effe2a644c44b1e6c720718212aea263c3155` on the separate
`pr-visual-evidence` branch. GitHub returned both files with the same blob
hashes as the local captures. Repository guidance accepts either GitHub
attachments or same-repository images that render inline in the description.
[PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238)

## KOReader progress protocol

A receiver recorded four PUTs from the official KOReader v2026.07.1
Linux ARM64 build's `KOSyncClient` and `KOSyncQueue`. The first push sent
position 20 percent, then position 80 percent. Draining the first position
from the offline queue and deliberately returning to 20 percent produced
the same route, headers, and JSON as the first push. The queue's local
`queued_at` value never reached the receiver. The wire request fields were
document, progress, percentage, device, device_id, and optional metadata.
A replay-safe client must keep an update's identity when retrying so the
service can recognize both a retry and a fresh backward move.
The bundled binary's Content matching mode uses a partial MD5; Filename
matching hashes the basename. Asset-version matching and the two-client
resume acceptance test remain in [#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
[KOReader client and queue source](https://github.com/koreader/koreader/tree/v2026.07.1/plugins/kosync.koplugin)

## PR gate rollout

The exact rollout cutoff for [#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)
was `2026-11-23T03:11:23Z`. A connector snapshot through
`2026-11-25T02:05:30Z` provided the run, attempt, job, step, and PR
association records. The checked-in `scripts/ci_timings.py` measurement
and distinct-PR selection ran against those records, including dependency
PRs and reruns.

```bash
python3 scripts/ci_timings.py --repo Ambiguous-Interactive/lit-ledger \
  --since 2026-11-23T03:11:23Z --until 2026-11-25T02:05:30Z \
  --samples 37 --nightly-workflow ci-nightly-race.yml
```

| Creation-to-gate measure             |     Prior 20 |  Latest 20 | All 37 green PRs |
| ------------------------------------ | -----------: | ---------: | ---------------: |
| Median                               |       16m29s |      5m00s |            4m59s |
| p95                                  |       19m48s |      6m05s |            6m05s |
| p95 initial queue                    |          22s |         7s |               7s |
| Successful / failed / cancelled runs | 37 / 71 / 37 | 27 / 1 / 0 |       49 / 5 / 0 |
| p95 time to first failure            |       16m58s |     30m07s |           30m07s |
| Unweighted runner-minutes            |     9,043.60 |   1,999.68 |         3,713.90 |

First-failure latency uses the first failed step or job of each run with
a recorded failure, including the first attempt of a successful rerun.
The windows contain different numbers of completed runs and span different
amounts of time. There was one extra attempt in the new cohort.

Ubuntu frontend testing was last before the gate in 18/37 first-selected
green runs. Three-way backend vet and lint had a 3m09s p95 from creation
until all three finished and a 7m41s p95 of combined runner time. The
previous sequential candidate's backend lint completed after 6m02s.
The shell, backend and launcher reliability groups had completion p95s
of 4m37s, 3m15s and 3m18s. They finished within 3m35s on the first
split-group candidate. The remaining p95 gap is 65 seconds. The Ubuntu
frontend job alone has a 5m20s completion p95. The Ubuntu backend job has
a 5m02s completion p95, so shortening frontend alone cannot establish the
five-minute target. Sharding their workload while keeping all shards in
the gate can reduce latency and increases setup runner-minutes. Moving any
of that coverage to the nightly increases merge-to-detection time.
[Pre-rollout baseline](session-204-iteration-loop.md)

Both scheduled full Windows ARM64 recovery jobs passed, in 23m07s with
a cold npm cache and 17m38s with a restored cache. Their temporary-directory
logs recorded the initial extraction at about ten and seven minutes,
production cleanup at 89 and 58 seconds, reinstall at about nine and seven
minutes, and the success marker to job-step completion at roughly 1m46s
and 1m09s. Checkout took 12 and 15 seconds. The Vite and internal
fixture-checkout phases were combined with neighboring steps in the logs.
The same-lockfile experiment comparing system temporary storage with the
runner workspace remains open.
[November 23 job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45138625722/job/137570847245) ·
[November 24 job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45355789758/job/138313140644)
