/**
 * Typed API client for the read-only observability surface (the in-app
 * dashboard rendered at `/admin/observability`). Functions in this module
 * thinly wrap `fetchApi` and project the server's [ListResponse] envelope
 * into the camelCase DTOs documented in the Phase-2 plan. Server-side
 * tags are camelCase (Phase 1B fixed those) so the wire shape matches
 * these interfaces verbatim.
 *
 * The dashboard panels treat each call as `useQuery` source — so this
 * file deliberately exposes thin functions that return promises rather
 * than smart wrappers. Caching, retries, and refetch policy live in the
 * panels' query options. Realtime invalidation is driven by
 * `useRealtimeInvalidate(["system","otel","jobs"])` in the page itself,
 * not here, so a panel can be reused outside the dashboard without
 * re-implementing its data fetch.
 */
import { fetchApi, fetchApiRaw } from "@/lib/api";
import type { ListResponse } from "@/lib/types";

/**
 * One sampled span as recorded by the in-process ring buffer.
 * `durationMs` is computed server-side from `endTime - startTime` so the
 * client can render histograms without a second round trip.
 *
 * Attributes are stringified by the server for stability with naive
 * viewers — see `stringifyAttributes` in `internal/api/otel.go`.
 */
export interface SpanDTO {
  traceId: string;
  spanId: string;
  name: string;
  startTime: string;
  endTime: string;
  durationMs: number;
  statusCode: string;
  errorMessage?: string;
  attributes?: Record<string, string>;
}

/**
 * One sampled metric point (counter or histogram bucket value).
 * `name` matches an OTEL instrument name, e.g. `http.server.requests`,
 * `http.server.duration`, `enrichment.jobs.active`.
 */
export interface MetricPointDTO {
  name: string;
  timestamp: string;
  value: number;
  attributes?: Record<string, string>;
}

/**
 * One log record. `severity` is the OTEL severity text (`INFO`, `ERROR`,
 * etc.); the dashboard filters case-insensitively against substrings.
 */
export interface LogDTO {
  timestamp: string;
  severity: string;
  body: string;
  attributes?: Record<string, string>;
}

/**
 * One eventbus event projected from the ring buffer. Mirrors the SSE
 * envelope minus the opaque payload — the server strips it on the way
 * out so the audit table doesn't surface internal snapshots.
 *
 * `attributes` carries the activity-correlation key pair
 * (`lit_ledger.activity.kind` + `lit_ledger.activity.id`) when the
 * originating event was published from an activity-tagged ctx. Powers
 * the Activity drill-down's Events tab.
 */
export interface EventDTO {
  timestamp: string;
  topic: string;
  action: string;
  resourceType?: string;
  resourceId?: string;
  sequence: number;
  attributes?: Record<string, string>;
}

/**
 * One in-flight job aggregated by the ActivityService. `type` discriminates
 * the renderer (`enrichment_job`, `calibre_sync`, `mega_backup`, `dep`),
 * `progress` is in `[0, 1]`, and `detail` is opaque per-type metadata.
 */
export interface ActivityEntry {
  type: string;
  id: string;
  title: string;
  status: string;
  progress: number;
  startedAt: string;
  eta?: string;
  detail?: Record<string, unknown>;
}

/**
 * Range filter common to every read endpoint. Concrete clients add their
 * own typed param keys via spread; the underlying URLSearchParams
 * builder accepts any string-coercible value, so the typed surface
 * stays narrow without losing flexibility.
 */
interface RangeFilter {
  /** RFC3339 timestamp; the ring returns records strictly newer. */
  since?: string;
  /** Hard cap on returned rows. The server bounds this to ring capacity. */
  limit?: number;
}

/**
 * Range filter for the export wrappers. The server intentionally
 * ignores `?limit=` on the export endpoints (operators paste the entire
 * matching window into a debugging session), so we drop the field here
 * to make the type surface honest about what the wire respects. Adding
 * a `limit` to a typed call would compile but be silently ignored — a
 * footgun the narrower type prevents.
 */
type ExportRangeFilter = Omit<RangeFilter, "limit">;

type RangeQueryInput = Record<string, string | number | string[] | undefined>;

function buildRangeQuery(params: RangeQueryInput): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue;
    if (Array.isArray(value)) {
      // Array values get one `?key=` per element (server uses repeatable
      // query params for filters like `?route=` and `?level=`). Empty
      // arrays drop the key entirely.
      for (const item of value) {
        if (item === undefined || item === null || item === "") continue;
        search.append(key, String(item));
      }
      continue;
    }
    if (value === "") continue;
    search.set(key, String(value));
  }
  const qs = search.toString();
  return qs ? `?${qs}` : "";
}

/**
 * Span scope filter: `internal` keeps spans whose name starts with
 * `http.server.` (or otherwise lacks a `provider` attribute), `external`
 * keeps spans tagged with a `provider` attribute, `all` (default) returns
 * everything in the ring buffer.
 */
export type SpanScope = "internal" | "external" | "all";

/**
 * Fetch recent spans. Optional `status` filter is `OK` / `ERROR` / `UNSET`
 * (case-insensitive). The server matches the project-wide pagination
 * envelope, so the panel can read `meta.total` to surface "showing N of M".
 *
 * `route` and `provider` are repeatable filters (one query-param per item);
 * the server matches each filter as an exact string against the span's
 * `http.route` / `provider` attribute. `scope` narrows to internal vs.
 * external spans.
 */
export function getSpans(
  params: RangeFilter & {
    status?: string;
    route?: string[];
    provider?: string[];
    scope?: SpanScope;
    /**
     * Activity drill-down filter — both `activityKind` and
     * `activityId` must be set for the server to apply the filter.
     * Half-set (one without the other) is treated as no-filter.
     */
    activityKind?: string;
    activityId?: string;
  } = {},
): Promise<ListResponse<SpanDTO>> {
  return fetchApi<ListResponse<SpanDTO>>(
    `/otel/spans${buildRangeQuery({ ...params })}`,
  );
}

/**
 * Fetch recent metric points. `name` filters to a single instrument; omit
 * to receive every recorded series in the window.
 */
export function getMetrics(
  params: RangeFilter & { name?: string } = {},
): Promise<ListResponse<MetricPointDTO>> {
  return fetchApi<ListResponse<MetricPointDTO>>(
    `/otel/metrics${buildRangeQuery({ ...params })}`,
  );
}

/**
 * Fetch recent log records. `levels` is repeatable and exact-match against
 * the upper-cased `severity` field; the legacy single-value `level` arg
 * is mapped into the array form for backward compatibility. `before` is
 * a cursor (RFC3339) for keyset pagination — the server returns records
 * strictly older than the value, newest-first.
 */
export function getLogs(
  params: RangeFilter & {
    /** Single-severity legacy filter. Prefer `levels`. */
    level?: string;
    /** Repeatable severity filter; one `?level=` per item. */
    levels?: string[];
    /** Keyset cursor — server returns records strictly older than this. */
    before?: string;
    /**
     * Activity drill-down filter — both `activityKind` and
     * `activityId` must be set for the server to apply the filter.
     * Half-set (one without the other) is treated as no-filter.
     */
    activityKind?: string;
    activityId?: string;
  } = {},
): Promise<ListResponse<LogDTO>> {
  const { level, levels, ...rest } = params;
  const merged = levels ?? (level ? [level] : undefined);
  return fetchApi<ListResponse<LogDTO>>(
    `/otel/logs${buildRangeQuery({ ...rest, level: merged })}`,
  );
}

/**
 * Fetch recent eventbus events. The server projects opaque payloads out
 * of the wire shape, so this is safe to render in a publicly-visible
 * dashboard without leaking per-event snapshots.
 */
export function getOtelEvents(
  params: RangeFilter & {
    /**
     * Activity drill-down filter — both `activityKind` and
     * `activityId` must be set for the server to apply the filter.
     * Half-set (one without the other) is treated as no-filter.
     */
    activityKind?: string;
    activityId?: string;
  } = {},
): Promise<ListResponse<EventDTO>> {
  return fetchApi<ListResponse<EventDTO>>(
    `/otel/events${buildRangeQuery({ ...params })}`,
  );
}

/**
 * Fetch the current snapshot of every in-flight job. The endpoint does
 * not paginate — the activity set is bounded by the number of running
 * jobs (a handful at most).
 */
export function getActivity(): Promise<ListResponse<ActivityEntry>> {
  return fetchApi<ListResponse<ActivityEntry>>("/activity");
}

// ---------------------------------------------------------------------------
// Exports — sibling endpoints that serve the entire matching ring window
// as JSON, CSV, or plain text suitable for pasting into an LLM debugging
// session. These are intentionally separate from the dashboard list
// functions above: the response shape is bare (CSV / TXT / bare JSON
// array, not the ListResponse envelope) and the `limit` parameter is
// ignored server-side. See `internal/api/otel_export.go` for the wire
// contract; the format strings are mirrored in the panels' Export ▾
// menus.
// ---------------------------------------------------------------------------

/** One of the three supported export formats. */
export type ExportFormat = "csv" | "json" | "txt";

/**
 * Fetches an export Blob for the chosen kind+format. The server sets a
 * `Content-Disposition: attachment` header for csv/txt so the browser's
 * native download path works; JSON is returned without it so a panel can
 * preview the body inline if needed.
 *
 * Throws on non-2xx responses with a message that includes the status
 * code so the caller can surface it in a toast/banner.
 */
async function fetchExportBlob(
  kind: "logs" | "events" | "spans" | "metrics",
  params: RangeQueryInput,
): Promise<Blob> {
  const qs = buildRangeQuery(params);
  const response = await fetchApiRaw(`/otel/${kind}/export${qs}`);
  if (!response.ok) {
    throw new Error(`Export failed: ${response.status} ${response.statusText}`);
  }
  return response.blob();
}

export function exportLogs(
  params: ExportRangeFilter & {
    level?: string;
    levels?: string[];
    before?: string;
    format: ExportFormat;
  },
): Promise<Blob> {
  const { level, levels, ...rest } = params;
  const merged = levels ?? (level ? [level] : undefined);
  return fetchExportBlob("logs", { ...rest, level: merged });
}

export async function exportLogsAsText(
  params: ExportRangeFilter & {
    level?: string;
    levels?: string[];
    before?: string;
  },
): Promise<string> {
  const blob = await exportLogs({ ...params, format: "txt" });
  return blob.text();
}

export function exportEvents(
  params: ExportRangeFilter & { format: ExportFormat },
): Promise<Blob> {
  return fetchExportBlob("events", { ...params });
}

export async function exportEventsAsText(
  params: ExportRangeFilter = {},
): Promise<string> {
  const blob = await exportEvents({ ...params, format: "txt" });
  return blob.text();
}

export function exportSpans(
  params: ExportRangeFilter & { status?: string; format: ExportFormat },
): Promise<Blob> {
  return fetchExportBlob("spans", { ...params });
}

export async function exportSpansAsText(
  params: ExportRangeFilter & { status?: string },
): Promise<string> {
  const blob = await exportSpans({ ...params, format: "txt" });
  return blob.text();
}

export function exportMetrics(
  params: ExportRangeFilter & { name?: string; format: ExportFormat },
): Promise<Blob> {
  return fetchExportBlob("metrics", { ...params });
}

export async function exportMetricsAsText(
  params: ExportRangeFilter & { name?: string },
): Promise<string> {
  const blob = await exportMetrics({ ...params, format: "txt" });
  return blob.text();
}

/**
 * Triggers a browser download of the supplied Blob with the given
 * filename. The implementation creates a temporary blob URL, clicks an
 * anchor element with a download attribute, and revokes the URL on the
 * next tick so the browser has time to consume it. Safe to call
 * synchronously from a click handler in every modern browser; the
 * documented escape hatch when `window` is unavailable (SSR, tests with
 * jsdom missing the helpers) is to swap `triggerBlobDownload` via the
 * caller's own DI rather than re-implementing this dance.
 */
export function triggerBlobDownload(blob: Blob, suggestedName: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = suggestedName;
  // Some test harnesses don't append the anchor automatically; do it
  // explicitly so a synthetic click event reliably reaches the listener.
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  // Defer revocation so a slow download initiation in Safari still has
  // the URL available to the renderer. queueMicrotask is preferred over
  // setTimeout(..., 0) here: it fires at the same "next tick" point but
  // avoids tripping no-restricted-globals lint rules around setTimeout
  // and signals intent ("yield to the microtask queue") more clearly.
  queueMicrotask(() => URL.revokeObjectURL(url));
}

/**
 * exportFilename builds the filename used by the client's `<a download>`
 * attribute. Note: this name overrides the server's `Content-Disposition`
 * filename — panels can pick a more descriptive label so the saved file
 * announces its filter context to whoever opens it. LogsPanel, for
 * example, builds `logs-<SEVERITIES>-YYYY-MM-DD.<ext>` directly (see
 * LogsPanel.tsx) rather than calling this helper. Format produced here:
 * `<kind>-YYYY-MM-DD.<ext>`.
 */
export function exportFilename(
  kind: "logs" | "events" | "spans" | "metrics" | "errors",
  format: ExportFormat,
): string {
  const today = new Date().toISOString().slice(0, 10);
  return `${kind}-${today}.${format}`;
}
