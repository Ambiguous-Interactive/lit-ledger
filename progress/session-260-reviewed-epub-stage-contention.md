# Session 260 · Reviewed EPUB staging contention

[Issue #268](https://github.com/Ambiguous-Interactive/lit-ledger/issues/268)
tracked an intermittent HTTP 409 in the reviewed EPUB journey.
The [failed coverage job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46187080636/job/141109282017)
points to the first library's content upload. The startup cleanup pass can
lock an uploading reservation while clearing scratch files. The hosted log
does not identify the holder.

With the real storage lock held, the original one-attempt content PUT failed
with `upload staging is busy. Retry this request.` The same journey passed with
a five-second retry for that exact HTTP and JSON error. The test releases the
held lock after checking the busy response, then verifies the full upload.
The interrupted transfer, review-before-scan conflict, and reuse of the same
upload ID across libraries remain part of the journey. The ClamAV scan
journey uses the same retry and still expects the distinct duplicate conflict
when reuploading a rejected file.

The shuffled API suite passed with atomic coverage, and both journeys passed
50 repetitions under the race detector.

```bash
CGO_ENABLED=0 go test -tags fts5 ./internal/api -run '^TestReviewedEPUBIntakeJourney$' -count=1
CGO_ENABLED=0 go test -tags fts5 -covermode=atomic -shuffle=1795898130483005668 -count=1 ./internal/api
go test -race -tags fts5 -shuffle=on -count=50 ./internal/api \
  -run '^(TestReviewedEPUBIntakeJourney|TestLocalUploadSessionScansWithClamAV)$'
```

[CI Success passed on main at `8fb319a`](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46195327835/job/141136665958).
Dependabot [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) had
failing CI on their current revisions. The root and web tooling still use
TypeScript 6.0.3 and use the native TypeScript compiler for builds.
