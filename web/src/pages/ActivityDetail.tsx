/**
 * Activity drill-down — `/activity/:kind/:id`.
 *
 * Renders a single in-flight (or recently terminal) activity with three
 * tabs over the OTel ring buffer scoped to this activity's correlation
 * key:
 *
 *   - **Logs** — `GET /api/otel/logs?activityKind=<kind>&activityId=<id>`
 *   - **Spans** — `GET /api/otel/spans?activityKind=<kind>&activityId=<id>`
 *   - **Events** — `GET /api/otel/events?activityKind=<kind>&activityId=<id>`
 *
 * The header resolves the activity row out of the global `/api/activity`
 * snapshot so this page knows the activity's title, status, progress,
 * and ETA. While the activity is in-flight (status not terminal) every
 * tab uses a 2 s `refetchInterval`; once the activity resolves to
 * `completed` / `failed` / `cancelled` (or vanishes from the snapshot)
 * polling stops.
 *
 * Wave 3 stream E. The OTel API filter that powers the drill-down is
 * `parseActivityFilter` in `internal/api/otel.go`.
 */
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import EmptyState from "@/components/EmptyState";
import DataErrorState from "@/components/DataErrorState";
import { Inbox } from "lucide-react";

import {
  getLogs,
  getSpans,
  getOtelEvents,
  type LogDTO,
  type SpanDTO,
  type EventDTO,
} from "@/lib/observability-api";
import { getActivity, type ActivityEntry } from "@/lib/activity-api";

const TERMINAL_STATUSES = new Set(["completed", "failed", "cancelled"]);

const POLL_INTERVAL_MS = 2_000;

type DrillDownTab = "logs" | "spans" | "events";

const TABS: ReadonlyArray<{ key: DrillDownTab; label: string }> = [
  { key: "logs", label: "Logs" },
  { key: "spans", label: "Spans" },
  { key: "events", label: "Events" },
];

function isTerminalStatus(status: string | undefined): boolean {
  if (!status) return false;
  return TERMINAL_STATUSES.has(status);
}

function progressPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  if (value < 0) return 0;
  if (value > 1) return 100;
  return Math.round(value * 100);
}

function formatTimestamp(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

interface DrillDownTabsProps {
  activeTab: DrillDownTab;
  onChange: (tab: DrillDownTab) => void;
}

function DrillDownTabs({ activeTab, onChange }: DrillDownTabsProps) {
  return (
    <div
      role="tablist"
      aria-label="Activity signals"
      className="flex gap-2 border-b border-border"
      data-testid="activity-detail-tabs"
    >
      {TABS.map((tab) => {
        const selected = tab.key === activeTab;
        return (
          <button
            key={tab.key}
            type="button"
            role="tab"
            aria-selected={selected}
            data-testid={`activity-detail-tab-${tab.key}`}
            className={
              "px-3 py-2 text-sm font-medium border-b-2 transition-colors " +
              (selected
                ? "border-primary text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground")
            }
            onClick={() => onChange(tab.key)}
          >
            {tab.label}
          </button>
        );
      })}
    </div>
  );
}

interface SignalsPanelStateProps {
  isLoading: boolean;
  isError: boolean;
  errorMessage?: string;
  onRetry: () => void;
  emptyTitle: string;
  hasRecords: boolean;
  testId: string;
  children: React.ReactNode;
}

function SignalsPanelState({
  isLoading,
  isError,
  errorMessage,
  onRetry,
  emptyTitle,
  hasRecords,
  testId,
  children,
}: SignalsPanelStateProps) {
  if (isLoading) {
    return (
      <div
        className="space-y-2 mt-3"
        aria-busy="true"
        data-testid={`${testId}-loading`}
      >
        <Skeleton className="h-6 w-full" />
        <Skeleton className="h-6 w-5/6" />
        <Skeleton className="h-6 w-4/6" />
      </div>
    );
  }
  if (isError) {
    return (
      <Card className="p-4 mt-3" role="alert" data-testid={`${testId}-error`}>
        <DataErrorState
          message={errorMessage ?? "Failed to load."}
          onRetry={onRetry}
        />
      </Card>
    );
  }
  if (!hasRecords) {
    return (
      <div className="mt-3" data-testid={`${testId}-empty`}>
        <EmptyState
          icon={Inbox}
          title={emptyTitle}
          description="Records will appear here as the activity emits them."
          compact
        />
      </div>
    );
  }
  return <div data-testid={`${testId}-records`}>{children}</div>;
}

interface SignalsTabProps {
  kind: string;
  id: string;
  inFlight: boolean;
}

function LogsTab({ kind, id, inFlight }: SignalsTabProps) {
  const query = useQuery({
    queryKey: ["activity", "logs", kind, id] as const,
    queryFn: () => getLogs({ activityKind: kind, activityId: id, limit: 200 }),
    refetchInterval: inFlight ? POLL_INTERVAL_MS : false,
  });
  const records = query.data?.data ?? [];
  return (
    <SignalsPanelState
      isLoading={query.isLoading}
      isError={query.isError}
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load logs."
      }
      onRetry={() => void query.refetch()}
      emptyTitle="No logs recorded for this activity yet."
      hasRecords={records.length > 0}
      testId="activity-detail-logs"
    >
      <div className="mt-3 max-h-96 overflow-y-auto rounded-md border border-border">
        <table className="w-full text-xs">
          <thead className="bg-muted text-left text-muted-foreground sticky top-0">
            <tr>
              <th className="px-2 py-1 font-medium">Time</th>
              <th className="px-2 py-1 font-medium">Severity</th>
              <th className="px-2 py-1 font-medium">Message</th>
            </tr>
          </thead>
          <tbody>
            {records.map((row: LogDTO, index: number) => (
              <tr
                key={`${row.timestamp}-${index}`}
                className="border-t border-border align-top"
                data-testid="activity-detail-log-row"
              >
                <td className="whitespace-nowrap px-2 py-1 font-mono">
                  {formatTimestamp(row.timestamp)}
                </td>
                <td className="px-2 py-1 font-mono uppercase">
                  {row.severity}
                </td>
                <td className="px-2 py-1 break-words">{row.body}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </SignalsPanelState>
  );
}

function SpansTab({ kind, id, inFlight }: SignalsTabProps) {
  const query = useQuery({
    queryKey: ["activity", "spans", kind, id] as const,
    queryFn: () => getSpans({ activityKind: kind, activityId: id, limit: 200 }),
    refetchInterval: inFlight ? POLL_INTERVAL_MS : false,
  });
  const records = query.data?.data ?? [];
  return (
    <SignalsPanelState
      isLoading={query.isLoading}
      isError={query.isError}
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load spans."
      }
      onRetry={() => void query.refetch()}
      emptyTitle="No spans recorded for this activity yet."
      hasRecords={records.length > 0}
      testId="activity-detail-spans"
    >
      <div className="mt-3 max-h-96 overflow-y-auto rounded-md border border-border">
        <table className="w-full text-xs">
          <thead className="bg-muted text-left text-muted-foreground sticky top-0">
            <tr>
              <th className="px-2 py-1 font-medium">Time</th>
              <th className="px-2 py-1 font-medium">Name</th>
              <th className="px-2 py-1 font-medium">Duration</th>
              <th className="px-2 py-1 font-medium">Status</th>
            </tr>
          </thead>
          <tbody>
            {records.map((row: SpanDTO) => (
              <tr
                key={`${row.traceId}-${row.spanId}`}
                className="border-t border-border align-top"
                data-testid="activity-detail-span-row"
              >
                <td className="whitespace-nowrap px-2 py-1 font-mono">
                  {formatTimestamp(row.startTime)}
                </td>
                <td className="px-2 py-1 break-words">{row.name}</td>
                <td className="whitespace-nowrap px-2 py-1 font-mono">
                  {row.durationMs.toFixed(1)} ms
                </td>
                <td className="px-2 py-1 font-mono">{row.statusCode || "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </SignalsPanelState>
  );
}

function EventsTab({ kind, id, inFlight }: SignalsTabProps) {
  const query = useQuery({
    queryKey: ["activity", "events", kind, id] as const,
    queryFn: () =>
      getOtelEvents({ activityKind: kind, activityId: id, limit: 200 }),
    refetchInterval: inFlight ? POLL_INTERVAL_MS : false,
  });
  const records = query.data?.data ?? [];
  return (
    <SignalsPanelState
      isLoading={query.isLoading}
      isError={query.isError}
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load events."
      }
      onRetry={() => void query.refetch()}
      emptyTitle="No events recorded for this activity yet."
      hasRecords={records.length > 0}
      testId="activity-detail-events"
    >
      <div className="mt-3 max-h-96 overflow-y-auto rounded-md border border-border">
        <table className="w-full text-xs">
          <thead className="bg-muted text-left text-muted-foreground sticky top-0">
            <tr>
              <th className="px-2 py-1 font-medium">Time</th>
              <th className="px-2 py-1 font-medium">Topic</th>
              <th className="px-2 py-1 font-medium">Action</th>
              <th className="px-2 py-1 font-medium">Sequence</th>
            </tr>
          </thead>
          <tbody>
            {records.map((row: EventDTO) => (
              <tr
                key={row.sequence}
                className="border-t border-border align-top"
                data-testid="activity-detail-event-row"
              >
                <td className="whitespace-nowrap px-2 py-1 font-mono">
                  {formatTimestamp(row.timestamp)}
                </td>
                <td className="px-2 py-1 font-mono">{row.topic}</td>
                <td className="px-2 py-1 font-mono">{row.action}</td>
                <td className="px-2 py-1 font-mono">{row.sequence}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </SignalsPanelState>
  );
}

interface ActivityHeaderProps {
  kind: string;
  id: string;
  entry: ActivityEntry | null;
  unknown: boolean;
}

function ActivityHeader({ kind, id, entry, unknown }: ActivityHeaderProps) {
  const title = entry?.title ?? `${kind} #${id}`;
  const status = entry?.status ?? (unknown ? "completed" : "loading");
  const percent = entry ? progressPercent(entry.progress) : 0;

  return (
    <div className="flex flex-col gap-2" data-testid="activity-detail-header">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Link to="/activity" aria-label="Back to activity list">
            <Button variant="ghost" size="sm">
              <ArrowLeft className="h-4 w-4" />
              <span className="sr-only">Back</span>
            </Button>
          </Link>
          <div>
            <h1
              className="text-lg font-semibold"
              data-testid="activity-detail-title"
            >
              {title}
            </h1>
            <p className="text-xs text-muted-foreground">
              {kind} · {id}
            </p>
          </div>
        </div>
        <Badge
          aria-label={`status ${status}`}
          data-testid="activity-detail-status"
          variant={status === "failed" ? "destructive" : "secondary"}
        >
          {status}
        </Badge>
      </div>
      {entry ? (
        <div
          className="h-2 overflow-hidden rounded-full bg-muted"
          role="progressbar"
          aria-valuenow={percent}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-label={`${title} progress`}
          data-testid="activity-detail-progress"
        >
          <div
            className="h-full bg-primary transition-all duration-300"
            style={{ width: `${percent}%` }}
          />
        </div>
      ) : null}
    </div>
  );
}

/**
 * Top-level page component. Resolves `:kind` + `:id` from the route,
 * fetches the activity snapshot to derive the title/progress/status,
 * and mounts the three signal tabs scoped to the activity's
 * correlation key.
 */
export default function ActivityDetail() {
  const params = useParams<{ kind: string; id: string }>();
  const kind = params.kind ?? "";
  const id = params.id ?? "";
  const [activeTab, setActiveTab] = useState<DrillDownTab>("logs");

  // Two-phase derivation: the snapshot query is ALWAYS enabled (so the
  // very first cold load fires even when `entry` is undefined), but its
  // refetchInterval is gated on `inFlight`. Once the underlying activity
  // resolves to a terminal status — or vanishes from the snapshot —
  // polling stops in lockstep with the per-tab queries below. We can't
  // collapse these into a single hook call: useQuery's refetchInterval
  // is read each render and is allowed to flip false → number → false
  // without re-mounting the query, but `enabled: false` would block the
  // initial fetch entirely and the page would never resolve `entry`.
  const activityQuery = useQuery({
    queryKey: ["activity"] as const,
    queryFn: getActivity,
    // Set below using `inFlight` derived from the same query's data.
    // Initial render: data === undefined ⇒ entry === null ⇒
    // inFlight === false ⇒ refetchInterval === false. The cold load
    // still happens because the query is enabled by default; once it
    // resolves and `entry.status` is non-terminal, this hook re-renders
    // with refetchInterval = POLL_INTERVAL_MS and polling kicks in.
    refetchInterval: (query) => {
      const data = query.state.data;
      if (!data) return false;
      const found = data.find((e) => e.type === kind && e.id === id);
      if (!found) return false;
      if (isTerminalStatus(found.status)) return false;
      return POLL_INTERVAL_MS;
    },
  });

  const entry = useMemo<ActivityEntry | null>(() => {
    if (!activityQuery.data) return null;
    return (
      activityQuery.data.find((e) => e.type === kind && e.id === id) ?? null
    );
  }, [activityQuery.data, kind, id]);

  // The activity vanishes from the snapshot once it terminates. Treat
  // a confirmed-fetched-but-missing entry as terminal so polling stops.
  const unknown = activityQuery.isSuccess && !entry;
  const inFlight = !!entry && !isTerminalStatus(entry.status);

  if (!kind || !id) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <DataErrorState message="Missing activity identifier in the route." />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4 p-4" data-testid="activity-detail-page">
      <ActivityHeader kind={kind} id={id} entry={entry} unknown={unknown} />
      <DrillDownTabs activeTab={activeTab} onChange={setActiveTab} />
      <div role="tabpanel">
        {activeTab === "logs" ? (
          <LogsTab kind={kind} id={id} inFlight={inFlight} />
        ) : null}
        {activeTab === "spans" ? (
          <SpansTab kind={kind} id={id} inFlight={inFlight} />
        ) : null}
        {activeTab === "events" ? (
          <EventsTab kind={kind} id={id} inFlight={inFlight} />
        ) : null}
      </div>
    </div>
  );
}
