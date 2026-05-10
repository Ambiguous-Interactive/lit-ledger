/**
 * QueueDepthPanel — list of currently-active jobs from `/api/activity`.
 *
 * The endpoint aggregates every long-running job (enrichment, calibre
 * sync, mega backup, dependency `EnsureRunning`). Each row shows the job
 * type, title, status, and a progress bar. The dashboard's
 * `useRealtimeInvalidate(["jobs"])` subscription keeps this fresh; the
 * panel itself does NOT open a separate stream — that responsibility
 * belongs to `EventTailPanel`.
 */
import { useQuery } from "@tanstack/react-query";
import { Activity } from "lucide-react";

import { PanelShell, type PanelDataState } from "./PanelShell";
import { Badge } from "@/components/ui/badge";
import { getActivity, type ActivityEntry } from "@/lib/observability-api";

function statusVariant(
  status: string,
): "default" | "destructive" | "secondary" | "outline" {
  const s = status.toLowerCase();
  if (s.includes("fail") || s.includes("error")) return "destructive";
  if (s.includes("complete") || s.includes("done") || s.includes("ok"))
    return "default";
  if (s.includes("queue") || s.includes("pending")) return "secondary";
  return "outline";
}

function progressLabel(entry: ActivityEntry): string {
  if (!Number.isFinite(entry.progress)) return "—";
  const pct = Math.max(0, Math.min(1, entry.progress)) * 100;
  return `${pct.toFixed(0)}%`;
}

export function QueueDepthPanel() {
  const query = useQuery({
    queryKey: ["activity"] as const,
    queryFn: () => getActivity(),
  });

  const entries = query.data?.data ?? [];
  const state: PanelDataState = query.isLoading
    ? "loading"
    : query.isError
      ? "error"
      : entries.length === 0
        ? "empty"
        : "ready";

  return (
    <PanelShell
      title="Active jobs"
      description="Live snapshot from /api/activity (refreshes via the jobs topic)."
      state={state}
      emptyMessage="No active jobs."
      emptyIcon={Activity}
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load activity snapshot."
      }
      onRetry={() => void query.refetch()}
      testId="observability-queue-depth"
    >
      <ul
        className="divide-y divide-border"
        aria-label="Active jobs list"
        data-testid="observability-queue-depth-list"
      >
        {entries.map((entry) => (
          <li key={`${entry.type}:${entry.id}`} className="py-2 text-sm">
            <div className="flex items-center justify-between gap-2">
              <div className="flex min-w-0 flex-col">
                <span className="truncate font-medium text-foreground">
                  {entry.title}
                </span>
                <span className="text-xs text-muted-foreground">
                  <code>{entry.type}</code> · {entry.id}
                </span>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Badge variant={statusVariant(entry.status)}>
                  {entry.status}
                </Badge>
                <span
                  className="text-xs font-mono text-muted-foreground"
                  aria-label={`Progress ${progressLabel(entry)}`}
                >
                  {progressLabel(entry)}
                </span>
              </div>
            </div>
            <div
              className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-muted"
              role="progressbar"
              aria-valuenow={Math.round(
                Math.max(0, Math.min(1, entry.progress)) * 100,
              )}
              aria-valuemin={0}
              aria-valuemax={100}
            >
              <div
                className="h-full bg-primary"
                style={{
                  width: `${Math.max(0, Math.min(1, entry.progress)) * 100}%`,
                }}
              />
            </div>
          </li>
        ))}
      </ul>
    </PanelShell>
  );
}
