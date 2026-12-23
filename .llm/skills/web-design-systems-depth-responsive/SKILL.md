---
name: "web-design-systems-depth-responsive"
description: "Depth strategy (borders vs shadows vs layered surfaces) with a shadow scale, and responsive behavior: mobile-first breakpoint tokens (sm/md/lg/xl) plus container queries for component-level responsiveness. Use when choosing an elevation strategy or documenting breakpoints in a design-system doc."
metadata:
  trigger: "depth, elevation, box-shadow, shadow scale, layered surfaces, breakpoints, responsive behavior, container queries, mobile-first"
  category: "feature"
---

# Skill: Web Design Systems — Depth & Responsive

Child of [web-design-systems](SKILL.md); the checklist and the
doc-format/token children live in the parent.

## Depth and Elevation

Pick ONE depth strategy and apply consistently:

| Strategy   | When to Use            | Example                                 |
| ---------- | ---------------------- | --------------------------------------- |
| Borders    | Flat/minimal design    | `border: 1px solid var(--color-border)` |
| Shadows    | Elevated cards, modals | `box-shadow: 0 1px 3px rgba(0,0,0,.1)`  |
| Background | Layered surfaces       | Distinct `--color-surface-{n}` tokens   |

Define a shadow scale:

```css
:root {
  --shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.05);
  --shadow-md: 0 4px 6px rgba(0, 0, 0, 0.07);
  --shadow-lg: 0 10px 15px rgba(0, 0, 0, 0.1);
}
```

## Responsive Behavior

Document breakpoints in the design-system doc (all values are `min-width` for
mobile-first):

| Token | Value  | Target       |
| ----- | ------ | ------------ |
| sm    | 640px  | Large phones |
| md    | 768px  | Tablets      |
| lg    | 1024px | Laptops      |
| xl    | 1280px | Desktops     |

Use container queries for component-level responsiveness when supported:

```css
.card-container {
  container-type: inline-size;
}

@container (min-width: 400px) {
  .card {
    flex-direction: row;
  }
}
```

## Related Skills

- [web-design-systems](SKILL.md) — parent skill: checklist and overview.
- [web-design-systems-doc-format](../web-design-systems-doc-format/SKILL.md) —
  the doc skeleton's Depth and Responsive sections.
- [web-design-systems-tokens](../web-design-systems-tokens/SKILL.md) — the
  color/surface/radius tokens referenced here.
