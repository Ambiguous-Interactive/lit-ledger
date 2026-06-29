/**
 * ActivityDetail page tests — pins the route shape, the OTel filter
 * params, the tab UX, and the polling contract.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse, type JsonBodyType } from "msw";

import {
  act,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { expectAriaReferencesToExist } from "@/test/dom-assertions";
import { server } from "@/test/msw-server";
import ActivityDetail from "@/pages/ActivityDetail";

interface CapturedRequest {
  url: string;
  searchParams: URLSearchParams;
}

function captureGetRequests(
  path: string,
  body: JsonBodyType,
): CapturedRequest[] {
  const captured: CapturedRequest[] = [];
  server.use(
    http.get(path, ({ request }) => {
      const url = new URL(request.url);
      captured.push({ url: request.url, searchParams: url.searchParams });
      return HttpResponse.json(body);
    }),
  );
  return captured;
}

describe("ActivityDetail page", () => {
  it("renders inside the production page shell", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "calibre_sync",
              id: "7",
              title: "Calibre sync: Primary",
              status: "running",
              progress: 0.25,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        }),
      ),
    );

    const { container } = renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/calibre_sync/7"],
      routePath: "/activity/:kind/:id",
    });

    const shell = await screen.findByTestId("activity-detail-page");
    expect(shell).toHaveAttribute("data-page-shell", "activity-detail");
    expect(
      container.querySelector('[data-page-header="activity-detail"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Activity drill-down")).toHaveClass("ll-eyebrow");
    expect(screen.getByTestId("activity-detail-title")).toHaveClass("ll-serif");
    expect(
      screen.getByRole("link", { name: /back to activity list/i }),
    ).toHaveAttribute("href", "/activity");
  });

  it("issues all three OTel fetches with the correct activity filter", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "42",
              title: "Enrichment job #42",
              status: "running",
              progress: 0.5,
              startedAt: "2026-04-29T00:00:00Z",
              detail: { jobId: 42 },
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );
    const logsCapture = captureGetRequests("/api/otel/logs", {
      data: [],
      meta: { total: 0, limit: 200, offset: 0 },
    });
    const spansCapture = captureGetRequests("/api/otel/spans", {
      data: [],
      meta: { total: 0, limit: 200, offset: 0 },
    });
    const eventsCapture = captureGetRequests("/api/otel/events", {
      data: [],
      meta: { total: 0, limit: 200, offset: 0 },
    });

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/enrichment_job/42"],
      routePath: "/activity/:kind/:id",
    });

    // Logs is the default tab — wait for the first log fetch.
    await waitFor(() => {
      expect(logsCapture.length).toBeGreaterThan(0);
    });
    expectAriaReferencesToExist();
    expect(spansCapture).toHaveLength(0);
    expect(eventsCapture).toHaveLength(0);

    expect(logsCapture[0].searchParams.get("activityKind")).toBe(
      "enrichment_job",
    );
    expect(logsCapture[0].searchParams.get("activityId")).toBe("42");

    // Switch to Spans — this triggers the spans fetch.
    const user = userEvent.setup();
    await user.click(screen.getByTestId("activity-detail-tab-spans"));
    await waitFor(() => {
      expect(spansCapture.length).toBeGreaterThan(0);
    });
    expectAriaReferencesToExist();
    expect(spansCapture[0].searchParams.get("activityKind")).toBe(
      "enrichment_job",
    );
    expect(spansCapture[0].searchParams.get("activityId")).toBe("42");
    expect(eventsCapture).toHaveLength(0);

    // Switch to Events.
    await user.click(screen.getByTestId("activity-detail-tab-events"));
    await waitFor(() => {
      expect(eventsCapture.length).toBeGreaterThan(0);
    });
    expectAriaReferencesToExist();
    expect(eventsCapture[0].searchParams.get("activityKind")).toBe(
      "enrichment_job",
    );
    expect(eventsCapture[0].searchParams.get("activityId")).toBe("42");
  });

  it("renders the resolved activity title in the header", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "calibre_sync",
              id: "7",
              title: "Calibre sync: Primary",
              status: "running",
              progress: 0.25,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/calibre_sync/7"],
      routePath: "/activity/:kind/:id",
    });

    await waitFor(() => {
      expect(screen.getByTestId("activity-detail-title")).toHaveTextContent(
        "Calibre sync: Primary",
      );
    });
    expect(screen.getByTestId("activity-detail-status")).toHaveTextContent(
      "running",
    );
  });

  it("renders malformed activity progress with indeterminate semantics", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "calibre_sync",
              id: "7",
              title: "Calibre sync: Primary",
              status: "running",
              progress: null,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/calibre_sync/7"],
      routePath: "/activity/:kind/:id",
    });

    const progress = await screen.findByTestId("activity-detail-progress");
    expect(progress).toHaveAccessibleName("Calibre sync: Primary progress");
    expect(progress).not.toHaveAttribute("aria-valuenow");
    expect(progress).toHaveAttribute("aria-valuemin", "0");
    expect(progress).toHaveAttribute("aria-valuemax", "100");
  });

  it("falls back to a synthetic title when the activity is unknown", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/mega_backup/99"],
      routePath: "/activity/:kind/:id",
    });

    await waitFor(() => {
      expect(screen.getByTestId("activity-detail-title")).toHaveTextContent(
        "mega_backup #99",
      );
    });
  });

  it("renders the empty state when no logs match the activity filter", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "1",
              title: "Job #1",
              status: "running",
              progress: 0,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/enrichment_job/1"],
      routePath: "/activity/:kind/:id",
    });

    await waitFor(() => {
      expect(
        screen.getByTestId("activity-detail-logs-empty"),
      ).toBeInTheDocument();
    });
    expect(
      screen
        .getByTestId("activity-detail-logs-empty")
        .querySelector('[data-empty-state="true"]'),
    ).toBeInTheDocument();
  });

  it("renders a named busy loading status while logs are in flight", async () => {
    let resolveLogs: ((value: Response) => void) | undefined;
    const pendingLogs = new Promise<Response>((resolve) => {
      resolveLogs = resolve;
    });
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "1",
              title: "Job #1",
              status: "running",
              progress: 0,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", async () => {
        await pendingLogs;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        });
      }),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/enrichment_job/1"],
      routePath: "/activity/:kind/:id",
    });

    const loading = await screen.findByTestId("activity-detail-logs-loading");
    expect(loading).toHaveAttribute("role", "status");
    expect(loading).toHaveAttribute("aria-live", "polite");
    expect(loading).toHaveAttribute("aria-busy", "true");
    expect(loading).toHaveTextContent("Loading logs");

    resolveLogs?.(
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 200, offset: 0 },
      }),
    );
    await waitFor(() => {
      expect(screen.queryByTestId("activity-detail-logs-loading")).toBeNull();
    });
  });

  it("renders a shared retry error state when logs fail", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "1",
              title: "Job #1",
              status: "running",
              progress: 0,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { code: 500, message: "logs exploded" } },
            { status: 500 },
          );
        }
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 200, offset: 0 },
        });
      }),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/enrichment_job/1"],
      routePath: "/activity/:kind/:id",
    });

    const error = await screen.findByTestId("activity-detail-logs-error");
    expect(error).toHaveAttribute("role", "alert");
    expect(
      error.querySelector('[data-error-state="true"]'),
    ).toBeInTheDocument();
    expect(error.querySelector('[data-error-state="true"]')).toHaveAttribute(
      "data-compact",
      "true",
    );
    expect(screen.getByText(/logs exploded/)).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => {
      expect(attempts).toBeGreaterThan(1);
    });
    await waitFor(() => {
      expect(
        screen.getByTestId("activity-detail-logs-empty"),
      ).toBeInTheDocument();
    });
  });

  it("renders named signal tables when the API returns matches", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "1",
              title: "Job #1",
              status: "running",
              progress: 0,
              startedAt: "2026-04-29T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/otel/logs", () =>
        HttpResponse.json({
          data: [
            {
              timestamp: "2026-04-29T00:00:01Z",
              severity: "INFO",
              body: "starting work",
              attributes: {
                "lit_ledger.activity.kind": "enrichment_job",
                "lit_ledger.activity.id": "1",
              },
            },
          ],
          meta: { total: 1, limit: 200, offset: 0 },
        }),
      ),
      http.get("/api/otel/spans", () =>
        HttpResponse.json({
          data: [
            {
              traceId: "trace-1",
              spanId: "span-1",
              name: "apply metadata",
              startTime: "2026-04-29T00:00:02Z",
              endTime: "2026-04-29T00:00:03Z",
              durationMs: 123.4,
              statusCode: "OK",
              attributes: {
                "lit_ledger.activity.kind": "enrichment_job",
                "lit_ledger.activity.id": "1",
              },
            },
          ],
          meta: { total: 1, limit: 200, offset: 0 },
        }),
      ),
      http.get("/api/otel/events", () =>
        HttpResponse.json({
          data: [
            {
              timestamp: "2026-04-29T00:00:04Z",
              topic: "jobs",
              action: "updated",
              resourceType: "enrichment_job",
              resourceId: "1",
              sequence: 17,
              attributes: {
                "lit_ledger.activity.kind": "enrichment_job",
                "lit_ledger.activity.id": "1",
              },
            },
          ],
          meta: { total: 1, limit: 200, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ActivityDetail />, {
      initialEntries: ["/activity/enrichment_job/1"],
      routePath: "/activity/:kind/:id",
    });

    await waitFor(() => {
      expect(screen.getAllByTestId("activity-detail-log-row")).toHaveLength(1);
    });
    expect(
      screen.getByRole("table", { name: "Activity logs" }),
    ).toBeInTheDocument();
    expect(screen.getByText("starting work")).toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(screen.getByTestId("activity-detail-tab-spans"));
    await waitFor(() => {
      expect(
        screen.getByRole("table", { name: "Activity spans" }),
      ).toBeInTheDocument();
    });
    expect(screen.getByText("apply metadata")).toBeInTheDocument();

    await user.click(screen.getByTestId("activity-detail-tab-events"));
    await waitFor(() => {
      expect(
        screen.getByRole("table", { name: "Activity events" }),
      ).toBeInTheDocument();
    });
    expect(screen.getByText("jobs")).toBeInTheDocument();
  });

  describe("polling-stop contract", () => {
    afterEach(() => {
      vi.useRealTimers();
    });

    // Regression guard for MAJOR-1: the snapshot query (the one
    // populating the page header off `/api/activity`) used to be wired
    // with an unconditional `refetchInterval: POLL_INTERVAL_MS`, so it
    // kept polling forever even after the activity flipped to a
    // terminal state. The fix gates `refetchInterval` on the same
    // `inFlight` derivation the per-tab queries use.
    //
    // This test asserts BOTH:
    //   1. After the snapshot reports a terminal status, the snapshot
    //      query stops issuing new fetches.
    //   2. After the same transition, the per-tab logs query also
    //      stops issuing new fetches.
    //
    // Reproduction of the bug: revert the snapshot query's
    // `refetchInterval` to `POLL_INTERVAL_MS` (unconditional) and the
    // first assertion fails — the activity-fetch counter keeps
    // incrementing as time advances past 2 s.
    it("polling stops when status transitions to terminal", async () => {
      // Per-handler counters so we can compare "fetch count when
      // running" vs "fetch count after terminal + 5 s of advanced
      // virtual time".
      let activityFetches = 0;
      let logsFetches = 0;
      // Mutable status: starts running, flips to completed after the
      // first fetch so subsequent polls observe the terminal state.
      let status: "running" | "completed" = "running";

      server.use(
        http.get("/api/activity", () => {
          activityFetches++;
          return HttpResponse.json({
            data:
              status === "running"
                ? [
                    {
                      type: "enrichment_job",
                      id: "55",
                      title: "Job #55",
                      status: "running",
                      progress: 0.5,
                      startedAt: "2026-04-29T00:00:00Z",
                    },
                  ]
                : [
                    {
                      type: "enrichment_job",
                      id: "55",
                      title: "Job #55",
                      status: "completed",
                      progress: 1,
                      startedAt: "2026-04-29T00:00:00Z",
                    },
                  ],
            meta: { total: 1, limit: 20, offset: 0 },
          });
        }),
        http.get("/api/otel/logs", () => {
          logsFetches++;
          return HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 200, offset: 0 },
          });
        }),
      );

      // Install fake timers BEFORE render so React Query's interval is
      // scheduled against the mocked clock.
      vi.useFakeTimers({ shouldAdvanceTime: true });

      renderWithProviders(<ActivityDetail />, {
        initialEntries: ["/activity/enrichment_job/55"],
        routePath: "/activity/:kind/:id",
      });

      // 1. Cold load completes — running status renders. Both queries
      //    have fetched at least once.
      await waitFor(() => {
        expect(screen.getByTestId("activity-detail-status")).toHaveTextContent(
          "running",
        );
      });
      await waitFor(() => {
        expect(activityFetches).toBeGreaterThanOrEqual(1);
        expect(logsFetches).toBeGreaterThanOrEqual(1);
      });

      // 2. Flip the upstream status to completed. The next poll (driven
      //    by the still-running 2 s `refetchInterval`) will observe the
      //    transition.
      status = "completed";

      // Drive one more poll cycle so the snapshot query observes the
      // terminal state and `inFlight` flips to false.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(2_500);
      });
      await waitFor(() => {
        expect(screen.getByTestId("activity-detail-status")).toHaveTextContent(
          "completed",
        );
      });

      // 3. Snapshot the per-query counters at the moment polling
      //    SHOULD stop. Anything beyond this is a polling-stop bug.
      const snapshotCountAtTerminal = activityFetches;
      const logsCountAtTerminal = logsFetches;

      // 4. Advance time well past two poll intervals. If polling were
      //    still active, both counters would tick at least twice more.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(6_000);
      });

      // 5. ASSERT both queries stopped polling. Snapshot query:
      expect(activityFetches).toBe(snapshotCountAtTerminal);
      // 6. Per-tab logs query:
      expect(logsFetches).toBe(logsCountAtTerminal);
    });
  });
});
