# Session 225 — Private local EPUB staging

Main was at `57a66c7) with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45373610546/job/138376679650).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The manifests use TypeScript 6.0.3, React and React DOM 19.3.1 on web, and
19.3.0 on mobile.

The first staging step for [#187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187)
lets a contributor reserve an EPUB for one library, retry interrupted
bytes, check transfer state, and discard the file. The setup is in
[ADR 0008](../docs/adr/0008-private-epub-staging.md).

```bash
go test -tags fts5 ./internal/api -run '^TestLocalUploadSessionStagesAndRetriesWithoutPublishing$' -count=1
go test -tags fts5 ./internal/db -run '^TestUploadSessionRepositoryContract$' -count=1
npm run check:api-client
npm run test:api-client-headers
```

The API regression originally returned 404 on the new upload route.
The contributor can now reserve and stage an EPUB. An interrupted stream
and a checksum mismatch leave no staged files. Retrying the valid body
stores one private object. No catalog book is created. Other contributors,
readers and users without a current write grant receive no session data.
Discarding twice removes the object and records one rejection audit event.

A failed staging audit leaves the reservation retryable. A restarted
server drops abandoned scratch and recovers that session with the same
bytes. Repeating a completed transfer repairs a missing or replaced object.
Cleanup removes scratch from an interrupted replay while preserving the
previously staged EPUB and its reservation.
Account erasure scrubs staging metadata and leaves a durable cleanup
record. Startup and hourly cleanup release quota only after private
files are removed, including files whose contributors lost write
access. The quota and erasure repository contracts ran against SQLite
and disposable PostgreSQL, including concurrent reservations from
multiple contributors to the same library.

Hosted review found that an in-memory guard could let another server
discard an in-flight file. The two-server test reproduced a successful
discard and a failed transfer. With the shared filesystem lock, discard
returns a retryable conflict during the transfer, then succeeds after
the complete file has been staged.
The final revision locks sessions independently and reclaims unused lock
files after an interrupted process. Invalid JSON receives a request-level
error.

Validation, edition review, and publication remain tracked in #187.
