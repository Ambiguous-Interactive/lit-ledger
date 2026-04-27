import { useEffect, useState } from "react";

/**
 * useDebouncedValue returns `value` after it has stayed unchanged for
 * `delayMs`. Re-firing during the wait window restarts the timer, so
 * callers see only the trailing-edge value once typing settles.
 *
 * Why this exists at the lib-level: the bulk-enrichment filter dialog
 * fires `previewEnrichmentJob` on every keystroke and the API is
 * rate-limited (1 / 10 s shared with Enqueue). Without debouncing, two
 * characters typed in quick succession would generate two preview
 * requests, the second 429s, and the UI shows "Will enrich ? books"
 * until cooldown.
 *
 * The PathInputWithBrowser component has a copy of this same hook
 * (predates the hooks/ directory). New consumers should import from
 * here; the duplicate in PathInputWithBrowser will migrate when that
 * file is next touched.
 */
export function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(t);
  }, [value, delayMs]);
  return debounced;
}
