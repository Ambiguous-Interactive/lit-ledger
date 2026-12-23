---
name: "web-design-systems"
description: "Creating and maintaining design-system docs for consistent UI generation"
metadata:
  trigger: "design-system, design-tokens, design-system.md, color-palette, typography-scale, spacing, theme"
  category: "feature"
---

**Trigger**: When creating, updating, or referencing a design system or
design-system doc for web UI generation.

---

## When to Use

- Creating a new web project that needs consistent UI
- Defining or updating design tokens (colors, spacing, typography)
- Building a design-system doc for AI-driven UI generation
- Establishing color palettes, depth strategies, or responsive rules
- Onboarding a codebase to a shared visual language

## When NOT to Use

- Backend-only services with no UI
- Purely structural HTML with no visual styling
- One-off scripts or CLI tools

---

## Overview

Every web project SHOULD have a kebab-case design-system doc such as
`.llm/design-system.md` that agents consume when generating UI. The doc
template, the token definitions (spacing, color, typography, radius),
and the depth/responsive strategies live in this skill's children. All
visual values use semantic CSS custom properties on `:root` — never
magic values — and every foreground/background pair MUST meet WCAG 2.2
AA contrast (4.5:1) in light and dark modes.

## Children

| Child                                                                                  | Covers                                                                        |
| -------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| [web-design-systems-doc-format](../web-design-systems-doc-format/SKILL.md)             | The `design-system.md` skeleton: minimum sections and worked template         |
| [web-design-systems-tokens](../web-design-systems-tokens/SKILL.md)                     | Tokens as CSS custom properties; spacing grid; color, typography, radius      |
| [web-design-systems-depth-responsive](../web-design-systems-depth-responsive/SKILL.md) | Depth/elevation strategy table + shadow scale; breakpoints, container queries |

---

## Checklist

- [ ] Design-system doc exists with color, typography, spacing, depth sections
- [ ] All visual values use design tokens (no magic numbers)
- [ ] Color pairs meet WCAG 2.2 AA contrast ratios
- [ ] Spacing follows the 4px/8px grid
- [ ] Dark mode tokens are defined and `color-scheme: light dark` is set
- [ ] Responsive breakpoints are documented
- [ ] Typography uses a defined scale (not arbitrary sizes)

---

## Related Skills

- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — component and layout patterns
- [web-accessibility](../web-accessibility/SKILL.md) — WCAG compliance for all UI
- [formatting](../formatting/SKILL.md) — code formatting after changes
