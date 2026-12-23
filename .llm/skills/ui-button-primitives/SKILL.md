---
name: "ui-button-primitives"
description: "All button-looking interactive controls MUST use Button or FileUploadButton or IconButton from components/ui, never ad-hoc styled spans or divs"
metadata:
  trigger: "ad-hoc button, FileUploadButton, Button primitive, buttonVariants, Sync Test Import button, span styled like button, label file input"
  category: "feature"
---

**Trigger**: When adding or modifying any interactive control that looks like a button — upload labels, toolbar actions, card actions, inline "Apply" / "Dismiss" chips — or when touching `web/src/components/ui/button.tsx`, `FileUploadButton.tsx`, the `no-ad-hoc-button` ESLint rule, or the Sources settings page.

**Audience**: Any contributor — human or LLM — writing button-shaped UI. The Sources page "Sync" vs "Import" mismatch (Button primitive vs hand-rolled `<span>` wrapping a file input) is the canonical bug this skill prevents.

---

## The Invariant

Every interactive control that looks like a button MUST be rendered through one of the sanctioned primitives in `web/src/components/ui/`:

- `<Button>` (`./button.tsx`) — the default `<button>` wrapping `buttonVariants()`.
- `<FileUploadButton>` (`./FileUploadButton.tsx`) — a `<label>` wrapping a hidden `<input type="file">`, styled via `buttonVariants()` so its visual contract matches `<Button>` exactly.
- `<IconButton>` — when added, the icon-only variant follows the same contract.

Ad-hoc styled `<span>` / `<div>` patterns with `rounded-md` + (`border` OR `bg-…`) that are interactive (via `onClick`, `cursor-pointer`, or `<label>` wrapping a form control) are a lint error.

Concretely, ALL of the following MUST be true:

1. Any `<span>` / `<div>` in `web/src/**` (outside `web/src/components/ui/`) whose className contains both `rounded-md` and either `border` or a `bg-…` token, and that is interactive (onClick, inside a `<label>`, or carries `cursor-pointer`), MUST be replaced with a primitive from `components/ui/`.
2. File-upload triggers MUST use `<FileUploadButton>` — never a bare `<label>` wrapping `<input type="file">` with an inner styled `<span>`.
3. Variant + size parity across a control group: sibling buttons in the same action row (e.g., Sources page: Test, Sync, Import) MUST share `variant` and `size`. Mixing `variant="outline" size="sm"` with a manual `<span>` trivially drifts color, padding, focus-ring, and hover treatment.
4. `<Button>` remains the source of truth for the visual contract: `FileUploadButton` internally calls `buttonVariants({ variant, size })` so a Button change propagates automatically.

## Why

- Visual drift is the common root cause of "why does Import look different from Sync?" bugs. Primitives solve this once.
- Button primitives already encode cursor-affordance (`cursor-pointer`, `disabled:cursor-not-allowed`), focus-ring, hover, disabled opacity — none of which are copied correctly by ad-hoc `<span>` styling.
- Accessibility: `<Button>` gets focus management and keyboard behavior for free; `<label>` wrapping a hidden file input (via `<FileUploadButton>`) routes activation through the input's native semantics.
- Enforcement is cheap: one ESLint rule + one skill + Vitest.

---

## Enforcement Layers

| Layer                                                              | What it catches                                                                                          | Runner                     |
| ------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------- | -------------------------- |
| ESLint `web/eslint-rules/no-ad-hoc-button.js`                      | `<span>` / `<div>` with rounded-md + (border OR bg-…) that looks interactive outside `components/ui/`    | `cd web && npm run lint`   |
| Vitest `web/src/components/ui/__tests__/FileUploadButton.test.tsx` | onChange fires callback, disabled prevents dispatch, `buttonVariants()` classes applied to the `<label>` | `cd web && npx vitest run` |
| Vitest `web/src/components/ui/__tests__/button.test.tsx`           | Default `cursor-pointer`; `disabled:cursor-not-allowed` applied                                          | `cd web && npx vitest run` |
| Skill-size lint                                                    | This file stays under 300 lines                                                                          | `make lint-skill-sizes`    |

---

## Escape Hatches

There is no escape hatch attribute for this rule. If a control genuinely cannot be a Button / FileUploadButton / IconButton, either extend the primitives (add a variant, add a size, add an icon-only sibling) or — as a last resort — use a per-line disable:

```tsx
{/* eslint-disable-next-line lit-ledger/no-ad-hoc-button */}
<div className="rounded-md border bg-muted cursor-pointer" onClick={...}>…</div>
```

Expect review pushback. Roll a primitive and remove the exemption in a follow-up.

---

## Playbook: Adding a File-Upload Action

1. Import: `import FileUploadButton from "@/components/ui/FileUploadButton";`
2. Render:

   ```tsx
   <FileUploadButton
     variant="outline"
     size="sm"
     accept=".tsv,.csv"
     onFileSelected={(f) => importMut.mutate({ file: f })}
     ariaLabel={`Upload file for ${label}`}
   >
     <Upload className="h-3 w-3 mr-1" /> Import
   </FileUploadButton>
   ```

3. Match the sibling Button's `variant` + `size` exactly (this is the point — visual parity).
4. Verify the tests in `web/src/components/ui/__tests__/FileUploadButton.test.tsx` still pass: `cd web && npx vitest run`.

## Playbook: Auditing an Existing Toolbar

1. Identify every interactive element in the row (buttons, label-wrapped inputs, onClick spans).
2. Assert a single (variant, size) pair across the row. If inconsistent, pick one and normalize.
3. For spans/divs, swap to `<Button>`; for file inputs, swap to `<FileUploadButton>`; for icon-only triggers, use `<Button size="icon" variant="ghost">`.
4. Run `cd web && npm run lint` — the rule flags any remaining drift.

---

## Common Mistakes

| Mistake                                                                                     | Consequence                                                                                        |
| ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `<label><input type="file"/><span className="rounded-md border px-2">Import</span></label>` | Mismatched look vs `<Button>`, no cursor/focus/hover parity, fails lint. Use `<FileUploadButton>`. |
| Mixing variants within a row (`variant="default"` + `variant="outline"`)                    | Visual hierarchy collapses; users cannot distinguish primary vs secondary. Pick one.               |
| Sizing drift (`size="sm"` for Sync, no size for Import)                                     | Height mismatch, vertical jitter. Normalize size.                                                  |
| Re-implementing `buttonVariants()` classes by hand                                          | Drift; any future Button-layer change does not propagate. Compose, don't copy.                     |
| Adding a new primitive without a Vitest covering disabled/ariaLabel                         | Accessibility regressions slip in silently.                                                        |

---

## Related Skills

- [ui-safe-html](../ui-safe-html/SKILL.md) — sibling two-layer enforcement pattern for HTML rendering.
- [ui-cursor-affordance](../ui-cursor-affordance/SKILL.md) — the semantic-HTML + global cursor rule that Button primitives already satisfy.
- [ui-path-inputs](../ui-path-inputs/SKILL.md) — the original two-layer pattern these skills model.
- [web-design-systems](../web-design-systems/SKILL.md) — broader context on primitives and design tokens.
- See also: [Clickability Contract](../ui-ux-patterns-navigation/SKILL.md#clickability-contract).
