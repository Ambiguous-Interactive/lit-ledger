---
name: "ui-empty-error-states"
description: "Severity ladder + zero-count policy + two-stage onboarding gate for fetch/empty/error UIs"
metadata:
  trigger: "empty-state, error-state, fetch-error, DataErrorState, EmptyState, StatCard, hideWhenZero, showWhenZero, onboarding, OnboardGate, SetupWizard, LibrarySeedWizard, wizard_completed, library_seeded, fresh-install"
  category: "feature"
---

**Trigger**: When building dashboards, list views, stat cards, or any
component that renders the result of a fetch (React Query / SWR), and when
deciding what to show before a user has seeded the library.

> All component, prop, ESLint rule, and test identifiers in this skill
> are live. Cross-references point at landed code.

---

## When to Use

- Rendering the result of any `useQuery` / SWR / fetch hook in a card,
  list, table, or dashboard tile
- Choosing whether a zero-count card hides or surfaces itself
- Wiring a route through `/setup` → `/onboard` → `/dashboard`
- Reviewing a PR that adds raw "Failed to load…" text or hardcoded red
  error copy

## When NOT to Use

- Form validation errors and destructive-action confirmations — those are
  blocking errors with `role="alert"`; see [ui-ux-patterns](../ui-ux-patterns/SKILL.md)
- Pure loading skeletons with no data yet — see ui-ux-patterns Loading
  States. This skill picks up once the fetch resolves.

---

## Severity Ladder

Three rungs. Pick the lowest one that honestly describes the situation.

| Rung           | Trigger                                                   | Component                                          | ARIA            | Color                                         |
| -------------- | --------------------------------------------------------- | -------------------------------------------------- | --------------- | --------------------------------------------- |
| Empty          | Fetch succeeded, zero rows                                | `<EmptyState>` (`@/components/EmptyState`)         | `role="status"` | `text-muted-foreground`                       |
| Degraded       | Fetch failed or subsystem unavailable, transient          | `<DataErrorState>` (`@/components/DataErrorState`) | `role="status"` | `text-muted-foreground` + subtle warning icon |
| Blocking error | Form save failure, auth required, destructive op rejected | inline alert / banner                              | `role="alert"`  | `text-destructive` may be used                |

Distinguishing **degraded** from **blocking**:

- A list endpoint returning 500 on a dashboard tile is **degraded** —
  the rest of the page still renders, the user can keep working, retry
  is offered. Do NOT shout in red.
- A POST that fails to save the user's edit is **blocking** — the user's
  intent did not complete and they MUST be told assertively.

---

## Children

| Child                                                                            | Covers                                                                                             |
| -------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| [ui-empty-error-states-zero-count](../ui-empty-error-states-zero-count/SKILL.md) | `<StatCard>` hideWhenZero/showWhenZero decision matrix, zero-policy ESLint rule, StatCard playbook |
| [ui-empty-error-states-onboarding](../ui-empty-error-states-onboarding/SKILL.md) | Two-stage wizard_completed/library_seeded gate, OnboardGate, multi-source page error boundaries    |

---

## Anti-patterns

| Anti-pattern                                                            | Instead                                                                    |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| `<p className="text-destructive">Failed to load…</p>` for a fetch error | `<DataErrorState onRetry={refetch} />`                                     |
| Multiple sections each shouting the same fetch error in red             | Collapse to one banner OR use the subtle per-section `<DataErrorState>`    |
| `<StatCard count={0} />` with no `hideWhenZero` / `showWhenZero` opt-in | Add the explicit prop; the choice MUST be visible at the call site         |
| Surfacing raw HTTP status (`500 Internal Server Error`) to the user     | Render `<DataErrorState onRetry={refetch} />`; log the status separately   |
| Storing onboarding flags in `localStorage`                              | Use server config keys `wizard_completed` and `library_seeded`             |
| Conditionally rendering the dashboard before both gate queries resolve  | Block in `OnboardGate` until both queries settle; show a Suspense skeleton |

## Enforcement Map

| Invariant                                               | Enforcement layer                                                                                     |
| ------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| No raw "Failed to load" / red fetch-error text          | `lit-ledger/no-raw-data-error-text` ESLint rule + `web/src/__tests__/no-failed-to-load-text.test.tsx` |
| `<StatCard>` zero-policy explicit                       | `lit-ledger/stat-card-zero-policy` ESLint rule                                                        |
| Fresh-install dashboard renders cleanly                 | `web/src/__tests__/dashboard-fresh-install.test.tsx`                                                  |
| Two-stage gate prevents dashboard flash                 | `web/src/__tests__/OnboardGate.test.tsx`                                                              |
| Backend list endpoints return `200` + `[]` for empty DB | `internal/api/fresh_install_handlers_test.go`                                                         |

## Playbook: Wiring a Fetch into a Tile

1. `const { data, isLoading, isError, refetch } = useQuery(...)`.
2. While `isLoading`: render the skeleton (see ui-ux-patterns Loading
   States).
3. On `isError`: render `<DataErrorState onRetry={refetch} />`. Do NOT
   render red text and do NOT include the HTTP status.
4. On success with empty data: render `<EmptyState>` with a friendly
   message and (optionally) a CTA. Use `role="status"`.
5. On success with data: render the content normally.

---

## Related Skills

- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — broader loading / error / empty
  patterns, Clickability Contract for StatCard navigation.
- [web-accessibility](../web-accessibility/SKILL.md) — `role="alert"` vs
  `role="status"` semantics.
- [route-guards](../route-guards/SKILL.md) — async route gating that the
  two-stage onboarding gate composes on top of.
- [defensive-programming](../defensive-programming/SKILL.md) — error-path
  handling at the data layer that feeds these UIs.
