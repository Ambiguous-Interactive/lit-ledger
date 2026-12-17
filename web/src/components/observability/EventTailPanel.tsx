/**
 * EventTailPanel — live feed of the last 200 EventBus events.
 *
 * This panel is the dashboard's self-test of the realtime architecture:
 * it opens its own all-topics subscription via `realtimeManager` and
 * renders incoming events directly. The subscription is independent of
 * the page-level `useRealtimeInvalidate(["system","otel","jobs"])` so
 * the tail captures every topic, not just the dashboard subset. Events
 * are rendered within ~200 ms of being published — the rendering path
 * is deliberately cheap (a `useState`-backed ring) so the panel itself
 * isn't a confounder when validating end-to-end realtime latency.
 */
import { useCallback, useEffect, useState } from "react";
import { Activity } from "lucide-react";

import { PanelShell, type PanelDataState } from "./PanelShell";
import realtimeManager, { type RealtimeEvent } from "@/lib/realtime";
import {
  exportEvents,
  exportEventsAsText,
  exportFilename,
  triggerBlobDownload,
} from "@/lib/observability-api";
import { ExportMenu } from "./ExportMenu";

const EVENT_TAIL_LIMIT = 200;

function timeLabel(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

export interface EventTailPanelProps {
  /** Override the default 200-event ring. Test seam. */
  limit?: number;
}

export function EventTailPanel({
  limit = EVENT_TAIL_LIMIT,
}: EventTailPanelProps = {}) {
  const [events, setEvents] = useState<RealtimeEvent[]>([]);

  useEffect(() => {
    // Empty topics array = "all topics" by manager convention.
    const unsubscribe = realtimeManager.subscribe([], (event) => {
      setEvents((prev) => {
        // Newest-first; cap the buffer so memory + DOM stay bounded.
        const next = [event, ...prev];
        if (next.length > limit) {
          next.length = limit;
        }
        return next;
      });
    });
    realtimeManager.connect();
    return unsubscribe;
  }, [limit]);

  // Loading / error are not meaningful for a stream — the panel either has
  // captured events since mount, or it hasn't. Empty stays explicit so the
  // user knows the subscription is live but quiet.
  const state: PanelDataState = events.length === 0 ? "empty" : "ready";

  // Export wires to the ring buffer (via /api/otel/events/export), NOT
  // the in-component live tail — the snapshot includes events that
  // arrived before mount and may include more than `limit` records. The
  // tooltip on the trigger flags the difference so a user pasting the
  // snapshot doesn't expect the rendered table's contents one-for-one.
  const downloadJSON = useCallback(async () => {
    const blob = await exportEvents({ format: "json" });
    triggerBlobDownload(blob, exportFilename("events", "json"));
  }, []);
  const downloadCSV = useCallback(async () => {
    const blob = await exportEvents({ format: "csv" });
    triggerBlobDownload(blob, exportFilename("events", "csv"));
  }, []);
  const copyAsText = useCallback(async () => {
    const text = await exportEventsAsText({});
    await navigator.clipboard.writeText(text);
  }, []);

  return (
    <PanelShell
      title="Live event tail"
      description={`Last ${limit} EventBus events received via the realtime bus.`}
      state={state}
      emptyMessage="No events received yet (subscription is live)."
      emptyIcon={Activity}
      testId="observability-event-tail"
      actions={
        <ExportMenu
          label="Export"
          tooltip="Exports from ring buffer (last N events), not the live tail"
          onDownloadJSON={downloadJSON}
          onDownloadCSV={downloadCSV}
          onCopyAsText={copyAsText}
        />
      }
    >
      <div
        className="max-h-72 overflow-y-auto rounded-md border border-border"
        data-testid="observability-event-tail-table"
      >
        <table className="w-full text-xs" aria-label="Live event tail">
          <thead className="bg-muted text-left text-muted-foreground">
            <tr>
              <th className="px-2 py-1 font-medium">Time</th>
              <th className="px-2 py-1 font-medium">Topic</th>
              <th className="px-2 py-1 font-medium">Action</th>
              <th className="px-2 py-1 font-medium">Resource</th>
              <th className="px-2 py-1 font-medium">Seq</th>
            </tr>
          </thead>
          <tbody>
            {events.map((event) => (
              <tr
                key={`${event.seq}-${event.ts}`}
                className="border-t border-border align-top"
              >
                <td className="whitespace-nowrap px-2 py-1 font-mono">
                  {timeLabel(event.ts)}
                </td>
                <td className="px-2 py-1 font-mono">{event.topic}</td>
                <td className="px-2 py-1 font-mono">{event.action}</td>
                <td className="px-2 py-1">
                  {event.resource
                    ? `${event.resource.type}:${event.resource.id}`
                    : "—"}
                </td>
                <td className="px-2 py-1 font-mono text-muted-foreground">
                  {event.seq}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </PanelShell>
  );
}
