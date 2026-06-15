# Session 089 — Enrichment Dialog Library Target Parity

## Summary

Completed the Phase 6 enrichment-dialog library-target parity item. Scoped
library admins can now choose which administered library to target before
running a bulk metadata enrichment job, and the web preview/enqueue payloads
carry that target as the backend expects.

Instance admins continue to omit `libraryId`, preserving the existing
default-library behavior documented in the backend slice.

## PLAN items advanced / completed

Phase 6 — Library Membership Authorization:

- [x] Add enrichment-dialog library-target parity (CLAUDE.md rule 61).

Only one PLAN item was fully implemented in this session.

## What changed

### Web UI

- `EnrichmentFilterDialog` now reads the auth context, derives finite
  administered-library targets through `adminLibraryTargets`, and renders a
  Library selector for scoped library admins.
- The dialog sends top-level `libraryId` on both preview and enqueue requests
  when a scoped admin target is selected.
- The submit button is disabled until the current target and debounced filter
  have a settled preview result, preventing enqueue under a stale count.
- Users without any usable `library_admin` target now see an explicit status
  message instead of a disabled dead end.

### API/types

- `previewEnrichmentJob` and `enqueueEnrichmentJob` accept target options and
  serialize `libraryId` as a top-level request field.
- `EnrichmentJob` now includes the backend `libraryId` field for frontend wire
  accuracy.

### Docs

- `PLAN.md` marks the enrichment-dialog library-target parity item complete and
  removes the stale description of the UI gap.
- `CHANGELOG.md` records the user-visible library-admin enrichment dialog
  improvement.

## Red / Green

- Red: added frontend tests first; they failed because the dialog had no
  Library selector and the API helper omitted `libraryId`.
- Green: implemented the selector and top-level request serialization.
- Review hardening: adversarial review found preview/enqueue mismatch windows
  during library changes and debounced filter edits, plus the no-admin dead
  state. Added submit gating and regression tests for both race windows and the
  no-admin explanation.

## Sub-agent review loop

- Explorer pass confirmed the bounded highest-priority item was the Phase 6
  enrichment-dialog library-target parity gap.
- Implementation review found no actionable issues.
- Adversarial review found three actionable issues: selected-library preview
  refetch race, no-admin dead state, and missing regression coverage.
- Recheck found no issues after those fixes, but the final validation pass
  caught a second debounce-window race for regular filter edits.
- After fixing the debounce-window race, two consecutive adversarial validation
  passes reported zero actionable findings; the last pass scored the result
  10/10.

## Verification

- `npm test --workspace web -- --run src/components/__tests__/EnrichmentFilterDialog.test.tsx` — PASS.
- `npm test --workspace web -- --run src/lib/__tests__/api.test.ts` — PASS.
- `npm test --workspace web -- --run src/lib/__tests__/api.test.ts src/components/__tests__/JobProgress.test.tsx src/pages/__tests__/Library.bulk-enrich.test.tsx src/pages/__tests__/Library.bulk-refresh.test.tsx` — PASS.
- `npm run typecheck:test --workspace web` — PASS.
- `npm run lint --workspace web` — PASS.
- `npm run build --workspace web` — PASS.
- `make lint-plan-checkboxes` — PASS.
- `npm run preflight:changelog` — PASS.
- `git diff --check` — PASS.

## Notes

- `npm run lint --workspace web` initially failed because the installed
  `node_modules` tree was stale relative to the lockfile. Running `npm ci`
  repaired the local install; the full web lint gate passed afterward.
- `npm run build --workspace web` rewrote `web/dist/index.html` hashed asset
  references as a validation artifact. That generated churn was removed from
  the final working tree; the source build itself passed.
