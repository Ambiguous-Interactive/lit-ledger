# Skill: Source Metadata Coverage

<!-- trigger: metadata coverage, MapBook, field coverage, source metadata, importer field routing, book field whitelist, schema drift | Guarantees every source populates the Book model fields it actually produces | Core -->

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

## Why

The mapper layer silently loses metadata by default. Every concrete
regression this skill exists to prevent had the same shape: the upstream
feed provided a field, the mapper quietly dropped it, and the loss only
surfaced when a user clicked the book-detail page and noticed an empty
cell. Recent examples from Waves 1–5:

- Calibre exposes `publisher` / `series` / `language` / `rating` on
  every book, but the pre-Wave-1 mapper only read title/authors/tags.
  `/books/:id` rendered "Language: —", "Publisher: —" for every book
  even though the data was right there in `metadata.db`.
- LibraryThing's TSV carries both `Summary` and `Description`. The
  pre-Wave-3 importer routed `Summary` into `books.description`, and
  whatever LibraryThing had written to `Description` (physical
  dimensions like `"6.9 x 4.1 x 0.5 inches"`) landed on the book as if
  it were prose.
- LibraryThing's TSV `Tags` column includes their internal numeric
  work id alongside real tags. The pre-Wave-3 importer wrote `1586826`
  into the tag table as a bare tag, producing orphan "tag pages" with
  a single book.
- Author-parsing: rows whose structured-author columns were empty but
  whose `Primary author` / `Author` columns had data silently lost the
  `books.author` relationship — "The Magician's Nephew" imported with
  no author at all.

All four bugs share the same failure mode: a field existed upstream,
the mapper silently dropped it, and nothing in CI noticed because no
test asserted "this field must be set". The coverage tests close that
hole by asserting field-by-field that either a value flowed through or
the omission was recorded on an allowlist.

---

## Enforcement Layers

| Layer                                                                                               | What it catches                                                                                                             | Runner                            |
| --------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- | --------------------------------- |
| Go test `internal/calibre/mapper_test.go::TestMapBookFieldCoverage`                                 | Reflection-based check that every `models.Book` field is populated or allowlisted when mapping a representative Calibre row | `go test ./internal/calibre/...`  |
| Go test `internal/services/import_service_test.go::TestLibraryThingTSVFieldCoverage`                | Golden-file check that every field in the fixture TSV row maps to the correct `models.Book` field                           | `go test ./internal/services/...` |
| Go test `internal/calibre/schema_drift_test.go`                                                     | Schema-drift tests against `CanonicalCalibreSchema` that catch upstream schema changes before they reach import             | `go test ./internal/calibre/...`  |
| Go test `internal/services/calibre_sync_service_test.go::TestCalibreSyncService_EnrichmentEndToEnd` | End-to-end that publisher, series, authors, and tags flow through the repository layer onto a persisted book row            | `go test ./internal/services/...` |

---

## When Adding a New Source (Playbook)

1. **Add the connector first**. Follow the
   [source-connector-contract](./source-connector-contract.md) playbook
   for registry entry, interface implementation, capabilities, and
   wiring. This skill picks up where that one ends.
2. **Designate and document the canonical reference**. Every connector
   MUST name a single source-of-truth describing what fields the
   upstream provides. Existing references:
   - **Calibre**: `CanonicalCalibreSchema` in
     `internal/calibre/schema_reference.go`.
   - **LibraryThing (file)**:
     `/workspaces/lit-ledger/internal/services/testdata/librarything_sample.tsv`
     — the fixture doubles as the canonical column list until a
     machine-readable upstream spec exists.
   - **LibraryThing (API/RSS)**: once the API connector ingests live,
     document the response shapes used (reference the structs in
     `internal/sources/librarything/api/client.go`).
   - **Future source**: the connector MUST designate and document its
     canonical reference in the connector's package doc.
3. **Enumerate every source field available**. Document the full list
   at the top of the mapper file as a comment (what the canonical
   reference says — not what the mapper currently reads). Calibre's
   mapper file is the reference: see the "Field-coverage contract"
   header in `internal/calibre/mapper.go`.
4. **Extend the mapper to populate every `models.Book` field that maps
   to a source field**. When a source field has no clean `models.Book`
   destination, extend `models.Book` (migration + repository + skill
   update) rather than silently dropping the value.
5. **Add a coverage test** at an appropriate path using one of the
   three template patterns from invariant 4 (reflection+allowlist,
   golden-file fixture, or synthetic JSON fixture). Open the test's
   docstring with which pattern was chosen and why.
6. **Add an allowlist for fields the source cannot provide** with a
   one-sentence justification comment per entry. An allowlist entry
   without a justification is a pending decision, not a finished one.
   Match the established style:

   ```go
   // PublisherID / SeriesID / SeriesPosition are lit-ledger-side FK
   // ids. The mapper is pure and holds no repo handle — the sync
   // service resolves these via UpsertPublisher / UpsertSeries
   // immediately before Create.
   "PublisherID":    "FK id resolved by sync service via UpsertPublisher, not at mapping time",
   "SeriesID":       "FK id resolved by sync service via UpsertSeries, not at mapping time",
   "SeriesPosition": "set by sync service alongside SeriesID using cb.SeriesIndex",
   ```

7. **Add a row to the enforcement-layers table** naming your new
   coverage test by its exact Go test function name. Path-level
   `go test ./internal/...` invocations execute the new test
   automatically, but the table is the human-readable registry of
   what exists — keep it complete.
8. **Run the full gate**:

   ```sh
   go test -race -tags fts5 ./internal/calibre/... ./internal/services/...
   make lint-llm-instructions lint-skill-sizes
   ```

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

## Related Skills

- [source-connector-contract](./source-connector-contract.md) — the
  transport-shape invariants. This skill is the payload-shape
  counterpart; a connector needs both.
- [recommendation-provider-contract](./recommendation-provider-contract.md)
  — parallel contract on the recommendation side. Note: that contract
  test enforces capability honesty (capabilities, `ErrUnsupported`,
  `Available` non-panic, registration) but **not** per-field `Result`
  coverage. Populating `Result` richly is currently a discipline
  convention, not test-enforced; if recommendation Result fields ever
  start regressing the way Book fields did, mirror this skill's
  pattern there.
- [calibre-integration](./calibre-integration.md) — the first connector
  and the canonical reflection-based coverage-test pattern.
- [media-source-coverage](./media-source-coverage.md) — ensures every
  registered source lights up filters, dashboards, and badges; this
  skill ensures the data those surfaces render is not silently empty.
