# Skill: Calibre Multi-Library

<!-- trigger: calibre-multi-library, calibre-overlap, calibre-presence, calibre-tombstone, calibre-schedule, file-hash | Invariants for Calibre multi-library identity, presence/tombstone history, per-library scheduling, and hashing | Feature -->

**Trigger**: When touching any Calibre multi-library code — identity
(`file_hash`, ISBN), presence snapshots, tombstones, the overlap view,
per-library schedules, or the `/calibre/*` UI.

See [ADR 0001: Calibre multi-library identity and history model](../../docs/adr/0001-calibre-identity-model.md).

---

## When to Use

- Modifying `internal/calibre/` (reader, writer, mapper, watcher, hasher)
- Modifying `internal/services/calibre_sync_service.go`,
  `internal/services/overlap_service.go`, or
  `internal/services/scheduler_service.go`
- Changing migrations 013/014/015 or any table/view they define
- Changing `/api/calibre/**` handlers
- Changing `/calibre/*` web pages or their API client wrappers

## When NOT to Use

- Base Calibre read/write plumbing without multi-library impact — prefer
  [calibre-integration](./calibre-integration.md)
- Pure lit-ledger domain changes that never touch Calibre tables

---

## Identity Rules

Two layered identities. Do not collapse them.

1. **Version identity — SHA-256 of file bytes.**
   - Canonical form: lowercase 64 hex chars. No `0x` prefix. No uppercase.
   - Stored in `digital_files.file_hash` (`NULL` allowed). The partial unique
     index applies to unscoped legacy rows. Distinct source copies can share a digest.
   - On write, validate with `db.IsCanonicalSHA256Hex` or rely on the
     migration 013 BEFORE INSERT/UPDATE triggers (equivalent to CHECK;
     SQLite cannot add a CHECK to an existing column, see the migration
     header for why triggers were used). Never bypass both.
   - Two files with the same hash are the same exact bytes — therefore
     the same version.
2. **Book identity — validated ISBN, file digest, or source coordinates.**
   - Keep established mappings on repeat sync. For a new mapping, a validated
     ISBN or an unambiguous verified file digest can identify the catalog
     book within the owner library when known publication years are compatible.
     A first evidence match can fill missing author and tag links. An
     unreadable identifier lookup leaves file and source evidence available.
   - Bind each imported source to its book independently of work-key matching.
     Hash the registered root, source row ID, and source UUID. When the UUID
     is missing, include the observed title, credits, and publication date.
   - Retain trusted UUID bindings when removing a registration. Reconnecting
     a source restores its mapping and downloads while preserving catalog
     metadata and reader state. Digest keys group identical files across roots,
     and verified digests from completed observations can identify copies imported under older keys.
   - Keep the owner publication lock through the terminal sync-log write.
     New file reservations become cross-registration evidence only with a
     completed log. A retry must participate even when its source is mapped.
     Within a run, an existing mapping can supply a digest when its source
     UUID matches or its legacy source has a reservation for those bytes.
   - Keep the representative digest in version history. Store the digests
     eligible for matching in the per-observation format table, including
     the representative. A raw observation from an older release needs
     corroboration from an independently recorded source file. A retained
     UUID-less source key recovers its mapping. Check each restored
     download against independently stored bytes before using its new path.
3. **Never** store uppercase, `0x`-prefixed, or non-hex values in
   `file_hash`. Migration 013 enforces this; tests assert rejection.

---

## Source Asset Locations

- Scope format paths by Calibre mapping and format. Each resolved path carries
  the root that supplied it.
- Keep source identity and catalog cover ownership when a file becomes
  unavailable. Withdraw a source if its UUID changes. Normal sync requires a
  previously observed digest to bind a legacy mapping that lacks a UUID.
- An operator can recover a legacy cover with independent UUID evidence.
  Recovery selects a mapping because two libraries may share a relative
  path. Metadata-only writes leave the cover columns alone so they preserve
  a selection even when a sync moves the cover after the metadata was read.
- Publish a moved cover, format path and digest in the same transaction as
  any title change for that mapping.

## Presence and Tombstone Semantics

- `calibre_book_presence` is **append-only**. A trigger rejects `UPDATE`
  statements. The only allowed _column mutation_ on presence rows is
  the `ON DELETE SET NULL` cascade on `book_id` when a book is deleted;
  the entire row is removed by `ON DELETE CASCADE` from library or
  sync_log. Never `UPDATE` presence rows from application code.
- One presence row per `(sync_log_id, library_id, calibre_book_id)`.
  A sync writes one row per observed book, per run.
- `calibre_book_tombstones` is **UPSERT on `(library_id, calibre_book_id)`**:
  - `first_seen_at` is immutable and monotonic (trigger-enforced). It
    marks the first sync run in which the book disappeared.
  - On re-appearance: set `removed_at = NULL`, advance `last_seen_at`.
    Do not rewrite `first_seen_at`.
  - Invariant: `removed_at IS NULL OR removed_at >= first_seen_at`.
  - Never set `removed_at` before `last_seen_at` for the same row.
- Only presence rows whose `calibre_sync_log.status = 'completed'`
  participate in downstream views. Always finish the sync log transition
  to `completed` before relying on a sync's presence rows.

---

## Overlap View

- `calibre_book_overlap` is a read-only SQL view over the **most recent
  completed** sync per library. It surfaces books observed in more than
  one library.
- Library IDs per row are aggregated via `json_group_array(library_id)`.
  In Go, parse with `models.UnmarshalLibraryIDs` — do **not** roll your
  own JSON parse.
- Never switch the view off the `status = 'completed'` filter. A
  library mid-sync must not poison overlap.
- The view joins on `calibre_book_mappings.book_id`. Do **not** delete
  `calibre_book_mappings` rows during sync — overlap relies on
  presence, not on mapping churn.

---

## Scheduling

- Schedules live in `calibre_schedules`, keyed by
  `(library_id, kind)` where `kind IN ('sync','backup')`.
- XOR constraint: exactly one of `cron` and `interval_seconds` is
  non-NULL. CHECK enforces it; tests assert both the "neither" and
  "both" rejections.
- Interval floor: **60 seconds**. Reject lower values at the API layer
  with HTTP 400 before the DB sees them.
- Runtime: `SchedulerService` wraps `gocron/v2` in-process. It reloads
  every schedule from the DB on startup. It is not durable across
  process restarts beyond what the DB already persists.
- Tick persistence: `db.UpdateScheduleTick` writes `last_run_at`,
  `last_status` (`success`|`failure`), `last_error` (stack trace on
  panic), and advances `next_run_at`.
- **Clock-skew clamp**: `UpdateScheduleTick` bounds the observed run time
  by the current clock, then raises it to `created_at` when necessary.
  This keeps the schedule history valid through backward clock steps.
- **Panic recovery**: tick handlers run under a `defer recover()` that
  persists `last_status='failure'` with the stack trace in
  `last_error`. One panic must not crash the scheduler.
- Use the same per-registration lock for sync publication and registration
  edits or removal. Read Calibre metadata and files outside the lock.
- An obsolete sync must stop before publishing its next catalog change.
  Publish its final presence and tombstones with sync-log completion under
  the same lock.
- A timer captures the schedule generation at creation. Verify that
  generation on admission and in the same SQL statement that writes tick
  results. Skip tick writeback if eligibility could not be verified. SQLite
  can reuse both schedule and registration IDs, even when
  the new schedule has the same cadence. Order the persisted start and
  status event with schedule mutations, then let scans and backups run
  outside the scheduler lock. Retire affected timers when the registration is removed.
- Match the observed generation in the schedule PUT's conditional update.
  A stale edit returns 404 without an update event. A successful edit returns the original run history.

---

## File Path Safety

- When constructing a filesystem path to hash or read, always pass
  Calibre's `path` column through `calibre.SafeRelativeLibraryPath`.
  It rejects:
  - Absolute paths (`/etc/passwd`)
  - `..` traversal
  - Symlink escape from the library root
- Never trust the raw `path` column. Calibre can produce entries that
  are valid for its own sandbox but unsafe for our process.

---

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

---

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
  [ui-path-inputs](./ui-path-inputs.md).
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

---

## Testing Requirements

Schema, dedup, hasher, scheduler, and API each have non-negotiable
coverage. See [comprehensive-testing](./comprehensive-testing.md) for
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

---

## Do-Not-Regress Checklist

- Do not switch `calibre_book_overlap` off the
  `status = 'completed'` filter.
- Do not store uppercase or non-hex values in `file_hash`.
- Do not `UPDATE` `calibre_book_presence` rows from application code.
- Do not delete `calibre_book_mappings` rows during sync.
- Do not set `removed_at` before `last_seen_at` in a tombstone.
- Do not remove the interval floor (60 seconds).
- Do not bypass `SafeRelativeLibraryPath` when constructing paths.
- Do not return bare arrays from list endpoints — always
  `ListResponse[T]` with `meta`.

---

## Related Skills

- [calibre-integration](./calibre-integration.md) — base read/write plumbing
- [comprehensive-testing](./comprehensive-testing.md) — 7-tier coverage
- [go-sqlite](./go-sqlite.md) — PRAGMAs, connection pooling, migrations
- [go-concurrency](./go-concurrency.md) — scheduler lock patterns
- [ui-path-inputs](./ui-path-inputs.md) — path input component
- [library-data-model](./library-data-model.md) — `digital_files` schema
- [media-source-coverage](./media-source-coverage.md) — source stamping on
  Calibre-imported books
