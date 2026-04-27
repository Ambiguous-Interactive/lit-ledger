/**
 * Pure helpers for the EnrichmentPanel CandidatePicker. Kept here
 * (rather than inside `components/CandidatePicker.tsx`) so HMR can
 * fast-refresh the component file — `react-refresh/only-export-components`
 * forbids non-component exports from a file that exports a component.
 *
 * Mirrors the dedup + auto-expand rules in the
 * `metadata-enrichment-ux` skill and the
 * `internal/metadata/querynorm` package on the backend.
 */
import type { Candidate, EnrichmentResult } from "@/lib/types";

/** Confidence threshold below which the picker auto-expands. */
export const CANDIDATE_CONFIDENCE_THRESHOLD = 0.85;

/**
 * CandidateGroup is one deduplicated candidate plus the set of source
 * keys that returned it. confidence is the MAX confidence across the
 * contributing sources (we want to surface the best signal for this
 * candidate, not an average that hides a strong endorsement).
 */
export interface CandidateGroup {
  /** Stable key used for selection state and dedup tracking. */
  dedupKey: string;
  /** The representative metadata for the rendered card. */
  candidate: Candidate;
  /** Source keys (e.g. "google", "loc") that returned this candidate. */
  sources: string[];
}

/**
 * normalizeTitleAuthorKey produces a frontend mirror of
 * `querynorm.NormalizeForCompare(title) + '|' + NormalizeForCompare(author)`.
 * Used as the secondary dedup key when ISBN-13 is missing. The
 * normalisation strips punctuation, collapses whitespace, lowercases,
 * and folds ASCII-equivalent diacritics.
 */
export function normalizeTitleAuthorKey(title: string, author: string): string {
  const norm = (s: string): string =>
    s
      .normalize("NFKD")
      // Strip combining marks (the diacritics dropped by NFKD).
      .replace(/[\u0300-\u036f]/g, "")
      .toLowerCase()
      // Replace any non-alphanumeric with a single space, then collapse.
      .replace(/[^a-z0-9]+/g, " ")
      .trim();
  return `${norm(title)}|${norm(author)}`;
}

/**
 * dedupKeyForCandidate prefers ISBN-13 (the precise key), then ISBN-10,
 * then the normalized title-author. Per the source-query-resilience
 * skill: ISBN presence is part of the key so two candidates that share
 * a title but differ on ISBN don't collapse.
 */
export function dedupKeyForCandidate(c: Candidate): string {
  if (c.metadata.isbn13) return `isbn13:${c.metadata.isbn13}`;
  if (c.metadata.isbn10) return `isbn10:${c.metadata.isbn10}`;
  const title = c.metadata.title ?? "";
  const author = c.metadata.authors?.[0] ?? "";
  return `tk:${normalizeTitleAuthorKey(title, author)}`;
}

/**
 * collectCandidateGroups walks the enrichment result and produces a
 * deduplicated, confidence-sorted list of CandidateGroups. The first
 * group is the default-selected candidate (highest confidence across
 * any source).
 */
export function collectCandidateGroups(
  result: EnrichmentResult,
): CandidateGroup[] {
  const byKey = new Map<string, CandidateGroup>();
  for (const source of result.sources) {
    const cands = source.candidates ?? [];
    for (const c of cands) {
      const key = dedupKeyForCandidate(c);
      const existing = byKey.get(key);
      if (existing) {
        // Keep the highest-confidence representative; record this
        // source as having returned this candidate too.
        if (c.confidence > existing.candidate.confidence) {
          existing.candidate = c;
        }
        if (!existing.sources.includes(source.source)) {
          existing.sources.push(source.source);
        }
      } else {
        byKey.set(key, {
          dedupKey: key,
          candidate: c,
          sources: [source.source],
        });
      }
    }
  }
  return Array.from(byKey.values()).sort(
    (a, b) => b.candidate.confidence - a.candidate.confidence,
  );
}

/**
 * shouldAutoExpand returns true when (a) any source's top candidate
 * has confidence < CANDIDATE_CONFIDENCE_THRESHOLD, OR (b) different
 * sources' top candidates disagree by ISBN-13 or by normalized
 * title-author key.
 */
export function shouldAutoExpand(result: EnrichmentResult): boolean {
  const tops: Array<{ source: string; candidate: Candidate; key: string }> = [];
  for (const s of result.sources) {
    const c = s.candidates?.[0];
    if (!c) continue;
    tops.push({ source: s.source, candidate: c, key: dedupKeyForCandidate(c) });
  }
  if (tops.length === 0) return false;
  for (const t of tops) {
    if (t.candidate.confidence < CANDIDATE_CONFIDENCE_THRESHOLD) return true;
  }
  // Disagreement across sources: any pair with different dedup keys.
  const firstKey = tops[0].key;
  for (const t of tops.slice(1)) {
    if (t.key !== firstKey) return true;
  }
  return false;
}
