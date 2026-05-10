/**
 * Pure helpers shared by the observability panels. Kept in a non-component
 * module so React Fast Refresh can stay happy (`react-refresh/only-export-components`).
 *
 * The pure-render rule (`react-hooks/purity`) also forbids reading
 * `Date.now()` during render. Components that need a "now" timestamp
 * should call [makeNowSince] inside `useState` (lazy initializer) so the
 * read happens once at mount.
 */
import type { LogDTO, MetricPointDTO, SpanDTO } from "@/lib/observability-api";

/**
 * Returns the ISO timestamp `lookbackMs` milliseconds before "now". Call
 * inside a `useState` lazy initializer — this is a pure function from the
 * observed wallclock at call time, but the wallclock itself is impure, so
 * the React purity lint requires the call to live outside the render path.
 */
export function makeNowSince(lookbackMs: number): string {
  return new Date(Date.now() - lookbackMs).toISOString();
}

export function bucketMinute(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  date.setSeconds(0, 0);
  return date.toISOString();
}

export function bucketLabel(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

/** Nearest-rank percentile. `samples` MUST be pre-sorted ascending. */
export function percentile(sortedSamples: number[], p: number): number {
  if (sortedSamples.length === 0) return 0;
  const rank = Math.max(
    1,
    Math.min(sortedSamples.length, Math.ceil(p * sortedSamples.length)),
  );
  return sortedSamples[rank - 1];
}

interface RouteSeries {
  bucket: string;
  [route: string]: number | string;
}

/**
 * Convert raw counter samples into per-route delta rows keyed by 1-minute
 * bucket. Routes with a single sample contribute zero (a delta needs two
 * points) so they don't pollute the chart with phantom spikes.
 */
export function buildSeries(points: MetricPointDTO[]): {
  rows: RouteSeries[];
  routes: string[];
} {
  if (points.length === 0) return { rows: [], routes: [] };

  const perRoute = new Map<string, MetricPointDTO[]>();
  for (const p of points) {
    const route = p.attributes?.["http.route"] ?? "unknown";
    let arr = perRoute.get(route);
    if (!arr) {
      arr = [];
      perRoute.set(route, arr);
    }
    arr.push(p);
  }
  const buckets = new Map<string, RouteSeries>();
  const routes: string[] = [];
  for (const [route, samples] of perRoute) {
    routes.push(route);
    samples.sort(
      (a, b) =>
        new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime(),
    );
    let prev = samples[0].value;
    for (let i = 1; i < samples.length; i += 1) {
      const sample = samples[i];
      const bucket = bucketMinute(sample.timestamp);
      const delta = Math.max(0, sample.value - prev);
      prev = sample.value;
      let row = buckets.get(bucket);
      if (!row) {
        row = { bucket };
        buckets.set(bucket, row);
      }
      row[route] = ((row[route] as number | undefined) ?? 0) + delta;
    }
  }
  const sortedBuckets = [...buckets.keys()].sort();
  const rows = sortedBuckets.map((bucket) => {
    const row = buckets.get(bucket) ?? { bucket };
    for (const route of routes) {
      if (typeof row[route] !== "number") {
        row[route] = 0;
      }
    }
    return row;
  });
  routes.sort();
  return { rows, routes };
}

interface LatencyRow {
  bucket: string;
  p50: number;
  p95: number;
  p99: number;
}

/**
 * Generic latency row keyed by `${bucket}` plus `${group}__${pLabel}`
 * numeric values for each (group, percentile) pair. The bucket field is
 * always a string (`bucketMinute` ISO); every other field is numeric.
 */
export interface GroupedLatencyRow {
  bucket: string;
  [series: string]: number | string;
}

/**
 * Format a percentile value (0..1) into the canonical series-key suffix.
 * 0.5 -> "p50", 0.95 -> "p95", 0.999 -> "p999". The leading "p" makes the
 * string a valid CSS identifier and recharts dataKey lookup never tries
 * to parse it as a number.
 */
export function percentileLabel(p: number): string {
  // Strip trailing zeros after the integer percent value while keeping
  // sub-percent precision (p999 for 0.999, p995 for 0.995, etc.). The
  // multiplier is 100 so 0.5 → 50, 0.999 → 99.9.
  const pct = p * 100;
  const rounded = Number(pct.toFixed(2));
  const str = Number.isInteger(rounded)
    ? String(rounded)
    : String(rounded).replace(".", "");
  return `p${str}`;
}

/**
 * Group spans into 1-minute buckets and compute the requested percentiles
 * of `durationMs` within each bucket, optionally split by `groupBy`.
 *
 * Returned rows are keyed by `${bucket}` plus `${group}__${pLabel}` for
 * each (group, percentile) pair so the recharts <Line dataKey="…"/> path
 * can plot multiple series side by side. When `groupBy` is null/omitted,
 * the result has a single synthetic group named `"all"`.
 */
export function buildLatencyRowsByGroup(
  spans: SpanDTO[],
  opts: {
    groupBy?: "route" | "provider" | null;
    percentiles?: number[];
  } = {},
): { rows: GroupedLatencyRow[]; groups: string[] } {
  const percentiles =
    opts.percentiles && opts.percentiles.length > 0
      ? opts.percentiles
      : [0.5, 0.95, 0.99];
  const groupBy = opts.groupBy ?? null;
  if (spans.length === 0) return { rows: [], groups: [] };
  // bucket -> group -> samples[]
  const buckets = new Map<string, Map<string, number[]>>();
  const groupSet = new Set<string>();
  for (const s of spans) {
    if (!Number.isFinite(s.durationMs) || s.durationMs <= 0) continue;
    let group: string;
    if (groupBy === "route") {
      group = s.attributes?.["http.route"] ?? "unknown";
    } else if (groupBy === "provider") {
      group = s.attributes?.["provider"] ?? "unknown";
    } else {
      group = "all";
    }
    groupSet.add(group);
    const bucket = bucketMinute(s.startTime);
    let perGroup = buckets.get(bucket);
    if (!perGroup) {
      perGroup = new Map();
      buckets.set(bucket, perGroup);
    }
    let samples = perGroup.get(group);
    if (!samples) {
      samples = [];
      perGroup.set(group, samples);
    }
    samples.push(s.durationMs);
  }
  const groups = [...groupSet].sort();
  const sortedBuckets = [...buckets.keys()].sort();
  const rows: GroupedLatencyRow[] = sortedBuckets.map((bucket) => {
    const row: GroupedLatencyRow = { bucket };
    const perGroup = buckets.get(bucket);
    if (!perGroup) return row;
    for (const group of groups) {
      const samples = (perGroup.get(group) ?? []).slice().sort((a, b) => a - b);
      for (const p of percentiles) {
        const key = `${group}__${percentileLabel(p)}`;
        row[key] = percentile(samples, p);
      }
    }
    return row;
  });
  return { rows, groups };
}

/**
 * Group spans into 1-minute buckets and compute p50/p95/p99 of `durationMs`
 * within each bucket. Spans without a positive duration are dropped.
 *
 * Thin shim over [buildLatencyRowsByGroup] kept for backward compatibility.
 * New callers should use the grouped variant directly so they can opt into
 * route/provider drill-down without re-shaping rows in the panel.
 */
export function buildLatencyRows(spans: SpanDTO[]): LatencyRow[] {
  const { rows } = buildLatencyRowsByGroup(spans, {
    groupBy: null,
    percentiles: [0.5, 0.95, 0.99],
  });
  return rows.map((row) => ({
    bucket: row.bucket,
    p50: (row["all__p50"] as number | undefined) ?? 0,
    p95: (row["all__p95"] as number | undefined) ?? 0,
    p99: (row["all__p99"] as number | undefined) ?? 0,
  }));
}

/**
 * Pick a "nice" Y-axis domain + tick set for the given max value.
 *
 * Algorithm: pick the smallest of {1, 2.5, 5, 10} × 10^k that is ≥
 * `maxValue` (rounding up to the next nice multiple). This gives an axis
 * that always covers the data with a small (typically 0–25%) implicit
 * headroom. Returns five evenly-spaced ticks from 0 to the snapped
 * domainMax (inclusive). For an empty/zero series a sensible 0..1
 * ladder is used so recharts never receives a `[0]`-only tick array.
 */
export function niceScale(maxValue: number): {
  domainMax: number;
  ticks: number[];
} {
  if (!Number.isFinite(maxValue) || maxValue <= 0) {
    return { domainMax: 1, ticks: [0, 0.25, 0.5, 0.75, 1] };
  }
  const magnitude = Math.pow(10, Math.floor(Math.log10(maxValue)));
  const normalized = maxValue / magnitude;
  // Pick the smallest "nice" multiplier that covers the data. The
  // multipliers are chosen so the resulting tick step (domainMax / 4)
  // is itself a clean number for the typical 5-tick layout.
  let nice: number;
  if (normalized <= 1) nice = 1;
  else if (normalized <= 2) nice = 2;
  else if (normalized <= 4) nice = 4;
  else if (normalized <= 5) nice = 5;
  else if (normalized <= 8) nice = 8;
  else nice = 10;
  const domainMax = nice * magnitude;
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((t) => {
    const value = t * domainMax;
    // Avoid floating point dust like 2500.0000004 — round to a sane
    // precision relative to the magnitude. Ticks at 0 stay 0.
    if (value === 0) return 0;
    const precision = Math.max(0, -Math.floor(Math.log10(value)) + 4);
    return Number(value.toFixed(precision));
  });
  return { domainMax, ticks };
}

/**
 * Parse a comma-separated list of percentile floats (each in (0, 1]).
 * Drops invalid (NaN, out of range) entries silently and returns the
 * survivors sorted ascending, deduped. 1.0 itself is allowed; 0 is
 * dropped because the 0th percentile is meaningless. Empty/all-invalid
 * input returns `[]`.
 */
export function parsePercentileSpec(value: string): number[] {
  if (!value) return [];
  const out = new Set<number>();
  for (const raw of value.split(",")) {
    const trimmed = raw.trim();
    if (!trimmed) continue;
    const num = Number(trimmed);
    if (!Number.isFinite(num)) continue;
    if (num <= 0 || num > 1) continue;
    out.add(num);
  }
  return [...out].sort((a, b) => a - b);
}

/**
 * Read severity values from a comma-separated string or `URLSearchParams`
 * (one `level=…` per severity). Returns an upper-cased Set so callers can
 * test membership without further normalization.
 */
export function parseSeveritySet(input: string | URLSearchParams): Set<string> {
  const out = new Set<string>();
  if (typeof input === "string") {
    for (const raw of input.split(",")) {
      const v = raw.trim();
      if (v) out.add(v.toUpperCase());
    }
    return out;
  }
  for (const v of input.getAll("level")) {
    const trimmed = v.trim();
    if (trimmed) out.add(trimmed.toUpperCase());
  }
  return out;
}

/**
 * Convert a severity Set into URL search params with one `level=` per
 * item, emitted in stable alphabetical order so two identical sets
 * produce identical URLs (deep-link friendly).
 */
export function severitySetToParams(set: Set<string>): URLSearchParams {
  const params = new URLSearchParams();
  for (const v of [...set].sort()) {
    params.append("level", v);
  }
  return params;
}

interface ErrorBucket {
  bucket: string;
  count: number;
}

/** Group ERROR records into 1-minute buckets. */
export function buildErrorBuckets(records: LogDTO[]): ErrorBucket[] {
  if (records.length === 0) return [];
  const counts = new Map<string, number>();
  for (const r of records) {
    const bucket = bucketMinute(r.timestamp);
    counts.set(bucket, (counts.get(bucket) ?? 0) + 1);
  }
  return [...counts.keys()]
    .sort()
    .map((bucket) => ({ bucket, count: counts.get(bucket) ?? 0 }));
}
