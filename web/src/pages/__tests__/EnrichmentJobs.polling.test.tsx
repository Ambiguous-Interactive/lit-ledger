import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { server } from "@/test/msw-server";
import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import EnrichmentJobs from "@/pages/EnrichmentJobs";

// These tests guard the conditional-polling fix for H2: the active-job
// query MUST stop firing once the server returns null OR the job has
// reached a terminal status. Without the guard the page burns 30
// hits/min/tab forever just to render "No active job".

describe("EnrichmentJobs conditional polling", () => {
  it("stops polling the active-job endpoint when the server returns null", async () => {
    let activeCalls = 0;
    server.use(
      http.get("/api/enrichment/jobs/active", () => {
        activeCalls += 1;
        return HttpResponse.json({ data: null });
      }),
      http.get("/api/enrichment/jobs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<EnrichmentJobs />);
    await screen.findByText(/No active or selected job/i);
    // Initial render should fire exactly one active-job request.
    await waitFor(() => {
      expect(activeCalls).toBeGreaterThanOrEqual(1);
    });
    const baseline = activeCalls;
    // Wait significantly longer than the 2s poll interval and assert no
    // additional poll has fired — the refetchInterval callback returned
    // false because data.data === null.
    await new Promise((r) => setTimeout(r, 2500));
    expect(activeCalls).toBe(baseline);
  });

  it("stops polling the detail query once the selected job is terminal", async () => {
    let detailCalls = 0;
    server.use(
      http.get("/api/enrichment/jobs/active", () =>
        HttpResponse.json({
          data: {
            id: 7,
            status: "completed",
            filter: {},
            totalBooks: 3,
            processedBooks: 3,
            succeededBooks: 3,
            failedBooks: 0,
            progress: 1,
            createdAt: "2026-04-26T00:00:00Z",
          },
        }),
      ),
      http.get("/api/enrichment/jobs/7", () => {
        detailCalls += 1;
        return HttpResponse.json({
          data: {
            job: {
              id: 7,
              status: "completed",
              filter: {},
              totalBooks: 3,
              processedBooks: 3,
              succeededBooks: 3,
              failedBooks: 0,
              progress: 1,
              createdAt: "2026-04-26T00:00:00Z",
            },
            books: { data: [], meta: { total: 0, limit: 50, offset: 0 } },
          },
        });
      }),
      http.get("/api/enrichment/jobs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<EnrichmentJobs />);
    // Wait for the detail query to fire at least once.
    await waitFor(() => {
      expect(detailCalls).toBeGreaterThanOrEqual(1);
    });
    const baseline = detailCalls;
    // Past the poll interval, the terminal-status guard MUST have stopped
    // further refetches.
    await new Promise((r) => setTimeout(r, 2500));
    expect(detailCalls).toBe(baseline);
  });
});
