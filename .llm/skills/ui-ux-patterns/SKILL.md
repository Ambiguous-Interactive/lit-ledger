---
name: "ui-ux-patterns"
description: "UI/UX best practices for building web interfaces"
metadata:
  trigger: "ui, ux, component, layout, responsive, form, loading-state, empty-state, navigation, web-vitals"
  category: "feature"
---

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

## Overview

- **Component & layout rules** — required interactive states, component
  API consistency, Grid/Flexbox selection, mobile-first responsive
  ([ui-ux-patterns-components](../ui-ux-patterns-components/SKILL.md))
- **Application states & forms** — skeleton loading, actionable errors,
  empty states, label/validation and touch-target rules
  ([ui-ux-patterns-states-forms](../ui-ux-patterns-states-forms/SKILL.md))
- **Navigation & performance** — nav landmarks, the Clickability
  Contract, Core Web Vitals
  ([ui-ux-patterns-navigation](../ui-ux-patterns-navigation/SKILL.md))

## Children

| Child                                                                  | Covers                                                                                      |
| ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| [ui-ux-patterns-components](../ui-ux-patterns-components/SKILL.md)     | State coverage table, component API consistency, Grid/Flexbox patterns, mobile-first layout |
| [ui-ux-patterns-states-forms](../ui-ux-patterns-states-forms/SKILL.md) | Loading skeletons, error/empty states, form labels & validation, touch/click targets        |
| [ui-ux-patterns-navigation](../ui-ux-patterns-navigation/SKILL.md)     | Nav landmarks & breadcrumbs, the Clickability Contract, Core Web Vitals                     |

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

- [web-design-systems](../web-design-systems/SKILL.md) — design tokens and design-system docs
- [web-accessibility](../web-accessibility/SKILL.md) — WCAG compliance for all UI
- [defensive-programming](../defensive-programming/SKILL.md) — error handling
- [ui-empty-error-states](../ui-empty-error-states/SKILL.md) — fetch empty/degraded/blocking ladder
