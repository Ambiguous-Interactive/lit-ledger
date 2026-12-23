---
name: "source-metadata-coverage"
description: "Guarantees every source populates the Book model fields it actually produces"
metadata:
  trigger: "metadata coverage, MapBook, field coverage, source metadata, importer field routing, book field whitelist, schema drift"
  category: "core"
---

**Trigger**: When adding or editing any source-side mapper that produces
a `models.Book` — `internal/calibre/mapper.go`, the LibraryThing TSV
row-to-Book path in `internal/services/import_service.go`, or any new
`internal/sources/<name>/` mapper package — or when extending
`internal/models/book.go` with a new field.

**Audience**: Any contributor — human or LLM — shaping the data that
arrives on a `models.Book`. The source-connector-contract skill covers
the transport shape; this skill covers the payload.

---

## The Invariant

Every source connector's mapping layer MUST simultaneously satisfy ALL
of the following:

1. **Populate everything the source provides**. Every connector's mapper
   MUST populate every `models.Book` field the source actually provides.
   If the source row carries a publisher, the mapper MUST set
   `PublisherID`; if the source row carries a rating, the mapper MUST
   set `Rating`. "The source provides it" is determined by the
   connector's documented **canonical reference** for upstream shape
   (see playbook step 2), not by what the mapper currently happens to
   read.

2. **Allowlist what the source genuinely lacks**. Fields the source does
   not and cannot provide MUST appear on a connector-specific allowlist
   with a one-sentence justification comment explaining why. The
   allowlist is the machine-readable record of "this omission is
   intentional". No field is simultaneously populated-sometimes and
   allowlisted — either the source provides it (populate) or it does
   not (allowlist).

3. **New `models.Book` fields propagate in the same commit**. Adding a
   field to `models.Book` requires updating every existing source's
   allowlist or mapper in the same commit. The coverage tests listed
   below fail as soon as a new field exists without a decision recorded
   against it — this is the forcing function.

4. **New connectors add a coverage test using one of three template
   patterns**. Pick the one closest to the source's ingestion shape and
   document the choice in the test's own docstring:
   - **Reflection + allowlist** (e.g. `TestMapBookFieldCoverage`) —
     best for connectors that read structured local data such as
     SQLite rows or typed in-process structs. The test reflects over
     `models.Book` and asserts each field is either populated by the
     mapper or named on the allowlist.
   - **Golden-file fixture** (e.g. `TestLibraryThingTSVFieldCoverage`)
     — best for connectors that ingest text exports like TSV/CSV. The
     test pins a real fixture row and asserts each upstream column
     reaches the correct `models.Book` destination.
   - **Synthetic JSON fixture** — best for connectors that ingest API
     responses (Goodreads, OpenLibrary, Hardcover, LibraryThing's
     JSON/RSS endpoints). The test stores a representative response
     under `testdata/`, decodes it through the connector's normal
     parser, and asserts mapper output covers every field the
     response shape exposes.

   A connector without a coverage test is invisible to invariants 1–3.

5. **Upstream schema changes are acknowledged in the same commit**.
   When the source's upstream schema changes (Calibre adds a
   `subtitle` column, LibraryThing adds a `Pages` column to the TSV,
   an API connector starts receiving a new JSON key), the mapper MUST
   be updated in the same commit that acknowledges the new shape
   (typically the commit that updates `CanonicalCalibreSchema`, the
   LibraryThing TSV fixture, or the synthetic JSON fixture). The
   schema-drift, golden-file, and fixture tests are deliberately
   paired with the mapper change so the two cannot diverge.

---

## Enforcement Layers

| Layer                                                                                               | What it catches                                                                                                             | Runner                            |
| --------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- | --------------------------------- |
| Go test `internal/calibre/mapper_test.go::TestMapBookFieldCoverage`                                 | Reflection-based check that every `models.Book` field is populated or allowlisted when mapping a representative Calibre row | `go test ./internal/calibre/...`  |
| Go test `internal/services/import_service_test.go::TestLibraryThingTSVFieldCoverage`                | Golden-file check that every field in the fixture TSV row maps to the correct `models.Book` field                           | `go test ./internal/services/...` |
| Go test `internal/calibre/schema_drift_test.go`                                                     | Schema-drift tests against `CanonicalCalibreSchema` that catch upstream schema changes before they reach import             | `go test ./internal/calibre/...`  |
| Go test `internal/services/calibre_sync_service_test.go::TestCalibreSyncService_EnrichmentEndToEnd` | End-to-end that publisher, series, authors, and tags flow through the repository layer onto a persisted book row            | `go test ./internal/services/...` |

---

## Common Mistakes

| Mistake                                                                                                             | Consequence                                                                                                                                                                           |
| ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Adding a field to `models.Book` without updating every mapper or allowlist                                          | `TestMapBookFieldCoverage` and `TestLibraryThingTSVFieldCoverage` fail; the field is silently empty on every book imported from every existing source.                                |
| Treating "the mapper currently doesn't read it" as "the source doesn't provide it"                                  | Metadata regressions like the Calibre Language / Rating / Publisher / Series gap ship to production because the allowlist lies.                                                       |
| Shipping a new connector without a coverage test                                                                    | Invariants 1–3 become unenforceable for the new connector; the next field added to `models.Book` drops silently on its rows.                                                          |
| Routing semantically-wrong fields (e.g., LibraryThing `Summary` → `books.description`)                              | User-visible wrong data — the `"6.9 x 4.1 x 0.5 inches"` bug is exactly this shape. Golden-file coverage tests catch the wrong destination, not just the missing one.                 |
| Updating the canonical reference (schema, TSV fixture, JSON fixture) without updating the mapper in the same commit | Drift tests fail on the schema side, OR the mapper silently drops the new field and the coverage test passes because the fixture does not exercise it. Keep the two changes together. |

---

## Children

| Child                                                                              | Covers                                                                                     |
| ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| [source-metadata-coverage-lessons](../source-metadata-coverage-lessons/SKILL.md)   | Why: the Wave 1-5 silent-drop regressions this invariant exists to prevent                 |
| [source-metadata-coverage-playbook](../source-metadata-coverage-playbook/SKILL.md) | The add-a-new-source playbook: canonical reference, mapper, coverage test, allowlist, gate |

---

## Related Skills

- [source-metadata-coverage-playbook](../source-metadata-coverage-playbook/SKILL.md) —
  how to satisfy the invariant for a new source.
- [source-connector-contract](../source-connector-contract/SKILL.md) — the
  transport-shape invariants. This skill is the payload-shape
  counterpart; a connector needs both.
- [recommendation-provider-contract](../recommendation-provider-contract/SKILL.md)
  — parallel contract on the recommendation side. Note: that contract
  test enforces capability honesty (capabilities, `ErrUnsupported`,
  `Available` non-panic, registration) but **not** per-field `Result`
  coverage. Populating `Result` richly is currently a discipline
  convention, not test-enforced; if recommendation Result fields ever
  start regressing the way Book fields did, mirror this skill's
  pattern there.
- [calibre-integration](../calibre-integration/SKILL.md) — the first connector
  and the canonical reflection-based coverage-test pattern.
- [media-source-coverage](../media-source-coverage/SKILL.md) — ensures every
  registered source lights up filters, dashboards, and badges; this
  skill ensures the data those surfaces render is not silently empty.
