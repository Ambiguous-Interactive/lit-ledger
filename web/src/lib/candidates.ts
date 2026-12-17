/**
 * Pure helpers for the EnrichmentPanel CandidatePicker. Kept here
 * (rather than inside `components/CandidatePicker.tsx`) so HMR can
 * fast-refresh the component file — `react-refresh/only-export-components`
 * forbids non-component exports from a file that exports a component.
 *
 * Mirrors the candidate identity rules in internal/metadata/merge_best.go.
 */
import type { Candidate, EnrichmentResult, SourceResult } from "@/lib/types";

/** Confidence threshold below which the picker auto-expands. */
export const CANDIDATE_CONFIDENCE_THRESHOLD = 0.85;

/**
 * CandidateGroup keeps the top-ranked candidate for the card and the
 * top-ranked match from each source for field selection.
 */
export interface CandidateGroup {
  /** Stable key used for selection state and dedup tracking. */
  dedupKey: string;
  /** The representative metadata for the rendered card. */
  candidate: Candidate;
  candidatesBySource: Map<string, Candidate>;
}

// Match normalizeCandidateText in internal/metadata/merge_best.go.
const MAX_CANDIDATE_IDENTITY_CODE_POINTS = 4096;

function normalizeCandidateText(value: string): string | null {
  let input = "";
  let count = 0;
  for (const char of value) {
    if (char === "\u034f") continue;
    if (++count > MAX_CANDIDATE_IDENTITY_CODE_POINTS) return null;
    input += char;
  }

  count = 0;
  let normalized = "";
  let inWord = false;
  let hasIdentity = false;
  for (const char of input.normalize("NFD")) {
    if (++count > MAX_CANDIDATE_IDENTITY_CODE_POINTS) return null;
    if (/[\p{L}\p{N}]/u.test(char)) {
      normalized += char === "ς" ? "σ" : char.toLowerCase();
      inWord = true;
      hasIdentity = true;
    } else if (char === "+" || char === "#") {
      normalized += char;
      inWord = true;
    } else if (/\p{M}/u.test(char)) {
      if (inWord) {
        normalized += char;
      }
    } else if (inWord) {
      normalized += " ";
      inWord = false;
    }
  }
  return hasIdentity ? normalized.trimEnd() : "";
}

function normalizedISBN(value: string | undefined): string {
  return (value ?? "").replace(/[ -]/g, "").toUpperCase();
}

function validISBN10(isbn: string): boolean {
  if (isbn.length !== 10 || !/^[0-9]{9}[0-9X]$/.test(isbn)) return false;
  let sum = 0;
  for (let i = 0; i < isbn.length; i++) {
    const digit = isbn[i] === "X" ? 10 : Number(isbn[i]);
    sum += (10 - i) * digit;
  }
  return sum % 11 === 0;
}

function validISBN13(isbn: string): boolean {
  if (isbn.length !== 13 || !/^97[89][0-9]{10}$/.test(isbn)) return false;
  return isbn13CheckDigit(isbn.slice(0, 12)) === isbn[12];
}

function isbn13CheckDigit(body: string): string {
  let sum = 0;
  for (let i = 0; i < body.length; i++) {
    sum += (1 + 2 * (i % 2)) * Number(body[i]);
  }
  return String((10 - (sum % 10)) % 10);
}

/** An empty key means there is insufficient evidence to group the result. */
export function dedupKeyForCandidate(c: Candidate): string {
  const metadata = c.metadata;
  if (!metadata.openLibraryId?.startsWith("/works/")) {
    const isbn13 = normalizedISBN(metadata.isbn13);
    const isbn10 = normalizedISBN(metadata.isbn10);
    const valid13 = validISBN13(isbn13);
    const valid10 = validISBN10(isbn10);
    if (
      valid10 &&
      valid13 &&
      `978${isbn10.slice(0, 9)}` !== isbn13.slice(0, 12)
    ) {
      return "";
    }
    if (valid13) return `isbn13:${isbn13}`;
    if (valid10) {
      const body = `978${isbn10.slice(0, 9)}`;
      return `isbn13:${body}${isbn13CheckDigit(body)}`;
    }
  }
  const title = normalizeCandidateText(metadata.title ?? "");
  const author = normalizeCandidateText(metadata.authors?.[0] ?? "");
  if (!title || !author) return "";

  const key = `tk:${title}|${author}`;
  const edition = [
    metadata.language ?? "",
    metadata.publicationDate ?? "",
    metadata.publishers?.[0] ?? "",
  ].map(normalizeCandidateText);
  if (edition.includes(null)) return "";
  return edition.some(Boolean) ? `${key}|${edition.join("|")}` : key;
}

/** Use the position within this result to keep unidentified candidates selectable. */
function candidateSelectionKey(
  candidate: Candidate,
  source: Pick<SourceResult, "source">,
  index: number,
): string {
  return (
    dedupKeyForCandidate(candidate) || `unidentified:${source.source}:${index}`
  );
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
  const ranked = result.sources.flatMap((source) =>
    (source.candidates ?? []).map((candidate, index) => ({
      key: candidateSelectionKey(candidate, source, index),
      candidate,
      source: source.source,
    })),
  );
  ranked.sort((a, b) => {
    const difference = b.candidate.confidence - a.candidate.confidence;
    if (difference) return difference;
    const verifiedDifference =
      Number(b.candidate.reason === "isbn") -
      Number(a.candidate.reason === "isbn");
    if (verifiedDifference) return verifiedDifference;
    return a.source < b.source ? -1 : Number(a.source > b.source);
  });

  const byKey = new Map<string, CandidateGroup>();
  for (const { key, candidate, source } of ranked) {
    const existing = byKey.get(key);
    if (!existing) {
      byKey.set(key, {
        dedupKey: key,
        candidate,
        candidatesBySource: new Map([[source, candidate]]),
      });
    } else if (!existing.candidatesBySource.has(source)) {
      existing.candidatesBySource.set(source, candidate);
    }
  }
  return Array.from(byKey.values());
}

/**
 * shouldAutoExpand returns true when (a) any source's top candidate
 * has confidence < CANDIDATE_CONFIDENCE_THRESHOLD, OR (b) different
 * sources' top candidates have different selection keys.
 */
export function shouldAutoExpand(result: EnrichmentResult): boolean {
  const tops: Array<{ source: string; candidate: Candidate; key: string }> = [];
  for (const s of result.sources) {
    const c = s.candidates?.[0];
    if (!c) continue;
    tops.push({
      source: s.source,
      candidate: c,
      key: candidateSelectionKey(c, s, 0),
    });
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
