# Session 207 — Calibre title refresh

In a two-book Calibre fixture, import both books, correct one source title and
edit the other title in Lit Ledger. On the original code, the normal repeat
sync reported zero updates and two skips. The corrected source title stayed
stale. With refresh enabled, the same run reports one update and one unchanged
book. The catalog shows the source correction and preserves the curator edit.

`TestCalibreSyncRefreshesMappedTitles` also exercises repeated divergent scans,
legacy mappings, convergence, a failed baseline write followed by retry, and a
replacement Calibre library that reuses the old integer book ID. The Calibre
detail test confirms the current disagreement is shown once alongside per-run
counts. The API test confirms a scheduled scan and a manual trigger share
per-library coordination.

Ran `TestCalibreRepositoryContract` on SQLite and PostgreSQL 19, including the
title refresh and latest completed history cases. The PostgreSQL migration-up
test and all six Calibre detail tests passed.

Calibre generates a `books.uuid` on insert. A title update preserves it, which
lets a sync distinguish the same source book from a replacement that reuses its
integer ID. The catalog title and source baseline are written in one transaction.
[Calibre schema](https://github.com/kovidgoyal/calibre/blob/master/resources/metadata_sqlite.sql)

Calibre can move associated files when a title changes. Cover and download path
refresh is tracked separately.
[Calibre asset paths](https://github.com/Ambiguous-Interactive/lit-ledger/issues/190)
