# Expand/Contract Migration Rules

Schema changes that must survive a rolling deploy follow the
expand/contract pattern. The goal is to keep at least one app version
compatible with both the old and new shape at every step, so a deploy
can be rolled back without data corruption.

Related: [ADR 0003](../adr/0003-database-portability-strategy.md),
[PLAN.md Phase 3](../../PLAN.md).

## Rules

1. **Expand first.** Add the new columns, tables, or indexes without
   removing or renaming anything that the currently-deployed app reads
   or writes. New columns are `NULL`-able or have a safe default so
   existing INSERTs keep working unchanged.
2. **Backfill in small batches.** When the change requires populating
   new data from old data, do it in bounded batches with explicit
   ordering so the migration cannot hold a write lock for long. For
   large tables the backfill runs as a background job, not inside the
   schema migration.
3. **Dual-read / dual-write.** Deploy one app version that both reads
   and writes the new shape while still keeping the old shape correct
   (e.g. writes a value to both `old_col` and `new_col` and prefers
   `new_col` on read). This version is the safe rollback target for
   the next step.
4. **Cut over reads, then writes.** Once the dual-read version is
   stable in production, deploy a version that reads only the new
   shape. Writes can still feed both shapes if the next step needs a
   short overlap.
5. **Contract.** Only after the cut-over version has been live long
   enough that rolling back is no longer required, run a migration
   that drops the old column / table / index. This migration is
   destructive and runs in its own deploy.

## Transaction Mode

Migrations run inside one transaction by default. This is the safest
mode for normal additive table/column/index changes because a failed
file rolls back before it is recorded in `schema_migrations`.

Use a non-transactional migration only when the database requires it,
such as Postgres `CREATE INDEX CONCURRENTLY`:

```sql
-- lit-ledger:migration-transaction none
```

Keep these migrations narrow. The SQL execution and
`schema_migrations` recording are not atomic in this mode, so the file
must be safe to diagnose and repair if recording fails after execution.
The directive must appear in the leading comment block before any SQL.
The policy checker accepts this directive only in the Postgres migration
stream and rejects malformed, duplicate, or late directives.

## Concrete Examples

### Renaming a column

| Step | Migration                                                                        | App release                                                                                 |
| ---- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| 1    | Add `new_title TEXT` alongside `title`                                           | Old version keeps reading/writing `title`                                                   |
| 2    | (none)                                                                           | Release N: writes both `title` and `new_title`; reads `new_title` and falls back to `title` |
| 3    | Backfill: `UPDATE books SET new_title = title WHERE new_title IS NULL` (batched) | (no app change)                                                                             |
| 4    | (none)                                                                           | Release N+1: reads/writes only `new_title`                                                  |
| 5    | Drop column `title`                                                              | (no app change)                                                                             |

### Splitting a table

1. Add the new child table with a foreign key back to the parent.
2. Backfill from the parent's denormalized columns into the new
   child rows in batches.
3. Release a version that writes to both shapes and reads from the
   new child table with a fallback to the parent columns.
4. Release a version that reads/writes only the new child.
5. Drop the now-unused parent columns.

### Adding a NOT NULL constraint

1. Add the column as `NULL`-able with a default that matches the
   intended semantics for existing rows.
2. Backfill any rows whose default does not match the real value.
3. Release the app version that always writes a non-NULL value.
4. Migration: add `NOT NULL` once every row is non-NULL. On Postgres
   this is `ALTER TABLE ... ALTER COLUMN ... SET NOT NULL`; on
   SQLite it requires the table-rewrite recipe.

## What this rules out

- Renaming a column in a single migration (breaks the old app
  immediately on deploy).
- Adding `NOT NULL` without a default while old code may still
  INSERT without the column.
- Dropping a column in the same release that stops referencing it
  (no rollback path).
- A migration whose backfill scans a large table inside one
  transaction with no batching (long lock + memory blowup).
