# Session 283 · EPUB scan failure audit

The GitHub connector confirmed main at `bd57117b9707e2ee3c2f34e391e9a25aebd970f9`
and its [successful CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46591765719/job/142453965834).
The older working branch's [PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238)
was already merged and there were no open draft PRs. The session used a worktree
at the confirmed main revision to preserve the uncommitted devcontainer edits.
SSH fetch failed host-key verification. The local `origin/main` was already at
the verified revision.

The open dependency PRs [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) both
failed CI Success and were left open. Root, web lint, and mobile tooling still
pin TypeScript 6.0.3. Web and mobile build with the native TypeScript 7.0.2
alias. PR #236 changes the web tooling manifest without its workspace
lockfile. PR #203 includes corresponding lockfile changes and also changes
mobile React and React DOM. A clean workspace install confirmed one npm
audit alert through Expo CLI's Windows development tooling.
[Issue #305](https://github.com/Ambiguous-Interactive/lit-ledger/issues/305)
records the resolved version, affected dependency paths, and verification for
the targeted upgrade.

## Scan and publication audit

A contributor staged an EPUB and the scanner reported that it was busy. The
private status showed `failed`, while the administrator's audit query returned
zero events. After the fix, the same query returns one failure with the upload
ID, library, and uploader. The background event has no user actor or scanner
details. The scan worker can later record a clean retry for the same upload ID.
Detections and successful publication retain their existing audit events.

The worker retries failed scans on a one-minute schedule. The initial change
produced two audit rows for two failures on the same validated transfer. The
repository contract now verifies one row for that transfer and a second row
after the upload is resent and validated again. The lookup uses the latest
validation or failure audit entry scoped to the same upload, library, and
uploader. The status update and audit write share a database transaction.
The retry test rejects the first audit insert and confirms the upload stays
in `scanning`. Once the audit accepts writes again, the worker can reclaim
the upload and record the failed verdict. Two uploaders in the same library
can use the same upload ID. The contract verifies that each uploader gets a
failure audit. The operator instructions identify which user field to match
when tracing scans and publication.

```bash
go test -tags fts5 ./internal/api -run '^TestLocalUploadSessionScansWithClamAV$' -count=1
go test -tags fts5 ./internal/db -run '^TestUploadSessionRepositoryContract$/sqlite' -count=1
go test -race -tags fts5 ./internal/db ./internal/api -run '^(TestUploadSessionRepositoryContract|TestLocalUploadSessionScansWithClamAV|TestLocalReviewedEPUBPublication|TestReviewedEPUBIntakeJourney)$' -count=1 -v
```

The focused audit API and repository assertions failed before their respective
fixes and passed afterward. The race run passed with SQLite and a disposable
PostgreSQL 15 database. It included the reviewed EPUB intake and publication
tests, including transactional rollback when the publication audit cannot be
written.
