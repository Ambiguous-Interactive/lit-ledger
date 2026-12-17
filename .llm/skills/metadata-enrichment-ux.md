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

## Applicable-Field Coverage

Every field in `APPLICABLE_FIELD_KEYS` MUST have:

1. A matching `Book` property OR an explicit mapping. The `coverUrl` field is special — see "Cover routing" below.
2. Rendering rules in `EnrichmentPanel.ValueCell` covering the field's shape (plain text / SafeHtml / CoverPreview).
3. A test in `web/src/components/__tests__/EnrichmentPanel.test.tsx` that exercises picking a non-default source for the field and asserts the payload contains the picked value.

### Cover routing (Fix 3)

`coverUrl` is the only metadata field that splits across TWO Book columns
depending on the value's shape:

- URL-shaped (`http://` / `https://` with a non-empty host) → `coverImageUrl`.
  The backend cover handler 302-redirects to it.
- Anything else (Calibre-relative path, filename, opaque, scheme-relative,
  malformed) → `coverImagePath`. The cover handler resolves it against the
  active Calibre library root.

The split is performed by `routeCoverValue` in `web/src/lib/cover-routing.ts`,
which is the canonical helper. `buildApplyPayload` in `EnrichmentPanel.tsx`
calls it on every apply and writes BOTH `coverImagePath` and `coverImageUrl`
into the update payload (the non-chosen field is `null`, not `undefined`,
so the backend interprets the PUT as "drop this column" rather than "leave
alone"). Without this routing, a URL picked from Open Library / Google Books
landed in `coverImagePath`, the cover handler tried to resolve it as a local
path, and `/api/books/:id/cover` 404'd forever.

Defense in depth: the backend `routeCoverFieldsForUpdate` helper (in
`internal/api/books.go`) mirrors the same rule — any caller that forgets
the frontend helper (CLI, scripts, alternate UI) gets the same protection.
The reroute only fires when the caller did NOT also set `coverImageUrl`
in the same request — an explicit URL set wins.

URL validity criteria are pinned to the Cover handler's URL gate in
`internal/api/books.go`: scheme is `http`/`https`, host non-empty, no
`Opaque`. Keep these criteria identical between the helper, the cover
handler, and the backend reroute — drift would let a URL pass into
`coverImageUrl` that the cover endpoint subsequently refuses, producing
the same 404 the original bug caused.

Enforcement layers:

- Vitest `web/src/lib/__tests__/cover-routing.test.ts` — the helper
  contract.
- Vitest cases in `EnrichmentPanel.test.tsx` ("Fix 3" describe block) —
  the EnrichmentPanel writes BOTH fields on apply.
- Go contract test `internal/api/cover_url_routing_contract_test.go` —
  the backend reroute fires on PUT and an explicit URL wins.

### Cover image cache bust (Fix 2)

The cover endpoint at `/api/books/:id/cover` sets
`Cache-Control: private, max-age=3600`. Without further intervention,
the browser would serve the previous bytes for up to an hour after a
metadata-apply changes the cover — even though the React Query cache
holds the post-apply DTO. The fix is a version-busting query param on
every cover URL:

- The canonical builder is `coverUrlFor(book)` in
  `web/src/lib/cover-url.ts`. Every `<img src>` that points at the
  cover endpoint MUST go through this helper.
- The bust value comes from `book.updatedAt` (an ISO 8601 string).
  The backend repository layer advances `updatedAt` on every successful
  Update (`BookRepository.Update` calls `models.Now()`). The `updatedAt`
  field already lives on both `bookListDTO` (Library grid) and
  `bookDetailDTO` (BookDetail page) so both surfaces produce a fresh
  bust value after apply.
- When `updatedAt` is missing (pre-upgrade clients, fresh fixtures),
  the helper falls back to `book.id` so the URL never carries a
  literal `undefined`/`null` segment.
- The cover endpoint's `Cache-Control` is intentionally NOT weakened —
  the bust solves the freshness problem without slowing down hot pages.
- The EnrichmentPanel `applyMutation.onSuccess` invalidates `["books"]`,
  `["books", bookId]`, and `["books", bookId, "metadata-sources"]` so
  the React Query cache surfaces the post-apply DTO across every
  consumer (Library list, BookDetail, metadata-sources side panel).
- The bust value is `${updatedAt}.${coverGeneration}` (see
  `web/src/lib/cover-url.ts`). `coverGeneration` is an additive
  `INTEGER NOT NULL DEFAULT 0` column on `books`, advanced
  unconditionally by
  `internal/services/enrichment_apply.go::ApplyMergedToBook` on every
  invocation — even no-op merges where no field changed. This guarantees
  a fresh cover URL after every enrichment attempt. Backed by
  `internal/services/enrichment_apply_test.go::TestApplyMergedToBook_NoOpStillBumpsCoverGen`.

Enforcement:

- Vitest `web/src/components/__tests__/BookCover.test.tsx`
  ("cache bust" describe block) — asserts the `?v=` segment, the
  `updatedAt`-then-`id` fallback, and that the URL changes when
  `updatedAt` advances.
- Vitest `web/src/__tests__/cover-cache-bust.test.tsx` — contract
  test that scans every TSX/JSX/TS/JS file under `web/src` and fails
  CI if any non-test, non-helper file references `/api/books/{id}/cover`
  WITHOUT a `?v=` segment in the same expression.
- Vitest `EnrichmentPanel.test.tsx` ("Fix 2 invalidation" describe
  block) — asserts the three keys above are invalidated on apply
  success.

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

---

## Candidate Picker (Phase 1 — shipped)

When a backend `SourceResult.Candidates` slice is non-empty (per
[source-query-resilience](./source-query-resilience.md), every
title-search provider returns up to 5 ranked candidates), the
`EnrichmentPanel` MUST render a Candidate Picker as a _prelude_ to
the per-field grid. The behaviour is locked in by
`web/src/components/__tests__/EnrichmentPanel.candidate-picker.test.tsx`
— that Vitest is the enforcement layer; a regression in any of the
five rules below fails the test.

1. **Show expanded** when ANY of the following is true:
   - Any source's top candidate has `confidence < 0.85`, OR
   - Different sources' top candidates have different candidate identity keys,
     or lack evidence to group them.
2. **Show collapsed** with an "Other matches (N)" expand link when all
   sources' top candidates agree above the threshold. The common case
   stays one click.
3. **Render one row per unique candidate.** Use a validated ISBN-13 key
   across sources. Convert a valid ISBN-10 to its equivalent 978 ISBN-13
   key. Keep 979 ISBNs distinct. Contradictory valid ISBNs prevent grouping.
   Fall back to normalized title, first author, and known edition details
   when usable ISBN evidence is absent, including Open Library work summaries.
   Show a thumbnail, title, author, year, a confidence badge with `aria-label`,
   and the providers that returned the candidate.
4. **Default-select the top-1 across all sources.** An explicit card
   selection, including the primary card, uses the group's representative
   for `merged` and each participating provider's highest-ranked match for
   that provider's values in the per-field selector.
5. **The picker is a prelude, not a replacement.** Every invariant from
   §"The Invariant" above still applies after a candidate is chosen.

The picker is the natural seam where the backend's recall improvement
becomes user-visible: the user sees ranked candidates and can correct
an obvious mismatch BEFORE per-field selection. Without this UI, a
high-confidence candidate that happens to be the wrong book silently
overwrites curated data when the user clicks Apply.

---

## Bulk vs Per-Book Parity Invariant

The dedup key the per-book Candidate Picker uses
(`web/src/lib/candidates.ts::dedupKeyForCandidate`) and the dedup
key the backend cross-provider merge uses
(`internal/metadata/merge_best.go::DedupKeyForCandidate`) MUST emit
byte-identical strings for the same input. Otherwise the two surfaces
will collapse different sets of candidates into one group: the picker
shows two cards for "the same" book the backend merged, OR the
backend treats a single picker selection as two separate sources.

Enforcement: `web/src/lib/__tests__/candidates.test.ts::"dedupKeyForCandidate parity with backend"`
and `internal/metadata/merge_best_test.go::TestDedupKey_MirrorsFrontend`
read the same labeled fixture in `testdata/metadata-candidate-identity.json`.
Candidates without enough identity evidence retain their own selection key.
Fallback text keys use canonical decomposition and retain the relative order
of marks with the same combining class. A field exceeding 4,096 decomposed
code points prevents text grouping. A valid ISBN can still identify the candidate.
Bulk enrichment only fills edition fields from candidates with matching ISBN
evidence. Confidence scoring has its own normalization policy.

## Related Skills

- [enrichment-jobs](./enrichment-jobs.md) — Bulk enrichment counterpart. The
  per-book panel documented here is for cherry-picking per-field source values
  one book at a time; the bulk job's auto-apply path uses the merged result
  to apply the same field policy across many books. An unverified ISBN
  lookup can still provide manual choices while leaving the merged suggestion
  empty.
- [source-query-resilience](./source-query-resilience.md) — backend
  contract that produces the ranked `SourceResult.Candidates` this UI
  consumes.
- [ui-safe-html](./ui-safe-html.md) — Description rendering funnels through SafeHtml in both the Current and Proposed cells.
- [ui-button-primitives](./ui-button-primitives.md) — Apply / Dismiss buttons use the shared Button primitive, not styled divs.
- [source-metadata-coverage](./source-metadata-coverage.md) — New fields a source populates should flow into this panel too.
- [library-data-model](./library-data-model.md) — Canonical reference for which Book fields are writable and their shapes.
