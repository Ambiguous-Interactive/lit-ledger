# Skill: Async Route Guards — Block, Don't Sibling

<!-- trigger: route guard, wizard guard, auth guard, onboarding gate, feature flag gate, protected route, useAsyncGate | Async route gates MUST wrap routes, block while loading, and own navigation cleanly | Feature -->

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

## Why

**Setup wizard flash (resolved in 2026-04)**: `WizardGuard` sat beside
`<Routes>`; both evaluated on every render. After completion:

1. `finishMutation.onSuccess` invalidated config and navigated to `/`.
2. `WizardGuard` refetched. During refetch, the gate was still observing
   the old outcome and emitted `<Navigate to="/setup">`.
3. A separate `useEffect` in the wizard also watched `completed` and
   fired `navigate("/")`.
4. The three nav sources ping-ponged, painting Dashboard, then back to
   the wizard, then an empty frame while SetupWizard unmounted
   mid-redirect.

The gate pattern below is the minimum correct shape.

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

## How to Implement

```tsx
import { useAsyncGate } from "@/hooks/useAsyncGate";

function MyGate({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();
  const query = useQuery({
    queryKey: ["entitlement"],
    queryFn: fetchEntitlement,
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const gate = useAsyncGate({
    query,
    predicate: (data) => (data?.active ? "pass" : "block"),
  });

  useEffect(() => {
    if (gate.status === "pass" && location.pathname === "/upgrade") {
      navigate("/", { replace: true });
    }
  }, [gate.status, location.pathname, navigate]);

  useEffect(() => {
    if (gate.status === "block" && location.pathname !== "/upgrade") {
      navigate("/upgrade", { replace: true });
    }
  }, [gate.status, location.pathname, navigate]);

  if (gate.status === "loading") return <GateLoader />;
  if (gate.status === "block") {
    return location.pathname === "/upgrade" ? <UpgradePage /> : <GateLoader />;
  }
  return <>{children}</>;
}
```

And on the mutation that flips the gate:

```tsx
const finishMutation = useMutation({
  mutationFn: completeUpgrade,
  onSuccess: (payload) => {
    queryClient.setQueryData(["entitlement"], { active: true, ...payload });
    queryClient.invalidateQueries({ queryKey: ["entitlement"] });
    navigate("/", { replace: true });
  },
});
```

### Canonical implementation

- Hook: `web/src/hooks/useAsyncGate.ts`
- Example gate: `web/src/App.tsx` → `WizardGate`
- Test reference: `web/src/__tests__/WizardGate.test.tsx`
- E2E reference: `web/e2e/wizard-completion.spec.ts` — selectors use
  `page.getByTestId("wizard-finish-button")` and
  `page.getByTestId("dashboard-root")` for copy-insensitive assertions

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

## How to Verify Before Push

```bash
cd web && npm run lint
cd web && npx vitest run src/hooks/__tests__/useAsyncGate.test.ts
cd web && npx vitest run src/__tests__/WizardGate.test.tsx
cd web && npm run typecheck:e2e
cd web && npx playwright test e2e/wizard-completion.spec.ts   # if browser deps installed
make lint-skill-sizes
```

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

## Related Skills

- [ui-ux-patterns](./ui-ux-patterns.md) — loading state patterns
- [web-accessibility](./web-accessibility.md) — loader must announce busy
  via `aria-busy` / `role="status"`
- [comprehensive-testing](./comprehensive-testing.md) — the flash-regression
  scenario is the negative-path test every async gate needs
- [validate-before-commit](./validate-before-commit.md) — run linters
