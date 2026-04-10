# Skill: Web Design Systems

<!-- trigger: design-system, design-tokens, DESIGN.md, color-palette, typography-scale, spacing, theme | Creating and maintaining design systems and DESIGN.md files for consistent UI generation | Feature -->

**Trigger**: When creating, updating, or referencing a design system or
DESIGN.md file for web UI generation.

---

## When to Use

- Creating a new web project that needs consistent UI
- Defining or updating design tokens (colors, spacing, typography)
- Building a DESIGN.md file for AI-driven UI generation
- Establishing color palettes, depth strategies, or responsive rules
- Onboarding a codebase to a shared visual language

## When NOT to Use

- Backend-only services with no UI
- Purely structural HTML with no visual styling
- One-off scripts or CLI tools

---

## DESIGN.md Format

Every web project SHOULD have a `.llm/DESIGN.md` (or `DESIGN.md` at root)
that agents consume when generating UI. Minimum sections:

```markdown
# Design System: [Project Name]

## Visual Theme
[One-sentence description: e.g., "Clean, modern SaaS with neutral tones"]

## Color Palette
| Token              | Light          | Dark           | Usage           |
| ------------------ | -------------- | -------------- | --------------- |
| --color-primary    | #2563eb        | #3b82f6        | Actions, links  |
| --color-surface    | #ffffff        | #1e1e2e        | Card/page bg    |
| --color-text       | #1a1a2e        | #e2e8f0        | Body text       |
| --color-border     | #e2e8f0        | #334155        | Dividers        |
| --color-danger     | #dc2626        | #f87171        | Errors, delete  |

## Typography Scale
| Token       | Size        | Weight | Line Height | Usage        |
| ----------- | ----------- | ------ | ----------- | ------------ |
| --text-xs   | 0.75rem     | 400    | 1rem        | Captions     |
| --text-sm   | 0.875rem    | 400    | 1.25rem     | Secondary    |
| --text-base | 1rem        | 400    | 1.5rem      | Body         |
| --text-lg   | 1.125rem    | 600    | 1.75rem     | Subheadings  |
| --text-xl   | 1.5rem      | 700    | 2rem        | Headings     |

## Spacing System
[Define base unit and spacing scale tokens — see below]

## Component Patterns
[List reusable components with their token usage]

## Depth and Elevation
[Choose strategy: borders, shadows, or layered surfaces]

## Responsive Behavior
[Define breakpoints and mobile-first rules]

## Do's and Don'ts
[Concrete examples of correct and incorrect token usage]
```

---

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
  --space-2: 0.5rem;  /* 8px  */
  --space-3: 0.75rem; /* 12px */
  --space-4: 1rem;    /* 16px */
  --space-6: 1.5rem;  /* 24px */
  --space-8: 2rem;    /* 32px */
  --space-12: 3rem;   /* 48px */
  --space-16: 4rem;   /* 64px */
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
  :root { --color-surface: #1e1e2e; --color-text: #e2e8f0; }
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

## Depth and Elevation

Pick ONE depth strategy and apply consistently:

| Strategy    | When to Use                   | Example                          |
| ----------- | ----------------------------- | -------------------------------- |
| Borders     | Flat/minimal design           | `border: 1px solid var(--color-border)` |
| Shadows     | Elevated cards, modals        | `box-shadow: 0 1px 3px rgba(0,0,0,.1)` |
| Background  | Layered surfaces              | Distinct `--color-surface-{n}` tokens  |

Define a shadow scale:

```css
:root {
  --shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.05);
  --shadow-md: 0 4px 6px rgba(0, 0, 0, 0.07);
  --shadow-lg: 0 10px 15px rgba(0, 0, 0, 0.1);
}
```

## Border Radius Scale

```css
:root {
  --radius-sm: 0.25rem;  /* 4px — pills, tags    */
  --radius-md: 0.5rem;   /* 8px — cards, inputs  */
  --radius-lg: 0.75rem;  /* 12px — modals        */
  --radius-full: 9999px; /* circles, pill buttons */
}
```

## Responsive Behavior

Document breakpoints in DESIGN.md (all values are `min-width` for
mobile-first):

| Token  | Value     | Target           |
| ------ | --------- | ---------------- |
| sm     | 640px     | Large phones     |
| md     | 768px     | Tablets          |
| lg     | 1024px    | Laptops          |
| xl     | 1280px    | Desktops         |

Use container queries for component-level responsiveness when supported:

```css
.card-container { container-type: inline-size; }

@container (min-width: 400px) {
  .card { flex-direction: row; }
}
```

## Checklist

- [ ] DESIGN.md exists with color, typography, spacing, depth sections
- [ ] All visual values use design tokens (no magic numbers)
- [ ] Color pairs meet WCAG 2.2 AA contrast ratios
- [ ] Spacing follows the 4px/8px grid
- [ ] Dark mode tokens are defined and `color-scheme: light dark` is set
- [ ] Responsive breakpoints are documented
- [ ] Typography uses a defined scale (not arbitrary sizes)

---

## Related Skills

- [ui-ux-patterns](./ui-ux-patterns.md) — component and layout patterns
- [web-accessibility](./web-accessibility.md) — WCAG compliance for all UI
- [formatting](./formatting.md) — code formatting after changes
