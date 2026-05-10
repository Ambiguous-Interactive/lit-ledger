/**
 * Global activity feed — every in-flight job across the system.
 *
 * Data flow:
 *   - `useQuery({ queryKey: ["activity"] })` fetches the snapshot. This is
 *     the source of truth on first render and after window-focus.
 *   - `useRealtimeInvalidate(["jobs", "deps", "schedules"])` invalidates
 *     the snapshot on bus events so polling-free refresh "just works".
 *   - In addition we open a direct `EventSource` against
 *     `/api/activity/stream` for sub-second updates: the SSE frames are
 *     pre-shaped `ActivityEntry`s, so we patch the cache locally without
 *     waiting for the next snapshot fetch.
 *
 * The two paths are belt-and-suspenders: the bus invalidation triggers a
 * fresh GET (authoritative), the direct stream gives optimistic
 * sub-second feedback while that GET is in flight.
 *
 * The whole tree lives inside an [ErrorBoundary] so a malformed SSE frame
 * (or any other render-time throw from the children) surfaces a
 * recoverable error UI instead of unmounting the SPA shell. The boundary
 * is keyed off a manual nonce so the operator can recover by clicking
 * Retry, which both clears the boundary state and forces a remount.
 */
import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import JobsPanel from "@/components/JobsPanel";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import DataErrorState from "@/components/DataErrorState";
import { Skeleton } from "@/components/ui/skeleton";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import { getActivity, type ActivityEntry } from "@/lib/activity-api";

const ACTIVITY_QUERY_KEY = ["activity"] as const;
const ACTIVITY_PROGRESS_REFRESH_MS = 2_000;

function applyStreamUpdate(
  prev: ActivityEntry[] | undefined,
  incoming: ActivityEntry,
): ActivityEntry[] {
  const list = prev ?? [];
  const key = (e: ActivityEntry) => `${e.type}:${e.id}`;
  const incomingKey = key(incoming);
  // Drop terminal entries (the snapshot endpoint won't include them, so
  // the locally-patched cache shouldn't either). The bus keeps clients
  // in sync over the long run via the invalidate hint.
  const isTerminal =
    incoming.status === "completed" ||
    incoming.status === "failed" ||
    incoming.status === "cancelled" ||
    (incoming.type === "dep" && incoming.status === "running");
  const next = list.filter((e) => key(e) !== incomingKey);
  if (!isTerminal) {
    next.push(incoming);
  }
  return next;
}

function ActivityBody() {
  const queryClient = useQueryClient();
  // Subscribe to the topics that drive activity updates. The hook is a
  // singleton wrapper — only the first mount opens the underlying
  // EventSource; subsequent mounts share it.
  useRealtimeInvalidate(["jobs", "deps", "schedules"]);

  const query = useQuery({
    queryKey: ACTIVITY_QUERY_KEY,
    queryFn: getActivity,
    // Drop staleness so a tab switch returns instantly without a flash
    // of "Loading activity…" while the cache is technically fresh.
    staleTime: 5_000,
  });
  const refetchActivity = query.refetch;

  const entries = query.data ?? [];
  const hasTimeDerivedDepProgress = entries.some(
    (entry) =>
      entry.type === "dep" &&
      (entry.status === "pulling" || entry.status === "starting"),
  );

  useEffect(() => {
    if (!hasTimeDerivedDepProgress) return;
    const timer = window.setInterval(() => {
      void refetchActivity();
    }, ACTIVITY_PROGRESS_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [hasTimeDerivedDepProgress, refetchActivity]);

  // Direct SSE subscription for sub-second updates. We patch the
  // QueryClient cache rather than rendering off a separate state tree
  // so a snapshot refetch and a stream event converge on the same
  // shape.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const url = new URL("/api/activity/stream", window.location.origin);
    let es: EventSource;
    try {
      es = new EventSource(url.toString(), { withCredentials: true });
    } catch {
      // Construction can throw in some CSP-restricted browsers — fall
      // back silently. The polling-free path (bus invalidations) still
      // keeps the cache fresh.
      return;
    }
    const handleFrame = (ev: MessageEvent) => {
      if (typeof ev.data !== "string" || ev.data.length === 0) return;
      let parsed: unknown;
      try {
        parsed = JSON.parse(ev.data);
      } catch {
        return;
      }
      if (
        typeof parsed !== "object" ||
        parsed === null ||
        !("type" in parsed) ||
        !("id" in parsed)
      ) {
        return;
      }
      const entry = parsed as ActivityEntry;
      queryClient.setQueryData<ActivityEntry[]>(ACTIVITY_QUERY_KEY, (prev) =>
        applyStreamUpdate(prev, entry),
      );
    };
    // Backend emits frames with `event: activity`. Listen on both the
    // explicit event name and the default `message` channel so a future
    // change in event name does not silently break the page.
    es.addEventListener("activity", handleFrame as EventListener);
    es.onmessage = handleFrame;
    return () => {
      es.close();
    };
  }, [queryClient]);

  if (query.isLoading) {
    return (
      <div
        role="status"
        aria-live="polite"
        aria-busy="true"
        className="flex flex-col gap-2"
        data-testid="activity-loading"
      >
        <Skeleton className="h-6 w-1/3" />
        <Skeleton className="h-24 w-full" />
        <span className="sr-only">Loading activity</span>
      </div>
    );
  }

  if (query.isError) {
    return (
      <DataErrorState
        message={
          query.error instanceof Error
            ? query.error.message
            : "Couldn't load activity."
        }
        onRetry={() => void query.refetch()}
      />
    );
  }

  return <JobsPanel entries={entries} />;
}

function Activity() {
  // Manual nonce drives the ErrorBoundary key so a transient SSE failure
  // can be cleared without poisoning the cache forever — Retry bumps the
  // nonce, React remounts the boundary + body, and the underlying query
  // refetches from scratch.
  const [resetNonce, setResetNonce] = useState(0);
  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-3xl font-bold text-foreground">Activity</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          Every long-running job currently in flight across the system.
        </p>
      </div>
      <ErrorBoundary
        key={resetNonce}
        fallback={(error, retry) => (
          <DataErrorState
            message={error.message}
            onRetry={() => {
              retry();
              setResetNonce((n) => n + 1);
            }}
          />
        )}
      >
        <ActivityBody />
      </ErrorBoundary>
    </div>
  );
}

export default Activity;
