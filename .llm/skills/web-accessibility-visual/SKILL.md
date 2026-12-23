---
name: "web-accessibility-visual"
description: "Visual and media accessibility for lit-ledger web UI: WCAG 2.2 AA contrast ratios (4.5:1 text, 3:1 non-text) including placeholder examples, prefers-reduced-motion and prefers-contrast/forced-colors media queries, touch target size standards (24px minimum, 44px recommended), and image alt-text rules for informative/decorative/complex media. Use when choosing colors, animation, target sizes, or imagery."
metadata:
  trigger: "color contrast, 4.5:1, 3:1, placeholder contrast, prefers-reduced-motion, prefers-contrast, forced-colors, forced-color-adjust, touch target, 24px 44px, alt text, figcaption"
  category: "core"
---

# Skill: Web Accessibility — Visual & Media

Child of [web-accessibility](../web-accessibility/SKILL.md); the checklist and sibling
topics live in the parent.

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

## Related Skills

- [web-accessibility](../web-accessibility/SKILL.md) — parent skill: checklist and topic index.
- [web-design-systems](../web-design-systems/SKILL.md) — design tokens and
  contrast pairing.
