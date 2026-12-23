---
name: "ui-ux-patterns-components"
description: "Component and layout rules for lit-ledger web UI: the mandatory interactive state coverage table (default/hover/focus/active/disabled/loading/error), component API naming consistency, when to use CSS Grid vs Flexbox, and mobile-first responsive patterns with min-width queries. Use when building or reviewing components, layouts, or responsive behavior."
metadata:
  trigger: "component states, hover focus active disabled, component API consistency, css grid, flexbox, card grid, mobile-first, min-width media query, responsive layout"
  category: "feature"
---

# Skill: UI/UX Patterns — Components & Layout

Child of [ui-ux-patterns](../ui-ux-patterns/SKILL.md); the checklist and sibling
topics live in the parent.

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

## Related Skills

- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — parent skill: checklist and topic index.
- [web-design-systems](../web-design-systems/SKILL.md) — the design tokens
  (`--color-primary`, `--space-4`, …) used above.
- [web-accessibility](../web-accessibility/SKILL.md) — the focus-visible and
  keyboard rules behind the state table.
