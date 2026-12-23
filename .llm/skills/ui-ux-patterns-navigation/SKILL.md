---
name: "ui-ux-patterns-navigation"
description: "Navigation and performance patterns for lit-ledger web UI: nav landmarks with aria-current, 5-7 item cap, breadcrumbs, the enforced Clickability Contract (stat cards must link, rows must link to owning entities, back-links required, dashboard density caps, no div onClick), and Core Web Vitals targets (LCP/INP/CLS) with quick wins. Use when building navigation, dashboards, or tuning web performance."
metadata:
  trigger: "navigation patterns, aria-current, breadcrumbs, clickability contract, StatCard must link, dashboard density caps, div onClick forbidden, core web vitals, LCP, INP, CLS"
  category: "feature"
---

# Skill: UI/UX Patterns — Navigation & Web Vitals

Child of [ui-ux-patterns](../ui-ux-patterns/SKILL.md); the checklist and sibling
topics live in the parent.

## Navigation Patterns

- Use `<nav>` with `aria-label` for navigation landmarks
- Highlight the current page with `aria-current="page"`
- Keep primary navigation to 5-7 top-level items maximum
- Provide breadcrumbs for deep hierarchies (use `<ol>` with structured data)

### Clickability Contract

Every visible number, stat, or row that implies an owning entity must
navigate somewhere. The following rules are enforced by custom ESLint
rules, belt-guard shell scripts, Vitest contract tests, and Playwright
specs landed under Phase 5:

1. Stat-shaped elements (large count + label, e.g. `<StatCard>`) MUST be
   wrapped in a `<Link>` or carry an explicit `as="static"` escape.
   Enforced by `lit-ledger/stat-card-must-link` +
   `scripts/lint-stat-card-link.sh`.
2. List rows whose metadata implies an owning entity (loan → contact,
   review → book) MUST link to that entity. Covered by the
   `stat-card-link-contract` and route-reachability Vitest suites.
3. Pages under nested routes MUST render a back-link or breadcrumb to
   their parent. Enforced by `lit-ledger/detail-page-requires-backlink`
   and the `detail-page-backlink` Playwright spec.
4. Dashboard density respects `DASHBOARD_DENSITY_CAPS` (12 StatCards,
   14 top-level Cards — aligned with the plan's ≤14 first-paint budget).
   Raising a cap requires a rationale comment next to the bump. Enforced
   by `lit-ledger/dashboard-density-cap` +
   `web/src/__tests__/dashboard-density.test.tsx` (counting semantics
   shared via the `data-card-root` / `data-testid^="stat-card"` DOM
   markers and the AST-exact `Card` / `StatCard` openers).
5. `<div onClick>` is forbidden. Use `<button>` or `<Link>`. Enforced by
   `jsx-a11y/no-static-element-interactions` (error severity).

## Core Web Vitals

| Metric | Target  | What It Measures           | Key Lever                       |
| ------ | ------- | -------------------------- | ------------------------------- |
| LCP    | < 2.5s  | Largest visible element    | Optimize images, font load      |
| INP    | < 200ms | Interaction responsiveness | Reduce JS blocking, debounce    |
| CLS    | < 0.1   | Visual stability           | Set image dimensions, no shifts |

Quick wins:

- Set explicit `width` and `height` on `<img>` and `<video>`
- Use `aspect-ratio` for responsive media; `loading="lazy"` on below-fold images
- Use `fetchpriority="high"` on the LCP image
- Avoid injecting content above existing content after load
- Use `font-display: swap` and preload critical fonts
- Defer non-critical JS with `defer` or dynamic `import()`

## Related Skills

- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — parent skill: checklist and topic index.
- [web-accessibility](../web-accessibility/SKILL.md) — the landmark and
  ARIA rules behind `aria-label` / `aria-current`.
- [web-design-systems](../web-design-systems/SKILL.md) — design tokens for
  spacing and typography budgets.
