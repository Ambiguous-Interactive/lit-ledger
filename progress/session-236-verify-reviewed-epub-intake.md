# Session 236 — Verify the reviewed EPUB intake journey

Main matched `50a158b` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45469640618/job/138716829680).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

The separate transfer, scan, and publication tests passed on main. The
new `TestReviewedEPUBIntakeJourney` exercises them through a single local
catalog and its registered HTTP routes. It uses the real EPUB validator
and background scan worker with controlled daemon replies over the Unix
socket. The test checks the exact bytes streamed to the daemon.

```bash
go test -tags fts5 ./internal/api -run '^TestLocal(UploadSessionScansWithClamAV|ReviewedEPUBPublication|UploadSessionStagesAndRetriesWithoutPublishing)$' -count=1
go test -race -tags fts5 ./internal/api -run '^(TestReviewedEPUBIntakeJourney|TestLocalUploadSessionScansWithClamAV|TestLocalReviewedEPUBPublication)$' -count=20 -shuffle=on -timeout=5m
go test -race -tags fts5 ./internal/api -run '^TestReviewedEPUBIntakeJourney$' -count=5 -timeout=2m
npm run test:e2e --workspace web -- book-to-contact-one-click.spec.ts private-epub-review.spec.ts private-epub-publication.spec.ts --workers=4
```

The interrupted transfer preserved its reservation and succeeded on retry
with the same ID. While the daemon withheld its reply, readers saw only
previously published copies and the review route refused the pending
upload. Work and edition lists stayed unchanged through scanning and
private review. Two libraries then published identical bytes to their own works.
A librarian in the first library published an EPUB with a
different package identifier and chapter text as a distinct edition of
the same work. Each reader saw the expected work, editions, and copies
within their own library. Removing the first copy preserved both the
second library's download and the distinct EPUB in the first library.
The paperback loan stayed active and reachable from Book Detail.
The final journey passed five race-detector runs after the catalog
assertions were added. All 12 focused Chromium scenarios passed. Two
independent rechecks found no remaining actionable findings.

This supplies the remaining local intake evidence for
[#187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187).
S3 uploads and automated work matching remain in `PLAN.md`.
