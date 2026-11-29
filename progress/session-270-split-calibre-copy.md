# Session 270 · Split a verified Calibre copy

[Issue #260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260)
covers older Calibre imports that attached two source works to one catalog
book. Open Book Detail, choose **Calibre history**, and preview a split for
a copy with distinct edition evidence. The preview identifies the current
edition and the downloads to move. Confirm to open a separate book with
the selected copy.

The coalesced _Ender's Game_ fixture originally returned source information
but omitted a proposal for the novel. The API test now previews the shared
EPUB edition, moves the novel download, and leaves the short story review,
reading status, curated description, and download on the original book.
Repeated and concurrent confirmations return the same new book. Matching ISBN-10 and ISBN-13
evidence declines a split. The test also checks a changed file, a rejected
final transaction write, and a successful Calibre re-sync.

```bash
go test -tags fts5 ./internal/api -run '^TestCalibreCopySplitKeepsTheOriginalReaderState$' -count=1
go test -tags fts5 ./internal/db -run '^TestCalibreRepositoryContract$/.*/^split_a_verified_copy$' -count=1
npm run test --workspace web -- src/components/__tests__/CalibreBookHistoryDialog.test.tsx
```

The repository contract ran against SQLite and a disposable PostgreSQL
database. It verified that existing file identity and source keys resolve to
the new book and that a retry stays within the original owning library.
Removing a source or destination keeps the old download controls accurate.
Deleting a destination also retires its earlier file evidence, while a later
verified observation can establish a new match.

Chromium opened the same Calibre history at 1280 × 960 and 390 × 844,
previewed the novel split, and confirmed retrieval of both downloads after
applying. A library-admin session scoped to the fixture also completed the
preview and split and retrieved both downloads. The images use the same source, viewport, and theme before and
after.
[Desktop before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/377ae1adc2adc5c9e09103ce4369e7b096730d64/pr-visual-evidence/calibre-copy-split/before-desktop.png) ·
[Desktop after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/377ae1adc2adc5c9e09103ce4369e7b096730d64/pr-visual-evidence/calibre-copy-split/after-desktop.png) ·
[Mobile before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/377ae1adc2adc5c9e09103ce4369e7b096730d64/pr-visual-evidence/calibre-copy-split/before-mobile.png) ·
[Mobile after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/377ae1adc2adc5c9e09103ce4369e7b096730d64/pr-visual-evidence/calibre-copy-split/after-mobile.png) ·
[Confirmed](https://github.com/Ambiguous-Interactive/lit-ledger/blob/377ae1adc2adc5c9e09103ce4369e7b096730d64/pr-visual-evidence/calibre-copy-split/confirmed-mobile.png)
