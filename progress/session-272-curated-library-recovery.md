# Session 272 — Curated library recovery

## Outcome

A SQLite operator can recover a curated catalog and its Calibre book files from
clean storage using the [recovery guide](../docs/restore-library.md). The guide
is linked from the README and includes a path for recovering detached Calibre
snapshots when the application backup history is unavailable.

## Recovery drill

[The family-library tracker](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183)
asks how many metadata edits survive a clean rebuild. The disposable fixture
contained one Calibre title with an EPUB, one manual print record, and three
deliberate edits in each system. Calibre and Lit Ledger had different title,
series and position, and cover selections for the same Calibre book. The app's
cover pointed to a second image within the source directory. The original
directory was taken offline before recovery. Results count the series and
position together.

| Recovered from                                                 | Source observations                                                      | Lit Ledger observations                                                                                                                                      | Manual fixes to reproduce the original Lit Ledger catalog |
| -------------------------------------------------------------- | ------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------- |
| Calibre snapshot and fresh import                              | Source title, series, and cover recovered 3/3. EPUB bytes recovered 1/1. | Local title, series, and cover selection 0/3. Manual print record 0/1. Three differing source values appeared in the catalog.                                | Reapply three catalog edits and recreate one record.      |
| SQLite download with Calibre offline                           | EPUB bytes 0/1.                                                          | Local title, series, and cover path recovered 3/3 in the catalog. The reader's cover and EPUB requests returned 404.                                         | Restore the Calibre files to make both assets readable.   |
| SQLite download and Calibre snapshot, followed by another sync | EPUB bytes recovered 1/1.                                                | Local title, series, and cover selection with matching image bytes recovered 3/3. Manual print record recovered 1/1. Zero conflicting field values remained. | Zero catalog edits.                                       |

Before this session, the README described both backup cards and had no
recovery procedure. After adding the guide, the drill ran its shell block
against an actual database backup and copied the detached Calibre snapshot
back to its registered path. The integrity check passed. A real server started with the extracted
database set through an explicit absolute `DB_PATH` outside the configured
`DATA_DIR`. The server logged that the saved `data_directory_override` was
applied, used the explicit database path, and created no new database under
the override directory. The reader could see all three catalog edits and
the print record. The cover and EPUB returned HTTP 404 with the source
offline and HTTP 200 with exact bytes after the source snapshot was restored.
The durable test repeats the reader requests and checks that the edits
survive another Calibre sync.

```sh
go test -tags fts5 -run '^TestCuratedCatalogRestoreDrill$' -v ./internal/services
```

The guide uses the official [SQLite CLI](https://www.sqlite.org/cli.html) to
open the recovered copy read-only and perform its integrity check. This drill
used a synthetic Calibre fixture with local source files. Uploaded EPUB
recovery and household pilot measurements remain untested.

## Decision and follow-up

Use the database archive and file snapshots together for same-instance
disaster recovery. Revisit a portable sidecar when a librarian needs to carry
Lit Ledger edits into a fresh catalog and cannot restore the original
database. Keep the remaining investigations and pilot measurements on the
family-library tracker.

An injected Calibre manifest write failure showed a separate restore problem.
A run with one ebook recorded both `completed` and `passed`. Its preview and
restore copied zero ebook files and reported zero errors, and a retention
count of one removed the previous usable snapshot. The raw directory still
contained the ebook. The guide tells operators to compare the preview
and actual restore counts with the backup history and recover the files from
the saved directory if needed. The product defect is tracked in
[#288](https://github.com/Ambiguous-Interactive/lit-ledger/issues/288).
