/**
 * Observability dashboard — admin-gated page at `/admin/observability`.
 *
 * Renders six panels driven by the read-only OTEL ring buffer
 * (`/api/otel/{spans,metrics,logs,events}`), the activity aggregator
 * (`/api/activity`), and the system health snapshot
 * (`/api/system/status`). The page subscribes to topics
 * `system,otel,jobs,deps` so panels auto-refresh as new state arrives. The
 * "Live event tail" panel ALSO opens its own all-topics subscription —
 * see the panel's docstring for why.
 *
 * Admin gate: there is no client-side admin session model yet (the
 * server enforces `X-Admin-Token` per endpoint via `unsafeAdmin`
 * middleware). For Phase 2 this page is reachable by any signed-in
 * user; the underlying endpoints are read-only views and do not mutate
 * state. The plan's gate is documented at the route registration site
 * — when an admin context lands, wrap `<Observability />` in
 * `<RequireAdmin>` there without touching this file.
 */
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

import { RequestRatePanel } from "@/components/observability/RequestRatePanel";
import { LatencyPanel } from "@/components/observability/LatencyPanel";
import { LogsPanel } from "@/components/observability/LogsPanel";
import { QueueDepthPanel } from "@/components/observability/QueueDepthPanel";
import { DependencyHealthPanel } from "@/components/observability/DependencyHealthPanel";
import { EventTailPanel } from "@/components/observability/EventTailPanel";

function Observability() {
  // Subscribe to the topics whose events should drive panel refetches.
  // The hook forwards each event's `invalidate` array to TanStack Query,
  // so the panels stay fresh without per-panel polling intervals.
  useRealtimeInvalidate(["system", "otel", "jobs", "deps"]);

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-col gap-1">
        <h1 className="text-2xl font-bold tracking-tight text-foreground">
          Observability
        </h1>
        <p className="text-sm text-muted-foreground">
          Live HTTP, latency, errors, jobs, dependency health, and event-bus
          activity. Backed by the in-process OTEL ring buffer; restart-bound
          history is cleared on reboot. For cross-restart history use the
          provisioned Grafana dashboards.
        </p>
      </header>
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <RequestRatePanel />
        <LatencyPanel />
        <LogsPanel />
        <QueueDepthPanel />
        <DependencyHealthPanel />
        <EventTailPanel />
      </div>
    </div>
  );
}

export default Observability;
