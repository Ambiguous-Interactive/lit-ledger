# Session 261 · Calibre ISBNs for enrichment

[Issue #258](https://github.com/Ambiguous-Interactive/lit-ledger/issues/258)
reported that Calibre sync used an ISBN to look up a catalog book but left
its catalog identifier list empty. The focused test reproduced the missing
ISBN on a new import and on previously mapped copies. A real enrichment
service with a recording provider now receives the canonical ISBN-13. The
same-title short story retains its own catalog ID and no ISBN. Repeat syncs
retain the mapping and keep a single identifier. Conflicting or invalid
source values leave the identifier empty, and existing catalog ISBNs win.

Before the identity checks, a reused numeric row with changed EPUB bytes
and a row replaced while the source was being read could supply the old
book's ISBN. The regression tests exercise both cases and a historical
coalesced mapping that survives re-registration. Failed identifier writes
roll back the new mapping and a repeat sync can publish it with the ISBN.
Librarian repair for coalesced works remains in
[#260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260).

Calibre's source schema stores identifiers in a dedicated table with a
unique index beginning with the numeric book ID. Sync reads books and their
ISBNs in one short source snapshot so a replacement cannot supply an ISBN
for a book already read. A second source read after hashing defers a changed
copy to the next sync, so an older ISBN cannot be combined with new bytes.
The sync samples file identity, size, and modification time in the initial
source snapshot. It compares that sample to the opened file at hashing time
and checks the format rows and file again before publishing. Tests switch the
selected format and edit the file before or after hashing while the ISBN and
book fields stay stable. The SQLite format read binds the snapshot's eligible
ISBN book IDs as an array. An orphan format row or a replacement with a
different UUID stays out of the ISBN observation. Headers remain available
for withdrawing replaced assets even when another book has unreadable
format metadata.
When a listed format cannot be read, a stable ISBN can still identify its
source. The partial set of files supplies no catalog match or presence hash.
The ISBN writer treats an empty observation as a no-op.
The completed sync still records that Calibre listed the source row. A
matching UUID preserves the known catalog association, and file evidence
waits until a later stable read. The catalog write reuses the existing retryable serializable
transaction for the new mapping and identifier. A mapped book counts as
updated when the sync fills an ISBN, so open book views can refresh.
[Calibre schema](https://github.com/kovidgoyal/calibre/blob/master/resources/metadata_sqlite.sql) ·
[SQLite isolation](https://sqlite.org/isolation.html) ·
[SQLite JSON row functions](https://www.sqlite.org/json1.html#j_each) ·
[PostgreSQL transaction isolation](https://www.postgresql.org/docs/19/transaction-iso.html#XACT-SERIALIZABLE)

```bash
go test -tags fts5 ./internal/services ./internal/calibre -run 'Test(CalibreSync(PreservesISBNForEnrichment|LeavesArchivedCoalescedISBNForReview|IgnoresISBNFromRowReplacedDuringRead|DefersISBNWhenSourceChangesAfterSnapshot|DefersISBNWhenFormatEvidenceChanges|WithdrawsReplacedAssetWhenAnotherISBNFormatIsUnreadable)|Reader_(GetBookIdentifiers|GetBookFormats))' -count=1
```

The SQLite and PostgreSQL 19 service contracts passed with a disposable
PostgreSQL database. `main` at `451bbc0` had an explicit successful
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46198640671/job/141146969528).
Both open dependency PRs failed CI. The current manifests use TypeScript
6.0.3 for tooling alongside a native TypeScript 7 alias for builds.
[#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203) changes
root, web, and mobile tooling and also bumps mobile React. The web-only
[#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)
changes its TypeScript manifest without a matching lockfile change.
