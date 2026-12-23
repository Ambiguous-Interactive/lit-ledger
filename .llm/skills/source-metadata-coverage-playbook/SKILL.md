---
name: "source-metadata-coverage-playbook"
description: "Step-by-step playbook for satisfying source metadata coverage on a new or changed source: follow the connector contract, designate and document the canonical upstream reference, enumerate every source field, extend the mapper, add a coverage test (reflection+allowlist, golden-file, or synthetic JSON), write justified allowlist entries, register the test in the enforcement table, and run the full gate. Use when adding a new source mapper or extending models.Book."
metadata:
  trigger: "metadata coverage playbook, canonical reference, CanonicalCalibreSchema, librarything_sample.tsv, field-coverage contract, allowlist justification, coverage test template, mapper enumeration, schema drift playbook"
  category: "core"
---

# Skill: Source Metadata Coverage — Playbook

Child of [source-metadata-coverage](../source-metadata-coverage/SKILL.md); the invariant,
enforcement layers, and the regression lessons live in the parent and in
[source-metadata-coverage-lessons](../source-metadata-coverage-lessons/SKILL.md).

## When Adding a New Source (Playbook)

1. **Add the connector first**. Follow the
   [source-connector-contract](../source-connector-contract/SKILL.md) playbook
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

## Related Skills

- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — parent skill: the invariant
  and enforcement layers.
- [source-connector-contract](../source-connector-contract/SKILL.md) —
  playbook step 1: the connector contract this skill builds on.
- [calibre-integration](../calibre-integration/SKILL.md) — the
  canonical reflection-based coverage-test pattern.
