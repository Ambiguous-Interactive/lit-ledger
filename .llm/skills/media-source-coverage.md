# Skill: Media-Source Coverage Invariant

<!-- trigger: source badge, sources registry, SourceBadge, source filter, by-source, book provenance, new media source | Keep every Surfaced source in internal/sources/registry.go wired into UI filters, dashboards, badges, ingestion stamping, and the books.source CHECK list | Feature -->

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

## Enforcement Layers

| Layer                                                | What it catches                                                                        | Runner                           |
| ---------------------------------------------------- | -------------------------------------------------------------------------------------- | -------------------------------- |
| Go test `internal/sources/registry_test.go`          | Registry shape, CHECK-list drift, RouteSlug transform                                  | `go test ./internal/sources/...` |
| Go test `internal/db/migrations_book_source_test.go` | Migration CHECK text matches `sources.CheckConstraintList()`                           | `go test ./internal/db/...`      |
| Vitest `web/src/__tests__/source-coverage.test.tsx`  | FilterPanel checkbox, Dashboard StatCard, BookCard badge per surfaced source           | `cd web && npx vitest run`       |
| Playwright `web/e2e/source-discoverability.spec.ts`  | `/library?source=<id>` renders, Dashboard strip reachable                              | `cd web && npx playwright test`  |
| Shell `scripts/lint-source-coverage.sh`              | grep-level check that each surfaced id appears in all required files                   | `make lint-source-coverage`      |
| ESLint `web/eslint-rules/require-source-badge.js`    | JSX that renders both `book.title` and `book.source` without a sibling `<SourceBadge>` | `cd web && npm run lint`         |
| Pre-push hook                                        | Prints full-gate guidance for reliability-sensitive changes                            | `.githooks/pre-push`             |

Skill size ceiling enforced by `make lint-skill-sizes` (<=300 lines).

---

## Escape Hatch

Some book-like renders — printable lists, export previews, embedded
widgets — may legitimately omit the badge. Mark the opener with the
attribute `data-source-badge-override="allowed"` and leave a code
comment explaining why. Both the ESLint rule and the shell lint honor
this marker.

```tsx
// Rendered into a print stylesheet; badges are visually noisy here.
return (
  <article data-source-badge-override="allowed">
    <h2>{book.title}</h2>
  </article>
);
```

Use the escape hatch sparingly. Reviewers should push back on new
usages; they do not count toward coverage.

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

> Note: the Playwright spec `web/e2e/source-discoverability.spec.ts` is
> currently local/manual-only — it is not wired into CI. Run it with
> `cd web && npx playwright test e2e/source-discoverability.spec.ts`
> when touching discoverability-sensitive UI.

---

## Common Mistakes

| Mistake                                                           | Consequence                                                                                                                                             |
| ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Adding a registry entry without updating the migration CHECK list | Backend tests fail fast; ingestion writes are rejected at the DB layer.                                                                                 |
| Stamping a brand-new id the registry doesn't know about           | `sources.Valid` rejects the row; the service layer returns `ValidationError`.                                                                           |
| Rendering `book.title` in a new component without `<SourceBadge>` | ESLint rule fires; push is blocked. Add the badge or the escape hatch.                                                                                  |
| Removing a source without a migration                             | Old rows still reference the id; the `CHECK` constraint now rejects them on updates, and counts drift into the "other" bucket. Plan removals carefully. |
| Renaming the `DisplayName` only                                   | OK; persisted ids are unaffected. The Dashboard strip and filter re-render with the new label automatically.                                            |

---

## Related Skills

- [calibre-integration](./calibre-integration.md) — the primary source
  that drove this contract (Calibre-imported books must show up in
  filters/dashboards).
- [ui-path-inputs](./ui-path-inputs.md) — same two-layer enforcement
  pattern (ESLint rule + shell lint + skill file).
- [route-guards](./route-guards.md) — companion frontend invariant
  covering async routes; source filters flow through the same gate
  semantics.
- [library-data-model](./library-data-model.md) — broader context on
  the `books` table, including the new `source` column.
