/**
 * LatencyPanel — line chart of HTTP / outbound-provider latency percentiles.
 *
 * Source: span ring buffer (`GET /api/otel/spans`), where every server-side
 * request span carries a `durationMs`. The OTEL histogram instrument is
 * the canonical source on the server, but the spans give us a fully
 * sampled view (counter histograms only export bucket *counts*), so the
 * dashboard derives percentiles client-side from the spans within a
 * 1-minute bucket. The percentile math + bucketing live in `./utils.ts`.
 *
 * The panel exposes three operator controls: group-by (none / route /
 * provider), scope (all / internal / external), and the percentile set.
 * Clicking a route legend entry filters the underlying query down to
 * that route via the backend's `?route=` filter, surfacing a clearable
 * "Showing route: <x>" badge near the title.
 */
import { useCallback, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

import { PanelShell, type PanelDataState } from "./PanelShell";
import { getSpans, type SpanScope } from "@/lib/observability-api";
import { Select } from "@/components/ui/select";
import { Checkbox } from "@/components/ui/checkbox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  bucketLabel,
  buildLatencyRowsByGroup,
  makeNowSince,
  niceScale,
  parsePercentileSpec,
  percentileLabel,
} from "./utils";
import {
  LegendLineSwatch,
  OBSERVABILITY_SERIES_COLORS,
  OBSERVABILITY_STROKE_PATTERNS,
} from "./chart-palette";

export interface LatencyPanelProps {
  lookbackMs?: number;
}

/** Widths vary across percentiles so custom percentile sets do not rely on colour alone. */
const PERCENTILE_STROKE_WIDTHS = [2, 2.5, 3, 1.75, 3.5] as const;

const PERCENTILE_OPTIONS: ReadonlyArray<{ label: string; value: number }> = [
  { label: "p50", value: 0.5 },
  { label: "p75", value: 0.75 },
  { label: "p90", value: 0.9 },
  { label: "p95", value: 0.95 },
  { label: "p99", value: 0.99 },
];

type GroupBy = "none" | "route" | "provider";

export function LatencyPanel({
  lookbackMs = 30 * 60 * 1000,
}: LatencyPanelProps = {}) {
  const [since] = useState(() => makeNowSince(lookbackMs));
  const [groupBy, setGroupBy] = useState<GroupBy>("none");
  const [scope, setScope] = useState<SpanScope>("all");
  const [percentiles, setPercentiles] = useState<number[]>([0.5, 0.95, 0.99]);
  const [selectedRoute, setSelectedRoute] = useState<string | null>(null);
  const [customPercentiles, setCustomPercentiles] = useState<string>("");

  // Derive the resolved query input so getSpans receives stable, sorted
  // arrays regardless of the order in which controls were toggled.
  const queryParams = useMemo(() => {
    const out: Parameters<typeof getSpans>[0] = { since };
    if (scope !== "all") out.scope = scope;
    if (selectedRoute) out.route = [selectedRoute];
    return out;
  }, [since, scope, selectedRoute]);

  const queryKey = useMemo(
    () =>
      ["otel", "spans", "latency", since, scope, selectedRoute ?? ""] as const,
    [since, scope, selectedRoute],
  );

  const query = useQuery({
    queryKey,
    queryFn: () => getSpans(queryParams),
  });

  const spans = useMemo(() => query.data?.data ?? [], [query.data]);
  const { rows, groups } = useMemo(
    () =>
      buildLatencyRowsByGroup(spans, {
        groupBy: groupBy === "none" ? null : groupBy,
        percentiles,
      }),
    [spans, groupBy, percentiles],
  );

  // Determine the maximum numeric value across every plotted series so
  // niceScale can pick a sensible Y domain. Empty rows fall back to 0,
  // which niceScale turns into a 0..1 ladder.
  const maxYValue = useMemo(() => {
    let max = 0;
    for (const row of rows) {
      for (const [key, value] of Object.entries(row)) {
        if (key === "bucket") continue;
        if (typeof value === "number" && value > max) max = value;
      }
    }
    return max;
  }, [rows]);

  const { domainMax, ticks: yTicks } = useMemo(
    () => niceScale(maxYValue),
    [maxYValue],
  );

  const state: PanelDataState = query.isLoading
    ? "loading"
    : query.isError
      ? "error"
      : rows.length === 0
        ? "empty"
        : "ready";

  const togglePercentile = useCallback((value: number) => {
    setPercentiles((prev) => {
      const set = new Set(prev);
      if (set.has(value)) set.delete(value);
      else set.add(value);
      // Keep at least one percentile so the chart always renders. The
      // last-checked checkbox is `disabled` in the UI so this branch is
      // load-bearing only against programmatic mis-toggling.
      if (set.size === 0) return prev;
      return [...set].sort((a, b) => a - b);
    });
  }, []);

  // Merge a comma-separated custom percentile spec (e.g. `0.99,0.999`)
  // with the current checkbox set. Invalid / out-of-range entries are
  // dropped silently by parsePercentileSpec; an entry that yields an
  // empty parse result leaves the current set untouched (no destructive
  // edit on a typo). The input is cleared on a successful merge so
  // repeated additions don't pile stale text in the field.
  const applyCustomPercentiles = useCallback(() => {
    const parsed = parsePercentileSpec(customPercentiles);
    if (parsed.length === 0) return;
    setPercentiles((prev) => {
      const merged = new Set<number>(prev);
      for (const p of parsed) merged.add(p);
      return [...merged].sort((a, b) => a - b);
    });
    setCustomPercentiles("");
  }, [customPercentiles]);

  const onSelectGroup = useCallback(
    (group: string) => {
      // Clicking a legend entry under "group by route" pins the filter so
      // the operator can drill into a single endpoint. Other groupings
      // (provider, none) are display-only — no backend filter applies.
      if (groupBy !== "route") return;
      setSelectedRoute(group);
    },
    [groupBy],
  );

  const clearRouteFilter = useCallback(() => setSelectedRoute(null), []);

  return (
    <PanelShell
      title="Latency"
      description="Per-minute percentile latency derived from request spans (ms)."
      state={state}
      emptyMessage="No request spans recorded in the lookback window."
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load latency spans."
      }
      onRetry={() => void query.refetch()}
      testId="observability-latency"
      actions={
        <div className="flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1 text-xs">
            <span className="text-muted-foreground">Group</span>
            <Select
              data-testid="latency-group-by"
              aria-label="Group by"
              className="h-8 w-28 px-2 py-1"
              value={groupBy}
              onChange={(e) => {
                const next = e.target.value as GroupBy;
                setGroupBy(next);
                // Switching away from route grouping clears any active
                // route drilldown so the chart matches the new dimension.
                if (next !== "route") setSelectedRoute(null);
              }}
            >
              <option value="none">None</option>
              <option value="route">Route</option>
              <option value="provider">Provider</option>
            </Select>
          </label>
          <label className="flex items-center gap-1 text-xs">
            <span className="text-muted-foreground">Scope</span>
            <Select
              data-testid="latency-scope"
              aria-label="Scope"
              className="h-8 w-28 px-2 py-1"
              value={scope}
              onChange={(e) => setScope(e.target.value as SpanScope)}
            >
              <option value="all">All</option>
              <option value="internal">Internal</option>
              <option value="external">External</option>
            </Select>
          </label>
          <fieldset
            className="flex min-w-0 flex-wrap items-center gap-2 rounded-md border border-border px-2 py-1 text-xs"
            data-testid="latency-percentiles"
          >
            <legend className="sr-only">Percentiles</legend>
            {PERCENTILE_OPTIONS.map(({ label, value }) => {
              const id = `latency-pct-${label}`;
              const checked = percentiles.includes(value);
              // Disable the last-checked checkbox so the operator can't
              // uncheck it: the chart needs at least one percentile to
              // render, and a silent no-op flicker is worse UX than the
              // visible "you can't uncheck this one" affordance.
              const isLastChecked = checked && percentiles.length === 1;
              return (
                <label
                  key={label}
                  htmlFor={id}
                  className="flex items-center gap-1"
                >
                  <Checkbox
                    id={id}
                    data-testid={`latency-pct-${label}`}
                    checked={checked}
                    disabled={isLastChecked}
                    onCheckedChange={() => togglePercentile(value)}
                  />
                  <span>{label}</span>
                </label>
              );
            })}
            <div
              className="flex min-w-0 flex-wrap items-center gap-1 border-l border-border pl-2 sm:ml-2"
              data-testid="latency-percentiles-custom"
            >
              <Input
                type="text"
                aria-label="Custom percentiles (comma-separated, e.g. 0.99,0.999)"
                placeholder="0.99,0.999"
                value={customPercentiles}
                onChange={(e) => setCustomPercentiles(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    applyCustomPercentiles();
                  }
                }}
                className="h-7 w-32 px-2 py-0 text-xs"
                data-testid="latency-percentiles-custom-input"
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={applyCustomPercentiles}
                data-testid="latency-percentiles-custom-apply"
              >
                Use custom
              </Button>
            </div>
          </fieldset>
        </div>
      }
    >
      {selectedRoute ? (
        <div
          className="mb-2 flex min-w-0 flex-wrap items-start gap-2"
          data-testid="latency-route-filter"
        >
          <Badge
            variant="secondary"
            className="min-w-0 max-w-full whitespace-normal"
          >
            <span className="min-w-0 break-all">
              Showing route: {selectedRoute}
            </span>
          </Badge>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-label="Clear latency route filter"
            onClick={clearRouteFilter}
            data-testid="latency-route-filter-clear"
          >
            Clear
          </Button>
        </div>
      ) : null}
      <figure aria-label="HTTP request latency percentiles over time">
        <div style={{ width: "100%", height: 220 }}>
          <ResponsiveContainer width="100%" height="100%">
            <LineChart data={rows}>
              <CartesianGrid strokeDasharray="3 3" />
              <XAxis dataKey="bucket" tickFormatter={bucketLabel} />
              <YAxis
                domain={[0, domainMax]}
                ticks={yTicks}
                tickFormatter={(v: number) => `${v}ms`}
              />
              <Tooltip
                labelFormatter={(label) => bucketLabel(String(label ?? ""))}
                formatter={(value, name) => [
                  `${Number(value ?? 0).toFixed(1)} ms`,
                  String(name),
                ]}
              />
              {groups.flatMap((group, groupIndex) =>
                percentiles.map((p, pIndex) => {
                  const dataKey = `${group}__${percentileLabel(p)}`;
                  const stroke =
                    OBSERVABILITY_SERIES_COLORS[
                      pIndex % OBSERVABILITY_SERIES_COLORS.length
                    ];
                  const dash =
                    OBSERVABILITY_STROKE_PATTERNS[
                      groupIndex % OBSERVABILITY_STROKE_PATTERNS.length
                    ];
                  const width =
                    PERCENTILE_STROKE_WIDTHS[
                      pIndex % PERCENTILE_STROKE_WIDTHS.length
                    ];
                  return (
                    <Line
                      key={dataKey}
                      type="monotone"
                      dataKey={dataKey}
                      stroke={stroke}
                      strokeWidth={width}
                      strokeDasharray={dash || undefined}
                      dot={false}
                      isAnimationActive={false}
                    />
                  );
                }),
              )}
            </LineChart>
          </ResponsiveContainer>
        </div>
        <figcaption className="mt-2 flex flex-wrap gap-3 text-xs text-muted-foreground">
          {groups.flatMap((group, groupIndex) =>
            percentiles.map((p, pIndex) => {
              const label = percentileLabel(p);
              const stroke =
                OBSERVABILITY_SERIES_COLORS[
                  pIndex % OBSERVABILITY_SERIES_COLORS.length
                ];
              const dash =
                OBSERVABILITY_STROKE_PATTERNS[
                  groupIndex % OBSERVABILITY_STROKE_PATTERNS.length
                ];
              const width =
                PERCENTILE_STROKE_WIDTHS[
                  pIndex % PERCENTILE_STROKE_WIDTHS.length
                ];
              const seriesId = `${group}__${label}`;
              const labelText =
                groupBy === "none" ? label : `${group} · ${label}`;
              const legendContent = (
                <>
                  <LegendLineSwatch
                    color={stroke}
                    dash={dash}
                    width={width}
                    testId={`latency-legend-swatch-${seriesId}`}
                  />
                  {labelText}
                </>
              );

              if (groupBy === "route") {
                return (
                  <button
                    key={seriesId}
                    type="button"
                    data-testid={`latency-legend-${seriesId}`}
                    data-group={group}
                    data-percentile={label}
                    className="inline-flex cursor-pointer appearance-none items-center gap-1 rounded-sm border-0 bg-transparent p-0 text-left hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2"
                    onClick={() => onSelectGroup(group)}
                  >
                    {legendContent}
                  </button>
                );
              }

              return (
                <span
                  key={seriesId}
                  data-testid={`latency-legend-${seriesId}`}
                  data-group={group}
                  data-percentile={label}
                  className="inline-flex items-center gap-1"
                >
                  {legendContent}
                </span>
              );
            }),
          )}
        </figcaption>
      </figure>
    </PanelShell>
  );
}
