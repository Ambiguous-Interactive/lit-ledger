# Session 274 — Published EPUB recovery

## Outcome

An operator can recover a locally uploaded EPUB by restoring both the database
archive and the saved media directory into clean storage. The
[recovery guide](../docs/restore-library.md) now gives the media-copy command
and explains how to keep the restored storage root separate from any saved
data directory override.

## Recovery drill

Session 272 exercised Calibre files. This drill published one EPUB through
the review and publication routes in a synthetic library, downloaded the
database archive through the backup API, and booted two fresh catalogs.
The fixture supplied a clean scanner verdict and preserved the reader's
session and library membership in the database archive.

| Restore inputs                         | Catalog               | Download                                                                                                                                                                       |
| -------------------------------------- | --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Database archive alone                 | Published EPUB listed | Reader request returned HTTP 404.                                                                                                                                              |
| Database archive and copied media root | Published EPUB listed | Reader received the exact EPUB bytes. The original ETag resumed a byte range with HTTP 206. An authenticated reader with no access to the recovered library received HTTP 404. |

```sh
go test -tags fts5 ./internal/api -run '^TestSQLiteRecoveryOfPublishedLocalEPUB$' -count=1 -v
```

The previous guide described restoring the media directory in prose. The live
drill ran both shell blocks from the revised guide and booted the server on the
extracted SQLite archive. The saved data directory override applied without
moving the explicit database or media paths. The live HTTP requests repeated
the missing-file, exact SHA-256, range, and access checks in the table.
With the saved override still in place, separate live boots also served the
exact EPUB and resumed it with HTTP 206 in three configurations. The default
media directory followed the override. An explicit media root nested under
the configured data directory kept its nested path under the override.
A relative external root resolved against the server's working directory
and stayed there when the override applied.

This was a local storage drill. Household pilot measurements remain open in
[issue #183](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183).
