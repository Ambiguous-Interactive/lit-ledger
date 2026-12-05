# Session 341 · Boot the server on Postgres and measure the gap (S3a)

Focus item S3a (#366). The hypothesis was that the Postgres code path is
mostly built, and that booting it end to end would show the real parity gap.
At `0c70851` the server could not run on Postgres: `cmd/server/main.go`
always opened SQLite through `db.NewDB(cfg.DBPath, ...)`.

## Change

- **Config:** `DB_DIALECT=sqlite|postgres` (default `sqlite`) and
  `DATABASE_URL`. Invalid settings stop startup, and the errors never echo
  the connection string. Load rejects:
  - a `DATABASE_URL` without `DB_DIALECT=postgres`;
  - Postgres without a `DATABASE_URL`;
  - a DSN that sets `options` or `search_path`, in any letter case;
  - a non-empty `PGOPTIONS`, which pgx would merge in.

  Postgres skips the SQLite `DB_PATH` directory setup.

- **One parser:** `dialect.PostgresDSNOverridesSearchPath` replaces two
  diverged test-only copies, in `internal/db` and `internal/services`. The
  services copy failed closed on a spaced key and an empty trailing value.
  The db copy accepted both, so `x options='-c search_path=evil'` got past
  it. The shared parser keeps the stricter behavior.
- **Boot:** the server opens through `db.NewDBWithDialect` and
  `db.ApplyMigrationsWithDialect`. Postgres skips the SQLite-only
  `data_directory_override` peek.
- **`lit-ledger migrate`:** a one-shot command that applies pending
  migrations, prints the opened dialect and the count, then exits.
- **Backups:** on Postgres, `POST /api/backups` returns 409
  (`ErrDatabaseBackupUnsupported`) and writes no history row.
- **Smoke:** `TestServerSmoke` re-executes the test binary as the server. It
  runs `migrate` twice, boots the server, drives a family flow, and sweeps
  124 GET routes: every documented operation plus the undocumented-route
  allowlist, with path parameters set to 1. Two outcomes count as failures:
  a status that differs from the flow's expectation, and a 5xx from the
  sweep, except OIDC start (503 while OIDC is unconfigured). The test runs
  on SQLite in every backend shard. The Postgres CI job adds a step that runs
  it against a fresh database.

## Measurement

The same smoke ran locally on PostgreSQL 15.20, in a throwaway cluster, and
on SQLite. CI runs it on `postgres:19-alpine`.

| Check                                                | SQLite      | Postgres                 |
| ---------------------------------------------------- | ----------- | ------------------------ |
| First `migrate`                                      | applied all | applied 43               |
| Second `migrate`                                     | applied 0   | applied 0                |
| Boot to healthy `/api/health`                        | pass        | pass                     |
| Family flow (16 writes, member read and status sync) | pass        | pass                     |
| `POST /api/backups`                                  | 201         | 409                      |
| GET sweep over populated data, 5xx count             | 0 of 124    | 0 of 124                 |
| CSV import and an enrichment job, run by hand        | not run     | completed, no WARN/ERROR |
| Whole smoke test                                     | 0.47s       | 0.76s                    |

The family flow covers bootstrap, book create, update and delete, search,
reading status, rating, review, tags, authors, contacts, collections, a
reader invitation and its redemption, the member's read and status update,
and an OPDS credential with progress sync.

**Failing smoke paths on Postgres: 0.** The hypothesis held more strongly
than expected. The gap is in coverage, not in the paths the smoke reaches.

A mutation check confirmed the smoke has teeth. Forcing the server back to
SQLite while `DB_DIALECT=postgres` failed the Postgres subtest at the first
`migrate` check. The test also counts the users in the Postgres database
directly.

```bash
export LIT_LEDGER_TEST_POSTGRES_DSN='postgres://lit_ledger@127.0.0.1:55432/lit_ledger_test?sslmode=disable'
go test -tags fts5 ./cmd/server -run '^TestServerSmoke$' -count=1 -v
```

## Left for S3b (#368)

- Paths the smoke cannot reach yet:
  - EPUB upload sessions, publication, and KOSync progress, the C-track
    "syncs progress" path;
  - Calibre library sync;
  - source-config sync;
  - loans, which need a book instance.
- Concurrent `migrate`. Migration locking is per process (`migrationMu`).
  Two processes starting at once on a fresh Postgres database can race,
  and a `pg_advisory_lock` around the migration loop would close it.
- PLAN.md Phase 10 keeps its Postgres runtime bullets, because
  `scripts/check-plan-aws-lowcost.mjs` pins that text.
