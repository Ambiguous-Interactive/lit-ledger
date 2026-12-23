---
name: "route-guards-implementation"
description: "Reference implementation for async route gates: the 2026-04 setup-wizard flash incident that motivated the rule, the full useAsyncGate gate component with imperative useEffect redirects, the mutation onSuccess ordering (setQueryData → invalidateQueries → navigate), canonical hook/gate/test/E2E references, and the verify-before-push commands. Use when implementing or debugging a specific route gate."
metadata:
  trigger: "WizardGuard, useAsyncGate implementation, gate flash, ping-pong redirect, setQueryData onSuccess, GateLoader, WizardGate test, wizard-completion e2e, verify route gate"
  category: "feature"
---

# Skill: Route Guards — Implementation

Child of [route-guards](../route-guards/SKILL.md); the rule, anti-patterns, and
pre-landing checklist live in the parent.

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

## How to Verify Before Push

```bash
cd web && npm run lint
cd web && npx vitest run src/hooks/__tests__/useAsyncGate.test.ts
cd web && npx vitest run src/__tests__/WizardGate.test.tsx
cd web && npm run typecheck:e2e
cd web && npx playwright test e2e/wizard-completion.spec.ts   # if browser deps installed
make lint-skill-sizes
```

## Related Skills

- [route-guards](../route-guards/SKILL.md) — parent skill: the rule, anti-patterns,
  and pre-landing checklist.
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — the
  flash-regression scenario is the negative-path test every async gate
  needs.
- [validate-before-commit](../validate-before-commit/SKILL.md) — run
  linters before handoff.
