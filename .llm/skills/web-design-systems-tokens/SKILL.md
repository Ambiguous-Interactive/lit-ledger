---
name: "web-design-systems-tokens"
description: "Design tokens as CSS custom properties: semantic naming over magic values, the 4px/8px spacing scale, WCAG 2.2 AA color palette rules with light/dark modes and color-scheme, clamp()-based typography scale, and the border-radius scale. Use when defining or updating design tokens in CSS or a design-system doc."
metadata:
  trigger: "css custom properties, design tokens, spacing scale, 4px grid, color palette, wcag contrast, color-scheme, dark mode, typography scale, clamp, border-radius"
  category: "feature"
---

# Skill: Web Design Systems — Tokens

Child of [web-design-systems](../web-design-systems/SKILL.md); the checklist and the
doc-format/depth children live in the parent.

## Design Tokens as CSS Custom Properties

Always define tokens as CSS custom properties on `:root`. Use semantic names,
not literal values.

```css
/* WRONG — magic values scattered everywhere */
.card {
  background: #ffffff;
  padding: 16px;
  border-radius: 8px;
  font-size: 14px;
}

/* RIGHT — tokens from the design system */
.card {
  background: var(--color-surface);
  padding: var(--space-4);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
}
```

## Spacing System (4px/8px Grid)

Use a consistent spacing scale based on a 4px base unit:

```css
:root {
  --space-0: 0;
  --space-1: 0.25rem; /* 4px  */
  --space-2: 0.5rem; /* 8px  */
  --space-3: 0.75rem; /* 12px */
  --space-4: 1rem; /* 16px */
  --space-6: 1.5rem; /* 24px */
  --space-8: 2rem; /* 32px */
  --space-12: 3rem; /* 48px */
  --space-16: 4rem; /* 64px */
}
```

Rules:

- Component internal padding: `--space-3` to `--space-4`
- Between sibling components: `--space-4` to `--space-6`
- Section-level gaps: `--space-8` to `--space-16`
- Never use arbitrary pixel values — always use a token
- Prefer CSS logical properties (`margin-inline`, `padding-block`) over
  physical properties (`margin-left`, `padding-top`) for i18n support

## Color Palette Rules

- Define semantic tokens (`--color-primary`), not raw hex values
- When documenting token tables, add or update an automated parity check against
  the runtime token source so docs, CSS fallbacks, and theme code cannot drift
- Every foreground/background pair MUST meet WCAG 2.2 AA contrast (4.5:1)
- Support light and dark modes using `prefers-color-scheme` or class toggle
- Always set `color-scheme` so browser-native UI adapts (scrollbars, form controls):

```css
:root {
  color-scheme: light dark;
  --color-surface: #ffffff;
  --color-text: #1a1a2e;
}

@media (prefers-color-scheme: dark) {
  :root {
    --color-surface: #1e1e2e;
    --color-text: #e2e8f0;
  }
}
```

## Typography Scale

Use `clamp()` for fluid sizing between breakpoints:

```css
:root {
  --text-base: clamp(0.938rem, 0.9rem + 0.2vw, 1rem);
  --text-xl: clamp(1.25rem, 1.1rem + 0.75vw, 1.5rem);
}
```

Rules:

- Max 2-3 font families (1 sans-serif body, 1 optional heading, 1 mono)
- Set `line-height` per scale step, not globally
- Use `font-display: swap` for web fonts

## Border Radius Scale

```css
:root {
  --radius-sm: 0.25rem; /* 4px — pills, tags    */
  --radius-md: 0.5rem; /* 8px — cards, inputs  */
  --radius-lg: 0.75rem; /* 12px — modals        */
  --radius-full: 9999px; /* circles, pill buttons */
}
```

## Related Skills

- [web-design-systems](../web-design-systems/SKILL.md) — parent skill: checklist and overview.
- [web-design-systems-doc-format](../web-design-systems-doc-format/SKILL.md) —
  the doc skeleton these token tables populate.
- [web-accessibility](../web-accessibility/SKILL.md) — contrast and
  focus-visible requirements.
