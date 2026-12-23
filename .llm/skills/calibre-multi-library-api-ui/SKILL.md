---
name: "calibre-multi-library-api-ui"
description: "Calibre multi-library API and UI conventions: ListResponse[T] envelopes, schedule CRUD status codes (201/409/404/204) and kind validation, overlap/history endpoints, camelCase wire format with apierr.Error, /calibre/* page structure and legacy history redirect, React Query invalidation keys, calibre_enabled gating, and the non-negotiable schema/dedup/hasher/scheduler/API test coverage. Use when changing /api/calibre/** handlers or /calibre/* pages."
metadata:
  trigger: "calibre API, ListResponse, schedule CRUD, overlap endpoint, calibre UI, React Query invalidation, calibre_enabled, rapid property tests, FuzzHasher, comprehensive-testing"
  category: "feature"
---

# Skill: Calibre Multi-Library — API, UI & Testing

Child of [calibre-multi-library](SKILL.md); the do-not-regress
checklist lives in the parent.

## API Conventions

- All list endpoints return `ListResponse[T]` with a populated `meta`
  (`total`, `limit`, `offset`). Do not return bare arrays or ad-hoc
  `{"data": ...}` envelopes.
- Schedule CRUD:
  - `GET    /api/calibre/libraries/:libraryId/schedules`
  - `POST   /api/calibre/libraries/:libraryId/schedules` — 201 on
    create, 409 if a schedule already exists for that `(libraryId, kind)`.
    `kind` is supplied in the JSON body (validated against `sync` /
    `backup`).
  - `PUT    /api/calibre/libraries/:libraryId/schedules/:kind` — 200 on
    update, 404 if missing. `kind` is supplied as a path parameter and
    validated server-side.
  - `DELETE /api/calibre/libraries/:libraryId/schedules/:id` — 204 on
    success, 404 if the schedule ID exists but does not belong to the
    library (ownership check)
  - `kind` is `sync` or `backup`; reject anything else with 400. For
    `POST`, validate the value parsed out of the JSON body; for `PUT`,
    validate the path parameter.
- Overlap / history:
  - `GET /api/calibre/overlap`
  - `GET /api/calibre/books/:id/presence`
  - `GET /api/calibre/books/:id/versions`
- Wire format: camelCase JSON. Nullable DB columns map to Go pointer
  types (`*string`, `*int64`), serialized as `null`, not `""`/`0`.
- Error shape: the shared `apierr.Error` envelope with `code`,
  `message`, and optional `details`. Do not return plain strings.

## UI Conventions

- Pages live under `/calibre/*`:
  - `/calibre/libraries` — dashboard (grid/list toggle)
  - `/calibre/libraries/:id` — tabs: Overview | Books | Schedule |
    Backup | History
  - `/calibre/overlap` — overlap matrix + shared-books table
- Per-book presence timeline + hash list surfaces as an in-page dialog
  opened from `/books/:id` (BookDetail → Calibre History). The legacy
  `/calibre/books/:id/history` route survives as a 1-hop redirect to
  `/books/:id?history=open` so old bookmarks still land on the dialog.
  Internal links should target the query-string form directly; do not
  route through the legacy path.
- Any path input reuses
  `web/src/components/filesystem/PathInputWithBrowser.tsx`. Never roll
  a plain `<input type="text">` for a filesystem path. See
  [ui-path-inputs](../ui-path-inputs/SKILL.md).
- `ListResponse<T>` is unwrapped via `.data` in the API client. UI code
  must not inline raw `fetch` results.
- React Query cache keys on mutation must invalidate:
  - `["calibre-library", id]`
  - `["calibre-libraries"]`
  - `["calibre-schedules", id]`
  - `["calibre-overlap"]` when sync state changes
- Calibre nav entries are gated on `calibre_enabled` — read via
  `getConfig('calibre_enabled')` inside a React Query using key
  `['config', 'calibre_enabled']` (see
  `web/src/components/Layout.tsx`), never hardcode.

## Testing Requirements

Schema, dedup, hasher, scheduler, and API each have non-negotiable
coverage. See [comprehensive-testing](../comprehensive-testing/SKILL.md) for
the full 7-tier rubric.

- **Schema**: every new `CHECK` gets a companion test that inserts a
  rejected row and asserts `sqlite3.ErrConstraintCheck`.
- **Overlap / dedup logic**: property tests (using `pgregory.net/rapid`)
  for:
  - Symmetry: `overlap(A, B) == overlap(B, A)`
  - Transitivity of hash identity
  - Determinism: two runs on the same presence set produce the same
    overlap rows and the same ordering
- **Hasher**: `FuzzHasher` cross-checks `calibre.Hasher` against
  `sha256.Sum256` for arbitrary byte streams. Fuzz target asserts hash
  format and idempotence.
- **Scheduler**: tests for panic recovery (handler panics →
  `last_status='failure'`), clock-skew clamp (inject a fake clock that
  steps backward), and concurrent reload (two `Start` calls must not
  double-schedule).
- **API handlers**: each endpoint covers positive (200/201/204),
  validation (400), missing (404), conflict where applicable (409), and
  `ListResponse` shape assertion for list endpoints.

## Related Skills

- [calibre-multi-library](SKILL.md) — parent skill: overview and
  do-not-regress checklist.
- [calibre-multi-library-scheduling](../calibre-multi-library-scheduling/SKILL.md) —
  the scheduler behavior these API and test rules cover.
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — 7-tier coverage.
