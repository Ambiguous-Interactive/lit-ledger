# Session 099: Dashboard Page Shell

## Scope

Completed one focused Phase 6.5 sub-item:

- Migrate the dashboard surface to the production design-system page shell.

Deferred by design:

- Library grid/list/filtering, book detail/edit, contacts, loans, membership
  management, activity, observability, imports/exports, ebook sync, source
  configuration, and Calibre screens remain open under the Phase 6.5
  high-value web-surface item.

## Changes

- Added a reusable `PageShell` primitive for authenticated app pages.
- Migrated the dashboard header onto the shared shell with a
  `data-page-shell="dashboard"` marker, `data-page-header="dashboard"` marker,
  `ll-eyebrow` section label, token-scale `ll-serif` heading, and semantic
  description slot.
- Converted the dashboard header Add Book link to a `Button asChild` action
  with a `Plus` icon while preserving the `/books/new` target and test id.
- Preserved the existing dashboard summary stat-card, source/media strip,
  reading shelf, recent books, recent loans, `DataErrorState`, `EmptyState`,
  navigability, and density contracts.
- Updated `PLAN.md` and `CHANGELOG.md` for the completed dashboard slice.

## Red-Green Notes

- Added a focused dashboard shell test that failed against the legacy local
  wrapper because the dashboard root had no page-shell marker, page-header
  marker, eyebrow label, or token-scale heading contract.
- Implemented `PageShell` and migrated `Dashboard` until the focused shell test
  passed.
- Added a zero-count reading-shelf badge regression to pin the existing
  `count == null` behavior so `0` remains a linked count instead of being hidden
  by a future truthy check.
- Added focused `PageShell` tests for shell structure, non-rendering slot
  suppression, and renderable numeric zero slots after adversarial review found
  reusable slot-presence edge cases.

## Review Loop

- Initial explorer sub-agent independently identified the page-shell/header
  migration as the smallest complete dashboard design-system slice and
  recommended the zero-count badge regression.
- Implementation review found a TypeScript-only issue in the new dashboard
  zero-count test (`closest()` inferred `Element` before `within()`); fixed by
  narrowing the closest result to `HTMLElement`.
- Adversarial review found `PageShell` would render empty wrappers for boolean
  and empty-string slot values; fixed with a renderable-slot helper that keeps
  numeric `0` valid.
- The first adversarial recheck found empty arrays from JSX map expressions
  still counted as renderable; fixed by recursively checking array slot
  contents.
- The second adversarial recheck found empty fragments wrapping empty arrays
  still counted as renderable; fixed by detecting `React.Fragment` and
  recursively checking its children.
- The third adversarial recheck found empty non-array iterables could still
  render empty wrappers; fixed by normalizing iterable slot contents and
  rendering the normalized children.

## Verification

Passed:

- `npm run test --workspace web -- --run src/pages/__tests__/Dashboard.test.tsx -t "production page shell"`
- `npm run test --workspace web -- --run src/components/__tests__/PageShell.test.tsx`
- `npm run test --workspace web -- --run src/pages/__tests__/Dashboard.test.tsx`
- `npm run test --workspace web -- --run src/__tests__/dashboard-states-navigable.test.tsx`
- `npm run test --workspace web -- --run src/__tests__/dashboard-density.test.tsx`
- `npm run test --workspace web -- --run src/__tests__/stat-card-link-contract.test.tsx`
- `npm run typecheck:test --workspace web`
- `cd web && npx eslint src/components/page-shell.tsx src/components/__tests__/PageShell.test.tsx src/pages/Dashboard.tsx src/pages/__tests__/Dashboard.test.tsx --max-warnings=0`
- `make generate-skills-index`
- `make lint-skill-sizes`
- `make lint-llm-instructions`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

Intermittency note: several early Vitest attempts timed out before importing
tests while other checks/sub-agents were active. The focused one-at-a-time
reruns listed above completed successfully on the main thread.
