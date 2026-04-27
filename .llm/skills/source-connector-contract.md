# Skill: Source Connector Contract

<!-- trigger: source connector, connector.Connector, ImportOnce, continuous sync, source config, SourceConnector, sources/connector, editions write, UpsertByBookSourceFormat, edition upsert, digital_files edition_id, INSERT INTO editions, editions_unique_bst, duplicate editions, migration 021, NULL source_id, dedup editions | Invariants every new source connector must honor (Calibre, LibraryThing, future Goodreads/OpenLibrary/TasteDive) | Feature -->

**Trigger**: When adding, editing, or reviewing any file under
`internal/sources/` (especially a new `internal/sources/<name>/` package)
or touching `/api/source-connectors`, `/api/source-configs`, the
`SourceSchedulerService`, or the frontend `Sources.tsx` /
`SourceConfigForm.tsx` pair.

**Audience**: Any contributor — human or LLM — introducing a new external
book-data source (Goodreads, OpenLibrary, TasteDive API, Hardcover, …)
or changing the existing Calibre or LibraryThing connectors.

---

## The Invariant

Every registered connector MUST simultaneously satisfy ALL of the
following. A connector that breaks any of them is either insecure,
invisible, or untrustworthy, and will fail CI before merge:

1. **Implements `connector.Connector`**
   (`internal/sources/connector/connector.go`). The interface is
   intentionally narrow — one verb per capability. Adding a method is a
   deliberate change to the interface + every implementation + the
   contract test in the same commit.

2. **Honest capabilities**. The slice returned by `Capabilities()` is the
   whole truth. If the connector's `Sync` actually performs a sync, it
   MUST declare `CapContinuousSync`; if it does not, `Sync` MUST return
   `ErrUnsupported` (wrapped with context is fine — `errors.Is` is how
   callers check). Same rule for `ImportOnce` / `CapOneShotImport` and
   `Test` / `CapTestConnection`.

3. **Parseable JSON settings schema**. `SettingsSchema()` returns bytes
   that `json.Valid` accepts. The frontend form renderer
   (`SourceConfigForm.tsx`) consumes this directly; an invalid schema
   means "user sees a blank dialog".

4. **SourceID is registered**. The string returned by `SourceID()` MUST
   appear in `internal/sources/registry.go`. The connector registry's
   `Register` method enforces this via `sources.Valid`, but a new
   connector still needs to add the registry entry first.

5. **Registered at wiring time**. The connector is wired into the
   process-scoped registry in `internal/api/router.go` via
   `connectorRegistry.Register(...)`. Without this, `/api/source-connectors`
   will not list it and the scheduler cannot dispatch to it.

6. **Exercised by the contract test**. Append the connector to the
   `productionConnectors()` slice in
   [`internal/sources/connector/contract_test.go`](../../internal/sources/connector/contract_test.go).
   The table-driven test enforces all of the invariants above
   automatically for every row. Skipping this step makes the regression
   surface invisible to CI.

7. **Frontend schema card exists**. `web/src/pages/settings/Sources.tsx`
   lists every connector returned by `/api/source-connectors` generically,
   but the "New config" dialog is driven by `SourceConfigForm.tsx`. If
   the connector's JSON schema uses any type outside
   `string | password | number | integer | boolean`, extend
   `SourceConfigForm.tsx` to render it — do NOT silently fall through.

8. **Optional `MediaTyped` declaration**. Connectors that produce a
   single, predictable media type (LibraryThing is physical-only;
   Calibre is digital-only) SHOULD implement the optional
   `connector.MediaTyped` interface with a `DefaultMediaType() string`
   method returning one of the `models.MediaType*` constants. Mixed-
   media connectors (a future Hardcover or Goodreads integration that
   surfaces both ebook and paperback editions) MAY return
   `models.MediaTypeUnknown` and let the per-book ingest path derive
   via `services.DeriveMediaType`. The contract test
   `TestConnectorContract_MediaTypeOrDerived` enforces that every
   connector either implements the interface or appears in a
   documented exemption table.

9. **Data writes go through the repository layer**. The Calibre connector
   delegates to `CalibreRepository`; LibraryThing delegates to
   `ImportService` (which in turn uses the book/author repositories).
   Raw `INSERT` / `UPDATE` statements from the connector are forbidden —
   they bypass validation, source-stamping (`media-source-coverage`
   skill), and the ingestion-hashing path.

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

## Why

- The contract test (`TestConnectorContract`) fans every invariant out
  across every connector in a single table. A missing capability
  declaration or a forgotten `ErrUnsupported` fails one row and blocks
  the merge.
- `sources.Valid` protects against the "connector advertises a
  non-existent id" footgun — new ids must be added to the registry
  FIRST, and every downstream surface (migration CHECK list, UI filter,
  dashboard strip) updates with it (see `media-source-coverage` skill).
- Honest capabilities give the UI a rule to disable greyed-out buttons
  on: "Test" is only shown when `CapTestConnection` is declared, etc.
- The JSON schema is the contract for the frontend form — lying in the
  schema means the user submits data the backend can't parse.

---

## Enforcement Layers

| Layer                                                      | What it catches                                                                                                  | Runner                                     |
| ---------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| Go test `internal/sources/connector/contract_test.go`      | Every connector honors the full contract (SourceID valid + schema parses + capabilities honest + ErrUnsupported) | `go test ./internal/sources/connector/...` |
| Go test `internal/sources/<name>/connector_test.go`        | Per-connector unit-level behavior (happy path, path-validation, dispatch to adapter)                             | `go test ./internal/sources/<name>/...`    |
| Go test `internal/sources/registry_test.go`                | Registry shape, CHECK-list drift, SourceID↔RouteSlug transform                                                   | `go test ./internal/sources/...`           |
| Go test `internal/api/sources_handler_test.go`             | `/api/source-connectors` and `/api/source-configs/*` responses; capability gates return HTTP 400                 | `go test ./internal/api/...`               |
| Vitest `web/src/pages/settings/__tests__/Sources.test.tsx` | UI renders the connector list, capability-gated action buttons, new-config dialog                                | `cd web && npx vitest run`                 |

---

## When to Add a New Connector (Playbook)

1. **Add the registry entry** in `internal/sources/registry.go`. Pick a
   stable lowercase id (e.g. `"goodreads"`), set `DisplayName`, `Icon`,
   `Surfaced`. Mirror the entry into the frontend registry mirrors as
   documented in the `media-source-coverage` skill.
2. **Update migration 012** (`internal/db/migrations/012_book_source.sql`)
   to extend the `source CHECK(...)` list. Keep alphabetical order.
3. **Create the connector package** at
   `internal/sources/<name>/connector.go`. Define a narrow adapter
   interface (the connector only needs the subset of a service it uses);
   the real service satisfies it in production, fakes satisfy it in
   tests.
4. **Implement `Connector`**. Declare capabilities honestly; return
   `ErrUnsupported` from every method whose capability is not declared.
5. **Wire it in `router.go`** via
   `connectorRegistry.Register(<name>.New(<adapter>))`.
6. **Add the connector to the contract-test table** in
   `internal/sources/connector/contract_test.go`. This is the guardrail
   that keeps #2-#5 honest across future refactors.
7. **Extend `SourceConfigForm.tsx`** only if your JSON schema needs a
   type beyond the default string/password/number/integer/boolean.
8. **Update the CHANGELOG** under `## [Unreleased]`. A new connector is
   user-facing.
9. **Run the full gate**:
   ```sh
   go test -race -tags fts5 ./internal/sources/... ./internal/api/...
   cd web && npx vitest run && npx eslint src/
   make lint-llm-instructions lint-skill-sizes
   ```

---

## Common Mistakes

| Mistake                                                      | Consequence                                                                                                                       |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------- |
| Forgetting to register in `router.go`                        | `/api/source-connectors` silently omits the connector; `Sources.tsx` never lists it; the scheduler cannot dispatch.               |
| Declaring a capability without implementing it               | UI offers the action, the backend accepts the request, and the user gets a 500 at runtime. Contract test catches this pre-CI.     |
| Returning `nil` instead of `ErrUnsupported` for missing caps | `errors.Is` checks in the dispatcher never fire; callers cannot distinguish "nothing to do" from "wrong verb".                    |
| Writing directly to the DB instead of through a repository   | Bypasses source-stamping and hashing; rows silently fall back to `source='manual'` and disappear from filters.                    |
| Shipping a SettingsSchema that isn't valid JSON              | Frontend form renderer renders a blank dialog; user sees no fields; `json.Valid` fails in the contract test.                      |
| Renaming `SourceID()` without updating the registry          | `Register` fails at startup with `"connector source id X is not in sources.Registry"`; server logs the error.                     |
| Inserting editions outside `EditionsRepository`              | Bypasses dedup; produces duplicate `(book_id, NULL, format)` rows that break migration 021's stamp pass and brick server startup. |

---

## Related Skills

- [source-metadata-coverage](./source-metadata-coverage.md) — the
  payload-shape counterpart to this skill: enforces that every
  connector's mapper populates every `models.Book` field the source
  actually provides (or allowlists the omission).
- [source-query-resilience](./source-query-resilience.md) — the
  title-search counterpart for connectors that expose
  `metadata.Provider.SearchByTitle`. Every such provider must run
  the `querynorm.Variants` cascade and return ranked
  `[]Candidate`; this connector contract is the transport-shape
  layer that surrounds that title-search invariant.
- [media-source-coverage](./media-source-coverage.md) — every surfaced
  source MUST light up filters, dashboards, badges; the connector
  contract is the backend half of that invariant.
- [recommendation-provider-contract](./recommendation-provider-contract.md)
  — parallel skill for the recommendation Provider registry.
- [go-sqlite](./go-sqlite.md) — for connectors that touch SQLite
  databases directly (Calibre).
- [go-error-handling](./go-error-handling.md) — how to wrap
  `ErrUnsupported` without losing the sentinel.
- [calibre-integration](./calibre-integration.md) — the first connector
  and the pattern every subsequent connector follows.
