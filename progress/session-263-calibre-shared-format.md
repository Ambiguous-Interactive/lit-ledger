# Session 263 · Calibre copies with different format sets

[CI Success on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46221880591/job/141219528919)
passed on `b204d46`. The GitHub connector returned the two signed main commits
missing locally. Their reconstructed object IDs and tree IDs matched GitHub's,
so the working branch started at the verified main revision. There were no
open drafts. Dependabot [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) both
failed `CI Success`. Root and web lint still use TypeScript 6.0.3, the web
build uses the native TypeScript 7 compiler, and the mobile manifest pins
React 19.3.0. The web-only change lacks a corresponding lockfile update.
Neither dependency PR was incorporated.

## Shared file matching

Sync an ISBN-less AZW3 and EPUB copy in one Calibre root and an EPUB-only
copy with identical EPUB bytes and a different UUID in another root owned
by the same Lit Ledger library. Before the fix, both import orders created
two catalog books. After the fix, both orders produce one overlap row, keep
distinct EPUB download paths and retain the mappings on repeat syncs.

The representative digest still supports existing history and exact-file
work keys. Other verified, nonempty digests share the completed presence
record so refreshing a source file cannot erase a known ambiguity. The
lookup is owner-scoped. Two candidate books, conflicting years and files
that share only a title and author all leave the copies separate.

The SQLite and PostgreSQL migration test starts one schema revision back
and runs migration-up twice. A mapped format from the latest completed sync
is carried forward. Assets with a newer failed sync, withdrawn coordinates,
an empty file or an empty representative are excluded. Additional digests and their source
presence are committed together. A failed sync does not make them eligible
for matching.

The main query uses the digest indexes and the owner/work-key index in
SQLite's `EXPLAIN QUERY PLAN` and PostgreSQL 19's `EXPLAIN`. On analyzed
temporary PostgreSQL tables with 20,000 observations, a JSON row expansion
produced sequential hash-table scans. The array predicate used indexed
digest scans for the same lookup.
[PostgreSQL EXPLAIN](https://www.postgresql.org/docs/19/sql-explain.html)

```bash
go test -p 1 -race -tags fts5 ./internal/db ./internal/services \
  -run 'TestCalibre(RepositoryContract|Sync.*ServiceDBContract)' -count=1
```

Set `LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable `lit_ledger_test` database
to run the PostgreSQL cases. The cases cover the changed paths when Calibre
replaces a mapped row, removes a format, or moves a file while preserving
the row UUID. The sync holds back the unverified digests and withdraws stale
download coordinates. The same-UUID case restores the moved file on the next
stable sync. Empty placeholders also fail to establish identity for an old
UUID-less mapping.

Hosted review found that the first revision still accepted a compatible ISBN
before checking whether a secondary digest pointed to a different book.
With two catalog books of the same publication year, the focused contract
originally attached the incoming source to the ISBN candidate. The corrected
sync keeps the incoming copy separate and retains its own mapping on repeat
sync. When the evidence agrees, or the ISBN identifies the only candidate,
the copy still joins the existing book.
[Hosted review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/275#discussion_r4730225561)

[Issue #261](https://github.com/Ambiguous-Interactive/lit-ledger/issues/261)
tracks the shared-format workflow. Repairing prior coalesced catalog books
remains covered by [#260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260).
[Issue #274](https://github.com/Ambiguous-Interactive/lit-ledger/issues/274)
tracks simultaneous first imports that run before either sync has published
completed file evidence.
