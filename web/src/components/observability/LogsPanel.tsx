/**
 * LogsPanel — multi-severity log viewer with sparkline + load-older paging.
 *
 * Source: log ring buffer (`GET /api/otel/logs?level=…`). The panel issues
 * one query keyed off the active severity set, accepts repeatable
 * `?level=` filters server-side, and surfaces a "Load older" button at
 * the table tail that pages backward via the `?before=<rfc3339>` cursor
 * the backend exposes. Records arrive newest-first; the older page is
 * concatenated to the existing list.
 *
 * a11y: the sparkline carries an aria-label summarizing total record
 * count, and the table is scrollable but always visible — colour is
 * never the sole signal (each row prints its severity text plus the
 * timestamp).
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import {
  Bar,
  BarChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

import { PanelShell, type PanelDataState } from "./PanelShell";
import {
  exportLogs,
  exportLogsAsText,
  getLogs,
  triggerBlobDownload,
  type LogDTO,
} from "@/lib/observability-api";
import { ExportMenu } from "./ExportMenu";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import EmptyState from "@/components/EmptyState";
import { Inbox } from "lucide-react";
import {
  bucketLabel,
  buildErrorBuckets,
  makeNowSince,
  parseSeveritySet,
  severitySetToParams,
} from "./utils";
import { OBSERVABILITY_ERROR_FILL } from "./chart-palette";

const TABLE_LIMIT = 50;
const PAGE_SIZE = 200;
const SEVERITY_OPTIONS = ["DEBUG", "INFO", "WARN", "ERROR"] as const;
const DEFAULT_SEVERITIES = new Set<string>(["WARN", "ERROR"]);

export interface LogsPanelProps {
  lookbackMs?: number;
}

function pickFilenameSlug(set: Set<string>): string {
  if (set.size === 0) return "logs";
  // Severities are joined with `_` and kept upper-cased so the filename
  // mirrors the rendered table's severity badges (DEBUG/INFO/WARN/ERROR)
  // verbatim — operators eyeballing a download stack can match the file
  // name to the filter set without case-folding in their head.
  return [...set]
    .sort()
    .map((s) => s.toUpperCase())
    .join("_");
}

function exportFilenameForSeverities(
  set: Set<string>,
  format: "csv" | "json" | "txt",
): string {
  const today = new Date().toISOString().slice(0, 10);
  return `logs-${pickFilenameSlug(set)}-${today}.${format}`;
}

export function LogsPanel({
  lookbackMs = 60 * 60 * 1000,
}: LogsPanelProps = {}) {
  const [since] = useState(() => makeNowSince(lookbackMs));
  const [searchParams, setSearchParams] = useSearchParams();

  // Hydrate severity selection from the URL once on mount; thereafter the
  // checkbox cluster owns the source of truth and writes back via the URL
  // for shareable deep-links.
  const [severitySet, setSeveritySet] = useState<Set<string>>(() => {
    const fromUrl = parseSeveritySet(searchParams);
    if (fromUrl.size > 0) return fromUrl;
    return new Set(DEFAULT_SEVERITIES);
  });

  // Older pages keyed by the (sorted) severity set + lookback so a
  // severity flip clears the tail without triggering a stateful effect.
  // Reading the bag is O(1); writes go through a functional setState.
  const cacheKey = useMemo(
    () => JSON.stringify({ since, sevs: [...severitySet].sort() }),
    [since, severitySet],
  );
  const [olderPagesByKey, setOlderPagesByKey] = useState<
    Record<string, LogDTO[]>
  >({});
  const olderPages = useMemo(
    () => olderPagesByKey[cacheKey] ?? [],
    [olderPagesByKey, cacheKey],
  );
  const [hasMoreByKey, setHasMoreByKey] = useState<Record<string, boolean>>({});
  const [loadingOlder, setLoadingOlder] = useState<boolean>(false);

  const severities = useMemo(() => [...severitySet].sort(), [severitySet]);

  // Persist severities to the URL so refresh / share preserves the view.
  // Mutate only when the value actually differs to avoid churning the
  // history stack on every render.
  useEffect(() => {
    const next = severitySetToParams(severitySet);
    const current = parseSeveritySet(searchParams);
    const same =
      current.size === severitySet.size &&
      [...severitySet].every((v) => current.has(v));
    if (same) return;
    // Preserve any non-level query params (e.g. nested router state).
    const merged = new URLSearchParams(searchParams);
    merged.delete("level");
    for (const v of next.getAll("level")) merged.append("level", v);
    setSearchParams(merged, { replace: true });
  }, [severitySet, searchParams, setSearchParams]);

  const headQuery = useQuery({
    queryKey: ["otel", "logs", since, severities] as const,
    queryFn: () => getLogs({ levels: severities, since, limit: PAGE_SIZE }),
    enabled: severitySet.size > 0,
  });

  const headRecords = useMemo(
    () => headQuery.data?.data ?? [],
    [headQuery.data],
  );

  // Derived: oldest record in the head page, used as the cursor for the
  // next "Load older" request. Pure function of headRecords.
  const headOldestCursor = useMemo(() => {
    if (headRecords.length === 0) return null;
    let oldest = headRecords[0].timestamp;
    for (let i = 1; i < headRecords.length; i += 1) {
      if (headRecords[i].timestamp < oldest) oldest = headRecords[i].timestamp;
    }
    return oldest;
  }, [headRecords]);

  // Derived: whether more pages exist. Default to "yes" until the head
  // page proves otherwise; once `loadOlder` returns < PAGE_SIZE we
  // remember "no" in `hasMoreByKey` to disable the button.
  const hasMore = useMemo(() => {
    const explicit = hasMoreByKey[cacheKey];
    if (explicit === false) return false;
    return headRecords.length >= PAGE_SIZE;
  }, [hasMoreByKey, cacheKey, headRecords.length]);
  // The cursor is the oldest of (head, all older pages combined).
  const oldestCursor = useMemo(() => {
    let oldest = headOldestCursor;
    for (const r of olderPages) {
      if (oldest === null || r.timestamp < oldest) oldest = r.timestamp;
    }
    return oldest;
  }, [headOldestCursor, olderPages]);

  const records = useMemo(
    () => [...headRecords, ...olderPages],
    [headRecords, olderPages],
  );

  const buckets = useMemo(() => buildErrorBuckets(records), [records]);
  const tableRows = useMemo(() => {
    const sorted = records
      .slice()
      .sort((a, b) => b.timestamp.localeCompare(a.timestamp));
    // Show TABLE_LIMIT rows from the head page plus every older entry
    // the operator has explicitly fetched. We can't simply cap to
    // TABLE_LIMIT because the head response may already exceed it (e.g.
    // a 200-row first page) — clamp the head slice but always include
    // every paged older record so a successful "Load older" click is
    // visible without scrolling past 50 hidden head rows.
    const headSlice = sorted.slice(0, TABLE_LIMIT);
    if (olderPages.length === 0) return headSlice;
    // De-dupe by timestamp+severity+body to avoid double-listing if the
    // server happens to return overlapping records on the cursor edge.
    const seen = new Set(
      headSlice.map((r) => `${r.timestamp}|${r.severity}|${r.body}`),
    );
    const olderSorted = olderPages
      .slice()
      .sort((a, b) => b.timestamp.localeCompare(a.timestamp));
    const dedupedOlder = olderSorted.filter(
      (r) => !seen.has(`${r.timestamp}|${r.severity}|${r.body}`),
    );
    return [...headSlice, ...dedupedOlder];
  }, [records, olderPages]);

  const totalRecords = records.length;
  const state: PanelDataState =
    severitySet.size === 0
      ? "ready"
      : headQuery.isLoading
        ? "loading"
        : headQuery.isError
          ? "error"
          : tableRows.length === 0
            ? "empty"
            : "ready";

  const exportParams = useMemo(
    () => ({ levels: severities, since }),
    [severities, since],
  );

  const downloadJSON = useCallback(async () => {
    const blob = await exportLogs({ ...exportParams, format: "json" });
    triggerBlobDownload(blob, exportFilenameForSeverities(severitySet, "json"));
  }, [exportParams, severitySet]);
  const downloadCSV = useCallback(async () => {
    const blob = await exportLogs({ ...exportParams, format: "csv" });
    triggerBlobDownload(blob, exportFilenameForSeverities(severitySet, "csv"));
  }, [exportParams, severitySet]);
  const copyAsText = useCallback(async () => {
    const text = await exportLogsAsText(exportParams);
    await navigator.clipboard.writeText(text);
  }, [exportParams]);

  const toggleSeverity = useCallback((sev: string) => {
    setSeveritySet((prev) => {
      const next = new Set(prev);
      if (next.has(sev)) next.delete(sev);
      else next.add(sev);
      return next;
    });
  }, []);

  const loadOlder = useCallback(async () => {
    if (!oldestCursor || !hasMore || loadingOlder) return;
    setLoadingOlder(true);
    try {
      const res = await getLogs({
        levels: severities,
        before: oldestCursor,
        limit: PAGE_SIZE,
      });
      const data = res.data;
      if (data.length === 0) {
        setHasMoreByKey((prev) => ({ ...prev, [cacheKey]: false }));
        return;
      }
      if (data.length < PAGE_SIZE) {
        setHasMoreByKey((prev) => ({ ...prev, [cacheKey]: false }));
      }
      setOlderPagesByKey((prev) => ({
        ...prev,
        [cacheKey]: [...(prev[cacheKey] ?? []), ...data],
      }));
    } finally {
      setLoadingOlder(false);
    }
  }, [oldestCursor, hasMore, loadingOlder, severities, cacheKey]);

  const description =
    severitySet.size === 0
      ? "Select at least one severity to view logs."
      : `Last ${TABLE_LIMIT} records matching: ${severities.join(", ")}.`;

  return (
    <PanelShell
      title="Logs"
      description={description}
      state={state}
      emptyMessage="No log records in the lookback window."
      errorMessage={
        headQuery.error instanceof Error
          ? headQuery.error.message
          : "Failed to load logs."
      }
      onRetry={() => void headQuery.refetch()}
      testId="observability-logs"
      actions={
        <div className="flex flex-wrap items-center gap-3">
          <fieldset
            className="flex flex-wrap items-center gap-3 text-xs"
            data-testid="logs-severity-filter"
          >
            <legend className="sr-only">Severity</legend>
            {SEVERITY_OPTIONS.map((sev) => {
              const id = `logs-sev-${sev}`;
              const checked = severitySet.has(sev);
              return (
                <label
                  key={sev}
                  htmlFor={id}
                  className="flex items-center gap-1"
                >
                  <Checkbox
                    id={id}
                    data-testid={`logs-sev-${sev}`}
                    checked={checked}
                    onCheckedChange={() => toggleSeverity(sev)}
                  />
                  <span>{sev}</span>
                </label>
              );
            })}
          </fieldset>
          <ExportMenu
            label="Export"
            onDownloadJSON={downloadJSON}
            onDownloadCSV={downloadCSV}
            onCopyAsText={copyAsText}
          />
        </div>
      }
    >
      {severitySet.size === 0 ? (
        <EmptyState
          icon={Inbox}
          title="Select at least one severity to view logs."
          description="Use the checkboxes above to choose one or more severities."
          compact
        />
      ) : (
        <>
          <figure
            aria-label={`Log sparkline: ${totalRecords} record${totalRecords === 1 ? "" : "s"} in window.`}
          >
            <div style={{ width: "100%", height: 80 }}>
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={buckets}>
                  <XAxis dataKey="bucket" tickFormatter={bucketLabel} hide />
                  <YAxis hide allowDecimals={false} />
                  <Tooltip
                    labelFormatter={(label) => bucketLabel(String(label ?? ""))}
                    formatter={(value) => [Number(value ?? 0), "records"]}
                  />
                  <Bar
                    dataKey="count"
                    fill={OBSERVABILITY_ERROR_FILL}
                    isAnimationActive={false}
                  />
                </BarChart>
              </ResponsiveContainer>
            </div>
            <figcaption className="mt-1 text-xs text-muted-foreground">
              {totalRecords} log record{totalRecords === 1 ? "" : "s"} captured.
            </figcaption>
          </figure>
          <div
            className="mt-3 max-h-64 overflow-y-auto rounded-md border border-border"
            data-testid="observability-logs-table"
          >
            <table className="w-full text-xs" aria-label="Observability logs">
              <thead className="bg-muted text-left text-muted-foreground">
                <tr>
                  <th className="px-2 py-1 font-medium">Time</th>
                  <th className="px-2 py-1 font-medium">Severity</th>
                  <th className="px-2 py-1 font-medium">Message</th>
                </tr>
              </thead>
              <tbody>
                {tableRows.map((row, index) => (
                  <tr
                    key={`${row.timestamp}-${index}`}
                    className="border-t border-border align-top"
                  >
                    <td className="whitespace-nowrap px-2 py-1 font-mono">
                      {bucketLabel(row.timestamp)}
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
          <div className="mt-2 flex justify-end">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void loadOlder()}
              disabled={tableRows.length === 0 || !hasMore || loadingOlder}
              data-testid="logs-load-older"
            >
              {loadingOlder ? "Loading…" : "Load older"}
            </Button>
          </div>
        </>
      )}
    </PanelShell>
  );
}
