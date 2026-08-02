# Session 190: Authenticated Media And Per-Book Calibre Library Roots

## Scope

- Closed issue #74 ("Download functionality is broken"). It turned out to be
  two independent defects, either of which alone breaks a download link.
- Swept the whole frontend for the same class of problem and put a
  build-failing guard on it.
- Incorporated four of the six open dependency PRs plus two thirds of a fifth.

## The Reported Bug Had Two Causes

### 1. Browser-initiated requests to authenticated routes

Every `/api/**` route outside the small public auth set requires
`Authorization: Bearer <token>` (`routeRequiresBearerSession`, rule 38). The
download links were `<a href>` and covers were `<img src>` — requests the
**browser** issues, which cannot carry that header.

- book format downloads answered 401 — the reported symptom exactly
- covers 401'd and degraded **silently** to generated art, so nobody filed it
- the same shape was live on backup downloads and the JSON/CSV exports

Why no test caught it: `internal/api/api_test.go`'s
`installDefaultAuthHeaderMiddlewareForTest` injects a bearer header into every
`/api/` request that lacks one, so the browser case is unrepresentable in the
API suite. `books_authz_test.go` always passes `bearer(alice.Token)`. The
harness made the bug invisible.

Fix: `web/src/lib/authed-media.ts` (+ `useAuthedMediaUrl`) fetches through the
bearer path and hands the browser a `blob:` URL. `fetchApiResponse` was
extracted from `fetchApi` so the 401-refresh interceptor has exactly one
implementation rather than a copy for binary callers.

### 2. Calibre library roots were instance-wide, not per book

`book_formats.relative_path` is relative to the library its book synced from
(only `CalibreSyncService` writes those rows), and the row does not record
which library. `resolveLibraryRoot` returned the **first active** library for
every book.

Reverting just the resolver reproduces both halves:

```text
cover status = 404, want 200
download status = 200, want 404. body=first library epub   <-- wrong library
```

The second line is the one worth noting: this was not only a 404 bug. Where two
libraries share a relative layout, the endpoint served **the other library's
file**. Fixed via `CalibreRepository.ListLibraryRootsForBook` (active libraries
the book is actually mapped to, deduped, library-id order). The handler probes
them in order and `resolveSafeLibraryFile` still enforces containment per root,
so probing several roots does not widen the path-safety boundary.

## Changes

### Frontend

- `lib/authed-media.ts` — `fetchMediaObjectUrl`, `downloadMediaFile`,
  `filenameFromContentDisposition` (RFC 5987 extended form, quoted, and bare
  forms; path separators stripped).
- `hooks/useAuthedMediaUrl.ts` — blob lifecycle with revoke-on-unmount and
  revoke-on-path-change, result keyed by the path it belongs to so a stale
  result can never paint the previous book's cover.
- `components/DownloadFormatButton.tsx` — shared by both BookDetail call sites.
- `pages/Settings.tsx`, `pages/ImportExport.tsx` — backup download and
  JSON/CSV exports moved off `<a href download>`.
- `__tests__/no-browser-initiated-api-requests.test.ts` — fails the build on any
  `src` / `href` / `window.open` aimed at `/api/`, with self-checks for each
  detected shape and each non-offending shape.

### Backend

- `CalibreRepository.ListLibraryRootsForBook`.
- `internal/api/calibre_library_roots.go` — the canonical resolver, extracted
  from the router closure so it is unit-testable.
- `BookHandler.openBookLibraryFile` + `logMediaMiss` — media misses now log
  which of the six branches refused while the 404 body stays opaque (rule 15).

## Red-Green

- Backend: reverted the resolver in place and confirmed the new API tests fail
  with the reported symptom (above), then restored and confirmed green.
- Frontend: the contract test's self-check asserts detection of the six exact
  shapes that were in production before this session.
- `filenameFromContentDisposition` was written test-first and the first run
  found two real parser bugs: a quoted filename that sanitizes to nothing
  (`filename=".."`, `filename=""`) fell through to the bare-form branch, which
  re-matched the same parameter and captured the quote characters as part of
  the name. The branches are now exclusive.

## Reviewer Feedback (Cursor Bugbot, 4 findings)

Three were real and are fixed in `159c74c`.

- **External covers fail under fetch (High)** — correct, and the one I would
  have shipped broken. The cover endpoint 302s to a remote `coverImageUrl`;
  `fetch` follows the redirect and must _read_ a cross-origin body, which needs
  CORS headers cover CDNs do not send. A browser `<img>` never needed CORS.
  Remote covers now load directly through `externalCoverUrlFor`, mirroring the
  server's own validation (explicit http/https scheme, non-empty host), so
  scheme-relative, path-only, opaque, `javascript:`, and `data:` forms still
  never reach the DOM. Network exposure is unchanged — the redirect sent the
  browser to that same host — and the image now carries
  `referrerPolicy="no-referrer"`, which the redirect path did not.
- **Error path serves wrong library (High)** — correct. The unmapped-book
  fallback also caught the _error_ return, so a transient DB error on a mapped
  book could resolve against an unrelated library. A failed lookup now resolves
  nothing and the caller answers 404.
- **Export failures stay silent (Medium)** — correct. Now surfaced via `Banner`.
- **Agent goal file committed (Low)** — declined. `GOAL.md` is the owner's own
  commit (`aa37250`), already on the local `main` this branch was cut from.

Copilot could not review: the requesting account is over its quota.

### Second round: inactive mappings resolved to the wrong library

A later Bugbot pass caught the same defect class surviving in the fallback, and
it was right. `ListLibraryRootsForBook` filtered `cl.is_active = 1` in SQL, so a
book mapped ONLY to deactivated libraries returned an empty slice —
indistinguishable from a book that was never Calibre-synced. The resolver then
took the unmapped-book path and fell back to the first active library.

The first fix's own commit message asserted the fallback "only ever applies to
rows the sync did not create, so it cannot reintroduce the wrong-library
resolution it replaces." That was wrong: deactivating a library moves a mapped
book into the fallback without deleting a single mapping row. Reproduced before
fixing —

```text
download status = 200, want 404. body=first library epub
```

— i.e. the endpoint served bytes from a library the book is not mapped to,
exactly the original bug in a different disguise.

The signal the resolver needed did not exist in the return type, so the fix is
in the shape rather than a condition: `ListLibraryRootsForBook` now returns
`db.BookLibraryRoots{ActiveRoots, Mapped}`, dropping the `is_active` filter from
the WHERE clause and partitioning in Go. "No active roots" and "not a Calibre
book" are opposite cases and an empty slice alone cannot tell them apart. Only a
book with no mapping row at all reaches the first-active-library fallback.

Lesson worth keeping: the first fix narrowed the fallback for the failure mode
it was shown (a lookup error) instead of asking what else could produce an empty
result. A filter applied in SQL erases the distinction the caller needs; push it
to the boundary that has to make the decision.

Residual, deliberately unchanged: a book whose mapping rows were deleted while
its `book_formats` rows survive still reaches the fallback. That is the
pre-existing behaviour for non-Calibre sources and narrowing it further is a
behaviour change beyond this fix.

## Dependency Incorporation

Aggregated into this session's PR rather than stacked, per GOAL.md.

| PR   | Change                          | Disposition                      |
| ---- | ------------------------------- | -------------------------------- |
| #89  | devcontainer node feature 2.1.0 | incorporated                     |
| #118 | GitHub Actions v7 (5 actions)   | incorporated                     |
| #131 | Go modules (5)                  | incorporated                     |
| #130 | Ollama 0.32.5, OTel LGTM 0.29.2 | re-done by hand (rule 28)        |
| #117 | npm-web dev deps (3)            | 2 of 3 incorporated; TS7 blocked |
| #120 | npm root (36)                   | left alone; TS7 blocked (#124)   |

#130 is red by construction, not by accident: Dependabot only edits the two
compose files its watcher owns, but rule 28 needs all eight Ollama anchors to
move together. Docker Hub was probed before the bump (both tags HTTP 200), then
all anchors moved and `TestImageTagConsistency` / `make check-dep-images` /
`dep-state-init.test.sh` re-run. This recurs on every dep-image bump (#128).

#117 and #120 are both blocked by the same thing: TypeScript 7's npm package is
the Go-native rewrite exposing three symbols, so the compiler API the
source-parsing contract tests use is gone (#124). Landed the two bumps in #117
that are independent of it.

## Verification

- `go test ./...` — pass (full backend, post module bump)
- `make lint-backend` with an empty `GOLANGCI_LINT_CACHE` — 0 issues
- `bash scripts/run-govulncheck.sh` — 0 unsuppressed
- web suite — 185 files, 1484 tests pass
- `npm run lint --workspace web` (`--max-warnings=0`) — pass
- `npx tsc --noEmit` for both the app and e2e projects — pass
- `npx playwright test --project=chromium` — 30/30
- `make lint-workflows`, `scripts/workflow-contracts.test.sh`,
  `scripts/check-ci-workflow-guards.mjs`,
  `scripts/devcontainer-contracts.test.sh` — pass
- `TestImageTagConsistency`, `make check-dep-images`,
  `scripts/dep-state-init.test.sh` — pass

### Local e2e needs a build first

`npx playwright test` failed 27 of 30 on a clean checkout before any of this
session's changes — theme tokens resolved empty because the served `web/dist`
was stale. CI runs `npm run build --workspace web` before Playwright; locally
that step is manual. This is the practical cost of the tracked-`dist` situation
in #129: `web/dist/index.html` is committed while its hashed assets are not.
Ruled out as a regression by reproducing it on a stashed tree.

## Follow-ups

- Covers now fetch eagerly instead of relying on `<img loading="lazy">` for the
  library-file case. Page sizes are bounded and the response keeps
  `Cache-Control: private, max-age=3600`, so an IntersectionObserver layer was
  judged more machinery than the cost warrants. A signed short-lived media URL
  would restore native lazy-loading and browser caching for that case, but it
  changes the auth boundary — owner decision, flagged on the PR.
- `GO-2026-5668`'s suppression `review_by` is still overdue (now 3 days) and
  needs an owner decision. `GO-2026-4883` / `GO-2026-4887` come due 2026-08-01.
- #124 (TypeScript 7) blocks two dependency PRs; it is the highest-leverage
  dependency item left.
- Settings section bodies still render legacy layouts (Phase 6.5 sub-item), and
  screenshot-baseline visual regression remains an open Phase 6.6 item.
