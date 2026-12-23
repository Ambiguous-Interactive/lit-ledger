---
name: "source-connector-contract-editions"
description: "Invariant 9a of the source connector contract: editions writes MUST go through EditionsRepository.UpsertByBookSourceFormat (idempotent against the editions_unique_bst partial UNIQUE index with the migration-022 'other' canonicalization); raw INSERT/UPDATE editions is forbidden, the migration-021 NULL-source duplicate incident, and the CI contract test that enforces it. Use when touching edition writes, edition dedupe, or migrations that stamp editions."
metadata:
  trigger: "UpsertByBookSourceFormat, editions_unique_bst, canonicalEditionFormat, migration 021, migration 022, NULL source_id, duplicate editions, TestOnlyEditionsRepositoryInsertsEditions, editions_write_contract, REPLACE INTO editions"
  category: "feature"
---

# Skill: Source Connector Contract — Editions Writes

Child of [source-connector-contract](../source-connector-contract/SKILL.md); invariants 1-9, the
playbook, and the common-mistakes table live in the parent and in
[source-connector-contract-playbook](../source-connector-contract-playbook/SKILL.md).

### 9a. Editions writes go through `EditionsRepository.UpsertByBookSourceFormat`

Rule: connectors and sync services MUST NOT execute `INSERT INTO editions`
(any variant — `OR IGNORE`, `OR REPLACE`, `REPLACE INTO`, …) or
`UPDATE editions SET {book_id|source_id|format} = …` directly. Every
write to the three columns feeding `editions_unique_bst` funnels through
`EditionsRepository.UpsertByBookSourceFormat`, which is idempotent against
the partial UNIQUE index
(`(book_id, source_id, COALESCE(NULLIF(TRIM(format), ''), 'other'))`
WHERE `source_id IS NOT NULL`). Canonicalization contract: empty,
whitespace-only, and NULL `format` values all collapse onto the `'other'`
sentinel on both sides of the index expression — the runtime
`canonicalEditionFormat` helper in `internal/db/editions.go` applies the
same rule on write, so a legacy NULL-format row and a new upsert with
empty format resolve onto the same index key instead of producing
duplicates. Migration 022 tightened the expression from the original
`COALESCE(format,'')` (which kept `''` and `'other'` in separate buckets)
to the `COALESCE(NULLIF(TRIM(format), ''), 'other')` form now in effect.

Rationale: the partial UNIQUE index only constrains rows with a non-NULL
`source_id`. Ad-hoc inserts with a NULL source bypass it entirely, and on
re-sync accumulate one fresh `(book_id, NULL, format)` row per call. A
migration that later stamps those rows to their source id trips the
constraint, rolls back, and the server cannot start. A hypothetical
`UPDATE editions SET source_id = 'calibre' WHERE book_id = ?` from
outside the repo causes the same class of collision.
`digital_files.edition_id` is resolved from the upserted edition's
returned id, never by a fresh insert.

#### Historical Incident (migration 021)

On the `dev/wallstop/apps` branch (2026-04), real user DBs held multiple
`(book_id, NULL, format)` edition rows per Calibre book — the pre-dedup
Calibre sync path wrote a fresh NULL-source edition on every re-sync.
Migration 021's Step 3 stamped `source_id = 'calibre'` onto those
duplicates and tripped `editions_unique_bst`:

```text
running migrations: migration "021_editions.sql": executing SQL:
constraint failed: UNIQUE constraint failed: index 'editions_unique_bst' (2067)
```

The migration rolled back in its single transaction, `schema_migrations`
never recorded it, and every restart reproduced the failure. The fix
collapses duplicates before stamping (Steps 0a/0b of 021) and funnels
every runtime write through `EditionsRepository`.

Enforcement: `TestOnlyEditionsRepositoryInsertsEditions`
(`internal/db/editions_write_contract_test.go`) walks the Go and SQL
sources on every CI run and fails the build on any raw
`INSERT [OR …] INTO editions`, `REPLACE INTO editions`, or
`UPDATE editions SET {book_id|source_id|format} = …` statement outside
the allowlist (`internal/db/editions.go` and
`internal/db/migrations/*.sql`). Extending the allowlist requires a
matching CHANGELOG entry.

## Related Skills

- [source-connector-contract](../source-connector-contract/SKILL.md) — parent skill: invariants
  1-9 and the Why.
- [library-data-model](../library-data-model/SKILL.md) — the
  `editions`/`digital_files` schema and the migration-021 dedupe
  contract from the data-model side.
