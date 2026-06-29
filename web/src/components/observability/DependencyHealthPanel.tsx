/**
 * DependencyHealthPanel — one row per registered dependency (calibre,
 * ollama, supervisor, etc.) backed by `GET /api/system/status`. The
 * dashboard's `useRealtimeInvalidate(["system"])` triggers refetches as
 * health snapshots change.
 *
 * a11y: each row carries an explicit "healthy" / "unhealthy" label and
 * a status icon — colour is never the sole signal. Reasons strings
 * surface as text under the row when present.
 */
import { useQuery } from "@tanstack/react-query";
import { AlertCircle, CheckCircle2, ServerCrash } from "lucide-react";

import { PanelShell, type PanelDataState } from "./PanelShell";
import { Badge } from "@/components/ui/badge";
import { getSystemStatus } from "@/lib/api";

export function DependencyHealthPanel() {
  const query = useQuery({
    queryKey: ["system", "status"] as const,
    queryFn: () => getSystemStatus(),
  });

  const data = query.data;
  const deps = data?.deps ?? [];
  const state: PanelDataState = query.isLoading
    ? "loading"
    : query.isError
      ? "error"
      : deps.length === 0
        ? "empty"
        : "ready";

  return (
    <PanelShell
      title="Dependency health"
      description="Live health of every registered service dependency."
      state={state}
      emptyMessage="No dependencies registered."
      emptyIcon={ServerCrash}
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load /api/system/status."
      }
      onRetry={() => void query.refetch()}
      testId="observability-dependency-health"
      actions={
        data?.healthy === false ? (
          <Badge
            variant="destructive"
            aria-label="Overall dependency health degraded"
          >
            degraded
          </Badge>
        ) : data?.healthy === true ? (
          <Badge
            variant="default"
            aria-label="Overall dependency health healthy"
          >
            healthy
          </Badge>
        ) : null
      }
    >
      <ul
        className="divide-y divide-border"
        aria-label="Dependency health list"
        data-testid="observability-dependency-health-list"
      >
        {deps.map((dep) => (
          <li key={dep.id} className="flex flex-col gap-1 py-2 text-sm">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                {dep.healthy ? (
                  <CheckCircle2
                    className="h-4 w-4 text-success"
                    aria-label="Healthy"
                  />
                ) : (
                  <AlertCircle
                    className="h-4 w-4 text-destructive"
                    aria-label="Unhealthy"
                  />
                )}
                <code className="font-medium text-foreground">{dep.id}</code>
                <Badge variant="outline">{dep.mode}</Badge>
              </div>
              <Badge variant={dep.healthy ? "default" : "destructive"}>
                {dep.healthy ? "healthy" : "unhealthy"}
              </Badge>
            </div>
            {!dep.healthy && dep.reason ? (
              <p className="ml-6 text-xs text-destructive">{dep.reason}</p>
            ) : null}
          </li>
        ))}
      </ul>
    </PanelShell>
  );
}
