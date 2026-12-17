import { describe, expect, it } from "vitest";

import {
  buildLatencyRowsByGroup,
  niceScale,
  parsePercentileSpec,
  parseSeveritySet,
  percentileLabel,
  severitySetToParams,
} from "@/components/observability/utils";

describe("niceScale", () => {
  it("snaps a max value of 9500 to ticks every 2500ms", () => {
    const { domainMax, ticks } = niceScale(9500);
    expect(domainMax).toBe(10000);
    expect(ticks).toEqual([0, 2500, 5000, 7500, 10000]);
  });

  it("returns a 0..1 fallback when the max is 0", () => {
    const { domainMax, ticks } = niceScale(0);
    expect(domainMax).toBe(1);
    expect(ticks).toEqual([0, 0.25, 0.5, 0.75, 1]);
  });

  it("produces nicely-rounded ticks for a 50ms max", () => {
    const { domainMax, ticks } = niceScale(50);
    expect(domainMax).toBeGreaterThanOrEqual(50);
    // domainMax is one of {50, 100, …}; ticks must include 0 and domainMax
    // and have exactly 5 elements.
    expect(ticks.length).toBe(5);
    expect(ticks[0]).toBe(0);
    expect(ticks[ticks.length - 1]).toBe(domainMax);
  });

  it("handles a tiny sub-millisecond range without dust", () => {
    const { domainMax, ticks } = niceScale(0.04);
    expect(domainMax).toBeGreaterThan(0);
    expect(ticks.length).toBe(5);
    // No NaNs, no Infinities.
    for (const t of ticks) {
      expect(Number.isFinite(t)).toBe(true);
    }
  });
});

describe("parsePercentileSpec", () => {
  it("parses a comma-separated list, sorting ascending", () => {
    expect(parsePercentileSpec("0.99, 0.5, 0.95")).toEqual([0.5, 0.95, 0.99]);
  });

  it("drops invalid and out-of-range values", () => {
    expect(parsePercentileSpec("0, -1, 0.5, 2, NaN, 0.95")).toEqual([
      0.5, 0.95,
    ]);
  });

  it("returns an empty array for empty input", () => {
    expect(parsePercentileSpec("")).toEqual([]);
    expect(parsePercentileSpec(",, ,")).toEqual([]);
  });

  it("allows 1.0 but drops 0", () => {
    expect(parsePercentileSpec("0,1")).toEqual([1]);
  });
});

describe("parseSeveritySet", () => {
  it("uppercases and dedupes a comma-separated string", () => {
    const set = parseSeveritySet("error, warn, error");
    expect([...set].sort()).toEqual(["ERROR", "WARN"]);
  });

  it("reads repeatable level= params from URLSearchParams", () => {
    const params = new URLSearchParams("level=info&level=DEBUG&level=info");
    const set = parseSeveritySet(params);
    expect([...set].sort()).toEqual(["DEBUG", "INFO"]);
  });

  it("returns an empty set for empty input", () => {
    expect(parseSeveritySet("").size).toBe(0);
    expect(parseSeveritySet(new URLSearchParams()).size).toBe(0);
  });
});

describe("severitySetToParams", () => {
  it("emits one level= per entry in alphabetical order", () => {
    const params = severitySetToParams(new Set(["ERROR", "INFO", "DEBUG"]));
    expect(params.toString()).toBe("level=DEBUG&level=ERROR&level=INFO");
  });

  it("returns an empty params object for an empty set", () => {
    expect(severitySetToParams(new Set()).toString()).toBe("");
  });

  it("is deterministic across set construction order", () => {
    const a = severitySetToParams(new Set(["WARN", "ERROR"]));
    const b = severitySetToParams(new Set(["ERROR", "WARN"]));
    expect(a.toString()).toBe(b.toString());
  });
});

describe("buildLatencyRowsByGroup", () => {
  it("returns a single 'all' group when groupBy is null", () => {
    const spans = Array.from({ length: 100 }, (_, i) => ({
      traceId: `t${i}`,
      spanId: `s${i}`,
      name: "GET /api/books",
      startTime: "2026-04-29T12:00:00Z",
      endTime: "2026-04-29T12:00:01Z",
      durationMs: i + 1,
      statusCode: "OK",
    }));
    const { rows, groups } = buildLatencyRowsByGroup(spans, {
      groupBy: null,
      percentiles: [0.5, 0.95, 0.99],
    });
    expect(groups).toEqual(["all"]);
    expect(rows).toHaveLength(1);
    expect(rows[0]["all__p50"]).toBe(50);
    expect(rows[0]["all__p95"]).toBe(95);
    expect(rows[0]["all__p99"]).toBe(99);
  });

  it("splits rows by route when groupBy='route'", () => {
    const make = (route: string, dur: number, idx: number) => ({
      traceId: `t${idx}`,
      spanId: `s${idx}`,
      name: "GET",
      startTime: "2026-04-29T12:00:00Z",
      endTime: "2026-04-29T12:00:00Z",
      durationMs: dur,
      statusCode: "OK",
      attributes: { "http.route": route },
    });
    const spans = [
      make("/api/books", 10, 1),
      make("/api/books", 20, 2),
      make("/api/loans", 100, 3),
      make("/api/loans", 200, 4),
    ];
    const { rows, groups } = buildLatencyRowsByGroup(spans, {
      groupBy: "route",
      percentiles: [0.5],
    });
    expect(groups.sort()).toEqual(["/api/books", "/api/loans"]);
    expect(rows).toHaveLength(1);
    expect(rows[0]["/api/books__p50"]).toBe(10);
    expect(rows[0]["/api/loans__p50"]).toBe(100);
  });

  it("splits rows by provider when groupBy='provider'", () => {
    const make = (provider: string, dur: number, idx: number) => ({
      traceId: `t${idx}`,
      spanId: `s${idx}`,
      name: "outbound",
      startTime: "2026-04-29T12:00:00Z",
      endTime: "2026-04-29T12:00:00Z",
      durationMs: dur,
      statusCode: "OK",
      attributes: { provider },
    });
    const spans = [
      make("tastedive", 30, 1),
      make("tastedive", 50, 2),
      make("ollama", 5, 3),
      make("ollama", 7, 4),
    ];
    const { rows, groups } = buildLatencyRowsByGroup(spans, {
      groupBy: "provider",
      percentiles: [0.95],
    });
    expect(groups.sort()).toEqual(["ollama", "tastedive"]);
    expect(rows).toHaveLength(1);
    expect(rows[0]["ollama__p95"]).toBe(7);
    expect(rows[0]["tastedive__p95"]).toBe(50);
  });

  it("returns empty rows + groups for empty input", () => {
    expect(buildLatencyRowsByGroup([])).toEqual({ rows: [], groups: [] });
  });
});

describe("percentileLabel", () => {
  it("formats integers without decimals", () => {
    expect(percentileLabel(0.5)).toBe("p50");
    expect(percentileLabel(0.95)).toBe("p95");
    expect(percentileLabel(1)).toBe("p100");
  });

  it("retains sub-percent precision", () => {
    expect(percentileLabel(0.999)).toBe("p999");
  });
});
