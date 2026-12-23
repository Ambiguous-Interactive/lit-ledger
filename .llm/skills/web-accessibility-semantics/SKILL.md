---
name: "web-accessibility-semantics"
description: "Semantic HTML first and ARIA essentials for lit-ledger web UI: native elements before ARIA, landmark/heading/table rules, renderable-slot normalization, the modal/tab/live-region/toggle/expandable ARIA pattern table, repo tabs component rule, dialog showModal() requirement, and alert-vs-status severity picking. Use when writing or reviewing markup, custom widgets, or ARIA attributes."
metadata:
  trigger: "semantic html, aria, role dialog, aria-modal, tablist, aria-selected, aria-live, role alert, role status, aria-pressed, aria-expanded, aria-busy, normalizeRenderableSlot"
  category: "core"
---

# Skill: Web Accessibility — Semantics & ARIA

Child of [web-accessibility](../web-accessibility/SKILL.md); the checklist and sibling
topics live in the parent.

## Semantic HTML First

Use the correct HTML element before reaching for ARIA.

Avoid `<div role="button" tabindex="0" onclick>` and `<div role="navigation">`
— use the native element instead.

Rules:

- Use `<button>` for actions, `<a>` for navigation
- Use `<nav>`, `<main>`, `<header>`, `<footer>`, `<aside>` for landmarks
- Use `<h1>`–`<h6>` in order — never skip heading levels
- Use `<table>` for tabular data (not Grid/Flexbox)
- Do not render `ReactNode` slots inside `<p>` unless the prop is narrowed to
  text/phrasing content; rich slots need neutral wrappers such as `<div>`
- First rule of ARIA: **don't use ARIA if a native element works**
- Optional `ReactNode` slots need a helper before structural wrappers: treat
  null/undefined, booleans, `""`, empty fragments, and empty arrays/iterables as
  absent while preserving valid `0`. In the web app, use
  `web/src/lib/renderable-slot.ts::normalizeRenderableSlot`.
- See also: [Clickability Contract](../ui-ux-patterns-navigation/SKILL.md#clickability-contract).

## ARIA Essentials

When ARIA is necessary, follow these patterns:

| Pattern        | Required ARIA                                                                                                       |
| -------------- | ------------------------------------------------------------------------------------------------------------------- |
| Modal (custom) | `role="dialog"`, `aria-modal="true"`, `aria-labelledby` (native `<dialog>` + `showModal()` provides these built-in) |
| Tab interface  | `role="tablist/tab/tabpanel"`, `aria-selected`                                                                      |
| Live update    | `aria-live="polite"` or `role="status"`                                                                             |
| Error message  | `role="alert"` or `aria-live="assertive"`                                                                           |
| Toggle button  | `aria-pressed="true/false"`                                                                                         |
| Expandable     | `aria-expanded="true/false"`                                                                                        |
| Loading region | `aria-busy="true"`, `aria-live="polite"`                                                                            |

Repo rule: use `components/ui/tabs` for tab interfaces. `aria-controls`
targets must exist whenever the attribute is present (hidden is fine).
Test helpers that accept a DOM root must resolve ARIA IDREFs within that
root's subtree, using the root's `ownerDocument` only for DOM ownership.

```html
<!-- Live region for async updates -->
<div aria-live="polite" aria-atomic="true">
  <p>3 results found.</p>
</div>

<!-- Accessible modal — MUST open via dialogElement.showModal() -->
<!-- showModal() enables built-in focus trapping and top-layer rendering -->
<dialog aria-labelledby="modal-title">
  <h2 id="modal-title">Confirm Delete</h2>
  <p>This action cannot be undone.</p>
  <button type="button" autofocus>Cancel</button>
  <button type="button" class="btn-danger">Delete</button>
</dialog>
```

Severity picks the role: `role="alert"` for blocking errors (interrupting); `role="status"` for non-blocking degraded/empty states (polite). Examples: `<DataErrorState>`, `<EmptyState>` — see [ui-empty-error-states](../ui-empty-error-states/SKILL.md).

## Related Skills

- [web-accessibility](../web-accessibility/SKILL.md) — parent skill: checklist and topic index.
- [ui-ux-patterns](../ui-ux-patterns/SKILL.md) — component patterns and the
  clickability contract.
- [ui-empty-error-states](../ui-empty-error-states/SKILL.md) — the severity
  ladder behind the alert/status role choice.
