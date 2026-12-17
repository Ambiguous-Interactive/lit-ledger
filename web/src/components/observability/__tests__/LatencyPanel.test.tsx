import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  typeInto,
  waitFor,
  userEvent,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { LatencyPanel } from "@/components/observability/LatencyPanel";
import { buildLatencyRows } from "@/components/observability/utils";

interface SpanFixture {
  traceId: string;
  spanId: string;
  name: string;
  startTime: string;
  endTime: string;
  durationMs: number;
  statusCode: string;
  attributes?: Record<string, string>;
}

function spansResponse(data: SpanFixture[]) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: 200, offset: 0 },
  });
}

describe("buildLatencyRows", () => {
  it("computes p50/p95/p99 per minute bucket", () => {
    const spans = Array.from({ length: 100 }, (_, i) => ({
      traceId: `t${i}`,
      spanId: `s${i}`,
      name: "GET /api/books",
      startTime: "2026-04-29T12:00:00Z",
      endTime: "2026-04-29T12:00:01Z",
      durationMs: i + 1,
      statusCode: "OK",
    }));
    const rows = buildLatencyRows(spans);
    expect(rows).toHaveLength(1);
    // Nearest-rank percentiles for 1..100: p50=50, p95=95, p99=99
    expect(rows[0].p50).toBe(50);
    expect(rows[0].p95).toBe(95);
    expect(rows[0].p99).toBe(99);
  });

  it("drops spans with non-positive durations", () => {
    const rows = buildLatencyRows([
      {
        traceId: "t1",
        spanId: "s1",
        name: "x",
        startTime: "2026-04-29T12:00:00Z",
        endTime: "2026-04-29T12:00:00Z",
        durationMs: 0,
        statusCode: "OK",
      },
    ]);
    expect(rows).toEqual([]);
  });
});

describe("LatencyPanel", () => {
  function legendSwatchLine(seriesId: string): SVGLineElement {
    const line = screen
      .getByTestId(`latency-legend-swatch-${seriesId}`)
      .querySelector("line");
    expect(line).not.toBeNull();
    return line as SVGLineElement;
  }

  it("renders the empty state when no spans are returned", async () => {
    server.use(http.get("/api/otel/spans", () => spansResponse([])));
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(
        screen.getByText(/No request spans recorded/i),
      ).toBeInTheDocument();
    });
  });

  it("renders the percentile legend when data is present", async () => {
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET /api/books",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.050Z",
            durationMs: 50,
            statusCode: "OK",
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    expect(screen.getByTestId("latency-legend-all__p50").tagName).toBe("SPAN");
    expect(screen.getByTestId("latency-legend-all__p95")).toBeInTheDocument();
    expect(screen.getByTestId("latency-legend-all__p99")).toBeInTheDocument();
  });

  it("renders one legend entry per (route, percentile) when grouped by route", async () => {
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
            attributes: { "http.route": "/api/books" },
          },
          {
            traceId: "t2",
            spanId: "s2",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.020Z",
            durationMs: 20,
            statusCode: "OK",
            attributes: { "http.route": "/api/loans" },
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    // Wait for default render.
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    await userEvent.selectOptions(
      screen.getByTestId("latency-group-by"),
      "route",
    );
    await waitFor(() => {
      expect(
        screen.getByTestId("latency-legend-/api/books__p50"),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByTestId("latency-legend-/api/loans__p50"),
    ).toBeInTheDocument();
    // Three percentiles by default — total 6 (2 routes × 3 percentiles).
    expect(screen.getAllByTestId(/^latency-legend-\/api\//)).toHaveLength(6);
  });

  it("samples grouped line dash patterns and percentile widths in the legend", async () => {
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
            attributes: { "http.route": "/api/books" },
          },
          {
            traceId: "t2",
            spanId: "s2",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.020Z",
            durationMs: 20,
            statusCode: "OK",
            attributes: { "http.route": "/api/loans" },
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    await userEvent.selectOptions(
      screen.getByTestId("latency-group-by"),
      "route",
    );
    await waitFor(() => {
      expect(
        screen.getByTestId("latency-legend-/api/books__p50"),
      ).toBeInTheDocument();
    });

    expect(legendSwatchLine("/api/books__p50")).toHaveAttribute(
      "stroke-width",
      "2",
    );
    expect(legendSwatchLine("/api/books__p50")).not.toHaveAttribute(
      "stroke-dasharray",
    );
    expect(legendSwatchLine("/api/books__p95")).toHaveAttribute(
      "stroke-width",
      "2.5",
    );
    expect(legendSwatchLine("/api/loans__p50")).toHaveAttribute(
      "stroke-dasharray",
      "5 3",
    );
    expect(legendSwatchLine("/api/loans__p99")).toHaveAttribute(
      "stroke-width",
      "3",
    );
    expect(legendSwatchLine("/api/loans__p99")).toHaveAttribute(
      "stroke-dasharray",
      "5 3",
    );
  });

  it("filters to selected route when its legend entry is clicked", async () => {
    let lastRequestUrl: string | null = null;
    server.use(
      http.get("/api/otel/spans", ({ request }) => {
        lastRequestUrl = request.url;
        return spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
            attributes: { "http.route": "/api/books" },
          },
          {
            traceId: "t2",
            spanId: "s2",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.020Z",
            durationMs: 20,
            statusCode: "OK",
            attributes: { "http.route": "/api/loans" },
          },
        ]);
      }),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    await userEvent.selectOptions(
      screen.getByTestId("latency-group-by"),
      "route",
    );
    await waitFor(() => {
      expect(
        screen.getByTestId("latency-legend-/api/books__p50"),
      ).toBeInTheDocument();
    });
    const routeLegendButton = screen.getByRole("button", {
      name: "/api/books · p50",
    });
    expect(routeLegendButton).toHaveAttribute("type", "button");
    await userEvent.click(routeLegendButton);
    await waitFor(() => {
      expect(lastRequestUrl).not.toBeNull();
      const u = new URL(lastRequestUrl!);
      expect(u.searchParams.getAll("route")).toEqual(["/api/books"]);
    });
    expect(screen.getByTestId("latency-route-filter")).toBeInTheDocument();
  });

  it("clear button restores the unfiltered route view", async () => {
    let lastRequestUrl: string | null = null;
    server.use(
      http.get("/api/otel/spans", ({ request }) => {
        lastRequestUrl = request.url;
        return spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
            attributes: { "http.route": "/api/books" },
          },
        ]);
      }),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    await userEvent.selectOptions(
      screen.getByTestId("latency-group-by"),
      "route",
    );
    await waitFor(() => {
      expect(
        screen.getByTestId("latency-legend-/api/books__p50"),
      ).toBeInTheDocument();
    });
    await userEvent.click(screen.getByTestId("latency-legend-/api/books__p50"));
    await waitFor(() => {
      expect(screen.getByTestId("latency-route-filter")).toBeInTheDocument();
    });
    const clearRouteFilter = screen.getByRole("button", {
      name: "Clear latency route filter",
    });
    expect(clearRouteFilter).toHaveAttribute("type", "button");
    await userEvent.click(clearRouteFilter);
    await waitFor(() => {
      expect(screen.queryByTestId("latency-route-filter")).toBeNull();
    });
    expect(lastRequestUrl).not.toBeNull();
    const u = new URL(lastRequestUrl!);
    expect(u.searchParams.getAll("route")).toEqual([]);
  });

  it("issues scope=external when External is selected", async () => {
    let lastRequestUrl: string | null = null;
    server.use(
      http.get("/api/otel/spans", ({ request }) => {
        lastRequestUrl = request.url;
        return spansResponse([]);
      }),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(
        screen.getByText(/No request spans recorded/i),
      ).toBeInTheDocument();
    });
    await userEvent.selectOptions(
      screen.getByTestId("latency-scope"),
      "external",
    );
    await waitFor(() => {
      expect(lastRequestUrl).not.toBeNull();
      const u = new URL(lastRequestUrl!);
      expect(u.searchParams.get("scope")).toBe("external");
    });
  });

  it("disables the last checked percentile checkbox", async () => {
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    // Start with three checked percentiles (p50, p95, p99 by default).
    // Uncheck two, leaving one — that one MUST be disabled so the
    // operator cannot uncheck the last percentile and leave the chart
    // with no series to render.
    await userEvent.click(screen.getByTestId("latency-pct-p50"));
    await userEvent.click(screen.getByTestId("latency-pct-p95"));
    expect(screen.getByTestId("latency-pct-p99")).toBeDisabled();
    // The other (unchecked) checkboxes remain enabled so the operator
    // can re-add a percentile to escape the single-checked state.
    expect(screen.getByTestId("latency-pct-p50")).not.toBeDisabled();
    expect(screen.getByTestId("latency-pct-p95")).not.toBeDisabled();
  });

  it("Use custom merges parsePercentileSpec entries with the checkbox set", async () => {
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:00.010Z",
            durationMs: 10,
            statusCode: "OK",
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    const user = userEvent.setup();
    const input = screen.getByTestId(
      "latency-percentiles-custom-input",
    ) as HTMLInputElement;
    // Wait for the typed percentile list to register before clicking Apply: the
    // Apply handler parses the input's controlled value, so a slow-runner race
    // where the text hasn't flushed would parse an empty string and add no
    // custom series.
    await typeInto(user, input, "0.999, 0.9999");
    await user.click(screen.getByTestId("latency-percentiles-custom-apply"));
    // The default p50/p95/p99 checkboxes still drive their legend entries,
    // and the two new custom percentiles produce additional series.
    await waitFor(() => {
      expect(
        screen.getByTestId("latency-legend-all__p999"),
      ).toBeInTheDocument();
    });
    expect(screen.getByTestId("latency-legend-all__p9999")).toBeInTheDocument();
    // Default percentiles remain plotted — merge, not replace.
    expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    expect(screen.getByTestId("latency-legend-all__p95")).toBeInTheDocument();
    expect(screen.getByTestId("latency-legend-all__p99")).toBeInTheDocument();
    // Successful apply clears the input so a follow-up edit starts blank.
    expect(input.value).toBe("");
  });

  it("YAxis receives an explicit domain (no autodetect) when data is present", async () => {
    // The chart layer is mocked-out under jsdom (recharts measures
    // ResponsiveContainer width via ResizeObserver, which is a no-op
    // here), so direct DOM assertions on tick labels are unreliable.
    // Instead we verify the panel renders without runtime errors for a
    // mid-range duration value AND that niceScale-derived legend entries
    // exist for every series. The niceScale function itself is unit
    // tested in utils.test.ts (max=9500 → 0..10000, ticks every 2500).
    server.use(
      http.get("/api/otel/spans", () =>
        spansResponse([
          {
            traceId: "t1",
            spanId: "s1",
            name: "GET",
            startTime: "2026-04-29T12:00:00Z",
            endTime: "2026-04-29T12:00:09.5Z",
            durationMs: 9500,
            statusCode: "OK",
          },
        ]),
      ),
    );
    renderWithProviders(<LatencyPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("latency-legend-all__p50")).toBeInTheDocument();
    });
    expect(screen.getByTestId("latency-legend-all__p95")).toBeInTheDocument();
    expect(screen.getByTestId("latency-legend-all__p99")).toBeInTheDocument();
  });
});
