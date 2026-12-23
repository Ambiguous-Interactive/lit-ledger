---
name: "metadata-enrichment-ux-candidate-picker"
description: "Candidate Picker rules for the enrichment panel (expanded vs collapsed threshold, ISBN-13 dedup keys, top-1 default selection, prelude-not-replacement) and the byte-identical dedup-key parity invariant between web/src/lib/candidates.ts::dedupKeyForCandidate and internal/metadata/merge_best.go::DedupKeyForCandidate. Use when touching candidate grouping, ranking UI, or backend merge dedup."
metadata:
  trigger: "Candidate Picker, candidates.ts, dedupKeyForCandidate, DedupKeyForCandidate, ISBN-13, confidence 0.85, merge_best.go, other matches, candidate identity, bulk parity"
  category: "feature"
---

# Skill: Metadata Enrichment UX — Candidate Picker & Parity

Child of [metadata-enrichment-ux](SKILL.md); the per-field invariant
lives in the parent and still applies after a candidate is chosen.

## Candidate Picker (Phase 1 — shipped)

When a backend `SourceResult.Candidates` slice is non-empty (per
[source-query-resilience](../source-query-resilience/SKILL.md), every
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
   the parent's "The Invariant" section still applies after a candidate is chosen.

The picker is the natural seam where the backend's recall improvement
becomes user-visible: the user sees ranked candidates and can correct
an obvious mismatch BEFORE per-field selection. Without this UI, a
high-confidence candidate that happens to be the wrong book silently
overwrites curated data when the user clicks Apply.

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

- [metadata-enrichment-ux](SKILL.md) — parent skill: the per-field
  selector invariant the picker feeds.
- [enrichment-jobs](../enrichment-jobs/SKILL.md) — the bulk consumer of
  the same merged/dedup contract.
- [source-query-resilience](../source-query-resilience/SKILL.md) — the
  backend contract producing the ranked candidates.
