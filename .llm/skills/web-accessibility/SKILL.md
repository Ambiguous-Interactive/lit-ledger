---
name: "web-accessibility"
description: "WCAG 2.2 AA compliance and inclusive design for all web UI"
metadata:
  trigger: "accessibility, a11y, wcag, aria, screen-reader, keyboard-nav, contrast, focus, inclusive"
  category: "core"
---

**Trigger**: When building or reviewing any web UI — all interfaces must be
accessible.

---

## When to Use

- ALL web UI code, always
- Especially forms, navigation, modals, dynamic content
- When choosing colors, typography, or interactive patterns
- During code review of any front-end changes

## When NOT to Use

- Never skip this — accessibility is always applicable for web UI
- Backend-only code with no rendered output

---

## Overview

Accessibility work spans four children:

- **Semantics & ARIA** — native elements first, ARIA patterns when
  ARIA is necessary ([web-accessibility-semantics](../web-accessibility-semantics/SKILL.md))
- **Visual & media** — color contrast, user-preference media queries,
  touch targets, images ([web-accessibility-visual](../web-accessibility-visual/SKILL.md))
- **Keyboard & testing** — focus management, focus indicators,
  keyboard patterns, testing strategy ([web-accessibility-keyboard](../web-accessibility-keyboard/SKILL.md))

## Children

| Child                                                                  | Covers                                                                                   |
| ---------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| [web-accessibility-semantics](../web-accessibility-semantics/SKILL.md) | Semantic HTML first, ARIA essentials patterns, severity→role mapping                     |
| [web-accessibility-visual](../web-accessibility-visual/SKILL.md)       | Color contrast ratios, reduced motion/high contrast media queries, touch targets, images |
| [web-accessibility-keyboard](../web-accessibility-keyboard/SKILL.md)   | Focus management and indicators, keyboard patterns, manual/automated/screen-reader tests |

## Checklist

- [ ] Semantic HTML used (landmarks, headings, lists, buttons, links)
- [ ] ARIA used only when no native element works
- [ ] Color contrast meets 4.5:1 (text) and 3:1 (non-text)
- [ ] All interactive elements keyboard-accessible (tested with keyboard nav)
- [ ] Focus indicators visible with 3:1 contrast
- [ ] Focus trapped in modals, returned on close
- [ ] `prefers-reduced-motion` is respected
- [ ] `prefers-contrast` and `forced-colors` are handled
- [ ] Touch targets are at least 24x24px (44x44 recommended)
- [ ] All images have appropriate `alt` text
- [ ] Form inputs have visible labels and error messages
- [ ] `aria-live` used for dynamic content updates

---

## Related Skills

- [web-design-systems](../web-design-systems/SKILL.md) — tokens and contrast pairing
- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — component and form patterns
- [ui-empty-error-states](../ui-empty-error-states/SKILL.md) — fetch empty/degraded/blocking severity ladder
- [security-review](../security-review/SKILL.md) — input handling overlaps
