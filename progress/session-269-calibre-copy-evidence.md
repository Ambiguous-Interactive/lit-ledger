# Session 269 · Calibre copy evidence

[Issue #260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260)
describes source copies that earlier imports combined under one catalog book.
The inspection uses the original source IDs and stored UUIDs to read the
current Calibre metadata. Library administrators can open **Calibre history**
in Book Detail and compare the linked source dates, ISBNs, and available
formats.

Before the change, a book with the short and novel editions of _Ender's Game_
displayed version hashes and presence events. The authenticated inspection
route returned 404. After the change, the same
catalog fixture shows both registered records with their 1977 and 1985 dates.
A valid ISBN-10 and its corresponding ISBN-13 are matching evidence. A
replaced source UUID or a copy with no available formats calls for manual
review when comparing copies.

```bash
go test -tags fts5 ./internal/api -run '^TestCalibreCopyRepairPreview$' -count=1
npm run test --workspace web -- src/components/__tests__/CalibreBookHistoryDialog.test.tsx src/pages/__tests__/BookDetail.test.tsx
npm run check:api-client
```

The protected API returns no source evidence to contributors or to
administrators outside the owning library. The browser comparison uses one
catalog and two Calibre records in a disposable SQLite fixture, with matching
1280 × 960 and 390 × 844 viewports and the same theme.
[Desktop before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/3495d2a1d1414e43315014afe5029a1617dd81ab/pr-visual-evidence/calibre-copy-evidence/before-desktop.png) ·
[Desktop after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/3495d2a1d1414e43315014afe5029a1617dd81ab/pr-visual-evidence/calibre-copy-evidence/after-desktop.png) ·
[Mobile before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/3495d2a1d1414e43315014afe5029a1617dd81ab/pr-visual-evidence/calibre-copy-evidence/before-mobile.png) ·
[Mobile after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/3495d2a1d1414e43315014afe5029a1617dd81ab/pr-visual-evidence/calibre-copy-evidence/after-mobile.png)

The repair write still needs a preview of moved editions and downloads, an
atomic and retry-safe split, and verification that reader history and curated
fields stay on the original book after a Calibre re-sync.
