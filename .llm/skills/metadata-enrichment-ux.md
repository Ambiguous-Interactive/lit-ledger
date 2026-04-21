# Skill: Metadata Enrichment UX Invariant

<!-- trigger: EnrichmentPanel, APPLICABLE_FIELD_KEYS, per-field source selector, enrichment diff, metadata merge, BookMetadata apply, preferredSource localStorage | Per-field source selection with current-vs-proposed diff is the required UX for enrichment; merge-result alone is insufficient | Feature -->

**Trigger**: When touching `web/src/components/EnrichmentPanel.tsx`, `web/src/lib/enrichment.ts`, any `BookMetadata` → `models.Book` mapping, or adding a new field that a user should be able to apply from an external metadata source.

**Audience**: Any contributor adding or editing the Metadata Enrichment panel, the enrichment helper library, or the `Book` model's applicable fields.

---

## The Invariant

The Metadata Enrichment panel MUST expose a per-field source selector with a current-vs-proposed diff preview before the user applies changes. Concretely:

1. For every entry in `APPLICABLE_FIELD_KEYS` (in `web/src/lib/enrichment.ts`) that is populated by the backend-merged result OR any individual source, the "Apply to Book" section MUST render a row with four cells: field label, current book value, source selector, proposed value (with diff indicator).
2. The source selector MUST include "Keep current" and (when applicable) "Merged" plus one option per source that populated this specific field — not a fixed global source list.
3. The default selection MUST be driven by `defaultSelectionForField` in `web/src/lib/enrichment.ts`:
   - If the user's remembered `preferredSource` (localStorage key exported as `PREFERRED_SOURCE_STORAGE_KEY`, value `"lit-ledger.enrichment.preferredSource"`) supplies this field, pick it.
   - Else if the book has no value AND the merged result does, pick "Merged".
   - Else pick "Keep current".
   - If the user's preferred source does NOT populate a particular field, `defaultSelectionForField` silently falls through to the merged/keep rules. The panel MUST render a small inline hint (`data-testid="preferred-source-missing"`) under the row's `<select>` so the fall-through is visible rather than silent.
   - Writes to `PREFERRED_SOURCE_STORAGE_KEY` only happen when the user explicitly picks a `source:<name>` option. Picking "Keep current" or "Merged" explicitly clears the stored preference so a stale preference cannot silently outlive an intentional opt-out.
4. Backend merge (`merged`) remains a fallback — it is one more option in the selector, NOT the default apply target for fields already present on the book.
5. The proposed-value cell MUST display a visual diff indicator ("Unchanged" or "Will change") with a matching `aria-label`, so users and screen readers both see the delta.
6. The Apply button MUST be disabled when no row would actually change the book (`compareValues` returns `unchanged` for every applicable field).
7. If the resolved payload would empty the book's `title`, the apply handler MUST block submission and surface an inline error (`data-testid="enrichment-apply-error"`).

## Why

- The backend merge strategy (first-non-empty scalar / longest array) is a sensible default but can pick wrong sources — e.g. an Open Library stub cover URL over a higher-resolution Google Books cover. Users need the ability to cherry-pick per field.
- Applying blindly is a foot-gun. The current-vs-proposed diff lets the user eyeball the change before it lands, which is especially important for HTML-bearing fields (`description`) and covers.
- Remembering the user's last-picked source turns repeat enrichment (common during a bulk backfill) from "re-click three selects per book" into "click Apply" when their source preference is stable.

---

## Applicable-Field Coverage

Every field in `APPLICABLE_FIELD_KEYS` MUST have:

1. A matching `Book` property OR an explicit mapping in `bookFieldForMetadata` (`coverUrl` → `coverImagePath`).
2. Rendering rules in `EnrichmentPanel.ValueCell` covering the field's shape (plain text / SafeHtml / CoverPreview).
3. A test in `web/src/components/__tests__/EnrichmentPanel.test.tsx` that exercises picking a non-default source for the field and asserts the payload contains the picked value.

Adding a new applicable field is a 4-step change:

1. Extend `BookMetadata` + `CreateBookRequest` in `web/src/lib/types.ts`.
2. Add the key to `APPLICABLE_FIELD_KEYS` and a label in `fieldLabel` (both in `web/src/lib/enrichment.ts`).
3. If the field is HTML-bearing or a URL, update `ValueCell` in `EnrichmentPanel.tsx` to branch on the key. HTML MUST go through `<SafeHtml>` per [ui-safe-html](./ui-safe-html.md).
4. Add a test that selects a specific source for the new field, asserts the proposed-value cell, and asserts the update payload.

Failing to do any of these will cause the applied value to be silently dropped (step 1-2) or rendered insecurely (step 3).

---

## Enforcement Layers

| Layer                                     | What it catches                                                                                                                                     | Runner                     |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| Vitest `EnrichmentPanel.test.tsx`         | Row-per-field, select-changes-proposal, diff badges, Apply disable/enable, title-guard, localStorage persistence, SafeHtml + CoverPreview rendering | `cd web && npx vitest run` |
| ESLint `lit-ledger/no-raw-dangerous-html` | Description preview must flow through SafeHtml                                                                                                      | `cd web && npm run lint`   |
| ESLint `lit-ledger/no-ad-hoc-button`      | No `<div>` / `<span>` styled as Apply button                                                                                                        | `cd web && npm run lint`   |
| Skill-size lint                           | This file stays under 300 lines                                                                                                                     | `make lint-skill-sizes`    |

---

## Playbook: Adding a New Enrichment-Applicable Field

1. Add the property to `BookMetadata` in `web/src/lib/types.ts` and (if writable on the Book) to `CreateBookRequest` and `Book`.
2. Add the key to `APPLICABLE_FIELD_KEYS` in `web/src/lib/enrichment.ts` and add a label in `fieldLabel`.
3. If the field needs a non-text renderer, extend `ValueCell` in `EnrichmentPanel.tsx` with a branch. Reuse `<SafeHtml>` / `<CoverPreview>`; do not roll your own.
4. Extend `buildApplyPayload` in `EnrichmentPanel.tsx` to write the resolved value onto the correct `CreateBookRequest` key.
5. Add a Vitest that: (a) asserts a row renders for the field, (b) switches the select to a non-default source, and (c) asserts the PUT payload carries the selected value.
6. Run `cd web && npm run lint && npx vitest run` and the Go suite `go test -race -tags fts5 ./...` to make sure the backend still marshals the new field.

---

## Common Mistakes

| Mistake                                                           | Consequence                                                                                                                                                |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Applying `merged` by default on a field the book already has      | Silently overwrites curated values. Default MUST be "Keep current" when the book is already populated.                                                     |
| Rendering `description` in the proposed cell as plain text        | Users see literal `<p>` tags. Use `<SafeHtml>` — the ESLint rule will reject a raw `dangerouslySetInnerHTML`.                                              |
| Forgetting to extend `buildApplyPayload` when adding a field      | The UI shows a diff but Apply does nothing for that field. Tests in the playbook catch this.                                                               |
| Reading/writing `preferredSource` directly through `localStorage` | Bypasses the try/catch in `readPreferredSource`/`writePreferredSource`. Use the helpers so tests running in stripped-down jsdom environments do not throw. |
| Adding an aria-label-free badge that relies on color alone        | Fails accessibility. Both badges already carry `aria-label`; any new diff variants must, too.                                                              |

---

## Related Skills

- [ui-safe-html](./ui-safe-html.md) — Description rendering funnels through SafeHtml in both the Current and Proposed cells.
- [ui-button-primitives](./ui-button-primitives.md) — Apply / Dismiss buttons use the shared Button primitive, not styled divs.
- [source-metadata-coverage](./source-metadata-coverage.md) — New fields a source populates should flow into this panel too.
- [library-data-model](./library-data-model.md) — Canonical reference for which Book fields are writable and their shapes.
