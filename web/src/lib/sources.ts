import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { getSources } from "./api";
import type { Source } from "./types";

/**
 * Shared `react-query` key for the sources registry. Exported so pages
 * that need to invalidate the registry (e.g. after a hypothetical server
 * reload) can share the key rather than re-typing it.
 */
export const SOURCES_QUERY_KEY = ["sources", "registry"] as const;

/**
 * Result of {@link useSources}.
 *
 *   - `surfaced` — the ordered list of sources flagged `surfaced=true`. These
 *     are the entries UIs should render in filters, dashboards, and nav.
 *   - `all` — the complete registry (including non-surfaced entries like
 *     `csv`/`json`) in canonical display order.
 *   - `byId` — O(1) lookup by source id. Missing ids return `undefined`.
 *   - `isLoading`, `isError` — react-query status hoisted out so callers
 *     don't have to re-derive from the underlying query.
 */
export interface UseSourcesResult {
  surfaced: Source[];
  all: Source[];
  byId: Map<string, Source>;
  isLoading: boolean;
  isError: boolean;
}

/**
 * TanStack Query-backed mirror of the backend registry at
 * `GET /api/sources`. Cached aggressively because the registry is
 * effectively static within a process lifetime.
 */
export function useSources(): UseSourcesResult {
  const query = useQuery({
    queryKey: SOURCES_QUERY_KEY,
    queryFn: getSources,
    // The registry is emitted by a compiled Go map; it doesn't change
    // within a process lifetime. Keep it for the life of the tab.
    staleTime: Infinity,
    gcTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  return useMemo(() => {
    const all = query.data?.data ?? [];
    const surfaced = all.filter((s) => s.surfaced);
    const byId = new Map(all.map((s) => [s.id, s] as const));
    return {
      surfaced,
      all,
      byId,
      isLoading: query.isLoading,
      isError: query.isError,
    };
  }, [query.data, query.isLoading, query.isError]);
}

// Memoize the "we've warned once" state so repeated misses on the same
// unknown id don't spam the console.
const warnedUnknown = new Set<string>();

/**
 * Returns the human-readable label for `id`. If the id is registered
 * (per the last registry payload injected via {@link primeSourceRegistry}),
 * its `displayName` is returned; otherwise falls back to "Unknown source"
 * and emits a single console warning.
 *
 * Intended for contexts where the full `useSources` hook is not available
 * (e.g. deep inside a selector). Prefer `useSources().byId.get(id)?.displayName`
 * in components.
 */
export function sourceBadgeLabel(
  id: string,
  registry?: Map<string, Source>,
): string {
  const match = registry?.get(id);
  if (match) {
    return match.displayName;
  }
  if (!warnedUnknown.has(id)) {
    warnedUnknown.add(id);
    console.warn(
      `[sources] Unknown source id "${id}"; rendering "Unknown source" fallback. ` +
        `Add it to internal/sources/registry.go or fix the producer.`,
    );
  }
  return "Unknown source";
}

/** Test helper: reset the once-per-id warn cache between test cases. */
export function __resetSourceWarnCache(): void {
  warnedUnknown.clear();
}
