import { useEffect, useMemo, useState } from "react";
import {
  useQueryClient,
  type QueryClient,
  type QueryKey,
} from "@tanstack/react-query";

import realtimeManager, {
  type RealtimeEvent,
  type RealtimeStatus,
  type RealtimeTopic,
} from "@/lib/realtime";

export interface UseRealtimeInvalidateOptions {
  /**
   * Toggle the subscription without unmounting the host component. When
   * `false`, the hook is inert and reports the manager's last-known status.
   */
  enabled?: boolean;
  /** Refresh this stable query key whenever a subscribed topic changes. */
  queryKey?: QueryKey;
}

export interface UseRealtimeInvalidateResult {
  status: RealtimeStatus;
}

/**
 * Subscribe a page to one or more realtime topics. Every event whose topic
 * matches drives `queryClient.invalidateQueries` for each entry in the
 * event's `invalidate` array; if the server omits `invalidate`, we fall back
 * to invalidating the topic name itself so callers always get *some* refresh.
 *
 * Pass `[]` to receive every topic — used by the observability dashboard's
 * live event tail. Most pages should list the specific topics they care
 * about so the SSE filter on the server stays narrow.
 *
 * The dependency key is computed from a sorted JSON-stringified copy of
 * `topics`, so callers are free to construct fresh array literals on every
 * render without resubscribing — only a content change reopens the link.
 */
export function useRealtimeInvalidate(
  topics: RealtimeTopic[],
  opts?: UseRealtimeInvalidateOptions,
): UseRealtimeInvalidateResult {
  const queryClient = useQueryClient();
  const enabled = opts?.enabled ?? true;
  const queryKey = opts?.queryKey;

  // Sort + stringify gives us a stable dep key that survives array-literal
  // identity churn on every render.
  const topicsKey = useMemo(() => {
    return JSON.stringify([...topics].sort());
  }, [topics]);

  const [status, setStatus] = useState<RealtimeStatus>(() =>
    realtimeManager.getStatus(),
  );

  useEffect(() => {
    if (!enabled) return;
    // `topicsKey` is parsed back; the round trip is cheap and avoids
    // re-introducing a separate ref dance to read the latest array inside
    // the effect.
    const parsed = JSON.parse(topicsKey) as RealtimeTopic[];
    const invalidate: InvalidateFn = (filters) => {
      void invalidateRealtimeQueries(queryClient, filters);
    };
    const unsubscribe = realtimeManager.subscribe(parsed, (event) => {
      if (queryKey) {
        invalidate({ queryKey });
        return;
      }
      handleEvent(event, invalidate);
    });
    realtimeManager.connect();
    return unsubscribe;
  }, [enabled, queryClient, queryKey, topicsKey]);

  useEffect(() => {
    return realtimeManager.onStatusChange(setStatus);
  }, []);

  return { status };
}

/** Refresh a realtime snapshot even when its initial request is still pending. */
export async function invalidateRealtimeQueries(
  client: QueryClient,
  filters: { queryKey?: QueryKey } = {},
  canInvalidate: () => boolean = () => true,
): Promise<void> {
  // TanStack Query would otherwise reuse the pending request for an uncached query.
  await client.cancelQueries({
    ...filters,
    type: "active",
    fetchStatus: "fetching",
    predicate: (query) => query.state.data === undefined,
  });
  if (canInvalidate()) {
    await client.invalidateQueries(filters);
  }
}

type InvalidateFn = (input: { queryKey: ReadonlyArray<unknown> }) => unknown;

/**
 * Apply an event's invalidations. Exported as a free function so the unit
 * test can exercise the dispatch logic without a React render.
 */
export function handleEvent(
  event: RealtimeEvent,
  invalidate: InvalidateFn,
): void {
  const targets =
    event.invalidate && event.invalidate.length > 0
      ? event.invalidate
      : [[event.topic]];
  for (const queryKey of targets) {
    invalidate({ queryKey });
  }
}
