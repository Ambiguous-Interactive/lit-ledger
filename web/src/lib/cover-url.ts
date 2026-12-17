/**
 * Cover URL helper. Builds `/api/books/{id}/cover?v={bust}` so every
 * cover-rendering surface uses one canonical builder. The bust query
 * param is the cache-coherency mechanism for Fix 2:
 *
 *   The cover endpoint sets `Cache-Control: private, max-age=3600` so
 *   tile re-renders within a session don't re-hit the network. After a
 *   metadata apply the `book.updatedAt` advances; the new value lands in
 *   the React Query cache (the EnrichmentPanel apply path writes the
 *   post-update DTO back); the next render produces a NEW URL the
 *   browser treats as a distinct resource. Without the bust the browser
 *   serves the stale image for up to an hour — the user-visible "I
 *   picked a new cover and nothing happened" bug.
 *
 * Pulled out of `BookCover.tsx` so the component file remains a
 * components-only module (Vite fast-refresh + the
 * `react-refresh/only-export-components` ESLint rule both require this).
 *
 * Locked in by:
 *   - `web/src/components/__tests__/BookCover.test.tsx` ("cache bust" cases)
 *   - `web/src/__tests__/cover-cache-bust.test.tsx` (contract test that
 *     scans every TSX/JSX file for unbusted cover URLs)
 */
import type { Book } from "@/lib/types";

/**
 * Returns the version-busting query value for the cover URL. Composed as
 * `${updatedAt}.${coverGeneration}` so two independent signals can
 * advance the bust:
 *
 *   - `updatedAt` advances on any persisted column change
 *     (`BookRepository.Update` stamps it). Captures the common case of
 *     a metadata apply that mutates fields.
 *   - `coverGeneration` is the additive counter the backend
 *     `ApplyMergedToBook` bumps on EVERY apply invocation, including
 *     no-op merges where nothing else changed. Captures the case where
 *     the operator re-ran enrichment and expects the cover to refresh
 *     even when no field actually flipped.
 *
 * Falls back to `book.id` only when BOTH inputs are absent (the
 * pre-Wave-N upstream caller case). Empty-string fallbacks for the
 * individual components keep the URL well-formed (no literal
 * `?v=undefined.0` segments). The value is encoded with
 * `encodeURIComponent` so an ISO timestamp's `:` and `+` characters do
 * not break URL parsing in proxies / referrer logs.
 */
export function coverBustValue(book: Book): string {
  const raw = book.updatedAt;
  const gen = book.coverGeneration ?? 0;
  if (typeof raw === "string" && raw.trim() !== "") {
    return encodeURIComponent(`${raw}.${gen}`);
  }
  if (gen > 0) {
    return encodeURIComponent(`.${gen}`);
  }
  return String(book.id);
}

/**
 * Builds the cover URL for a book including the cache-bust query param.
 * Centralised so every cover-rendering surface (`BookCover` and any
 * future component) goes through one helper — the contract test asserts
 * no other module hand-rolls the URL.
 */
export function coverUrlFor(book: Book): string {
  return `/api/books/${book.id}/cover?v=${coverBustValue(book)}`;
}

/**
 * Returns the book's externally-hosted cover URL when it is a fully-qualified
 * `http(s)` URL, or null.
 *
 * Books whose cover lives on a remote host must load it directly rather than
 * through `/api/books/{id}/cover`. That endpoint answers such a book with a
 * 302 to this same URL — fine for a browser-issued `<img>`, but the cover is
 * now fetched with the bearer token so the blob can be rendered, and `fetch`
 * must READ the redirected cross-origin body, which requires CORS headers that
 * cover CDNs do not send. Loading it directly reaches the same host the
 * redirect would have, so network exposure is unchanged, and callers pair it
 * with `referrerPolicy="no-referrer"`.
 *
 * The validation mirrors the server's (`BookHandler.Cover`): an explicit
 * http/https scheme and a non-empty host, so scheme-relative, path-only, and
 * opaque forms are all refused and never reach the DOM. The two parsers
 * normalise a few malformed inputs differently (WHATWG resolves `http:/x` to
 * host `x`; Go's leaves the host empty); either way the result is a
 * well-formed absolute http(s) URL or null.
 */
export function externalCoverUrlFor(book: Book): string | null {
  const raw = book.coverImageUrl?.trim() ?? "";
  if (raw === "") return null;
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    return null;
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
  if (parsed.host === "" || parsed.username !== "" || parsed.password !== "") {
    return null;
  }
  return parsed.toString();
}
