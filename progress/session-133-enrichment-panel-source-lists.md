# Session 133: Enrichment Panel source lists

## Scope

- Continue the Phase 6.5/6.6 Book Detail body migration.
- Focus on `EnrichmentPanel` source-summary structure for current enrichment
  results and previously fetched enrichment sources.
- Preserve source names, fetched timestamps, status badges, and source-detail
  expand/collapse controls.

## Changes

- Added focused coverage requiring current source results to render as a named
  semantic `Sources` list.
- Added focused coverage requiring previous enrichment sources to render as a
  named semantic `Previous Enrichments` list.
- Migrated the current source summary strip to a heading-labeled `section` with
  a markerless `ul`/`li` structure and a stable `enrichment-source-summary`
  hook.
- Migrated the previous-enrichments strip to a heading-labeled `section` with a
  markerless `ul`/`li` structure and a stable `enrichment-previous-sources`
  hook.
- Updated `PLAN.md` to record this completed slice while keeping the remaining
  apply-table body work open.
- Updated `CHANGELOG.md` for the user-visible source-summary structure change.

## Red-Green Notes

- Red: the new source-summary tests failed because both current and previous
  source summaries were plain `div` groups without named list semantics.
- Green: after wrapping those rows in heading-labeled markerless lists, the
  focused `EnrichmentPanel` suite passed with existing behavior coverage intact.

## Verification

- `cd web && npx vitest run src/components/__tests__/EnrichmentPanel.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
