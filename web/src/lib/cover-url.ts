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
