# Skill: UI Empty / Error / Onboarding Gate States

<!-- trigger: empty-state, error-state, fetch-error, DataErrorState, EmptyState, StatCard, hideWhenZero, showWhenZero, onboarding, OnboardGate, SetupWizard, LibrarySeedWizard, wizard_completed, library_seeded, fresh-install | Severity ladder + zero-count policy + two-stage onboarding gate for fetch/empty/error UIs | Feature -->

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
  blocking errors with `role="alert"`; see [ui-ux-patterns](./ui-ux-patterns.md)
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

## Decision Matrix: Zero-Count Cards

`<StatCard>` with `count === 0` has two policies
(`hideWhenZero`/`showWhenZero`):

| Policy                          | Use when                                   | Trade-off                            |
| ------------------------------- | ------------------------------------------ | ------------------------------------ |
| Hide (`hideWhenZero` — default) | The card is meaningful only with data      | Cleaner dashboard; less discoverable |
| Show (`showWhenZero={true}`)    | The card's _presence_ itself is the signal | Discoverable; more clutter           |

Examples of legitimate `showWhenZero={true}`:

- Source registry tiles ("Calibre source exists, you just have no books
  in it yet") — presence communicates the connector is wired.
- Onboarding scaffolding tiles meant to invite the first action.

Always make the choice **explicit** at the call-site. The
`lit-ledger/stat-card-zero-policy` ESLint rule rejects a `<StatCard>`
that could render with `count === 0` and supplies neither prop.

## Two-Stage Onboarding Gate

Two server-side config keys gate the dashboard. Both live in the
config table — never `localStorage` (clearing browser data should not
re-trigger the wizard).

```text
                 ┌─────────────────┐
  request /  →   │ wizard_completed │  no  →  redirect /setup  (SetupWizard:
                 │       == true?   │           sources, LLM, themes)
                 └────────┬────────┘
                          │ yes
                          ▼
                 ┌──────────────────────┐
                 │ library_seeded == true│  no  →  redirect /onboard
                 │  OR totalBooks > 0?  │         (LibrarySeedWizard: Add-a-Book /
                 └────────┬─────────────┘          Connect-Calibre / Import)
                          │ yes
                          ▼
                    /dashboard renders
```

- **Stage 1 — `wizard_completed`**: gates `/setup`. The existing
  `WizardGate` (see `web/src/App.tsx`) covers initial config (source
  connectors, LLM provider keys, theme) via `SetupWizard`.
- **Stage 2 — `library_seeded`** OR `totalBooks > 0`:
  gates `/onboard`. `LibrarySeedWizard` offers three entry points:
  Add-a-Book, Connect-Calibre, Import (TSV/CSV/OPML).
- **Stage 3**: dashboard renders. All tiles assume seeded data is the
  _normal_ path; empty tiles default to `hideWhenZero`.

The `OnboardGate` component in [web/src/App.tsx](web/src/App.tsx) wraps
the existing `WizardGate` and MUST resolve both stages before rendering
children to avoid a flash of dashboard between the queries.

### Multi-source pages

Pages combining a snapshot fetch with an SSE patch stream MUST wrap the
page body in `<ErrorBoundary>` and render three explicit branches
(loading / error / ready) themselves; never delegate the error path to a
single child. A child swallowing the error leaves the page blank on
first load — see Activity page regression. Reset with a manual nonce so
a transient failure doesn't poison the cache permanently.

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
| Skill stays under 300 lines                             | `make lint-skill-sizes`                                                                               |

## Playbook: Wiring a Fetch into a Tile

1. `const { data, isLoading, isError, refetch } = useQuery(...)`.
2. While `isLoading`: render the skeleton (see ui-ux-patterns Loading
   States).
3. On `isError`: render `<DataErrorState onRetry={refetch} />`. Do NOT
   render red text and do NOT include the HTTP status.
4. On success with empty data: render `<EmptyState>` with a friendly
   message and (optionally) a CTA. Use `role="status"`.
5. On success with data: render the content normally.

## Playbook: Adding a New StatCard

1. Decide policy: is the card meaningful at zero? If no →
   `hideWhenZero`. If yes (presence is the signal) →
   `showWhenZero={true}` with a comment explaining why.
2. Pass `to={...}` (Clickability Contract) or `as="static"`.
3. Add a Vitest covering both the zero-render branch and the populated
   branch.
4. Run `cd web && npm run lint && npx vitest run`.

---

## Related Skills

- [ui-ux-patterns](./ui-ux-patterns.md) — broader loading / error / empty
  patterns, Clickability Contract for StatCard navigation.
- [web-accessibility](./web-accessibility.md) — `role="alert"` vs
  `role="status"` semantics.
- [route-guards](./route-guards.md) — async route gating that the
  two-stage onboarding gate composes on top of.
- [defensive-programming](./defensive-programming.md) — error-path
  handling at the data layer that feeds these UIs.
