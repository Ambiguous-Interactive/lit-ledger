# Session 256 · Distinct Calibre works

[Issue #257](https://github.com/Ambiguous-Interactive/lit-ledger/issues/257)
reported that Calibre attached a short work and its same-title novel
to one catalog book. The GitHub connector confirmed main at
`cc9957c9956c07a3454c5cd4482ffef440765dd1` with a successful
[CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46109362372/job/140870392558).
There were no draft PRs. Root and web still use TypeScript 6.0.3 for
tooling and lint. The web and mobile builds use the native TypeScript
7 alias. The root and web upgrade PRs both failed `CI Success`.
[Root dependency check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web dependency check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

```bash
go test -tags fts5 ./internal/services \
  -run '^(Test.*Calibre|TestDedupe)' -count=1
go test -tags fts5 ./internal/db \
  -run '^(TestCalibreRepositoryContract|TestBookRepositoryContract)$' -count=1
```

The focused test first returned one catalog book for each import order
and for the sparse pair. Equivalent ISBN-10 and ISBN-13 values already
shared one book. With title and author removed as automatic evidence,
the first three cases produced two catalog books. Their dates, source
UUIDs, editions, and download paths stayed associated across a second
sync. The SQLite and disposable Postgres 15 repository contracts passed.
The ISBN control still shared one catalog book.

Additional tests reproduced false matches on invalid or conflicting
ISBNs and the
same SQLite registration ID being reused for a different root. The
revised import passed these tests and kept identical EPUBs in the
overlap view, including a copy previously imported under a title key.
The ISBN lookup rejects a historical key when the catalog and source
have conflicting publication years. Cross-source fallback preserves
the work key on a catalog book that already has one. Replacing an older
UUID-less source at the same registered path no longer reuses the
retained book when the source title differs.

Calibre stores an undefined publication date as `0101-01-01`. Treating
it as a known year initially split the shared-ISBN control. Excluding
the placeholder from the year comparison restored the match.
[Calibre's date predicate](https://github.com/kovidgoyal/calibre/blob/master/src/calibre/utils/date.py#L59-L70) ·
[Calibre's publication-date writer](https://github.com/kovidgoyal/calibre/blob/master/src/calibre/db/write.py#L95-L100)

Existing coalesced records need a curator-guided split because multiple
mappings can also represent genuine copies. The original book must
retain reader history and curator edits while the librarian selects an
independently verified source to separate.
[Repair follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260) ·
[Catalog ISBN follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/258) ·
[Format matching follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/261)

Automated review reproduced a duplicate when a previously imported
Calibre root was registered again after its EPUB changed. The
reconnection test first returned a second catalog ID. It also exposed
a description being restored after the curator cleared it and an
older mapping missing a durable source binding.

```bash
go test -tags fts5 ./internal/services   -run '^TestCalibreSyncReconnectsUpdatedSourceToOriginalBook$' -count=1
```

The revised import stores source bindings independently of ISBN and
digest work keys. Reconnecting keeps the original book and serves the
revised EPUB, including for a previously verified mapping created
before upgrade. It preserves curator-edited or cleared descriptions,
authors, and tags. Repository contracts verify scoped bindings and
that a contested key or failed author link rolls back the new book on
SQLite and PostgreSQL.
[Review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/262#discussion_r4725746598) ·
[Concurrent registration follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/263)

The follow-up review caught two import compatibility regressions.
An unreadable ISBN row now leaves file and source evidence available
for import. Repairing the ISBN and reconnecting the source still
resolves to the original book. A first ISBN or file match fills missing
author and tag links in the same transaction as the binding. Exact
reconnects preserve deliberate clears and existing links.

```bash
go test -tags fts5 ./internal/services   -run '^(TestCalibreSyncImportsWithUnreadableIdentifiers|TestCalibreSyncFirstISBNMatchFillsOnlyMissingLinks)$' -count=1
```

The previous review head skipped the source with an unreadable ISBN
and left an ISBN-matched book without author links. Both regressions
passed after the fix, including the control with curated links.
[Identifier review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/262#discussion_r4725841816) ·
[Relationship review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/262#discussion_r4725841818)

The Postgres repository test also paused a curator update and a first
Calibre attachment after both observed empty author links. With the
curator transaction at Read Committed, both authors were attached.
With both operations using the existing serializable transaction
helper and retry, the same test retained only the curator-selected
author.
[Postgres consistency guidance](https://www.postgresql.org/docs/15/applevel-consistency.html)
