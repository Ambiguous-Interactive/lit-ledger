---
name: "ui-safe-html"
description: "All source-supplied prose that may contain HTML MUST render through SafeHtml, never raw dangerouslySetInnerHTML, never plain text interpolation"
metadata:
  trigger: "dangerouslySetInnerHTML, book description HTML, rich text, DOMPurify, sanitize HTML, Calibre comments, LibraryThing summary"
  category: "feature"
---

**Trigger**: When rendering any string field that may contain HTML — `book.description`, `book.summary`, enrichment metadata descriptions, review text — or when touching `web/src/components/SafeHtml.tsx`, the `no-raw-dangerous-html` ESLint rule, or the `lint-safe-html` shell check.

**Audience**: Any contributor — human or LLM — rendering rich text that originated outside the UI (Calibre `comments` is HTML by convention; LibraryThing `<summary>` is plain text; Google Books / Open Library mix both).

---

## The Invariant

All user-facing prose that may contain HTML MUST render through the single sanctioned component `web/src/components/SafeHtml.tsx`. Concretely:

1. Any source-supplied or user-supplied string that is known or suspected to contain HTML — notably `book.description`, `book.summary`, and every `metadata.description` from an enrichment source — MUST be passed to `<SafeHtml html={value} />`.
2. `dangerouslySetInnerHTML` MUST NOT appear anywhere in `web/src/**` outside `web/src/components/SafeHtml.tsx`. The ESLint rule `lit-ledger/no-raw-dangerous-html` and the shell lint `scripts/lint-safe-html.sh` enforce this.
3. `SafeHtml` MUST use DOMPurify with the allowlist:
   - `ALLOWED_TAGS`: `p, br, em, strong, i, b, a, ul, ol, li, blockquote, code, span, div, h1, h2, h3, h4`.
   - `ALLOWED_ATTR`: `href, title, target, rel`.
4. `SafeHtml` MUST register (once) a DOMPurify `afterSanitizeAttributes` hook that forces `target="_blank"` and `rel="noopener noreferrer"` on every surviving anchor so a sanitized link cannot reparent the tab via `window.opener`.
5. Empty / whitespace-only input MUST render a muted placeholder (`<p className="text-muted-foreground">`) — not an empty div, not the raw fallback string pre-formatted as HTML.

## Why

- Calibre stores its `comments` column as HTML; rendering it as text ships literal `<p>` tags to users.
- Every enrichment source (Google Books, Open Library, LoC) may return HTML in `description`.
- Centralizing sanitization means there is exactly one allowlist and exactly one anchor-hardening hook. Distributed sanitization drifts the moment someone adds a new field.
- `dangerouslySetInnerHTML` is a code-review magnet; funneling every use through `SafeHtml` keeps the surface auditable.

---

## Enforcement Layers

| Layer                                                   | What it catches                                                                                                                                                       | Runner                     |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| ESLint `web/eslint-rules/no-raw-dangerous-html.js`      | Any JSX attribute `dangerouslySetInnerHTML` outside `SafeHtml.tsx`                                                                                                    | `cd web && npm run lint`   |
| Shell `scripts/lint-safe-html.sh`                       | Grep-level belt-check: `dangerouslySetInnerHTML` outside `web/src/components/SafeHtml.tsx`                                                                            | `make lint-safe-html`      |
| Vitest `web/src/components/__tests__/SafeHtml.test.tsx` | Allowed tags pass through, `<script>` / `onerror` / `javascript:` are stripped, anchors get `target=_blank` / `rel=noopener noreferrer`, empty input renders fallback | `cd web && npx vitest run` |
| Skill-size lint                                         | This file stays under 300 lines                                                                                                                                       | `make lint-skill-sizes`    |

---

## Escape Hatches

There is effectively no escape hatch. If your use case genuinely cannot flow through `SafeHtml` (e.g., rendering a deliberately pre-sanitized blob from another layer), widen `SafeHtml` instead — add an accepted tag, add a prop, write a test — do not reach for raw `dangerouslySetInnerHTML`. If you truly must, the per-line exemption is:

```tsx
// eslint-disable-next-line lit-ledger/no-raw-dangerous-html
<div dangerouslySetInnerHTML={{ __html: alreadySanitized }} />
```

Expect pushback in review and a follow-up PR to remove the exemption.

**`make lint-safe-html` has no per-line escape hatch.** The shell lint is a `grep` for the literal string `dangerouslySetInnerHTML` across every tracked `.ts`/`.tsx` file under `web/src`; it does NOT parse or honor `eslint-disable-next-line` comments. The ONLY way to pass the shell lint is for the match to occur in a file whose path matches the file-level allowlist in `scripts/lint-safe-html.sh`. Today that allowlist contains exactly one entry — `web/src/components/SafeHtml.tsx`. Adding a new entry requires editing the script, which a reviewer will see. If you find yourself wanting to silence the shell lint elsewhere, stop and extend `SafeHtml` instead.

---

## Playbook: Rendering a New HTML-y Field

1. Import the component: `import SafeHtml from "@/components/SafeHtml";`
2. Render it inline: `<SafeHtml html={value || ""} fallback="No description available" />`
3. If the field is short (merged enrichment, per-source preview), pass `className="text-sm"` (or `text-xs`) to tighten the type scale; do NOT re-implement truncation or slice on the raw string.
4. For inline-only contexts (table cells, badges), still use `<SafeHtml>` — it wraps in a `<div>` with `prose prose-sm max-w-none`. If you need `<span>`-shaped output, extend `SafeHtml` to accept an `as` prop rather than bypassing it.
5. Add a Vitest covering both "renders the formatted tag" and "strips a dangerous tag in this context".
6. Run `cd web && npm run lint && npx vitest run` and `make lint-safe-html`.

---

## Common Mistakes

| Mistake                                                                  | Consequence                                                                                              |
| ------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------- |
| Passing `book.description` to `<p>{...}</p>` directly                    | Users see literal `<p>` tags. Everyone files the same bug twice a quarter.                               |
| Adding `dangerouslySetInnerHTML` to a new component "just this once"     | ESLint + shell lint block the push. Good — extend `SafeHtml` instead.                                    |
| Calling DOMPurify inline in a new component                              | Allowlist drifts; anchor-hardening hook not registered; two sources of truth. Use `<SafeHtml>`.          |
| Forgetting `target=_blank` / `rel=noopener noreferrer` on author anchors | Tab-reparenting / reverse-tabnabbing risk. `SafeHtml` handles it; don't roll your own.                   |
| Sanitizing server-side AND client-side                                   | Divergent allowlists cause truncation or double-escaping. Server stores raw, client sanitizes at render. |

---

## Related Skills

- [ui-button-primitives](../ui-button-primitives/SKILL.md) — same two-layer enforcement pattern (ESLint + shell + Vitest) for button-shaped controls.
- [ui-path-inputs](../ui-path-inputs/SKILL.md) — the original two-layer pattern this skill models.
- [media-source-coverage](../media-source-coverage/SKILL.md) — companion registry-coverage invariant covering `book.source`.
- [library-data-model](../library-data-model/SKILL.md) — context on `books.description`, `books.summary`, and the HTML-vs-text distinction across sources.
