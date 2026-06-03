# Skill: UI/UX Patterns

<!-- trigger: ui, ux, component, layout, responsive, form, loading-state, empty-state, navigation, web-vitals | UI/UX best practices for building web interfaces | Feature -->

**Trigger**: When building or reviewing web UI components, layouts, or
interaction patterns.

---

## When to Use

- Building UI components (buttons, cards, modals, forms)
- Designing page layouts and navigation
- Implementing loading, error, or empty states
- Reviewing UI for usability and performance
- Adding responsive behavior or micro-interactions

## When NOT to Use

- Backend API logic with no UI surface
- Design token/color/typography decisions (use web-design-systems)
- Accessibility-specific audits (use web-accessibility)

---

## Component Design Rules

### Consistent State Coverage

Every interactive component MUST handle these states:

| State    | Description            | Required |
| -------- | ---------------------- | -------- |
| Default  | Normal resting state   | Yes      |
| Hover    | Mouse over (non-touch) | Yes      |
| Focus    | Keyboard focus visible | Yes      |
| Active   | Being pressed/clicked  | Yes      |
| Disabled | Non-interactive        | Yes      |
| Loading  | Awaiting async result  | If async |
| Error    | Invalid or failed      | If input |

```css
/* RIGHT — all interactive states */
.btn {
  background: var(--color-primary);
}
.btn:hover {
  background: var(--color-primary-hover);
}
.btn:focus-visible {
  outline: 2px solid var(--color-focus);
  outline-offset: 2px;
}
.btn:active {
  transform: scale(0.98);
}
.btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
```

### Component API Consistency

Keep prop/attribute names and value scales consistent across a component
library (e.g. `size="lg"` everywhere, never `dimension="large"` on one and
`size="big"` on another).

## Layout Patterns

### Use CSS Grid and Flexbox Appropriately

| Pattern      | Use Grid            | Use Flexbox         |
| ------------ | ------------------- | ------------------- |
| Page layout  | Yes — 2D grid areas | No                  |
| Card grid    | Yes — auto-fill/fit | No                  |
| Nav/toolbar  | No                  | Yes — single axis   |
| Centering    | Yes — place-items   | Yes — align/justify |
| Content flow | No                  | Yes — flex-wrap     |

```css
/* Responsive card grid — no media queries needed */
.card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: var(--space-4);
}
```

### Mobile-First Responsive Design

Write base styles for mobile, then layer up with `min-width` queries
(never `max-width` overrides down):

```css
.sidebar {
  width: 100%;
}
@media (min-width: 768px) {
  .sidebar {
    width: 300px;
  }
}
```

## Application States

### Loading States

Prefer skeleton screens over spinners for content areas:

```html
<!-- Skeleton screen for a card -->
<div class="card skeleton" aria-busy="true" aria-label="Loading content">
  <div class="skeleton-line skeleton-line--heading"></div>
  <div class="skeleton-line skeleton-line--full"></div>
  <div class="skeleton-line skeleton-line--short"></div>
</div>
```

Rules:

- Use `aria-busy="true"` on loading containers
- Match skeleton shapes to expected content layout
- Use spinners only for discrete actions (button submit, inline fetch)

### Error States

```html
<!-- WRONG — generic unhelpful error -->
<p class="error">Something went wrong.</p>

<!-- RIGHT — specific, actionable error -->
<div role="alert" class="error-banner">
  <p>
    <strong>Could not save changes.</strong> The server returned a timeout.
    <button type="button">Retry</button>
  </p>
</div>
```

Rules:

- Use `role="alert"` for errors that need immediate attention
- Provide a specific message and a recovery action
- Never show raw stack traces or status codes to users
- For fetch-result errors (React Query/SWR), use `<DataErrorState>` — see [ui-empty-error-states](./ui-empty-error-states.md) for the severity ladder

### Empty States

```html
<div class="empty-state">
  <img src="/illustrations/no-results.svg" alt="" />
  <h2>No projects yet</h2>
  <p>Create your first project to get started.</p>
  <a href="/projects/new" class="btn btn-primary">Create Project</a>
</div>
```

Rules:

- Explain what the user is seeing (or not seeing)
- Provide a clear primary action to resolve the empty state
- Use illustrations sparingly — keep them decorative (`alt=""`)
- Use `<EmptyState>` from `@/components/EmptyState` — see [ui-empty-error-states](./ui-empty-error-states.md)

## Form Design

See [web-accessibility](./web-accessibility.md) for complete ARIA and label
requirements; this section covers UX-level patterns only.

### Labels and Validation

```html
<!-- WRONG — placeholder-only label -->
<input type="email" placeholder="Email address" />

<!-- RIGHT — visible label, helpful error -->
<label for="email">Email address</label>
<input
  type="email"
  id="email"
  aria-describedby="email-error"
  aria-invalid="true"
  required
/>
<p id="email-error" class="field-error">Enter a valid email address.</p>
```

Rules:

- Every input MUST have a visible `<label>`
- Use `aria-describedby` to link error messages
- Validate on blur and on submit (not only on submit)
- Mark invalid fields with `aria-invalid="true"`
- Group related fields with `<fieldset>` and `<legend>`

### Touch and Click Targets

```css
/* Recommended target sizes — WCAG 2.2 AA minimum is 24px */
.btn,
.link,
input[type="checkbox"] + label {
  min-height: 44px; /* 44px recommended (Apple HIG / WCAG best practice) */
  min-width: 44px;
  padding: var(--space-2) var(--space-4);
}
```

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

## Checklist

- [ ] All interactive components handle all required states
- [ ] Layout uses Grid/Flexbox appropriately (no float hacks)
- [ ] Mobile-first responsive approach
- [ ] Loading, error, and empty states are implemented
- [ ] Every form input has a visible label
- [ ] Touch targets are at least 24x24px (44x44 recommended)
- [ ] Core Web Vitals targets considered (LCP/INP/CLS, no layout shifts)

---

## Related Skills

- [web-design-systems](./web-design-systems.md) — design tokens and design-system docs
- [web-accessibility](./web-accessibility.md) — WCAG compliance for all UI
- [defensive-programming](./defensive-programming.md) — error handling
- [ui-empty-error-states](./ui-empty-error-states.md) — fetch empty/degraded/blocking ladder
