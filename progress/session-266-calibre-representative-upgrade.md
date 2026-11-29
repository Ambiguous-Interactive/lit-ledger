# Session 266 · Preserve verified Calibre representative hashes

[Issue #278](https://github.com/Ambiguous-Interactive/lit-ledger/issues/278)
described duplicate catalog books when another registration imported an
exact copy during the first post-upgrade sync. The original catalog book
had an ISBN work key. Its older presence row stored the file digest, and
the live file record corroborated it until a new sync started.

## Reproduction and verification

```bash
go test -tags fts5 ./internal/services \
  -run '^TestCalibreFirstSyncAfterRepresentativeUpgradeServiceDBContract$' -count=1
go test -race -tags fts5 ./internal/db ./internal/services \
  -run '^Test(CalibreRepositoryContract|CalibreFirstSyncAfterRepresentativeUpgradeServiceDBContract)$' -count=1
```

Set `LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable test database to run both
dialects. The service test imports an ISBN-backed EPUB, restores the old
presence and migration state, then pauses the original registration's next
sync. Without the migration, its peer created book 2 while the original was
book 1 on both SQLite and PostgreSQL. With the migration, the peer links to
book 1 while the first sync is still running.

The repository test starts before the first format-hash migration. Verified
representatives still match after later running logs disable the live
fallback, and two saved candidates still return ambiguity. A failed or
running attempt that already changed live assets cannot corroborate an
older digest. The test also covers a reused UUID-less row, withdrawn and
missing assets, empty files, repeat migration, and retained raw history.
A disposable SQLite backup taken before the backfill restored the original
history and migration state. The upgraded and restored files both passed
`PRAGMA integrity_check` and `PRAGMA foreign_key_check`.

SQLite migration 059 and PostgreSQL migration 063 record the representative
digest in the existing format-evidence table. The source must have an
available Calibre file with the same digest, a UUID, and the registered root.
The latest attempt must have completed. The earlier format-hash migrations
use the same latest-attempt ordering for secondary digests. The migration
runner writes the evidence and records application in the same transaction,
and startup migrates the database before starting the scheduler.

The implementation and adversarial reviews led to stronger assertions for
saved ambiguity and unavailable assets. Two independent rechecks passed
the SQLite and PostgreSQL contracts with zero actionable findings.

## Repository state at start

Main was at `087add64107337160bbf608fb55941cf5b46d092` after PR #279,
with an explicit [successful CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46299819268/job/141463744950).
The GitHub connector supplied the changed paths and blob IDs. They matched
the isolated local baseline. SSH failed host key verification, and HTTPS
Git and `gh` lacked credentials.

The web and mobile builds already use the native compiler alias for TypeScript
7.0.2. Their standalone TypeScript dependency and the root dependency remain
on 6.0.3. The web-only Dependabot PR changes the compiler in its manifest
without updating the lockfile. The root proposal changes mobile React
versions. Both current heads failed the required gate, so neither was
incorporated.
[Web dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876) ·
[Root dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500)

The roadmap still tracks Calibre sync and source-aware matching across the
whole feature. Repair of already coalesced catalog books stays with
[#260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260).
