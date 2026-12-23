---
name: "web-accessibility-keyboard"
description: "Keyboard navigation and accessibility testing for lit-ledger web UI: focus management rules (tabindex, modal trapping via showModal, inert backgrounds, non-modal popover focus), 3:1 focus indicators with focus-visible, the per-component expected-keys table, and the testing strategy of manual PR checks, axe-core/Lighthouse/jsx-a11y/pa11y tooling, and screen reader spot-checks. Use when reviewing keyboard operability or setting up a11y tests."
metadata:
  trigger: "keyboard nav, tabindex, focus management, focus trap, showModal, inert, focus-visible, focus indicator, arrow keys, axe-core, lighthouse, jsx-a11y, pa11y, VoiceOver, NVDA"
  category: "core"
---

# Skill: Web Accessibility — Keyboard & Testing

Child of [web-accessibility](../web-accessibility/SKILL.md); the checklist and sibling
topics live in the parent.

## Keyboard Navigation

### Focus Management Rules

- Every interactive element MUST be focusable and operable via keyboard
- Use `tabindex="0"` only on custom interactive widgets
- Never use `tabindex` > 0 (breaks natural tab order)
- Trap focus inside modals and skip hidden or disabled controls. If an async action
  disables the focused control, focus its status message and test Tab and Shift+Tab.
- Use `<dialog>` with `showModal()` for automatic focus trapping
- Mark background content as `inert` when custom modals/drawers are open
  (`<dialog>` with `showModal()` handles `inert` automatically)
- On close, focus the trigger or a surviving status message if the trigger was removed.
- Non-modal popovers/menus must not call `preventDefault()` or force trigger
  focus from outside pointer dismissal; let the clicked target receive the
  first interaction. Restore focus for Escape, Tab, and explicit close actions.

### Focus Indicators

<!-- prettier-ignore -->
```css
:focus { outline: none; } /* WRONG — no replacement */
:focus-visible {          /* RIGHT — visible, high-contrast indicator */
  outline: 2px solid var(--color-focus, #2563eb);
  outline-offset: 2px;
}
```

Rules:

- Focus indicator MUST have 3:1 contrast against adjacent colors
- Use `:focus-visible` (not `:focus`) to show outlines on keyboard only
- Minimum focus indicator area: 2px solid outline or equivalent

### Keyboard Patterns

| Component   | Expected Keys                      |
| ----------- | ---------------------------------- |
| Button      | Enter, Space                       |
| Link        | Enter                              |
| Tab bar     | Arrow Left/Right, Home, End        |
| Menu        | Arrow Up/Down, Enter, Escape       |
| Modal       | Escape to close, Tab cycles within |
| Checkbox    | Space to toggle                    |
| Radio group | Arrow Up/Down to select            |

## Testing Strategy

### Manual Checks (Every PR)

- [ ] Tab through all interactive elements — is order logical?
- [ ] Can all actions be completed with keyboard alone?
- [ ] Are focus indicators visible on every focusable element?
- [ ] Do error messages announce to screen readers?
- [ ] Does the page make sense with CSS disabled?

### Automated Tools

- **axe-core**: ~57% of WCAG issues (contrast, ARIA, labels)
- **Lighthouse**: subset of axe plus performance
- **eslint-plugin-jsx-a11y**: JSX-specific a11y lint rules
- **pa11y**: CLI-based automated audits

### Screen Reader Spot-Checks

Test critical flows with VoiceOver, NVDA, or TalkBack.

## Related Skills

- [web-accessibility](../web-accessibility/SKILL.md) — parent skill: checklist and topic index.
- [web-accessibility-semantics](../web-accessibility-semantics/SKILL.md) — the
  `showModal()` dialog rule these focus rules lean on.
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — where a11y
  tests sit in the overall test rubric.
