# Session 273 — Calibre backup manifest failure

## Outcome

A failed file manifest now appears as a failed Calibre backup in history.
The raw snapshot remains available for offline recovery. Retention keeps the
previous usable backup, and an older record with a missing, partial, or
duplicate manifest fails verification and restore before any destination
writes. [Issue #288](https://github.com/Ambiguous-Interactive/lit-ledger/issues/288)

## Before and after

The fixture backed up a Calibre library with one EPUB and a valid
`metadata.db`. Automatic verification and retention of one backup were
enabled. A SQLite trigger then rejected inserts into the file manifest.

- Before the fix, a manual backup reported completed and verified, pruned
  the first snapshot, and advertised a successful restore with zero ebooks.
  The scheduled path returned an error while history still showed the job
  as running. Both paths left the raw files on disk.
- After the fix, manual and scheduled runs record a terminal failure with
  the manifest error and copied file count. The earlier snapshot still
  restores the exact EPUB bytes and `metadata.db`. A successful retry
  removes the superseded usable backup and keeps the failed snapshot.
- Legacy records with missing, partial, or duplicate file lists fail
  verification and both preview and actual restore. Retention excludes them
  even before re-verification. A metadata-only Calibre library still verifies
  and restores with zero book files.
- An insert silently skipped with verification disabled also records a
  terminal failure and preserves both snapshots.
- A cancellation during manifest persistence and a destination creation
  failure both end in failed history. Scheduled runs also propagate copy
  errors to the scheduler.
- A linked Calibre root includes the exact ebook bytes. An empty mount with
  no metadata or files fails, and a files-only snapshot preserves the last
  metadata-bearing backup. Verification reports a failure if a recorded
  metadata database disappears.
- With retention set to two, a previously verified snapshot that loses its
  directory, expected database, or only book file loses its retention slot.
  An unreadable database or sampled ebook has the same result. An older
  backup still restores the exact EPUB, and the unavailable backup stays
  in history.

```sh
go test -tags fts5 ./internal/services -run '^TestCalibreBackup(ManifestWriteFailurePreservesRecovery|RejectsLegacyIncompleteManifest)$' -count=1 -v
go test -tags fts5 ./internal/services -run '^(TestCalibreBackupCancellationDuringManifestWrite|TestCalibreBackupStartFailureFinishesHistory|TestCalibreScheduledBackupReturnsCopyFailure|TestCalibreBackupRetentionProtectsTheMetadataDatabase|TestCalibreBackupRetentionIgnoresUnavailableSnapshots|TestCalibreRetentionContinuesAfterSnapshotRemovalError)$' -count=1 -v
go test -tags fts5 ./internal/backup -run '^TestMegaLibraryEngineBacksUpLinkedSourceRoot$' -count=1 -v
go test -tags fts5 ./internal/db -run '^TestMegaBackupRepositoryContract$' -count=1 -v
```

A live baseline server reproduced the false success over
`/api/backup/calibre`: the injected write failure left a completed and
verified backup, preview returned zero EPUBs, and retention removed the
usable predecessor. On the corrected server the same HTTP sequence showed
a failed backup and retained both snapshot directories. Restoring the
earlier backup through HTTP returned the exact EPUB bytes and the saved
record in `metadata.db`.

The retention contract runs against SQLite and a disposable PostgreSQL
database when `LIT_LEDGER_TEST_POSTGRES_DSN` is set. The
[recovery guide](../docs/restore-library.md) describes copying the saved
snapshot directory when the application reports an incomplete manifest.
