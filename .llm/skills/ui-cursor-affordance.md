# Skill: UI Cursor Affordance — Interactive Elements Must Look Clickable

<!-- trigger: cursor-pointer, cursor pointer, div onClick, noninteractive-element-interactions, button semantics, interactive affordance | Enforce semantic HTML + global cursor rule so every interactive element signals clickability | Feature -->

**Trigger**: When adding, editing, or reviewing React UI under
`web/src/`, especially when wiring new click handlers, building new
interactive primitives, or hand-rolling components that the shared
`Button` / `<a>` primitives don't cover.

**Audience**: Any contributor — human or LLM — touching `web/src/`.

---

## The Rule

Every element a user can click MUST look clickable. In practice this
means both of:

1. **Use semantic HTML**. A `<button>`, `<a href="…">`, `<summary>`, or
   an element with `role="button"` + keyboard handlers. Do NOT wire
   `onClick` onto a bare `<div>` or `<span>`.
2. **Rely on the global cursor rule**. `web/src/index.css @layer base`
   sets `cursor: pointer` on every semantically-interactive selector
   automatically. No hand-rolled `className="cursor-pointer"` is needed
   on standard buttons / links. Disabled elements (`disabled`,
   `aria-disabled="true"`) fall back to `cursor: not-allowed`.

## Why

- A missing cursor affordance is the first signal a user sees that
  "this thing does not work". The Tailwind v4 regression that prompted
  this skill shipped every button flat — the global base-layer rule is
  the safety net.
- Semantic HTML is the foundation: assistive tech needs the tag to know
  the role, the keyboard focus ring comes from the tag, `Enter` / `Space`
  activation comes from the tag, and the cursor rule only fires on the
  correct tag.
- `<div onClick>` is invisible to keyboard users, screen readers, and
  pointer-UX rules alike. It's a triple anti-pattern.

---

## How to Use

### The happy path: use the shared primitives

```tsx
import { Button } from "@/components/ui/button";

<Button onClick={onConfirm}>Save</Button>
<Button variant="ghost" onClick={onCancel}>Cancel</Button>
<a href="/books/123">View book</a>
```

`Button` (`web/src/components/ui/button.tsx`) already inlines
`cursor-pointer` alongside the global base-layer rule, so it works
even when a consumer wraps it in a Tailwind context that disables the
base layer.

### When the shared primitives don't fit

If you must build a custom clickable element (a tree-node row, a card
that navigates on click), reach for semantic HTML FIRST:

```tsx
// GOOD — real button, cursor + keyboard + a11y for free.
<button
  type="button"
  onClick={onSelect}
  className="flex w-full items-start gap-3 text-left"
>
  {/* card body */}
</button>
```

If a `<button>` won't wrap your content for layout reasons (e.g. you
need nested headings), use `role="button"` and wire a keyboard handler:

```tsx
<div
  role="button"
  tabIndex={0}
  onClick={onSelect}
  onKeyDown={(e) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onSelect();
    }
  }}
  className="…"
>
  {/* content that can't legally live inside <button> */}
</div>
```

The cursor rule in `index.css` targets `[role="button"]:not([aria-disabled="true"])`,
so this pattern gets the pointer affordance automatically.

## When It Does NOT Apply

- **Backdrop / dismiss overlays**: a full-viewport `<div onClick={close}>`
  with `aria-hidden="true"` is a visual scrim, not an interactive
  target. Keyboard users dismiss via `Escape` instead. The jsx-a11y rule
  (run by oxlint) ignores overlays when `aria-hidden="true"` is present.
- **Event propagation stops**: `<div onClick={(e) => e.stopPropagation()}>`
  on a container that contains real buttons is not itself interactive.
  Mark it with `data-interactive-override="stop-propagation"` or use a
  narrower selector so the child buttons are the actual click targets.

Use the escape hatches sparingly. Reviewers should push back on new
ones.

## Disabled state

Prefer the native attribute:

```tsx
<button type="button" disabled={isLoading} onClick={onSubmit}>Save</button>
<a aria-disabled={isPending ? "true" : undefined} href="…">Open</a>
```

The global rule switches the cursor to `not-allowed` automatically when
`disabled` or `aria-disabled="true"` is set.

---

## Enforcement Layers

| Layer                                                             | What it catches                                                                                        | Runner                     |
| ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ | -------------------------- |
| oxlint `jsx-a11y/no-noninteractive-element-interactions`          | `<div onClick>` / `<span onClick>` without `role` + keyboard handler                                   | `cd web && npm run lint`   |
| oxlint `jsx-a11y/click-events-have-key-events` (when enabled)     | `role="button"` without a matching `onKeyDown`                                                         | `cd web && npm run lint`   |
| Vitest `web/src/components/__tests__/Layout.test.tsx` and friends | Smoke coverage that interactive elements render as buttons/anchors rather than bare divs               | `cd web && npx vitest run` |
| Global CSS `web/src/index.css @layer base`                        | Automatic `cursor: pointer` on all semantic interactive selectors, `cursor: not-allowed` when disabled | Browser runtime            |

---

## Common Mistakes

| Mistake                                        | Consequence                                                                                |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `<div onClick={…}>` for a row that navigates   | Keyboard users cannot activate; screen readers ignore; ESLint flags; no cursor affordance. |
| Adding `className="cursor-pointer"` everywhere | Masks the real problem (wrong tag); the global rule already covers the right tags.         |
| `role="button"` without `tabIndex={0}`         | Element looks clickable but cannot receive focus; `Enter` / `Space` won't fire.            |
| `role="button"` without `onKeyDown`            | Pointer works; keyboard doesn't. Fails `click-events-have-key-events`.                     |
| `<a>` without `href`                           | Loses keyboard + cursor + semantics. Use `<button>` instead.                               |
| Relying on `:hover` to signal clickability     | Touch users see no hover state; the cursor rule is the primary cue for pointer users.      |

---

## Related Skills

- [web-accessibility](./web-accessibility.md) — the broader WCAG 2.2 AA
  context; this skill is the cursor + click-semantics subset.
- [ui-ux-patterns](./ui-ux-patterns.md) — general UI/UX patterns; use
  the shared `Button` primitive documented there before hand-rolling.
- [web-design-systems](./web-design-systems.md) — the design-system
  layer that owns the shared primitives.
