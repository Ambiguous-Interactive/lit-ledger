# 0001 — Calibre multi-library identity and history model

- Status: Accepted
- Date: 2026-04-13
- Deciders: lit-ledger maintainers
- Related skill: [.llm/skills/calibre-multi-library/SKILL.md](../../.llm/skills/calibre-multi-library/SKILL.md)
- Related migrations: `internal/db/migrations/013_file_hash_index.sql`,
  `internal/db/migrations/014_calibre_presence.sql`,
  `internal/db/migrations/015_calibre_schedules.sql`

## Context and Problem Statement

Before this ADR, lit-ledger's Calibre integration could read, write,
and sync a single library, but operationally lacked multi-library
primitives:

- No file hashing — `digital_files.file_hash` existed as a column but
  was never populated. The system could not detect "same file in two
  libraries", "two versions of the same book", or "file corruption
  since last sync".
- No cross-library overlap or history — `calibre_book_mappings` tracked
  per-library presence but could not answer "which books are in both
  Library A and Library B?" or "this book used to be in Library C;
  when did it disappear?".
- No background scheduling — sync and backup were strictly manual via
  HTTP. Operators could not configure cadence per library, per job.
- No codification — there was no durable, LLM-facing description of
  the identity/history model, so future agents or contributors could
  easily regress invariants while iterating on the sync service.

The product vision — pointing lit-ledger at an arbitrary number of
Calibre libraries with overlap, history, and versioning surfaced in
the UI — required a layered identity model, an explicit history
model, and durable codification of both.

## Decision Drivers

These four decisions were confirmed by the user on 2026-04-13 before
implementation began:

1. **Layered identity**: SHA-256 of file bytes (primary, exact version
   identity) combined with ISBN and title/author fuzzy match
   (secondary, logical book identity).
2. **Per-resource DB-backed scheduling**: per-library, per-kind
   (`sync` | `backup`) schedules stored in SQLite and driven by an
   in-process `gocron/v2` scheduler that reloads from the DB at
   startup.
3. **Presence + tombstones for history**: every sync writes a
   presence snapshot row per observed book; disappearance writes a
   tombstone; re-appearance clears `removed_at` and advances
   `last_seen_at` without rewriting `first_seen_at`.
4. **Durable codification**: enforce invariants at four layers — SQL
   `CHECK` constraints, Go helpers and tests, property / fuzz tests,
   and an LLM-facing procedural skill paired with this ADR.

## Considered Options

### Identity

1. **Hash-only** (SHA-256 of file bytes as the sole identity).
   - Pros: exact, symmetric, transitive, cheap to compute, collision
     probability negligible for a personal library.
   - Cons: loses cross-library _logical_ grouping. A user who owns a
     `.epub` of a book in Library A and a `.pdf` of the same book in
     Library B would see two unrelated hashes with no way to know
     they represent the same work. ISBN-driven overlap and
     "which libraries have this book" queries become impossible.
2. **ISBN-only** (ISBN as the sole identity).
   - Pros: matches how the publishing world already identifies works;
     cheap to extract from Calibre metadata.
   - Cons: loses version differentiation (two copies of the same ISBN
     with different binary content are indistinguishable); silently
     hides file corruption; many older/self-published books have no
     ISBN at all.
3. **Chosen — SHA-256 primary, ISBN/title+author secondary.**

### History

1. **Soft-delete only** — mark books deleted on disappearance, restore
   on re-appearance.
   - Pros: minimal schema, trivially queryable.
   - Cons: loses the "was here, now isn't, came back" history; a
     flaky NFS mount that loses 50 books for one sync would either
     permanently mark them deleted or require ad-hoc undelete logic.
2. **Immutable event log** — append an event for every observation and
   every disappearance.
   - Pros: maximum fidelity.
   - Cons: growth is proportional to
     `sync_frequency × library_size × library_count`. For daily syncs
     of 10k-book libraries, the event table dominates the DB size
     within weeks. Query patterns for "is this book here now?" require
     a recursive or window-function reduce, making common reads slow.
3. **Chosen — presence snapshots + tombstones.** Presence is
   append-only per sync run (bounded by sync cadence × library
   count), tombstones are UPSERT-keyed on
   `(library_id, calibre_book_id)` so they do not grow unbounded, and
   the "most recent completed sync per library" query shape matches
   the overlap view cleanly.

### Scheduling

1. **Single global scheduler** — one interval, applies to every
   library and every job kind.
   - Pros: trivially simple.
   - Cons: inflexible. An operator with one 50-book library and one
     50k-book library wants different cadences. A slow backup must
     not block a fast sync.
2. **`fsnotify`-only** — watch `metadata.db` for every library;
   trigger sync on change.
   - Pros: near-real-time, no polling.
   - Cons: `fsnotify` misses SMB / NFS mounts and misses
     rename-then-delete patterns that Calibre uses on some platforms.
     It also cannot drive backups (which are periodic, not
     event-driven). We keep `fsnotify` for local libraries as an
     optimization, but it cannot be the sole scheduling mechanism.
3. **Chosen — per-library, per-kind schedules in SQLite, driven by
   `gocron/v2`.** Each `(library_id, kind)` row has either a `cron`
   expression or an `interval_seconds` value (XOR). Scheduler
   reloads at startup. `fsnotify` remains available as an opt-in
   `kind='sync'` trigger but is layered on top of the DB schedule,
   not a replacement.

### Codification

1. **Docs-only** — describe the model in prose.
   - Cons: drifts; future agents skim and regress invariants.
2. **Tests-only** — enforce via assertions.
   - Cons: tests document the `what` but not the `why`; a new agent
     who breaks a test may "fix" it by weakening the assertion.
3. **Chosen — four-layer codification**:
   - SQL `CHECK` and trigger constraints (unbypassable from Go).
   - Go helpers (`db.IsCanonicalSHA256Hex`,
     `calibre.SafeRelativeLibraryPath`).
   - Property and fuzz tests (symmetry, transitivity, determinism,
     panic recovery, clock-skew clamp).
   - This ADR plus the
     [calibre-multi-library](../../.llm/skills/calibre-multi-library/SKILL.md)
     skill, cross-linked from `.llm/skills-index.md`.

## Decision

Adopt the layered model described in Decision Drivers: SHA-256 primary
version identity plus ISBN / title+author secondary book identity,
per-library per-kind schedules backed by SQLite and driven by
`gocron/v2`, presence snapshots plus tombstones for history, and a
four-layer codification strategy.

The normative Do-Not-Regress list lives in
`.llm/skills/calibre-multi-library/SKILL.md`; this ADR captures the
rationale.

## Matching new source rows

[Issue #257](https://github.com/Ambiguous-Interactive/lit-ledger/issues/257)
reproduced short stories and their novel adaptations being merged by title
and author. New Calibre mappings use a validated, unambiguous ISBN or
a matching verified file digest within the owner library. A known
publication-year conflict keeps the works separate. When neither match is
safe, a source key hashes the normalized root, source row ID, and source
UUID. For rows without a UUID, the key includes the observed title, author
credits, and publication date to distinguish replaced legacy records.
The catalog stores a source binding separately from the ISBN or file work
key. A new book, its keys, and its author and tag links commit together.
Removing a Calibre registration retains bindings for UUIDs previously
verified at their recorded asset roots. Reconnecting the same source
can therefore reuse its catalog book even after the file changes.

An unambiguous verified digest from completed sync history can identify earlier
imports across different sets of formats. The server holds an owner-scoped
lock from the first eligible file observation through the sync outcome,
including when a retry already has a source mapping. Manual and scheduled
syncs share this lock through the database handle. Syncs can read their
sources before acquiring the lock and recheck source metadata and file stamps
after waiting. Only new sources and verified mapped sources acquire the lock.
A registration edit that invalidates the run releases its slot and cancels
any pending acquisition. The lock uses no database connection.

A new file reservation is specific to its source. The completed-log
transaction can publish a verified representative key, which preserves
exact-file matching across removal of the original registration. A failed
or canceled run leaves its reservation available to its original source and
cannot publish a representative key. Matching still recognizes representative
keys stored by older versions. Within a run, a later import can use a
verified hash from a new mapping, a matching source UUID, or an existing
legacy reservation for the observed source and bytes. If completion fails,
sync records a failed status only while the log still shows the run as active.
[Concurrent publication evidence](../../progress/session-264-calibre-concurrent-import.md)

A reused UUID-less row may retain its catalog mapping and contribute a raw
digest to version history. The per-observation format table carries the
digests authorized for matching, including the representative. The same
list drives matching within a running sync and publication on completion.
For older data, the representative can participate when an independently
stored file corroborates it. Scoped assets must belong to the latest
completed attempt with no intervening failed or running sync. Legacy
unscoped assets require a uniquely attributable source mapping. Older
representatives without corroboration remain available in version history.
An exact source-key retry restores its mapping and any formats whose bytes
can be independently verified. The recovered download checks the digest.
ISBN fill also needs corroboration. The upgrade records a representative
digest as explicit matching evidence when a current UUID-scoped file
corroborates the latest completed attempt. The saved digest can match
during later syncs. Already coalesced records need librarian review.
[Upgrade follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/278)

Existing mappings still use the refresh path. A catalog book with several
Calibre mappings may represent legitimate copies or linked works that need
review. A repair needs a librarian's decision about which source to split
and which book should retain reading history and edits.
[Repair follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260)

## Source locations for repeat sync

A Calibre book UUID identifies the source record across directory and format
filename changes. Each observed download location belongs to that book's
Calibre mapping and format. Calibre copies can share an edition and a byte hash
while retaining different paths and roots. The legacy digest uniqueness rule
continues to apply to rows without a recorded mapping.

Sync commits format paths, digests, and cover paths together. A source update
can move the catalog cover when the catalog still references the previous
source cover. Downloads resolve each path under its recorded root. A changed
source UUID withdraws that mapping from media resolution and keeps other copies
available. A legacy file can be adopted in place when its book, integer Calibre
ID, and extension identify a single file and mapping.

## Registration changes during sync

One server coordinates registration edits and sync publication by registration
ID. The per-registration lock covers the catalog writes for one observation and
the final presence, tombstone, and sync-log writes. Reading Calibre metadata
and hashing files happen outside the lock so an administrator can change a
registration while the source is slow. A path, owner, or activity change
invalidates the active observation even if a later edit restores its settings.
A name change can leave the sync running.

Removing a registration invalidates its active sync and removes the old sync
log with it. SQLite can reuse a deleted row ID, so the old run skips writeback
to that log even if another registration already uses the same ID.
[SQLite row ID allocation](https://sqlite.org/autoinc.html)

## Repairing previously combined copies

A library administrator may separate a verified source copy after reviewing
the current edition and download associations. Matching or ambiguous
source evidence stays available for manual review. The confirmed proposal
binds the source UUID, the observed bibliography, and the catalog file
associations. Apply checks the current source and the file digests before
committing.

The transaction moves the source mapping, its catalog files, and their
identity bindings together. The original book keeps its reader history
and curated fields. Existing editions retain their identities. The new
book gets its own source editions and format summaries. Published uploads
stay with the original editions. Download visibility continues to follow
the tracked files after a Calibre registration is removed. Replaying the
same confirmed proposal returns the new book ID.

Historic presence rows still describe what earlier syncs observed. For
file matching, the earlier verified observations for the moved copy
follow the new book. Deleting that book excludes those observations
from automatic matching. Later observations establish their own evidence.

## Consequences

### Positive

- Cross-library overlap, history, and versioning queries become
  single-SQL operations instead of ad-hoc Go loops.
- File corruption is detectable: a changed `file_hash` for the same
  `(library_id, calibre_book_id)` signals drift without manual diff.
- Operators configure cadence per library and per job kind. A slow
  backup cannot block a fast sync.
- Panics in one tick handler do not crash the scheduler or the
  process — they persist as `last_status='failure'` with a stack
  trace.
- Future agents touching `internal/calibre/**`,
  `internal/services/calibre_sync_service.go`, or the `/calibre/*`
  UI are routed through the skill before making changes.
- Backward NTP steps (VM suspend/resume, container clock skew) do
  not corrupt schedule bookkeeping thanks to the `MAX(now, created_at)`
  clamp in `UpdateScheduleTick`.

### Negative

- Two identity axes increase the cognitive load for contributors —
  hence the skill and ADR.
- Hashing every file on every sync is I/O-bound for large libraries.
  Mitigation: `calibre.Hasher` is streaming with a bounded buffer,
  and the sync path skips hashing when `(path, size, mtime)` are
  unchanged since the last completed sync.
- Presence snapshots grow linearly with sync frequency and library
  size. For a 10k-book library synced hourly, presence accrues ~87M
  rows/year. Mitigation: a future retention job will prune presence
  rows older than the most recent completed sync per library; the
  data model is designed to permit that deletion without affecting
  overlap semantics.
- The overlap view is a SQL view, not a materialized table. Query
  cost scales with presence-row count. If this becomes a hotspot,
  the mitigation is a periodic materialization job — not a change
  to the source-of-truth tables.

## Implementation Notes

- Migrations: 013 (file hash UNIQUE + CHECK), 014 (presence,
  tombstones, overlap view), 015 (schedules).
- Key packages:
  - `internal/calibre` — `hasher.go`, `SafeRelativeLibraryPath`,
    `IsCanonicalSHA256Hex`
  - `internal/services/calibre_sync_service.go` — hashes files,
    writes presence rows, diffs against previous presence to emit
    tombstones
  - `internal/services/overlap_service.go` — overlap / presence /
    version queries
  - `internal/services/scheduler_service.go` — `gocron/v2` wrapper,
    DB reload at startup, tick persistence with panic recovery and
    clock-skew clamp
  - `internal/api/calibre_overlap.go`, `internal/api/calibre_schedule.go`
    — REST handlers
  - `web/src/pages/CalibreLibraries.tsx`,
    `web/src/pages/CalibreLibraryDetail.tsx`,
    `web/src/pages/CalibreOverlap.tsx`,
    `web/src/pages/CalibreBookHistory.tsx` — UI
- Test invariants (in `internal/services/overlap_service_test.go`,
  `internal/calibre/hasher_test.go`,
  `internal/services/scheduler_service_test.go`):
  - Overlap symmetry, hash-identity transitivity, presence
    reconstruction determinism, tombstone monotonicity.
  - Hasher fuzz cross-check against `sha256.Sum256`.
  - Scheduler panic recovery, clock-skew clamp, concurrent reload.

## References

- Procedural skill: [.llm/skills/calibre-multi-library/SKILL.md](../../.llm/skills/calibre-multi-library/SKILL.md)
- Base Calibre plumbing: [.llm/skills/calibre-integration/SKILL.md](../../.llm/skills/calibre-integration/SKILL.md)
- Testing rubric: [.llm/skills/comprehensive-testing/SKILL.md](../../.llm/skills/comprehensive-testing/SKILL.md)
- Library data model: [.llm/skills/library-data-model/SKILL.md](../../.llm/skills/library-data-model/SKILL.md)
- MADR template: <https://adr.github.io/madr/>
