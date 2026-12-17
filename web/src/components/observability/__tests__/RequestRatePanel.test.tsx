import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { RequestRatePanel } from "@/components/observability/RequestRatePanel";
import { buildSeries } from "@/components/observability/utils";

function metricsResponse(
  data: Array<{
    name: string;
    timestamp: string;
    value: number;
    attributes?: Record<string, string>;
  }>,
) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: 200, offset: 0 },
  });
}

describe("buildSeries", () => {
  it("derives per-route deltas across 1-minute buckets", () => {
    const points = [
      {
        name: "http.server.requests",
        timestamp: "2026-04-29T12:00:00Z",
        value: 0,
        attributes: { "http.route": "/api/books" },
      },
      {
        name: "http.server.requests",
        timestamp: "2026-04-29T12:00:30Z",
        value: 5,
        attributes: { "http.route": "/api/books" },
      },
      {
        name: "http.server.requests",
        timestamp: "2026-04-29T12:01:30Z",
        value: 8,
        attributes: { "http.route": "/api/books" },
      },
    ];
    const { rows, routes } = buildSeries(points);
    expect(routes).toEqual(["/api/books"]);
    expect(rows).toHaveLength(2);
    expect(rows[0]["/api/books"]).toBe(5);
    expect(rows[1]["/api/books"]).toBe(3);
  });

  it("returns empty for an empty input", () => {
    const result = buildSeries([]);
    expect(result.rows).toEqual([]);
    expect(result.routes).toEqual([]);
  });

  it("treats missing http.route attribute as 'unknown'", () => {
    const points = [
      {
        name: "http.server.requests",
        timestamp: "2026-04-29T12:00:00Z",
        value: 0,
      },
      {
        name: "http.server.requests",
        timestamp: "2026-04-29T12:00:45Z",
        value: 7,
      },
    ];
    const { routes } = buildSeries(points);
    expect(routes).toEqual(["unknown"]);
  });
});

describe("RequestRatePanel", () => {
  function legendSwatchLine(index: number): SVGLineElement {
    const line = screen
      .getByTestId(`request-rate-legend-swatch-${index}`)
      .querySelector("line");
    expect(line).not.toBeNull();
    return line as SVGLineElement;
  }

  it("renders the empty state when no metrics are returned", async () => {
    server.use(http.get("/api/otel/metrics", () => metricsResponse([])));
    renderWithProviders(<RequestRatePanel />);
    await waitFor(() => {
      expect(screen.getByText(/No HTTP traffic recorded/i)).toBeInTheDocument();
    });
  });

  it("renders the chart legend with one entry per route", async () => {
    server.use(
      http.get("/api/otel/metrics", () =>
        metricsResponse([
          {
            name: "http.server.requests",
            timestamp: "2026-04-29T12:00:00Z",
            value: 0,
            attributes: { "http.route": "/api/books" },
          },
          {
            name: "http.server.requests",
            timestamp: "2026-04-29T12:01:00Z",
            value: 3,
            attributes: { "http.route": "/api/books" },
          },
        ]),
      ),
    );
    const { container } = renderWithProviders(<RequestRatePanel />);
    await waitFor(() => {
      expect(
        container.querySelector('[data-testid="observability-request-rate"]'),
      ).toBeInTheDocument();
    });
    await waitFor(() => {
      expect(screen.getByText("/api/books")).toBeInTheDocument();
    });
  });

  it("gives repeated route series a non-color legend cue", async () => {
    const routes = [
      "/api/books",
      "/api/loans",
      "/api/auth/me",
      "/api/activity",
      "/api/settings",
      "/api/search",
      "/api/imports",
    ];
    server.use(
      http.get("/api/otel/metrics", () =>
        metricsResponse(
          routes.flatMap((route, index) => [
            {
              name: "http.server.requests",
              timestamp: "2026-04-29T12:00:00Z",
              value: 0,
              attributes: { "http.route": route },
            },
            {
              name: "http.server.requests",
              timestamp: "2026-04-29T12:01:00Z",
              value: index + 1,
              attributes: { "http.route": route },
            },
          ]),
        ),
      ),
    );

    renderWithProviders(<RequestRatePanel />);

    await waitFor(() => {
      expect(screen.getByText("/api/books")).toBeInTheDocument();
      expect(screen.getByText("/api/imports")).toBeInTheDocument();
    });

    expect(legendSwatchLine(0)).toHaveAttribute("stroke-width", "2");
    expect(legendSwatchLine(0)).not.toHaveAttribute("stroke-dasharray");
    expect(legendSwatchLine(1)).toHaveAttribute("stroke-width", "2");
    expect(legendSwatchLine(1)).toHaveAttribute("stroke-dasharray", "5 3");
    expect(legendSwatchLine(6)).toHaveAttribute("stroke-width", "2");
    expect(legendSwatchLine(6)).toHaveAttribute("stroke-dasharray", "12 2 4 2");
  });

  it("surfaces the error state when the endpoint fails", async () => {
    server.use(
      http.get("/api/otel/metrics", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<RequestRatePanel />);
    await waitFor(() => {
      expect(screen.getByText(/Retry/i)).toBeInTheDocument();
    });
  });
});
