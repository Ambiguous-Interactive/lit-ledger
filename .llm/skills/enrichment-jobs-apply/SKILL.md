---
name: "enrichment-jobs-apply"
description: "Bulk enrichment auto-apply policy: EnrichBookAndApply persists per-source rows then applies merged metadata via ApplyMergedToBook, the two-mode BulkApplyPolicy struct (confidence floor 0.85 with low-confidence skip audit, blank-wins vs confident-overwrite merge strategies), per-job override columns from migration 025 resolved once per job, and RouteCoverFields parity with the API update handler. Use when changing bulk apply behavior, confidence floors, or merge strategy semantics."
metadata:
  trigger: "EnrichBookAndApply, ApplyMergedToBook, BulkApplyPolicy, confidence floor, blank-wins, confident-overwrite, merge strategy, ContributingByField, LowConfidenceSkipReasonPrefix, migration 025, RouteCoverFields"
  category: "feature"
---

# Skill: Enrichment Jobs — Bulk Apply Policy

Child of [enrichment-jobs](../enrichment-jobs/SKILL.md); the single-active-job
invariant lives in the parent.

## Bulk Apply Policy (two-mode model)

The per-book worker calls
`EnrichmentService.EnrichBookAndApply`, which runs `EnrichBook`
(persists per-source `metadata_sources` rows) AND immediately invokes
`EnrichmentService.ApplyMergedToBook` so the books row reflects the
merged metadata when the job completes. Without auto-apply, a
"successful" bulk run leaves the user's library visually unchanged.

Two operator-tunable knobs live on a single `services.BulkApplyPolicy`
struct:

- **Confidence floor** (`policy.Floor`). Reads from the
  `enrichment.bulk.confidence_floor` setting (default `0.85`, mirrors
  the frontend `CANDIDATE_CONFIDENCE_THRESHOLD` constant). The bulk
  worker compares `result.TopConfidence` (set by
  `mergeBestCandidate`) to the floor BEFORE writing the book row;
  below-floor results return `services.ErrBelowConfidenceFloor` and
  the per-book audit row records `Skipped` with a reason prefixed by
  `LowConfidenceSkipReasonPrefix` (`"low-confidence:"`).
- **Merge strategy** (`policy.Strategy`). Reads from the
  `enrichment.bulk.merge_strategy` setting (default `blank-wins`).
  - `blank-wins`: only fill empty fields on the book. Curated values
    are preserved exactly (same as EnrichmentPanel "Keep current").
  - `confident-overwrite`: per field, replace a non-empty book value
    with the enrichment value when the contributing candidate's
    per-field confidence (tracked in
    `result.ContributingByField`) is at or above the floor.

Per-job overrides (`POST /api/enrichment/jobs` request body fields
`confidenceFloor` / `mergeStrategy`) land on the new
`enrichment_jobs.confidence_floor` / `merge_strategy` columns added by
migration 025; the worker resolves the effective policy ONCE per job
(NOT per book) so an operator editing the setting mid-run cannot
flip the policy halfway through.

Cover routing follows the same `services.RouteCoverFields` helper the
API Update handler uses, so a URL-shaped cover lands on
`coverImageUrl` and a path-shaped cover lands on `coverImagePath`
regardless of which entry point produced the write. An apply-step
failure is surfaced as the per-book audit row's error so operators
see "fetch succeeded but apply failed" rather than a misleading
generic enrichment error.

## Related Skills

- [enrichment-jobs](../enrichment-jobs/SKILL.md) — parent skill: single-active-job
  invariant and common mistakes.
- [enrichment-jobs-worker](../enrichment-jobs-worker/SKILL.md) — the worker
  loop that invokes the apply step per book.
- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — the
  per-book panel whose "Keep current" semantics `blank-wins` mirrors; its
  covers child pins the same URL/path cover split.
