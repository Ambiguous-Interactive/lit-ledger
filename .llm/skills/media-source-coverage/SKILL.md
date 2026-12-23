---
name: "media-source-coverage"
description: "Keep every Surfaced source in internal/sources/registry.go wired into UI filters, dashboards, badges, ingestion stamping, and the books.source CHECK list"
metadata:
  trigger: "source badge, sources registry, SourceBadge, source filter, by-source, book provenance, new media source"
  category: "feature"
---

# Skill: Media-Source Coverage Invariant

**Trigger**: When adding, removing, or reshaping an entry in
`internal/sources/registry.go`, touching ingestion code that stamps
`book.source`, or modifying any UI that renders book rows, the Library
filter, or the Dashboard "By source" strip.

**Audience**: Any contributor — human or LLM — touching book provenance
surfaces across backend and frontend.

---

## The Invariant

For every entry in `internal/sources/registry.go` whose `Surfaced=true`,
ALL of the following MUST be true simultaneously:

1. The source id is stamped on every ingested book — one of:
   - `internal/services/calibre_sync_service.go`,
   - `internal/services/import_service.go`,
   - `internal/services/ingest_service.go`,
   - `internal/calibre/mapper.go`, or
   - `internal/api/books.go` (manual create/update path).
2. `<SourceBadge source={book.source} />` renders alongside `book.title`
   in `web/src/components/BookCard.tsx`.
3. `<SourceBadge source={book.source} />` renders on
   `web/src/pages/BookDetail.tsx`.
4. A checkbox with `data-testid="filter-source-<id>"` exists in
   `web/src/components/FilterPanel.tsx`' "Source" group (auto-driven
   from `useSources().surfaced`).
5. A `StatCard` with `data-testid="stat-card-source-<id>"` exists in
   `web/src/pages/Dashboard.tsx`'s "By source" strip (auto-driven
   from `useSources().surfaced`).
6. `<SourceBadge source={book.source} />` appears in
   `web/src/pages/Library.tsx`'s table/list mode so source-filtered
   rows carry a visible indicator there too.
7. `<SourceBadge source={book.source} />` appears in Dashboard's
   `RecentBookRow`, "Currently Reading", and "Want to Read" list
   renderings (`web/src/pages/Dashboard.tsx`).

For every entry (surfaced OR not), ALL of the following MUST be true:

- The id appears in the `CHECK (source IN (...))` literal in
  `internal/db/migrations/012_book_source.sql`.
- The id appears in the `GET /api/sources` response
  (`internal/api/sources.go`) — which is served straight from
  `sources.All()`, so this is automatic once the registry is updated.

## Why

- Users cannot discover content they cannot filter or navigate to.
  The Calibre-invisibility bug that prompted this skill was rooted in
  exactly this gap: data existed, but no surface revealed it.
- The registry is the single source of truth. Every layer that forgets
  to consult it re-introduces the drift.
- Enforcement is cheap: fast scoped checks (Go tests, Vitest, ESLint,
  shell lint, explicit preflight) collectively refuse a push that breaks
  the invariant.

---

## Children

| Child                                                                              | Covers                                                                                             |
| ---------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| [media-source-coverage-enforcement](../media-source-coverage-enforcement/SKILL.md) | The seven enforcement layers table and the `data-source-badge-override` escape hatch               |
| [media-source-coverage-playbook](../media-source-coverage-playbook/SKILL.md)       | Step-by-step playbook for adding a new source, non-surfaced sources, and the common-mistakes table |

---

## Related Skills

- [calibre-integration](../calibre-integration/SKILL.md) — the primary source
  that drove this contract (Calibre-imported books must show up in
  filters/dashboards).
- [ui-path-inputs](../ui-path-inputs/SKILL.md) — same two-layer enforcement
  pattern (ESLint rule + shell lint + skill file).
- [route-guards](../route-guards/SKILL.md) — companion frontend invariant
  covering async routes; source filters flow through the same gate
  semantics.
- [library-data-model](../library-data-model/SKILL.md) — broader context on
  the `books` table, including the new `source` column.
