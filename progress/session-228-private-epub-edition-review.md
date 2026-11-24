# Session 228 — Save a private EPUB edition choice

Main was at `be1e891` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45406346150/job/138490833898).
The only open PR was [Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203),
whose last checked revision had a
[failed gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

This step of [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187)
lets a contributor compare catalog editions through the existing book detail
endpoint and save a choice on the clean staged upload. They can select a
digital EPUB edition or request a distinct edition for the selected book.
Both the book and edition must belong to that upload's library. The choice
is private and leaves the catalog unchanged until publication is implemented.

```bash
go test ./internal/api -run '^TestLocalUploadEditionReviewRecordsPrivateChoice$' -count=1
go test -tags fts5 ./internal/db -run '^TestUploadSessionRepositoryContract$' -count=1
npm run check:api-client
npm run test:api-client-headers
```

The first API run returned 404 because the route was absent. The same
test now records both kinds of choice, declines a pending upload, and
rejects print editions, other books' editions, and cross-library targets.
Readers and peer contributors cannot mutate a private session. The test
also confirms that discarding clears the choice and that the catalog
continues to show the original editions. The owner's profile export
includes the choice and a peer's export excludes it.

Nullable catalog foreign keys follow the
[SQLite ADD COLUMN rules](https://www.sqlite.org/lang_altertable.html#alter_table_add_column)
and clear a deleted target on both engines. The stored new-edition flag
keeps an explicitly requested distinct edition separate from a missing
existing choice.

The repository rejects contradictory choices before any write. A shared
serializable transaction keeps an identical retry on the same snapshot
and retries PostgreSQL serialization conflicts. A target deleted during
the update is reported as missing, so the contributor can choose again.
[PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html)

The concurrent review test passed on SQLite and PostgreSQL. A temporary
overlay that restored Read Committed reproduced a 404 for a valid replay
on PostgreSQL. Two independent rechecks found no actionable issues after
the fixes.
