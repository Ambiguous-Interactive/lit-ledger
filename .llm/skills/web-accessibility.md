# Skill: Web Accessibility

<!-- trigger: accessibility, a11y, wcag, aria, screen-reader, keyboard-nav, contrast, focus, inclusive | WCAG 2.2 AA compliance and inclusive design for all web UI | Core -->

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

## Semantic HTML First

Use the correct HTML element before reaching for ARIA:

```html
<!-- RIGHT — semantic elements with built-in behavior -->
<button type="submit">Submit</button>
<nav aria-label="Main"><a href="/">Home</a></nav>
```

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
- Optional `ReactNode` slots must use explicit null/undefined checks before
  conditional rendering; truthy checks hide valid `0` and empty-string content.
- See also: [Clickability Contract](./ui-ux-patterns.md#clickability-contract).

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

Severity picks the role: `role="alert"` for blocking errors (interrupting); `role="status"` for non-blocking degraded/empty states (polite). Examples: `<DataErrorState>`, `<EmptyState>` — see [ui-empty-error-states](./ui-empty-error-states.md).

## Color Contrast

WCAG 2.2 AA minimum ratios:

| Content Type                      | Minimum Ratio | Example                          |
| --------------------------------- | ------------- | -------------------------------- |
| Normal text                       | 4.5:1         | Body copy, labels                |
| Large text (≥24px / bold ≥18.5px) | 3:1           | Headings (24px+), bold (18.5px+) |
| Non-text (icons)                  | 3:1           | Icons, borders, focus rings      |
| Disabled elements                 | No minimum    | But never rely on color alone    |

Rules:

- Test every foreground/background pair — including hover/focus states
- Never convey information by color alone (add icons, text, or patterns)
- Ensure sufficient contrast in both light and dark modes

<!-- prettier-ignore -->
```css
::placeholder { color: #ccc; }    /* WRONG — ~1.6:1 on white, fails */
::placeholder { color: #767676; } /* RIGHT — meets 4.5:1 on white */
```

## Keyboard Navigation

### Focus Management Rules

- Every interactive element MUST be focusable and operable via keyboard
- Use `tabindex="0"` only on custom interactive widgets
- Never use `tabindex` > 0 (breaks natural tab order)
- Trap focus inside modals — tab must cycle within the dialog
- Use `<dialog>` with `showModal()` for automatic focus trapping
- Mark background content as `inert` when custom modals/drawers are open
  (`<dialog>` with `showModal()` handles `inert` automatically)
- Return focus to the trigger element when a modal closes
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

## User Preference Media Queries

### Reduced Motion

Respect `prefers-reduced-motion` for users sensitive to animation:

```css
.fade-in {
  animation: fadeIn 300ms ease-in;
}

@media (prefers-reduced-motion: reduce) {
  *,
  *::before,
  *::after {
    animation-duration: 0.01ms !important;
    animation-iteration-count: 1 !important;
    transition-duration: 0.01ms !important;
    scroll-behavior: auto !important;
  }
}
```

Rules:

- NEVER auto-play video or CSS animation without a reduced-motion check
- Provide a visible toggle if animations are a core feature
- Parallax scrolling and zooming animations are common triggers

### High Contrast

Support users who need increased or forced contrast:

<!-- prettier-ignore -->
```css
@media (prefers-contrast: more) {
  :root { --color-border: #000; --shadow-md: none; }
}
@media (forced-colors: active) {
  .btn:focus-visible { outline: 2px solid ButtonText; }
  .icon-btn svg { forced-color-adjust: auto; }
}
```

Rules:

- Test with Windows High Contrast Mode (`forced-colors: active`)
- Do NOT use `forced-color-adjust: none` unless absolutely necessary
- Background-image icons and custom borders break under forced colors

## Touch and Target Sizes

| Standard    | Minimum Size | Recommended |
| ----------- | ------------ | ----------- |
| WCAG 2.2 AA | 24 x 24 px   | 44 x 44 px  |
| Apple HIG   | 44 x 44 pt   | —           |
| Material 3  | 48 x 48 dp   | —           |

```css
/* Ensure adequate spacing between adjacent targets */
.action-list button {
  min-height: 44px;
  min-width: 44px;
  margin: var(--space-1);
}
```

## Images and Media

```html
<!-- Informative image — meaningful alt text -->
<img src="chart.png" alt="Revenue grew 25% from Q1 to Q4 2025" />

<!-- Decorative image — empty alt is sufficient -->
<img src="swoosh.svg" alt="" />

<!-- Complex image — long description -->
<figure>
  <img src="architecture.png" alt="System architecture diagram" />
  <figcaption>
    Three services communicate via an event bus. The API gateway routes to auth
    and content services.
  </figcaption>
</figure>
```

Rules:

- Every `<img>` MUST have an `alt` attribute
- Decorative images: `alt=""` (no `aria-hidden` needed — empty alt is sufficient)
- Complex images: use `<figcaption>` or `aria-describedby`
- Video/audio: provide captions and transcripts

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

- [web-design-systems](./web-design-systems.md) — tokens and contrast pairing
- [ui-ux-patterns](./ui-ux-patterns.md) — component and form patterns
- [ui-empty-error-states](./ui-empty-error-states.md) — fetch empty/degraded/blocking severity ladder
- [security-review](./security-review.md) — input handling overlaps
