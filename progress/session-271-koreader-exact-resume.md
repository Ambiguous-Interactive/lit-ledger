# Session 271 · Resume a published EPUB in KOReader

Main started at `3e2ec4c5` with
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46324459722/job/141541504107).
[Issue #188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188)
follows an invited reader from an OPDS EPUB acquisition to exact resume
on a second KOReader device.

The focused API journey originally failed when KOReader attempted to log
in to the progress server. The server returned 404. The journey now issues
two scoped credentials for one reader, acquires the same published EPUB
with both, saves the exact XPointer, and retrieves it on the second device.
That device moves backward. Repeating the first update leaves the newer
position current. The test also publishes a distinct version, verifies
that it has no inherited position, and preserves the work-level
`read` status while writing its own locator.

```bash
go test -race -tags fts5 -count=1 ./internal/api ./internal/db \
  -run '^(TestKOReaderResumesOnePublishedEPUBAcrossDevices|TestOPDSRepositoryContract)$'
npm run test --workspace web -- src/pages/__tests__/ReadingDevices.test.tsx
```

Two processes of the released
[KOReader v2026.07.1 Linux ARM64 client](https://github.com/koreader/koreader/releases/tag/v2026.07.1)
ran with separate configuration directories. Both used the stock OPDS
browser, the stock progress client, the CoolReader EPUB renderer, and
Binary matching against the same loopback Lit Ledger instance. The first
process downloaded the EPUB, opened it, and sent an exact XPointer. The
second downloaded the same bytes, fetched the XPointer, and rendered the
same location through KOReader’s manual pull and navigation modules. It
then moved backward and pushed its new location. The
first process queued its original update while simulating unavailable
network delivery and later drained KOReader’s offline queue through the
stock client. The server acknowledged the replay and returned the second
device’s backward position. The stock client downloaded a replacement
edition and found no inherited locator. The original work retained its
`read` status. Revoking the first credential then denied its catalog,
download, and progress requests.

The SQLite and PostgreSQL contract verifies exact authorization, a stable
retry receipt, backward updates, and revocation. PostgreSQL initially lost
as many as eight of 16 simultaneous same-reader updates to serialization
failures. Both engines now accepted the full 200-entry queue test,
including a concurrent burst, and still preserved replay receipts.
The API journey also
verifies credential revocation blocks OPDS catalog, acquisition, and
progress. The owner’s profile export retains version-specific positions
after removal of a published copy. A different reader cannot export them,
and account erasure deletes the owner’s positions and retry receipts.
The legacy-copy regression rejected an equal-length replacement with the
same sampled checksum until the original SHA-256 verified. A startup
regression indexed a legacy copy while the first identity sweep was held
open and checked staged upload validation after that sweep. The Unix storage regression
compared the former blocking FIFO open with the new immediate rejection.

Chromium exercised the consent option and custom server URL at 1280 × 960
and 390 × 844. The comparison captures use the same theme and fixture, and
mask the disposable passwords.
[Desktop before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/89082eb7cdcd66dc7711d47ba65e4e5c274204d2/pr-visual-evidence/koreader-progress/before-desktop-form.png) ·
[Desktop after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/89082eb7cdcd66dc7711d47ba65e4e5c274204d2/pr-visual-evidence/koreader-progress/after-desktop-form.png) ·
[Mobile before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/89082eb7cdcd66dc7711d47ba65e4e5c274204d2/pr-visual-evidence/koreader-progress/before-mobile-issued.png) ·
[Mobile after](https://github.com/Ambiguous-Interactive/lit-ledger/blob/89082eb7cdcd66dc7711d47ba65e4e5c274204d2/pr-visual-evidence/koreader-progress/after-mobile-issued.png)

The release client does not send an explicit update identity. It can
replay an exact update safely, and a different position can move backward.
A client that needs to distinguish a later visit to the same position on
the same device can supply a fresh UUID and reuse it only when retrying
that update. Receipts cover the stock 28-day queue. The released plugin
can skip applying another exact location if it has the same rounded
percentage. The compatibility boundary is recorded in
[ADR 0009](../docs/adr/0009-koreader-progress-identity.md).
