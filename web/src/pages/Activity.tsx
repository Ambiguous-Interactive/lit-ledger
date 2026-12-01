/** The Activity snapshot contains the in-flight jobs visible to the caller. */
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import JobsPanel from "@/components/JobsPanel";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import DataErrorState from "@/components/DataErrorState";
import PageShell from "@/components/page-shell";
import { Skeleton } from "@/components/ui/skeleton";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import { getActivity } from "@/lib/activity-api";

const ACTIVITY_QUERY_KEY = ["activity"] as const;
const ACTIVITY_PROGRESS_REFRESH_MS = 2_000;

function ActivityBody() {
  useRealtimeInvalidate(["jobs", "deps", "schedules"], {
    queryKey: ACTIVITY_QUERY_KEY,
  });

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
  // Remount the body after a render failure so the snapshot can be fetched again.
  const [resetNonce, setResetNonce] = useState(0);
  return (
    <PageShell
      kind="activity"
      data-testid="activity-root"
      eyebrow="System activity"
      title="Activity"
      description="Every long-running job currently in flight across the system."
    >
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
    </PageShell>
  );
}

export default Activity;
