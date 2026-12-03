# Session 312 · Protect bulk cover writes and verify workspace dependencies

GitHub main matched local `dced308cecc1`. The required gate and its workflow
both succeeded. The GitHub connector supplied the commit and check results.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47012821660/job/143939541406)

## Bulk cover review

Bulk enrichment checks competing title and author matches before it writes a
cover. If edition evidence is ambiguous, open **Skipped** on the completed
job, then open the book and compare matches under **Enrich from External
Sources**. The fix reuses the existing review outcome. The cover comparison
uses the candidate that supplied the cover, including when another candidate
contributes longer author credits to the merged metadata. Recognized edition
suffixes still allow a comparison. [Issue #337](https://github.com/Ambiguous-Interactive/lit-ledger/issues/337)

The same 30-case SQLite holdout passed through `EnrichBookAndApply` on
main and the candidate, both with and without the supplied catalog dates.
Main recorded 15 review outcomes and wrote 11 covers, two from the wrong
work. The candidate recorded 17 review outcomes and wrote nine covers,
with zero wrong-work covers in the sample. The nine previously legitimate
writes still completed. Separate fixtures checked decoration, coauthor
disambiguation, and the actual source of the winning cover. The rechecks
also verified that combined edition labels preserve numbered installments
and comic runs.

The cold review reproduced a wrong cover write when the rival title used
a hardcover or large-print edition label. It also reproduced a spurious
review when two JPEG references differed only by a named anchor. The
regression tests cover format labels and `2nd ed.`, and verify that named
raster anchors compare alike while crop parameters and SVG anchors remain
distinct. [W3C Media Fragments URI](https://www.w3.org/TR/media-frags/#naming-syntax)

## Dependency and CI verification

The frontend dependency guard checks the installed tree from the workspace
root. Mobile export analysis uses the native TypeScript 7 API, which removes
the root TypeScript 6 dependency. The web linter still uses the TypeScript 6
JavaScript API. The JSX accessibility plugin uses the workspace's ESLint 10
with a version-scoped peer override. [CI extraction #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126) · [TypeScript #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124) · [Workspace updates #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334)

The required CI job can reproduce Expo compatibility from a checkout with
`node scripts/check-expo-sdk-dependencies.mjs`. The offline bundle missed
Expo's published TypeScript range. Expo's online CLI also accepted an
incompatible React Native install when its server response omitted the React
Native version. The repository command separates dependency mismatches from
missing or incomplete SDK data. [Expo compatibility #336](https://github.com/Ambiguous-Interactive/lit-ledger/issues/336)

Lucide React moved from 1.86.0 to 1.87.0. The production book-detail captures
from Chromium matched byte for byte at 1280 by 900. Seven of the 92 Lucide
imports emitted different SVG markup and received side-by-side captures in
the PR. [Lucide 1.87.0 release](https://github.com/lucide-icons/lucide/releases/tag/1.87.0)

## Outstanding dependency constraints

The pinned npm 12.2.3 still exits with `EALLOWREMOTE` on an unrestricted
lockfile-only update when resolving Tailwind's registry tarball that bundles
WASM dependencies. A targeted install refreshed Lucide without changing any
other runtime package versions. The clean install and npm audit completed
with zero vulnerabilities. The Go proxy showed no updates for modules used
by the Linux FTS5 build and test graph.

The only remaining direct npm version gaps are mobile React and React DOM
19.3.0 versus 19.3.1 and the mobile and web TypeScript API 6.0.3 versus 7.0.2.
Current Expo SDK 58 metadata requires the mobile pins, and the current
TypeScript ESLint parser accepts TypeScript versions below 6.1. Both open
Dependabot revisions failed hosted CI. [Expo React tracking #318](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318) · [Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47021617332) · [Dependabot #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47020348848)

The pinned Node 26, npm, Corepack, and Go versions match their current
upstream versions. The checked public Actions refs and pinned release SHAs
resolve to their current releases. The Docker Hub Calibre, Ollama, Grafana,
and Alpine digests match upstream `latest`. The Node, Go, and Postgres
Alpine image tags match the checked current digests. The dev container base
matches the latest tag for the Go 1.27 Bookworm line. Both dev container
feature tags match their locked digests.

## Local checks

The clean install passed the workspace dependency guards on Linux ARM64
with glibc and with musl dependency selection. The web production build
passed asset verification. All 1,639 web tests, 37 mobile tests, 47 regular
Chromium tests, and three SQLite persistence journeys passed. Mobile
typechecking and Android and iOS Hermes exports succeeded. npm audit
and govulncheck reported zero findings.

An isolated PostgreSQL 15 instance passed the migration, repository, and
service contracts. The workflow tests exercise the installed Expo packages
and distinguish an unavailable or partial matrix from a confirmed mismatch.
The real CLI test with React Native 0.1.0 returned exit 2 when the matrix
omitted the requirement and exit 1 when the full matrix identified 0.88.1.

## CI timing follow-up

The latest 20 distinct green PRs in the sample ran from December 1 at
19:14 UTC through December 3 at 02:40 UTC. GitHub job records covering all
attempts gave a 6m36s median and an 11m03s p95 from workflow creation to
`CI Success`. The p95 remains 6m03s over the five-minute target. First
failure p95 was 5m51s. The window included 25 successful, 17 failed, and
four canceled runs and used 3,468 runner-minutes, including retries.
Windows backend shards finished last on 10 green PRs. The Linux backend
test finished last on five, including four of the latest seven green PRs.
[Five-minute gate issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

Five warm runs of the real pre-push hook on Linux ARM64, using the session
branch's full diff against main, had a 0.022s median and 0.037s maximum.
[CI and Git hook timing issue #123](https://github.com/Ambiguous-Interactive/lit-ledger/issues/123)
