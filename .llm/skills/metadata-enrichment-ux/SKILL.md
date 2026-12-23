---
name: "metadata-enrichment-ux"
description: "Per-field source selection with current-vs-proposed diff is the required UX for enrichment; merge-result alone is insufficient"
metadata:
  trigger: "EnrichmentPanel, APPLICABLE_FIELD_KEYS, per-field source selector, enrichment diff, metadata merge, BookMetadata apply, preferredSource localStorage"
  category: "feature"
---

# Skill: Metadata Enrichment UX Invariant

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

## Auto-refresh invariant

The terminal-status frame from `EnrichmentJobService.publishStatus` MUST
carry `["books"]` AND `["enrichment-jobs", "active"]` in its
`WithInvalidate` list. The bulk apply path emits per-book `TopicBooks`
events, but the Library list MUST NOT depend on those alone — under bus
backpressure (per-subscriber channel buffer ~64) per-book frames are
dropped silently. The terminal job event is the canonical "refetch
books" signal. The frontend Library page also has a belt-and-suspenders
`useEffect` (`web/src/pages/Library.tsx`) that invalidates `["books"]`
on the running→terminal transition. Backed by
`internal/services/enrichment_job_eventbus_test.go` + the AST contract
test
`internal/services/enrichment_job_terminal_invalidate_contract_test.go`.

## Children

| Child                                                                                          | Covers                                                                                                   |
| ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| [metadata-enrichment-ux-covers](../metadata-enrichment-ux-covers/SKILL.md)                     | Cover URL/path routing (`routeCoverValue`) and the `coverUrlFor` cache-bust contract                     |
| [metadata-enrichment-ux-fields](../metadata-enrichment-ux-fields/SKILL.md)                     | Applicable-field coverage, enforcement layers, add-a-field playbook, settings rendering, common mistakes |
| [metadata-enrichment-ux-candidate-picker](../metadata-enrichment-ux-candidate-picker/SKILL.md) | Candidate picker rules and the frontend/backend dedup-key parity invariant                               |

---

## Related Skills

- [enrichment-jobs](../enrichment-jobs/SKILL.md) — Bulk enrichment counterpart. The
  per-book panel documented here is for cherry-picking per-field source values
  one book at a time; the bulk job's auto-apply path uses the merged result
  to apply the same field policy across many books. An unverified ISBN
  lookup can still provide manual choices while leaving the merged suggestion
  empty.
- [source-query-resilience](../source-query-resilience/SKILL.md) — backend
  contract that produces the ranked `SourceResult.Candidates` this UI
  consumes.
- [ui-safe-html](../ui-safe-html/SKILL.md) — Description rendering funnels through SafeHtml in both the Current and Proposed cells.
- [ui-button-primitives](../ui-button-primitives/SKILL.md) — Apply / Dismiss buttons use the shared Button primitive, not styled divs.
- [source-metadata-coverage](../source-metadata-coverage/SKILL.md) — New fields a source populates should flow into this panel too.
- [library-data-model](../library-data-model/SKILL.md) — Canonical reference for which Book fields are writable and their shapes.
