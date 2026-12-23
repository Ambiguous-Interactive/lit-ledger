---
name: "metadata-enrichment-ux-fields"
description: "Applicable-field coverage and extension playbook for the enrichment panel: every APPLICABLE_FIELD_KEYS entry needs a Book mapping, a ValueCell renderer, and a source-picking test; enforcement layers (Vitest, ESLint no-raw-dangerous-html, no-ad-hoc-button), the step-by-step add-a-field playbook, bounded-numeric SliderWithInput settings rendering, and the common-mistakes table. Use when adding an enrichment-applicable field or editing EnrichmentPanel rendering."
metadata:
  trigger: "APPLICABLE_FIELD_KEYS, ValueCell, buildApplyPayload, add field playbook, fieldLabel, SafeHtml, CoverPreview, SliderWithInput, KindRatio, KindPercent, no-raw-dangerous-html, no-ad-hoc-button"
  category: "feature"
---

# Skill: Metadata Enrichment UX — Fields, Playbook & Mistakes

Child of [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md); the per-field invariant
lives in the parent. Cover-specific rules live in
[metadata-enrichment-ux-covers](../metadata-enrichment-ux-covers/SKILL.md)
(the `coverUrl` field is the special case referenced below).

## Applicable-Field Coverage

Every field in `APPLICABLE_FIELD_KEYS` MUST have:

1. A matching `Book` property OR an explicit mapping. The `coverUrl` field is special — see [metadata-enrichment-ux-covers](../metadata-enrichment-ux-covers/SKILL.md).
2. Rendering rules in `EnrichmentPanel.ValueCell` covering the field's shape (plain text / SafeHtml / CoverPreview).
3. A test in `web/src/components/__tests__/EnrichmentPanel.test.tsx` that exercises picking a non-default source for the field and asserts the payload contains the picked value.

## Enforcement Layers

| Layer                                     | What it catches                                                                                                                                     | Runner                     |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| Vitest `EnrichmentPanel.test.tsx`         | Row-per-field, select-changes-proposal, diff badges, Apply disable/enable, title-guard, localStorage persistence, SafeHtml + CoverPreview rendering | `cd web && npx vitest run` |
| ESLint `lit-ledger/no-raw-dangerous-html` | Description preview must flow through SafeHtml                                                                                                      | `cd web && npm run lint`   |
| ESLint `lit-ledger/no-ad-hoc-button`      | No `<div>` / `<span>` styled as Apply button                                                                                                        | `cd web && npm run lint`   |
| Skill-size lint                           | Skill files stay under the line limit                                                                                                               | `make lint-skill-sizes`    |

## Playbook: Adding a New Enrichment-Applicable Field

1. Add the property to `BookMetadata` in `web/src/lib/types.ts` and (if writable on the Book) to `CreateBookRequest` and `Book`.
2. Add the key to `APPLICABLE_FIELD_KEYS` in `web/src/lib/enrichment.ts` and add a label in `fieldLabel`.
3. If the field needs a non-text renderer, extend `ValueCell` in `EnrichmentPanel.tsx` with a branch. Reuse `<SafeHtml>` / `<CoverPreview>`; do not roll your own. HTML MUST go through `<SafeHtml>` per [ui-safe-html](../ui-safe-html/SKILL.md).
4. Extend `buildApplyPayload` in `EnrichmentPanel.tsx` to write the resolved value onto the correct `CreateBookRequest` key.
5. Add a Vitest that: (a) asserts a row renders for the field, (b) switches the select to a non-default source, and (c) asserts the PUT payload carries the selected value.
6. Run `cd web && npm run lint && npx vitest run` and the Go suite `go test -race -tags fts5 ./...` to make sure the backend still marshals the new field.

Skipping any of these causes the applied value to be silently dropped
(steps 1-2) or rendered insecurely (step 3).

## Settings Rendering Rules

- Bounded numeric settings (domain `[0,1]` or `[0,100]`) MUST render as
  a Slider+numeric-input pair backed by `KindRatio` (or `KindPercent`).
  Plain text inputs are reserved for unbounded numeric values.
- Bounded numeric ratios/percents (range `[0,1]` or `[0,100]`) MUST use
  the `SliderWithInput` composite at
  `web/src/components/ui/slider-with-input.tsx`. Bare
  `<Input type="number">` is forbidden for these because it lacks the
  visual affordance of a slider AND the click-to-reset semantic. The
  composite preserves the "null = use server default" sentinel via
  `onReset`.

## Common Mistakes

| Mistake                                                                              | Consequence                                                                                                                                                                                                                                             |
| ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Applying `merged` by default on a field the book already has                         | Silently overwrites curated values. Default MUST be "Keep current" when the book is already populated.                                                                                                                                                  |
| Rendering `description` in the proposed cell as plain text                           | Users see literal `<p>` tags. Use `<SafeHtml>` — the ESLint rule will reject a raw `dangerouslySetInnerHTML`.                                                                                                                                           |
| Forgetting to extend `buildApplyPayload` when adding a field                         | The UI shows a diff but Apply does nothing for that field. Tests in the playbook catch this.                                                                                                                                                            |
| Reading/writing `preferredSource` directly through `localStorage`                    | Bypasses the try/catch in `readPreferredSource`/`writePreferredSource`. Use the helpers so tests running in stripped-down jsdom environments do not throw.                                                                                              |
| Adding an aria-label-free badge that relies on color alone                           | Fails accessibility. Both badges already carry `aria-label`; any new diff variants must, too.                                                                                                                                                           |
| Writing a URL value into `coverImagePath` instead of routing via `routeCoverValue`   | Cover handler tries the path as a Calibre file, returns 404. Always route through `routeCoverValue` (frontend) or rely on `routeCoverFieldsForUpdate` (backend defense-in-depth).                                                                       |
| Constructing `/api/books/{id}/cover` URLs by hand instead of via `coverUrlFor(book)` | Browser caches stale art for `max-age=3600` after a metadata apply; the user assumes the apply failed. Always import `coverUrlFor` from `web/src/lib/cover-url.ts`; `web/src/__tests__/cover-cache-bust.test.tsx` is the contract test that catches it. |

## Related Skills

- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — parent skill: the per-field
  selector invariant.
- [metadata-enrichment-ux-covers](../metadata-enrichment-ux-covers/SKILL.md) —
  the `routeCoverValue` / `coverUrlFor` contracts behind two of the
  mistakes above.
- [ui-safe-html](../ui-safe-html/SKILL.md) — SafeHtml rendering.
- [settings-registry](../settings-registry/SKILL.md) — the
  `KindRatio`/`KindPercent` setting kinds the rendering rules assume.
