---
name: "route-guards"
description: "Async route gates MUST wrap routes, block while loading, and own navigation cleanly"
metadata:
  trigger: "route guard, wizard guard, auth guard, onboarding gate, feature flag gate, protected route, useAsyncGate"
  category: "feature"
---

**Trigger**: When adding, editing, or reviewing any React route gate in
`web/src/` that decides which routes render based on async state
(authentication, onboarding completion, feature flags, license checks, etc.).

**Audience**: Any contributor — human or LLM — touching frontend routing.

---

## The Rule

Async route gates **MUST**:

1. Read their source-of-truth via `useQuery` (or equivalent settled-state
   machine) and classify through `useAsyncGate` from `@/hooks/useAsyncGate`.
2. Keep `data` authoritative. Once the cache holds a trusted value (even
   after an optimistic `setQueryData`), the gate must decide immediately —
   no loader flash just because a refetch is in flight. Block only when
   there is no data and no prior settled outcome.
3. **Wrap** the protected `<Routes>` tree, never sit as a sibling to it.
   Sibling guards (`<Guard /><Routes />`) evaluate in parallel and paint a
   frame of the wrong subtree before the guard's navigation resolves.
4. Render the blocked branch **directly**, not inside a nested `<Routes>`
   subtree. A nested `<Routes>` unmounts the blocked page when the gate
   flips to `pass` — which happens WHILE the triggering mutation's
   `onSuccess` is still running, risking "setState on unmounted
   component" and losing in-flight work.
5. Navigate imperatively via `useNavigate` inside `useEffect` for ALL gate
   redirects (both `/setup` → `/` on pass and any path → `/setup` on
   block). Never emit `<Navigate>` synchronously during a render cycle
   where another subtree may also be rendering.
6. Have **exactly one** navigation source on mutation success
   (`onSuccess` in a mutation). Inside that handler, the order must be:
   `queryClient.setQueryData(scopedKey, nextValue)` →
   `queryClient.invalidateQueries({ queryKey: scopedKey })` → `navigate(path)`.
   Scope the invalidation to the exact key; do not invalidate broadly.
7. Opt the gate's query out of background refetching unless a fresh
   server read is genuinely required (`staleTime: Infinity`,
   `refetchOnWindowFocus: false`). Write-once settings like "wizard
   completed" must never flash a loader on tab refocus.
8. Ship tests covering:
   - initial-pending loader (no protected route paints)
   - settled-block (guard renders the gate, not the protected tree)
   - settled-pass (guard renders the protected tree, not the gate)
   - direct-nav-blocked: hitting a protected path while blocked redirects
     to the wizard without painting the protected page
   - direct-nav-passed: hitting `/setup` while passed redirects to `/`
     without painting the wizard
   - flash-regression: simulate mutation success with optimistic cache
     write + invalidation + imperative nav and assert the protected tree
     paints exactly once and the gate tree does not re-mount

## When It Applies

Any top-level gate controlling route visibility based on async server state:

- Wizard / onboarding completion
- Authentication (`/login` redirect)
- Feature flags / license entitlements
- Tenant / workspace selection before app access

## When It Does NOT Apply

- Component-level conditional rendering within a single route (use plain
  `useQuery` branching).
- Role-based UI affordance toggling (show/hide a button — not a redirect).
- Purely client-side state (query string flags, cookies without server
  validation).

## Anti-Patterns

- **Sibling guard + routes** (`<Guard /><Routes />` as siblings in the same
  parent). Always wrap routes as children of the gate.
- **Nested `<Routes>` in the blocked branch**. Render the blocked page
  directly; otherwise the subtree unmounts the moment the gate flips.
- **Duplicate navigation sources**. If a mutation `onSuccess` navigates,
  delete any `useEffect` that watches "completed" for the same purpose.
- **Using `<Navigate>` from render inside a gate**. Gate redirects are
  imperative — always `useNavigate` inside `useEffect`.
- **Relying on `invalidateQueries` alone**. Always `setQueryData` with the
  authoritative post-mutation value before invalidating and navigating;
  invalidation is for eventual reconciliation, not gate correctness.
- **Leaving `refetchOnWindowFocus` on**. Write-once values must not
  retrigger the gate's loader every time the tab regains focus.

## Pre-landing Checklist

- [ ] Gate wraps `<Routes>` as a parent, not as a sibling
- [ ] Uses `useAsyncGate` (or explicitly documents why it cannot)
- [ ] Blocked branch renders the blocked page directly, no nested `<Routes>`
- [ ] All gate redirects are imperative (`useNavigate` in `useEffect`)
- [ ] Exactly one `navigate(...)` source per successful mutation
- [ ] Mutation `onSuccess` order: `setQueryData` → `invalidateQueries` → `navigate`
- [ ] Invalidation is scoped to the specific key, not a broad prefix
- [ ] Gate's query disables focus/stale-based refetches when appropriate
- [ ] Unit test covers loader, block, pass, data-authoritative mid-refetch
- [ ] Integration test mounts the real `AppBody` and asserts protected
      routes do NOT paint during pending / blocked states
- [ ] E2E test asserts URL transitions `/{from} → /{to}` exactly once
      and no ping-pong back
- [ ] No console errors in e2e spec

---

## Children

| Child                                                                  | Covers                                                                                                    |
| ---------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| [route-guards-implementation](../route-guards-implementation/SKILL.md) | The setup-wizard flash incident, the full gate + mutation implementation, canonical refs, verify commands |

---

## Related Skills

- [route-guards-implementation](../route-guards-implementation/SKILL.md) — the
  reference gate implementation.
- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — loading state patterns
- [web-accessibility](../web-accessibility/SKILL.md) — loader must announce busy
  via `aria-busy` / `role="status"`
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — the flash-regression
  scenario is the negative-path test every async gate needs
- [validate-before-commit](../validate-before-commit/SKILL.md) — run linters
