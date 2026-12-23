---
name: "web-design-systems-doc-format"
description: "The design-system.md doc skeleton for web projects: minimum sections (visual theme, color palette, typography scale, spacing, component patterns, depth, responsive behavior, do's and don'ts) with a worked markdown template agents consume when generating UI. Use when creating or restructuring a project's design-system doc."
metadata:
  trigger: "design-system doc, design-system.md template, doc sections, visual theme, component patterns, design doc skeleton"
  category: "feature"
---

# Skill: Web Design Systems — Doc Format

Child of [web-design-systems](SKILL.md); the checklist and the
token/depth children live in the parent.

## Design-System Doc Format

Every web project SHOULD have a kebab-case design-system doc such as
`.llm/design-system.md` that agents consume when generating UI. Minimum
sections:

```markdown
# Design System: [Project Name]

## Visual Theme

[One-sentence description: e.g., "Clean, modern SaaS with neutral tones"]

## Color Palette

| Token           | Light   | Dark    | Usage          |
| --------------- | ------- | ------- | -------------- |
| --color-primary | #2563eb | #3b82f6 | Actions, links |
| --color-surface | #ffffff | #1e1e2e | Card/page bg   |
| --color-text    | #1a1a2e | #e2e8f0 | Body text      |
| --color-border  | #e2e8f0 | #334155 | Dividers       |
| --color-danger  | #dc2626 | #f87171 | Errors, delete |

## Typography Scale

| Token       | Size     | Weight | Line Height | Usage       |
| ----------- | -------- | ------ | ----------- | ----------- |
| --text-xs   | 0.75rem  | 400    | 1rem        | Captions    |
| --text-sm   | 0.875rem | 400    | 1.25rem     | Secondary   |
| --text-base | 1rem     | 400    | 1.5rem      | Body        |
| --text-lg   | 1.125rem | 600    | 1.75rem     | Subheadings |
| --text-xl   | 1.5rem   | 700    | 2rem        | Headings    |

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

## Related Skills

- [web-design-systems](SKILL.md) — parent skill: checklist and overview.
- [web-design-systems-tokens](../web-design-systems-tokens/SKILL.md) — the
  token definitions the template's tables enumerate.
- [web-design-systems-depth-responsive](../web-design-systems-depth-responsive/SKILL.md) —
  the depth strategy and breakpoint sections in full.
