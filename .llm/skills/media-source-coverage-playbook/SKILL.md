---
name: "media-source-coverage-playbook"
description: "Step-by-step playbook for adding a new media source end-to-end — registry entry, migration CHECK list, three frontend mirrors, ingestion stamping, tests and CHANGELOG — plus non-surfaced sources and the common-mistakes table"
metadata:
  trigger: "add new source, registry entry, msw-handlers, CANONICAL_REGISTRY, ICON_MAP, SourceBadge icon map, ingestion stamping, book source migration, non-surfaced source"
  category: "feature"
---

# Skill: Media-Source Coverage — Playbook

Parent skill: [media-source-coverage](../media-source-coverage/SKILL.md)

**Trigger**: When adding a new source to `internal/sources/registry.go`
or diagnosing a coverage failure after reshaping one.

---

## When to Add a New Source (Playbook)

1. **Add the registry entry** in `internal/sources/registry.go`. Pick
   a stable lowercase id, set `DisplayName`, `Icon` (lucide id), and
   `Surfaced`. Append to the ordered slice — do not reorder existing
   entries (dashboards rely on ordering).
2. **Update the migration CHECK list** in
   `internal/db/migrations/012_book_source.sql` (keep the literal
   alphabetically sorted to match `sources.SortedIDs()`).
3. **Mirror every frontend fixture/mirror that lists sources.** The
   registry is mirrored in three frontend locations that MUST be kept
   in sync with `registry.go` — there is no codegen, so missing one
   silently breaks a coverage assertion:
   - `web/src/test/msw-handlers.ts` — the MSW fixture served by
     `GET /api/sources` during Vitest runs.
   - `web/src/__tests__/source-coverage.test.tsx` — the
     `CANONICAL_REGISTRY` constant used by the coverage invariant
     tests. Mirror every field (`id`, `displayName`, `icon`,
     `routeSlug`, `surfaced`).
   - `web/src/components/SourceBadge.tsx` — add the `Icon` string to
     `ICON_MAP` and the `SourceIcon` switch. Unknown icons fall back
     to `HelpCircle` and emit a dev warn, but shipping with a real
     icon is the contract.
4. **Stamp the source on ingestion.** Every code path that inserts a
   `models.Book` must set `book.Source = "<new_id>"`. Skipping this
   means every new row falls back to `manual` and disappears from your
   new filter.
5. **Add Go tests** that assert ingestion stamps the right source
   (`internal/services/*_test.go`).
6. **Run the full local gate**:
   ```sh
   go test -race -tags fts5 ./...
   cd web && npx vitest run
   make lint-source-coverage
   make lint-llm-instructions lint-skill-sizes
   ```
7. **Update the CHANGELOG** under `## [Unreleased]`. A new visible
   source is a user-facing change.

For a non-surfaced (`Surfaced: false`) source — e.g. a one-off bulk
import whose rows are indistinguishable from other entries by design —
skip items (2)-(7) of the invariant and the frontend mirrors in step 3;
the shell lint only requires the registry + migration entries.

---

## Common Mistakes

| Mistake                                                           | Consequence                                                                                                                                             |
| ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Adding a registry entry without updating the migration CHECK list | Backend tests fail fast; ingestion writes are rejected at the DB layer.                                                                                 |
| Stamping a brand-new id the registry doesn't know about           | `sources.Valid` rejects the row; the service layer returns `ValidationError`.                                                                           |
| Rendering `book.title` in a new component without `<SourceBadge>` | ESLint rule fires; push is blocked. Add the badge or the escape hatch.                                                                                  |
| Removing a source without a migration                             | Old rows still reference the id; the `CHECK` constraint now rejects them on updates, and counts drift into the "other" bucket. Plan removals carefully. |
| Renaming the `DisplayName` only                                   | OK; persisted ids are unaffected. The Dashboard strip and filter re-render with the new label automatically.                                            |
