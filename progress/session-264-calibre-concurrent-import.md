# Session 264 · Simultaneous first Calibre imports

[Issue 274](https://github.com/Ambiguous-Interactive/lit-ledger/issues/274)
covers two Calibre registrations that share an EPUB while only one also
has an AZW3. Both registrations should map to one catalog book and keep
their download locations when both syncs start together.

A reader barrier held the first sync after mapping its book and before
publishing its presence records. On main at `2ffa8978`, the second sync
completed during that pause, before shared digest evidence was available.
The focused regression failed on SQLite and PostgreSQL with a successful
second sync where the test expected a canceled wait.

File identity decisions now wait for the preceding sync in the same
owner library to publish its outcome. Source metadata and file stamps
are checked after waiting. Source bindings still take precedence on a retry.
A new representative digest is a source-specific reservation until the
completed-log transaction publishes it for other syncs. The resulting
verified work key survives registration removal. Older representative work
keys continue to match. Earlier verified observations can supply file evidence to other rows within
the same run. A previously mapped row needs a matching source UUID or
a legacy reservation for the observed source and bytes.

The coordinator is shared by repositories using the server's database
handle. It keeps owner libraries independent and runs without a pinned
database connection. PostgreSQL advisory locks were considered for
database-wide coordination. They are session- or transaction-scoped,
which would dedicate a connection throughout the remainder of a sync.
[PostgreSQL locking documentation](https://www.postgresql.org/docs/current/explicit-locking.html#ADVISORY-LOCKS)

```bash
go test -tags fts5 ./internal/services -run '^TestCalibreConcurrentFirstImportServiceDBContract$' -count=1
```

The service contract passed against SQLite and PostgreSQL with a
disposable `LIT_LEDGER_TEST_POSTGRES_DSN`. Both import orders converged
and retained the two original EPUB paths. Conflicting years, ambiguous
candidates, and a canceled publisher kept separate books. A different owner
finished while the first sync was paused. A canceled waiter left no mapping
and recorded a failed sync log. A mapped retry published evidence before a
first import in another registration could match. Repeated imports retained
their source bindings. A locked PostgreSQL status row held the terminal write
until cancellation. The sync recorded a failed status and a same-digest peer
created its own book. The repository contract also verifies that recovery
cannot replace a completed result.

```bash
go test -tags fts5 ./internal/db -run 'TestCalibreFileMatchingCoordinatesByOwner|TestCalibreRepositoryContract$' -count=1
go test -tags fts5 ./internal/services -run 'TestCalibreSync(RecordsCancellationDuringCompletion|MatchesVerifiedMappedRetryWithinOneRegistration)ServiceDBContract' -count=1
```

Main's starting revision had a successful
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46232796314/job/141253631650).
The two open dependency PRs, #203 and #236, had failing CI Success checks.
The root and web TypeScript manifests still pin the compatibility line
and already declare the native frontend compiler separately.

## Final review and corrections

The final validation of local commit `ff134a0` reproduced two regressions
against `2ffa8978` on SQLite. The first import and retry contracts passed,
including the UUID-less retry with an exact reservation. The final review
added these cases.

- Hold a mapped registration just before it publishes a replacement EPUB
  for a reused UUID-less row. Main let a peer first import the replacement
  into a separate book during the pause. The patch made the peer wait, then
  attached it to the original book. Both revisions accept the replacement
  digest if the mapped sync has already completed.
- Hold a verified registration just before it completes, then remove it.
  An independently registered peer for the same owner finished on main.
  The patch left the peer waiting until its context expired because the
  removed registration still held publication.

The overlay and fixtures are in `.cache/calibre-final-review/` in the
session worktree. The negative cases are reproducible with the pinned Go
toolchain.

```bash
go test -overlay .cache/calibre-final-review/overlay.json -tags fts5 ./internal/services -run '^TestReview(ConcurrentLegacyReplacementBytesCrossRegistration|RemovedActiveRegistrationDoesNotBlockPeer)$' -count=1
```

The registration invalidation fix is in the session worktree. It releases
an invalidated run's slot under the same lock that guards publication.
The new removal and repoint tests both timed out on `ff134a0`. They pass
on SQLite and PostgreSQL with the fix while the old reader stays paused.
The same focused contract also passed with the race detector.

```bash
go test -tags fts5 ./internal/services -run '^TestCalibreRegistrationInvalidationReleasesFileMatchingServiceDBContract$' -count=1
```

The three-round review escalated the legacy evidence question. The concurrent
import fix stays within issue 274. Only new sources and verified mapped
sources can hold the owner slot. A paused UUID-less replacement now lets a
peer finish and keep its own catalog book. The saved review fixture passed
three times on SQLite. The permanent contract passed with race detection on
SQLite and PostgreSQL, alongside both invalidation cases and the mapped retry.

```bash
go test -race -tags fts5 ./internal/services -run '^TestCalibre(SyncUnverifiedLegacyRefreshDoesNotDelayFirstImport|SyncMatchesVerifiedMappedRetryWithinOneRegistration|RegistrationInvalidationReleasesFileMatching)ServiceDBContract$' -count=1
```

The catalog can still match a replacement digest from historical
observations that have already completed. A separate issue tracks how to
preserve history while requiring source identity for that evidence.
[Legacy digest provenance follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/276)
