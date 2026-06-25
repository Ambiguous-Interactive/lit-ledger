/**
 * RequestRatePanel — line chart of HTTP request rate by route.
 *
 * Source: `http.server.requests` counter, served by `GET /api/otel/metrics`.
 * The raw points are bucketed into 1-minute slots and split per route via
 * the `http.route` attribute so the chart shows a separate series for
 * each endpoint. Server-side semantics: each metric point's `value` is
 * the cumulative counter sample, so we render the per-bucket *increment*
 * (rate) rather than the raw values. Bucketing + delta math lives in
 * `./utils.ts` so the panel file stays focused on rendering.
 */
import { useMemo, useState } from "react";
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
import { getMetrics } from "@/lib/observability-api";
import { bucketLabel, buildSeries, makeNowSince } from "./utils";
import {
  LegendLineSwatch,
  OBSERVABILITY_SERIES_COLORS,
  OBSERVABILITY_STROKE_PATTERNS,
} from "./chart-palette";

/** Chart colour rotation. We avoid encoding meaning in colour alone — the
 *  legend below the chart is the canonical reference, and the chart's
 *  `<title>`/`aria-label` carry the underlying numbers for AT users. */
const SERIES_STROKE_WIDTH = 2;

export interface RequestRatePanelProps {
  /** Override the default 30-min lookback window. Tests pin this. */
  lookbackMs?: number;
}

export function RequestRatePanel({
  lookbackMs = 30 * 60 * 1000,
}: RequestRatePanelProps = {}) {
  // Wallclock read happens once at mount so the React purity rule is
  // honoured (impure functions can't run during render). Re-mount on
  // navigation gives the panel a fresh window.
  const [since] = useState(() => makeNowSince(lookbackMs));
  const query = useQuery({
    queryKey: ["otel", "metrics", "http.server.requests", since] as const,
    queryFn: () => getMetrics({ name: "http.server.requests", since }),
  });

  const points = useMemo(() => query.data?.data ?? [], [query.data]);
  const { rows, routes } = useMemo(() => buildSeries(points), [points]);

  const state: PanelDataState = query.isLoading
    ? "loading"
    : query.isError
      ? "error"
      : rows.length === 0
        ? "empty"
        : "ready";

  return (
    <PanelShell
      title="Request rate"
      description="Per-minute increments of http.server.requests by route."
      state={state}
      emptyMessage="No HTTP traffic recorded in the lookback window."
      errorMessage={
        query.error instanceof Error
          ? query.error.message
          : "Failed to load request metrics."
      }
      onRetry={() => void query.refetch()}
      testId="observability-request-rate"
    >
      <figure aria-label="HTTP request rate over time">
        <div style={{ width: "100%", height: 220 }}>
          <ResponsiveContainer width="100%" height="100%">
            <LineChart data={rows}>
              <CartesianGrid strokeDasharray="3 3" />
              <XAxis dataKey="bucket" tickFormatter={bucketLabel} />
              <YAxis allowDecimals={false} />
              <Tooltip
                labelFormatter={(label) => bucketLabel(String(label ?? ""))}
                formatter={(value, name) => [Number(value ?? 0), String(name)]}
              />
              {routes.map((route, index) => {
                const stroke =
                  OBSERVABILITY_SERIES_COLORS[
                    index % OBSERVABILITY_SERIES_COLORS.length
                  ];
                const dash =
                  OBSERVABILITY_STROKE_PATTERNS[
                    index % OBSERVABILITY_STROKE_PATTERNS.length
                  ];
                return (
                  <Line
                    key={route}
                    type="monotone"
                    dataKey={route}
                    stroke={stroke}
                    strokeWidth={SERIES_STROKE_WIDTH}
                    strokeDasharray={dash || undefined}
                    dot={false}
                    isAnimationActive={false}
                  />
                );
              })}
            </LineChart>
          </ResponsiveContainer>
        </div>
        <figcaption className="mt-2 flex flex-wrap gap-2 text-xs text-muted-foreground">
          {routes.map((route, index) => {
            const stroke =
              OBSERVABILITY_SERIES_COLORS[
                index % OBSERVABILITY_SERIES_COLORS.length
              ];
            const dash =
              OBSERVABILITY_STROKE_PATTERNS[
                index % OBSERVABILITY_STROKE_PATTERNS.length
              ];
            return (
              <span key={route} className="inline-flex items-center gap-1">
                <LegendLineSwatch
                  color={stroke}
                  dash={dash}
                  testId={`request-rate-legend-swatch-${index}`}
                  width={SERIES_STROKE_WIDTH}
                />
                <code>{route}</code>
              </span>
            );
          })}
        </figcaption>
      </figure>
    </PanelShell>
  );
}
