---
name: "media-source-coverage-enforcement"
description: "How the media-source coverage invariant is enforced — the seven-layer enforcement table (Go tests, Vitest, Playwright, shell lint, ESLint) and the data-source-badge-override escape hatch"
metadata:
  trigger: "lint-source-coverage, source-coverage test, require-source-badge, source-discoverability, enforcement layers, data-source-badge-override, escape hatch"
  category: "feature"
---

# Skill: Media-Source Coverage — Enforcement

Parent skill: [media-source-coverage](../media-source-coverage/SKILL.md)

**Trigger**: When debugging why a source-coverage gate failed or when
considering an escape hatch for a badge-less render.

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

> Note: the Playwright spec `web/e2e/source-discoverability.spec.ts` is
> currently local/manual-only — it is not wired into CI. Run it with
> `cd web && npx playwright test e2e/source-discoverability.spec.ts`
> when touching discoverability-sensitive UI.
