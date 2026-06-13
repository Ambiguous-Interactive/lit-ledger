# Session 087 — Activity Feed Library-Audience Filter (last Phase 6 service-layer gap)

## Summary

Closed the final cross-library leak in Phase 6: the `/api/activity` snapshot
and its `/api/activity/stream` SSE feed previously aggregated every in-flight
job and were classified `authenticated`, so **any signed-in user** could see the
active enrichment job's id + book counts (and calibre sync / mega backup / dep
activity) regardless of library — undercutting the existence-hiding shipped for
the six `/api/enrichment/jobs/*` routes in session 086.

`ActivityService.List` / `Subscribe` now take an `*AuthPrincipal` and apply a
per-entry audience filter that mirrors the per-resource gates on the underlying
routes:

- **Enrichment jobs** are visible only to a `library_admin` of the job's owning
  library (instance admins see every library).
- **Calibre sync, mega backup, and dependency lifecycle** are instance-scoped
  operator activity with no per-library dimension → instance-admin-only.
- **Unauthenticated** callers are rejected (401); any frame whose owning library
  cannot be resolved fails **closed**.

With this slice, every Phase 6 service-layer authorization surface is
principal-aware. Three Phase 6 PLAN items flip to `[x]`.

## PLAN items advanced / completed

Phase 6 — Library Membership Authorization:

- [x] **Membership-filter the `ActivityService` aggregation** (`/api/activity`
  and its SSE stream). — completed this session.
- [x] **Make authorization service-level, not only handler-level.** — was
  blocked solely on `ActivityService`; now done.
- [x] **Ensure list endpoints never fetch all rows then filter in memory for
  security-sensitive resources.** — `ActivityService` was the open surface; it
  is the one intentional in-memory exception (an unpaginated, bounded snapshot
  of the handful of in-flight jobs, not a row-backed list), documented as such.

Remaining open Phase 6 items (unchanged, deferred): notification Create-time
fan-out audience targeting; enrichment-dialog `libraryId` UI parity.

## What changed

### Service layer
- **`internal/services/activity_service.go`**
  - `activityEnrichmentRepo` gains `GetJob(ctx, id)` (resolves a job by id
    regardless of lifecycle state, so a terminal `completed` frame for a
    just-finished job still resolves its library — `GetActiveJob` returns nil
    once a job leaves the active set).
  - `List(ctx, principal)`: nil principal → empty; enrichment entry appended
    only when `principal.IsLibraryAdminOf(job.LibraryID)`; calibre / backup /
    deps sections gated behind `principal.InstanceAdmin`. `fetchEnrichment` now
    also returns the owning library id.
  - `Subscribe(ctx, principal)`: the drain goroutine filters every projected
    frame through the new `entryVisibleTo`, with a goroutine-local
    `libraryByJobID` cache (immutable job→library mapping; one map per
    subscriber, no locking) so a burst of per-book progress frames costs at most
    one `GetJob` lookup.
  - New `entryVisibleTo` (instance-admin short-circuit → enrichment library
    check → instance-scoped default deny) and `resolveEnrichmentLibrary`
    (cache-through, fails closed on parse error / missing job / lookup error).

### API layer
- **`internal/api/activity.go`** — `List` and `Stream` resolve the principal via
  `requireAuthenticatedPrincipal` and thread it into the service. The stream's
  auth check runs **before** any SSE header/byte is written (clean JSON 401 for
  unauthenticated callers, never a half-opened stream), and the initial snapshot
  reuses the same filtered `List`.

### Docs
- **`docs/permissions/route-classification.yaml`** — `/api/activity` +
  `/api/activity/stream` rationales rewritten to state the implemented audience
  policy (classification stays `authenticated`; the filter is service-level).
- **`docs/permissions/permission-matrix.yaml`** — `library.view_observability`
  clarified: instance-scoped Calibre sync / mega backups / dependency lifecycle
  are excluded from the per-library feed and gated by instance admin.
- **`CHANGELOG.md`** — `[Unreleased] → Added` entry.

### Tests
- **`internal/services/activity_service_test.go`**
  - `TestActivityService_List_EnrichmentLibraryAudience` — 5-case matrix
    (instance admin, owning-library admin, other-library admin, owning-library
    *reader*, nil) pinning the enrichment library gate.
  - `TestActivityService_List_InstanceScopedKindsAdminOnly` — calibre + backup
    visible to instance admin (exactly 2), zero for a default-library admin.
  - `TestActivityService_Subscribe_FiltersByAudience` — **timing-free**: the
    eventbus is a single FIFO producer drained by one goroutine, so publishing
    drop-frames *before* a frame the principal may see (a "sentinel") makes
    "sentinel arrives first" a deterministic proof that the earlier frames were
    dropped — no wall-clock window for the security assertion (the only timeout
    is a 2s read-deadline hang-guard).
  - Multi-job fake (`GetActiveJob` ← `job`, `GetJob` ← `jobs` map) + role helpers.
- **`internal/api/activity_test.go`**
  - `TestActivityList_RejectsUnauthenticated` (401 when no principal attached).
  - `TestActivityList_HidesCrossLibraryEnrichmentJob` (owning-library admin sees
    exactly the job; other-library admin gets an empty list).
  - `newActivityTestServer` now injects a principal the way the production route
    auth middleware would; existing tests pass an instance-admin principal.

## Sub-agent adversarial review loop

Followed implement → adversarial-review → fix → re-review to consensus.

- **Round 1 — two parallel adversarial reviewers** (security/authorization and
  correctness/regression/test-quality). Both **SHIP**. Security traced every
  attack surface (nil principal, cross-library enrichment, resolve failure
  modes, instance-scoped kinds, `schedule`/unknown types, snapshot-vs-stream
  parity, other callers) — no exploitable findings. Correctness mutation-tested
  every new assertion (each kills its guard), confirmed cache correctness under
  `-race`, no signature-change regressions, and that the instance-scoped
  behavior change is the intended Phase 6 policy. Two **non-blocking NITs**:
  (1) make the stream negative-path test fully deterministic; (2) clarify the
  `permission-matrix` wording re: instance-scoped activity.
- **Fix pass** — applied both: rewrote the Subscribe test with a publish-order
  sentinel (multi-job fake) so neither negative path relies on a timing window;
  clarified `permission-matrix.yaml`.
- **Round 2 — final consensus reviewer** — re-verified determinism, no dead
  code/new issues, doc accuracy, and CHANGELOG/PLAN accuracy. Verdict:
  **SHIP (110/100, zero issues)**.

## Verification (all green; SQLite local, Postgres CI-only)
- `go build -tags fts5 ./...` — clean.
- `go vet -tags fts5 ./internal/services/ ./internal/api/` — clean.
- `gofmt -l` on all touched files — clean.
- `go test -tags fts5 ./internal/services/ ./internal/api/` (full packages) —
  PASS. Activity service tests also pass under `-race`.
- `node scripts/check-permission-matrix.mjs` — ok.
- `go test ... -run 'TestRouteClassification|TestPermissionMatrix'` — PASS.
- `make lint-plan-checkboxes` — `PLAN.md ok (0 warnings)`.
- `make changelog-check` — satisfied (`[Unreleased]` entry present).

## Notes / deferred
- **Changes are uncommitted** (standing convention — the user commits).
- **`schedule` sub-resource on the stream** is instance-admin-only (hits the
  `entryVisibleTo` default-deny), although its CRUD routes are
  `admin_scope: library`. This **fails closed** (a library_admin loses
  visibility of their own schedule frames on the activity stream; they are never
  emitted by `List` anyway), so it is safe — flagged only as a possible future
  product-intent refinement if schedule activity should reach library admins.
- **`/api/events`** (the raw universal SSE bus, separate from `/api/activity`)
  is still classified `authenticated` and `route-classification.yaml` still
  notes it "must filter the stream." That is a distinct, broader follow-up
  outside this PLAN item's scope — not addressed here.
- Phase 6's two remaining open items (notification fan-out audience targeting,
  enrichment-dialog `libraryId` web parity) are untouched and still deferred.
