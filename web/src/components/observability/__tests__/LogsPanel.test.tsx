import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { LogsPanel } from "@/components/observability/LogsPanel";
import { buildErrorBuckets } from "@/components/observability/utils";

interface LogFixture {
  timestamp: string;
  severity: string;
  body: string;
}

function logsResponse(data: LogFixture[]) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: 200, offset: 0 },
  });
}

describe("buildErrorBuckets", () => {
  it("counts records per minute bucket", () => {
    const buckets = buildErrorBuckets([
      { timestamp: "2026-04-29T12:00:01Z", severity: "ERROR", body: "a" },
      { timestamp: "2026-04-29T12:00:30Z", severity: "ERROR", body: "b" },
      { timestamp: "2026-04-29T12:01:30Z", severity: "ERROR", body: "c" },
    ]);
    expect(buckets).toHaveLength(2);
    expect(buckets[0].count).toBe(2);
    expect(buckets[1].count).toBe(1);
  });

  it("returns empty for an empty input", () => {
    expect(buildErrorBuckets([])).toEqual([]);
  });
});

describe("LogsPanel", () => {
  it("renders 4 severity checkboxes with WARN+ERROR checked by default", async () => {
    server.use(http.get("/api/otel/logs", () => logsResponse([])));
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("logs-sev-DEBUG")).toBeInTheDocument();
    });
    expect(screen.getByTestId("logs-sev-INFO")).toBeInTheDocument();
    expect(screen.getByTestId("logs-sev-WARN")).toBeInTheDocument();
    expect(screen.getByTestId("logs-sev-ERROR")).toBeInTheDocument();
    expect(screen.getByTestId("logs-sev-WARN")).toHaveAttribute(
      "data-state",
      "checked",
    );
    expect(screen.getByTestId("logs-sev-ERROR")).toHaveAttribute(
      "data-state",
      "checked",
    );
    expect(screen.getByTestId("logs-sev-DEBUG")).toHaveAttribute(
      "data-state",
      "unchecked",
    );
    expect(screen.getByTestId("logs-sev-INFO")).toHaveAttribute(
      "data-state",
      "unchecked",
    );
  });

  it("calls getLogs with multiple level params when WARN+ERROR are checked", async () => {
    let lastRequestUrl: string | null = null;
    server.use(
      http.get("/api/otel/logs", ({ request }) => {
        lastRequestUrl = request.url;
        return logsResponse([]);
      }),
    );
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(lastRequestUrl).not.toBeNull();
    });
    const u = new URL(lastRequestUrl!);
    expect(u.searchParams.getAll("level").sort()).toEqual(["ERROR", "WARN"]);
  });

  it("renders rows in the table when records are returned", async () => {
    server.use(
      http.get("/api/otel/logs", () =>
        logsResponse([
          {
            timestamp: "2026-04-29T12:00:00Z",
            severity: "ERROR",
            body: "boom: subsystem failed",
          },
          {
            timestamp: "2026-04-29T12:01:00Z",
            severity: "ERROR",
            body: "second failure",
          },
        ]),
      ),
    );
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(screen.getByText(/boom: subsystem failed/i)).toBeInTheDocument();
    });
    expect(
      screen.getByRole("table", { name: "Observability logs" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/second failure/i)).toBeInTheDocument();
  });

  it("shows the empty state when no severities are selected", async () => {
    server.use(http.get("/api/otel/logs", () => logsResponse([])));
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(screen.getByTestId("logs-sev-WARN")).toBeInTheDocument();
    });
    await userEvent.click(screen.getByTestId("logs-sev-WARN"));
    await userEvent.click(screen.getByTestId("logs-sev-ERROR"));
    await waitFor(() => {
      expect(
        screen.getAllByText(/Select at least one severity to view logs/i)
          .length,
      ).toBeGreaterThan(0);
    });
  });

  it("Load older is disabled until a full page is loaded", async () => {
    server.use(
      http.get("/api/otel/logs", () =>
        logsResponse([
          {
            timestamp: "2026-04-29T12:00:00Z",
            severity: "ERROR",
            body: "newer entry",
          },
        ]),
      ),
    );
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(screen.getByText(/newer entry/i)).toBeInTheDocument();
    });
    expect(screen.getByTestId("logs-load-older")).toBeDisabled();
  });

  it("Load older issues getLogs with the before cursor when more data exists", async () => {
    const PAGE_SIZE = 200;
    const initialPage: LogFixture[] = Array.from(
      { length: PAGE_SIZE },
      (_, i) => ({
        timestamp: new Date(
          Date.parse("2026-04-29T12:00:00Z") - i * 1000,
        ).toISOString(),
        severity: "ERROR",
        body: `entry ${i}`,
      }),
    );
    const requestUrls: string[] = [];
    server.use(
      http.get("/api/otel/logs", ({ request }) => {
        requestUrls.push(request.url);
        const url = new URL(request.url);
        if (url.searchParams.has("before")) {
          return logsResponse([
            {
              timestamp: "2026-04-29T10:00:00Z",
              severity: "ERROR",
              body: "older entry",
            },
          ]);
        }
        return logsResponse(initialPage);
      }),
    );
    renderWithProviders(<LogsPanel />);
    await waitFor(() => {
      expect(screen.getByText(/entry 0/)).toBeInTheDocument();
    });
    await waitFor(() => {
      expect(screen.getByTestId("logs-load-older")).not.toBeDisabled();
    });
    await userEvent.click(screen.getByTestId("logs-load-older"));
    await waitFor(() => {
      expect(screen.getByText(/older entry/)).toBeInTheDocument();
    });
    const olderUrl = requestUrls.find((u) => u.includes("before="));
    expect(olderUrl).toBeDefined();
    const parsed = new URL(olderUrl!);
    expect(parsed.searchParams.get("before")).toBeTruthy();
    // Default severities still apply when paging older.
    expect(parsed.searchParams.getAll("level").sort()).toEqual([
      "ERROR",
      "WARN",
    ]);
  });
});

describe("LogsPanel export menu", () => {
  let lastAnchor: HTMLAnchorElement | null = null;
  let createObjectURL: ReturnType<typeof vi.fn>;
  let revokeObjectURL: ReturnType<typeof vi.fn>;
  let originalCreateElement: typeof document.createElement;

  beforeEach(() => {
    lastAnchor = null;
    createObjectURL = vi.fn(() => "blob:fake-url");
    revokeObjectURL = vi.fn();
    vi.stubGlobal(
      "URL",
      Object.assign(URL, {
        createObjectURL,
        revokeObjectURL,
      }),
    );

    originalCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((
      tag: string,
      options?: ElementCreationOptions,
    ) => {
      const el = originalCreateElement(tag, options);
      if (tag === "a") {
        lastAnchor = el as HTMLAnchorElement;
        (el as HTMLAnchorElement).click = vi.fn();
      }
      return el;
    }) as typeof document.createElement);

    server.use(
      http.get("/api/otel/logs", () => logsResponse([])),
      http.get("/api/otel/logs/export", () => {
        return new HttpResponse("ts,severity,body\n", {
          status: 200,
          headers: { "Content-Type": "text/csv" },
        });
      }),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("shows three menu options when opened", async () => {
    renderWithProviders(<LogsPanel />);
    const trigger = await screen.findByTestId("observability-export-trigger");
    await userEvent.click(trigger);
    expect(
      await screen.findByTestId("observability-export-download-json"),
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("observability-export-download-csv"),
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("observability-export-copy-text"),
    ).toBeInTheDocument();
  });

  it("dismisses the export menu without blocking the outside click", async () => {
    const onOutsideClick = vi.fn();
    renderWithProviders(
      <>
        <LogsPanel />
        <button type="button" onClick={onOutsideClick}>
          Outside
        </button>
      </>,
    );
    const trigger = await screen.findByTestId("observability-export-trigger");
    await userEvent.click(trigger);
    expect(
      await screen.findByTestId("observability-export-download-json"),
    ).toHaveFocus();

    const outside = screen.getByRole("button", { name: "Outside" });
    await userEvent.click(outside);

    expect(screen.queryByTestId("observability-export-menu")).toBeNull();
    expect(onOutsideClick).toHaveBeenCalledOnce();
    expect(outside).toHaveFocus();
  });

  it("Download CSV uses the current severity set in the filename", async () => {
    renderWithProviders(<LogsPanel />);
    await userEvent.click(
      await screen.findByTestId("observability-export-trigger"),
    );
    await userEvent.click(
      screen.getByTestId("observability-export-download-csv"),
    );
    await waitFor(() => {
      expect(createObjectURL).toHaveBeenCalled();
    });
    expect(lastAnchor).not.toBeNull();
    const today = new Date().toISOString().slice(0, 10);
    expect(lastAnchor!.download).toBe(`logs-ERROR_WARN-${today}.csv`);
    expect(lastAnchor!.click).toHaveBeenCalledTimes(1);
  });

  it("export request carries the current severity set as repeatable level params", async () => {
    let exportUrl: string | null = null;
    server.use(
      http.get("/api/otel/logs/export", ({ request }) => {
        exportUrl = request.url;
        return new HttpResponse("ok", {
          status: 200,
          headers: { "Content-Type": "text/csv" },
        });
      }),
    );
    renderWithProviders(<LogsPanel />);
    await userEvent.click(
      await screen.findByTestId("observability-export-trigger"),
    );
    await userEvent.click(
      screen.getByTestId("observability-export-download-csv"),
    );
    await waitFor(() => {
      expect(exportUrl).not.toBeNull();
    });
    const u = new URL(exportUrl!);
    expect(u.searchParams.getAll("level").sort()).toEqual(["ERROR", "WARN"]);
  });

  it("Copy as text writes the response body to navigator.clipboard", async () => {
    server.use(
      http.get("/api/otel/logs/export", () => {
        return new HttpResponse(`[2026-04-29T12:00:00Z] ERROR msg="boom"`, {
          status: 200,
          headers: { "Content-Type": "text/plain" },
        });
      }),
    );
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });

    renderWithProviders(<LogsPanel />);
    await userEvent.click(
      await screen.findByTestId("observability-export-trigger"),
    );
    await userEvent.click(screen.getByTestId("observability-export-copy-text"));
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(
        `[2026-04-29T12:00:00Z] ERROR msg="boom"`,
      );
    });
  });
});
