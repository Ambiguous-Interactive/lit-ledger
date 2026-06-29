# Session 132: Enrichment Panel status banners

## Scope

- Continue the Phase 6.5/6.6 Book Detail body migration.
- Focus on the `EnrichmentPanel` status surfaces embedded in Book Detail.
- Preserve enrichment, apply, candidate, field-selection, cache invalidation,
  and cover-routing behavior.

## Changes

- Added focused coverage that requires enrichment fetch failures, apply
  validation failures, apply mutation failures, and apply success to render
  through the shared `Banner` contract.
- Replaced raw inline status `div`/`p` markup in `EnrichmentPanel` with shared
  `Banner` statuses.
- Removed the now-redundant screen-reader-only live-region mirror; the shared
  `Banner` primitive provides `role="alert"` for error tones and
  `role="status"` for success.
- Updated `PLAN.md` to record this completed slice while keeping the remaining
  source-summary/apply-table body work open.
- Updated `CHANGELOG.md` for the user-visible status migration.

## Red-Green Notes

- Red: the new Banner contract assertions failed because fetch/apply statuses
  were still raw markup without `data-banner-title` and success/fetch states
  lacked shared alert/status roles.
- Green: after switching those statuses to `Banner`, the focused
  `EnrichmentPanel` suite passed with existing regression coverage intact.

## Verification

- `cd web && npx vitest run src/components/__tests__/EnrichmentPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
