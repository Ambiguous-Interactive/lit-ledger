/**
 * Helpers for the per-field source selector in the Metadata Enrichment panel.
 * See `web/src/components/EnrichmentPanel.tsx` and the
 * `metadata-enrichment-ux` skill for the invariant this module supports:
 * users must be able to cherry-pick the source for every applicable field,
 * and the UI must preview current-vs-proposed values before apply.
 */
import type {
  BookMetadata,
  Candidate,
  EnrichmentResult,
  SourceResult,
} from "@/lib/types";
import { dedupKeyForCandidate } from "@/lib/candidates";

/**
 * SourceSelection is a discriminated union describing which source the user
 * has picked for a given field. `keep` means "do not change the book",
 * `merged` reuses the backend merge result (first-non-empty scalars /
 * longest array), and `source` points at one specific source key.
 */
export type SourceSelection =
  | { kind: "keep" }
  | { kind: "merged" }
  | { kind: "source"; sourceKey: string };

/** Fields that can be applied to the Book model from enrichment metadata. */
export const APPLICABLE_FIELD_KEYS = [
  "title",
  "subtitle",
  "description",
  "pageCount",
  "language",
  "publicationDate",
  "coverUrl",
] as const;

export type ApplicableFieldKey = (typeof APPLICABLE_FIELD_KEYS)[number];

/** localStorage key for remembering the user's last-picked source. */
export const PREFERRED_SOURCE_STORAGE_KEY =
  "lit-ledger.enrichment.preferredSource";

/** Human-readable label for a metadata field key. */
export function fieldLabel(key: string): string {
  const labels: Record<string, string> = {
    title: "Title",
    subtitle: "Subtitle",
    description: "Description",
    authors: "Authors",
    publishers: "Publishers",
    publicationDate: "Publication Date",
    language: "Language",
    pageCount: "Page Count",
    categories: "Categories",
    coverUrl: "Cover",
    isbn10: "ISBN-10",
    isbn13: "ISBN-13",
    lccn: "LCCN",
    oclc: "OCLC",
    openLibraryId: "Open Library ID",
    googleId: "Google Books ID",
  };
  return labels[key] ?? key;
}

/** Display name for a source identifier. */
export function sourceDisplayName(source: string): string {
  const names: Record<string, string> = {
    openlibrary: "Open Library",
    google: "Google Books",
    loc: "Library of Congress",
  };
  return names[source] ?? source;
}

/**
 * Returns the raw value from a BookMetadata object, preserving arrays and
 * numbers (unlike the UI-oriented `formatValue`). Returns `null` when the
 * field is missing or empty by this module's definition of "populated".
 */
export function rawFieldValue(
  meta: BookMetadata | undefined,
  key: string,
): string | string[] | number | null {
  if (!meta) return null;
  const val = meta[key as keyof BookMetadata];
  if (val == null) return null;
  if (Array.isArray(val)) return val.length > 0 ? val : null;
  if (typeof val === "number") return val;
  if (typeof val === "string") return val.length > 0 ? val : null;
  return null;
}

/** Whether a source result populated a specific field. */
export function sourceHasField(result: SourceResult, key: string): boolean {
  return rawFieldValue(result.metadata, key) != null;
}

export interface SourceValueEntry {
  sourceKey: string;
  displayName: string;
  value: string | string[] | number;
}

/**
 * Collects every source that populated `fieldKey`, in the order the backend
 * returned them. The `merged` pseudo-source is NOT included here; the caller
 * is expected to render merged separately because the merge result is
 * already derived from these same sources.
 */
export function collectSourceValues(
  result: EnrichmentResult | null,
  fieldKey: string,
): SourceValueEntry[] {
  if (!result) return [];
  const out: SourceValueEntry[] = [];
  for (const s of result.sources) {
    const val = rawFieldValue(s.metadata, fieldKey);
    if (val == null) continue;
    out.push({
      sourceKey: s.source,
      displayName: sourceDisplayName(s.source),
      value: val,
    });
  }
  return out;
}

/**
 * True iff the field is populated on ANY source OR the merged result.
 * Used to decide whether to render a row in the enrichment diff table.
 */
export function fieldHasAnyValue(
  result: EnrichmentResult | null,
  fieldKey: string,
): boolean {
  if (!result) return false;
  if (rawFieldValue(result.merged, fieldKey) != null) return true;
  for (const s of result.sources) {
    if (rawFieldValue(s.metadata, fieldKey) != null) return true;
  }
  return false;
}

export type ValueComparison = "unchanged" | "changed" | "added" | "removed";

/**
 * Order-insensitive comparison for arrays (authors/categories), strict
 * equality for scalars. Null/empty on one side maps to added/removed.
 */
export function compareValues(
  a: string | string[] | number | null | undefined,
  b: string | string[] | number | null | undefined,
): ValueComparison {
  const aEmpty = isEmpty(a);
  const bEmpty = isEmpty(b);
  if (aEmpty && bEmpty) return "unchanged";
  if (aEmpty && !bEmpty) return "added";
  if (!aEmpty && bEmpty) return "removed";

  if (Array.isArray(a) && Array.isArray(b)) {
    if (a.length !== b.length) return "changed";
    const as = [...a].sort();
    const bs = [...b].sort();
    for (let i = 0; i < as.length; i++) {
      if (as[i] !== bs[i]) return "changed";
    }
    return "unchanged";
  }

  // Compare arrays to scalars / numbers to strings by stringifying the
  // scalar form. The UI never writes arrays to non-array book fields, so
  // mismatched shapes always mean "changed".
  if (Array.isArray(a) !== Array.isArray(b)) return "changed";

  return a === b ? "unchanged" : "changed";
}

function isEmpty(v: string | string[] | number | null | undefined): boolean {
  if (v == null) return true;
  if (Array.isArray(v)) return v.length === 0;
  if (typeof v === "string") return v.trim().length === 0;
  return false;
}

/**
 * formatValue returns a short string suitable for preview cells. Arrays
 * are comma-joined; long prose is truncated to ~150 chars. Callers that
 * need rich rendering (SafeHtml, CoverPreview) should branch on the
 * field key BEFORE calling this helper.
 */
export function formatValue(
  value: string | string[] | number | null | undefined,
  _fieldKey: string,
  maxLen = 150,
): string {
  if (value == null) return "";
  if (Array.isArray(value)) return value.join(", ");
  if (typeof value === "number") return String(value);
  const s = value;
  if (s.length <= maxLen) return s;
  return s.slice(0, maxLen).trimEnd() + "…";
}

/**
 * Maps the metadata field key to the Book model field used for diff
 * preview / "current value" display. The actual write path no longer
 * depends on this mapping — the EnrichmentPanel uses `routeCoverValue`
 * (in `web/src/lib/cover-routing.ts`) to splice both `coverImagePath`
 * AND `coverImageUrl` into the update payload depending on whether the
 * picked value parses as an http(s) URL. For diff comparison we still
 * need a single stable "current cover value" to compare against; we pick
 * whichever of the two cover columns is non-empty in `currentBookValue`
 * (URL preferred since enrichment-supplied covers are always URLs and
 * the user is most likely diffing against the previously-applied URL).
 *
 * This mapping is also used by callers that need to know "which Book
 * column does this metadata field map to?" for display purposes. For
 * `coverUrl` we return `coverImagePath` as the historical default so
 * existing usages keep compiling; new callers should prefer
 * `routeCoverValue` for the write path.
 */
export function bookFieldForMetadata(
  key: ApplicableFieldKey,
): keyof import("@/lib/types").Book {
  if (key === "coverUrl") return "coverImagePath";
  return key as keyof import("@/lib/types").Book;
}

/**
 * Read the current value on the Book for an applicable field key. For
 * `coverUrl` this returns whichever of `coverImageUrl` / `coverImagePath`
 * is non-empty (URL preferred — enrichment-supplied covers are always
 * URLs, and the cover handler resolves URL first too) so the diff cell
 * stays consistent with what the user just saw / applied.
 */
export function currentBookValue(
  book: import("@/lib/types").Book,
  key: ApplicableFieldKey,
): string | number | null {
  if (key === "coverUrl") {
    const url = book.coverImageUrl;
    if (typeof url === "string" && url.length > 0) return url;
    const path = book.coverImagePath;
    if (typeof path === "string" && path.length > 0) return path;
    return null;
  }
  const bookKey = bookFieldForMetadata(key);
  const v = book[bookKey];
  if (v == null) return null;
  if (typeof v === "string") return v.length > 0 ? v : null;
  if (typeof v === "number") return v;
  return null;
}

/**
 * Resolves the value the user selected for `fieldKey` given the current
 * book and the latest enrichment result. Returns `null` when the selection
 * is "keep" OR when the chosen source happens to not populate the field
 * (defensive fallback — the UI should not expose such a selection, but
 * state may lag an enrich cycle).
 */
export function resolveSelectedValue(
  selection: SourceSelection,
  fieldKey: ApplicableFieldKey,
  result: EnrichmentResult | null,
  book: import("@/lib/types").Book,
): string | string[] | number | null {
  if (selection.kind === "keep") {
    return currentBookValue(book, fieldKey);
  }
  if (selection.kind === "merged") {
    return rawFieldValue(result?.merged, fieldKey);
  }
  const src = result?.sources.find((s) => s.source === selection.sourceKey);
  return rawFieldValue(src?.metadata, fieldKey);
}

/** Safe wrapper around localStorage.getItem for environments where it throws. */
export function readPreferredSource(): string | null {
  try {
    if (typeof window === "undefined" || !window.localStorage) return null;
    return window.localStorage.getItem(PREFERRED_SOURCE_STORAGE_KEY);
  } catch {
    return null;
  }
}

/** Safe wrapper around localStorage.setItem. Silently no-ops on failure. */
export function writePreferredSource(sourceKey: string | null): void {
  try {
    if (typeof window === "undefined" || !window.localStorage) return;
    if (sourceKey == null) {
      window.localStorage.removeItem(PREFERRED_SOURCE_STORAGE_KEY);
    } else {
      window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, sourceKey);
    }
  } catch {
    /* ignore quota / disabled storage */
  }
}

/**
 * Computes the default SourceSelection for a field given the book and
 * enrichment result. Rules:
 *   - If the user's preferred source populates this field, pick it.
 *   - Else if the book currently has no value for this field AND the
 *     merged result has one, pick "merged".
 *   - Else pick "keep current".
 * Reused both by the initial-mount effect and by tests.
 */
export function defaultSelectionForField(
  fieldKey: ApplicableFieldKey,
  result: EnrichmentResult,
  book: import("@/lib/types").Book,
  preferredSource: string | null,
): SourceSelection {
  if (preferredSource) {
    const src = result.sources.find((s) => s.source === preferredSource);
    if (src && rawFieldValue(src.metadata, fieldKey) != null) {
      return { kind: "source", sourceKey: preferredSource };
    }
  }
  const current = currentBookValue(book, fieldKey);
  const merged = rawFieldValue(result.merged, fieldKey);
  if (current == null && merged != null) return { kind: "merged" };
  return { kind: "keep" };
}

/**
 * deriveEffectiveResult re-derives an EnrichmentResult so that any
 * source which returned the chosen candidate has its `metadata`
 * replaced by the chosen candidate's `metadata`. The `merged` field
 * also rolls up to the chosen candidate. When no override is active
 * (or no source returned the chosen candidate), the original result
 * is returned unchanged (same reference, so a downstream `useMemo`
 * with `[enrichmentResult, selectedCandidateKey]` dependencies stays
 * referentially stable).
 *
 * Lives in `lib/` (not the `EnrichmentPanel.tsx` component file) so
 * Vite's fast-refresh-only-export-components rule stays satisfied
 * AND so contract tests can import the helper without dragging the
 * whole component module in.
 *
 * The React Compiler is NOT enabled in this project (no
 * `babel-plugin-react-compiler` configured in `vite.config.ts`); the
 * caller MUST wrap the invocation in `useMemo([enrichmentResult,
 * selectedCandidateKey])` so the fresh-object-per-call doesn't bust
 * downstream useMemo dependencies for `rows` / `changeCount`.
 */
export function deriveEffectiveResult(
  enrichmentResult: EnrichmentResult | null,
  selectedCandidateKey: string | null,
): EnrichmentResult | null {
  if (!enrichmentResult) return null;
  if (!selectedCandidateKey) return enrichmentResult;
  let chosen: Candidate | null = null;
  const sourcesWithChosen = new Set<string>();
  for (const s of enrichmentResult.sources) {
    for (const c of s.candidates ?? []) {
      if (dedupKeyForCandidate(c) === selectedCandidateKey) {
        if (!chosen) chosen = c;
        sourcesWithChosen.add(s.source);
      }
    }
  }
  if (!chosen) return enrichmentResult;
  // Capture the chosen metadata in a const to side-step the
  // narrowing-loss when the closure inside .map() reads `chosen`.
  const chosenMetadata = chosen.metadata;
  return {
    merged: chosenMetadata,
    sources: enrichmentResult.sources.map((s) =>
      sourcesWithChosen.has(s.source) ? { ...s, metadata: chosenMetadata } : s,
    ),
  };
}
