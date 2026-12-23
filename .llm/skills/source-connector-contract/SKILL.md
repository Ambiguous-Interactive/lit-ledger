---
name: "source-connector-contract"
description: "Invariants every new source connector must honor (Calibre, LibraryThing, future Goodreads/OpenLibrary/TasteDive)"
metadata:
  trigger: "source connector, connector.Connector, ImportOnce, continuous sync, source config, SourceConnector, sources/connector, editions write, UpsertByBookSourceFormat, edition upsert, digital_files edition_id, INSERT INTO editions, editions_unique_bst, duplicate editions, migration 021, NULL source_id, dedup editions"
  category: "feature"
---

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
   [`internal/sources/connector/contract_test.go`](../../../internal/sources/connector/contract_test.go).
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

   **9a. Editions writes go through
   `EditionsRepository.UpsertByBookSourceFormat`** — connectors and sync
   services MUST NOT execute raw `INSERT/UPDATE editions` statements; every
   write to the columns feeding `editions_unique_bst` funnels through the
   repository. Full rule, migration-021 incident history, and enforcement:
   [source-connector-contract-editions](../source-connector-contract-editions/SKILL.md).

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

## Children

| Child                                                                                | Covers                                                                              |
| ------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------- |
| [source-connector-contract-editions](../source-connector-contract-editions/SKILL.md) | Invariant 9a: editions upsert rule, migration-021 incident, raw-write enforcement   |
| [source-connector-contract-playbook](../source-connector-contract-playbook/SKILL.md) | Enforcement layers, the add-a-new-connector playbook, and the common-mistakes table |

---

## Related Skills

- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — the
  payload-shape counterpart to this skill: enforces that every
  connector's mapper populates every `models.Book` field the source
  actually provides (or allowlists the omission).
- [source-query-resilience](../source-query-resilience/SKILL.md) — the
  title-search counterpart for connectors that expose
  `metadata.Provider.SearchByTitle`.
- [media-source-coverage](../media-source-coverage/SKILL.md) — every surfaced
  source MUST light up filters, dashboards, badges; the connector
  contract is the backend half of that invariant.
- [recommendation-provider-contract](../recommendation-provider-contract/SKILL.md)
  — parallel skill for the recommendation Provider registry.
- [go-sqlite](../go-sqlite/SKILL.md) — for connectors that touch SQLite
  databases directly (Calibre).
- [go-error-handling](../go-error-handling/SKILL.md) — how to wrap
  `ErrUnsupported` without losing the sentinel.
- [calibre-integration](../calibre-integration/SKILL.md) — the first connector
  and the pattern every subsequent connector follows.
