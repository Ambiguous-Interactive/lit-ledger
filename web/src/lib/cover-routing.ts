/**
 * Cover URL vs path routing helper.
 *
 * The Book model carries two cover-related columns:
 *   - `coverImagePath`: a path relative to the active Calibre library root,
 *     resolved by `/api/books/:id/cover` against the on-disk library.
 *   - `coverImageUrl`: an absolute http(s) URL the cover handler 302-redirects
 *     to.
 *
 * External enrichment sources (Open Library, Google Books, Library of
 * Congress, ...) deliver their cover as a URL on `BookMetadata.coverUrl`. The
 * EnrichmentPanel must therefore SPLIT a single user-picked value into the
 * correct destination column: URL-shaped → `coverImageUrl`, path-shaped →
 * `coverImagePath`. Writing a URL into `coverImagePath` (the previous bug)
 * causes the cover endpoint to try resolving an HTTP string against the
 * library root and 404 forever.
 *
 * The helper is pure (string in / object out, no side effects, no React
 * hooks) so it stays trivially testable and reusable on the wizard / bulk
 * edit / future surfaces. The backend `routeCoverFieldsForUpdate` (in
 * `internal/api/books.go`) applies the same rule as defense-in-depth for any
 * caller that forgets this helper.
 *
 * URL validity criteria mirror the Cover handler's URL gate in
 * `internal/api/books.go` exactly: parses via `URL`, scheme is `http`
 * or `https`, host non-empty. Anything else (relative paths,
 * scheme-relative `//evil`, opaque `https:opaque`, malformed `https://`)
 * falls through to `coverImagePath`.
 */

export type CoverRouting = {
  coverImageUrl?: string | null;
  coverImagePath?: string | null;
};

/**
 * Routes a raw cover value to the correct Book field.
 *
 * Returns an object whose keys MUST be spliced into the update payload:
 *   - empty/null/whitespace → both fields explicitly cleared (`null`,
 *     not `undefined`, so the backend interprets the PUT as "drop this
 *     value" rather than "leave alone").
 *   - http(s) URL with a non-empty host → `coverImageUrl` set, `coverImagePath`
 *     cleared (so a stale Calibre path doesn't keep beating the new URL).
 *   - anything else → `coverImagePath` set, `coverImageUrl` cleared.
 */
export function routeCoverValue(raw: string | null | undefined): CoverRouting {
  if (raw == null) {
    return { coverImagePath: null, coverImageUrl: null };
  }
  const trimmed = raw.trim();
  if (trimmed === "") {
    return { coverImagePath: null, coverImageUrl: null };
  }

  let parsed: URL | null;
  try {
    parsed = new URL(trimmed);
  } catch {
    parsed = null;
  }

  // The browser's WHATWG URL parser is more permissive than Go's `net/url`
  // — `https:opaque` is parsed as `https://opaque/` with `opaque` as the
  // host. The Go cover handler treats `https:opaque` as opaque (no host)
  // and 404s. To keep the helper's decisions consistent with what the
  // cover endpoint will accept, we additionally require the original
  // (lowercased) string to contain the `://` separator after the scheme.
  // That single check rules out the WHATWG-vs-Go divergence without
  // re-implementing Go's parser.
  const lower = trimmed.toLowerCase();
  const hasSchemeSeparator =
    lower.startsWith("http://") || lower.startsWith("https://");

  if (
    parsed != null &&
    (parsed.protocol === "http:" || parsed.protocol === "https:") &&
    parsed.host !== "" &&
    hasSchemeSeparator
  ) {
    if (parsed.username !== "" || parsed.password !== "") {
      return { coverImagePath: null, coverImageUrl: null };
    }
    return { coverImageUrl: trimmed, coverImagePath: null };
  }

  // Relative path, Calibre-style filename, opaque URL, scheme-relative,
  // malformed — everything else lands on the path column. We persist the
  // trimmed value (NOT the raw input) so leading/trailing whitespace is
  // stripped on both branches; otherwise a copy/paste with stray spaces
  // would round-trip into the database and the cover handler would
  // resolve `" Smith/Book/cover.jpg"` against the library root and 404.
  // The backend `routeCoverFieldsForUpdate` mirrors this trim for
  // defense-in-depth on non-frontend callers.
  return { coverImagePath: trimmed, coverImageUrl: null };
}
