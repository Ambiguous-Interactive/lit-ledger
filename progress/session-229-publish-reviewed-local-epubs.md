# Session 229 — Publish a reviewed local EPUB

Main was at `2bed988` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45412816602/job/138514088872).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its last checked revision had a
[failed gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

This step of [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187)
lets contributors publish a clean, reviewed local EPUB to an existing or
distinct edition. Readers with access to the book can list its published
EPUB attachments. The library file outlives staging cleanup and uploader
erasure. The download endpoint remains pending.

```bash
go test ./internal/api -run '^TestLocalReviewedEPUBPublication$' -count=1
go test -tags fts5 ./internal/db -run '^TestUploadSessionRepositoryContract$' -count=1
npm run check:api-client
npm run test:api-client-headers
```

The first API run returned 404 because attachment listing was missing.
The scenario now observes an empty list before publication, rejects
outside readers and unreviewed uploads, then shows an attachment after
publication. It exercises both edition choices, same-ID retries, staged
bytes changed at the same size, and cleanup after account erasure or
catalog deletion. The list returns count metadata and rejects unsupported
pagination parameters. A legacy account-erasure scenario confirms
attribution is scrubbed even when local storage is disabled. The dual
database contract changes the review during a copy and verifies that only
the new confirmed target can commit.

The durability checks verify full SQLite synchronization within each
publication transaction, restoration of the prior setting, and
synchronous PostgreSQL commit. The local provider checks and flushes a
separate asset file before the private staging copy can be reclaimed.
SQLite WAL can lose a recent transaction on power loss with
[`synchronous=NORMAL`](https://www.sqlite.org/pragma.html#pragma_synchronous).
The publication path pins a connection and temporarily uses `FULL`
so its candidate and publication records are durable before cleanup.
On Unix the provider also syncs the containing directory because file
[`fsync`](https://man7.org/linux/man-pages/man2/fsync.2.html) alone
does not persist directory changes.

The final review reproduced a metadata write that could restore a stale
media type after publication and a missing catalog refresh. Metadata
writers now preserve the stored classification. Import and sync derive
it inside a transaction. A successful publication invalidates the
catalog after commit through a book refresh event without resource IDs.
Retrying the same publication returns the attachment without another event.
Two independent rechecks found no remaining actionable issue. The
publication contract also checks that losing write access, changing the
edition format, or reclaiming an interrupted copy prevents the final
transaction. SQLite tests verify that the
previous writer setting is restored after cancellation and that a
connection is discarded if restoration fails.
