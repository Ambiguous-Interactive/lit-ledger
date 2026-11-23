/**
 * Belt-and-suspenders contract: when the active enrichment job
 * transitions from a non-terminal status (running/queued) to a
 * terminal status (completed/failed/cancelled) OR to null, the
 * Library page MUST invalidate the `["books"]` query so the grid
 * refetches without waiting on the SSE pipeline. This protects
 * against the bulk-apply backpressure failure mode where the
 * terminal `publishStatus` frame is shed under the per-subscriber
 * bus channel's bound.
 *
 * Strategy: drive the active-job query via `queryClient.setQueryData`
 * so we control the lifecycle deterministically without round-tripping
 * the API. The page's effect keys on `activeEnrichJob?.status` so a
 * data change is enough to trigger the transition.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  act,
  makeTestQueryClient,
  renderWithProviders,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Library from "@/pages/Library";
import realtimeManager from "@/lib/realtime";
import type { EnrichmentJob, ItemResponse } from "@/lib/types";

function makeJob(overrides: Partial<EnrichmentJob> = {}): EnrichmentJob {
  return {
    id: 7,
    libraryId: 1,
    status: "running",
    filter: {},
    totalBooks: 100,
    processedBooks: 50,
    succeededBooks: 50,
    failedBooks: 0,
    createdAt: "2026-04-30T00:00:00Z",
    progress: 0.5,
    ...overrides,
  };
}

function jobBody(
  job: EnrichmentJob | null,
): ItemResponse<EnrichmentJob | null> {
  return { data: job };
}

beforeEach(() => {
  realtimeManager.__resetForTests();
  // Stub /api/books and /api/enrichment/jobs/active so initial fetches
  // resolve cleanly. The active-job lifecycle is driven via
  // `queryClient.setQueryData` per test rather than the HTTP layer.
  server.use(
    http.get("/api/books", () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 12, offset: 0 },
      }),
    ),
    http.get("/api/enrichment/jobs/active", () =>
      HttpResponse.json(jobBody(null)),
    ),
  );
});

afterEach(() => {
  realtimeManager.__resetForTests();
  vi.restoreAllMocks();
});

// Counts the number of calls to invalidateQueries whose queryKey is
// exactly `["books"]` (the global library refetch). Filters out the
// per-detail keys (e.g. `["books", 42]`) that are unrelated to the
// belt-and-suspenders contract.
function countBooksGlobalInvalidations(
  spy: ReturnType<typeof vi.spyOn>,
): number {
  const calls = spy.mock.calls as Array<[{ queryKey?: unknown[] }?]>;
  return calls.filter((call) => {
    const key = call[0]?.queryKey;
    return Array.isArray(key) && key.length === 1 && key[0] === "books";
  }).length;
}

describe("Library — terminal-job belt-and-suspenders invalidate", () => {
  it("fires invalidateQueries(['books']) on running -> completed transition", async () => {
    const queryClient = makeTestQueryClient();
    // Pre-seed the active-job query so the page mounts in 'running'.
    queryClient.setQueryData(
      ["enrichment-jobs", "active"],
      jobBody(makeJob({ status: "running" })),
    );

    renderWithProviders(<Library />, { queryClient });

    // The mount-time effect saw `running` and stashed it in the ref.
    // Spy AFTER the initial render so any incidental invalidations on
    // mount are not counted.
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    await act(async () => {
      queryClient.setQueryData(
        ["enrichment-jobs", "active"],
        jobBody(makeJob({ status: "completed", processedBooks: 100 })),
      );
    });

    await waitFor(() => {
      expect(
        countBooksGlobalInvalidations(invalidateSpy),
      ).toBeGreaterThanOrEqual(1);
    });
  });

  it("fires invalidateQueries(['books']) on running -> null transition", async () => {
    const queryClient = makeTestQueryClient();
    queryClient.setQueryData(
      ["enrichment-jobs", "active"],
      jobBody(makeJob({ status: "running" })),
    );

    renderWithProviders(<Library />, { queryClient });

    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    await act(async () => {
      queryClient.setQueryData(["enrichment-jobs", "active"], jobBody(null));
    });

    await waitFor(() => {
      expect(
        countBooksGlobalInvalidations(invalidateSpy),
      ).toBeGreaterThanOrEqual(1);
    });
  });

  it("does NOT fire invalidateQueries(['books']) on initial mount with no active job", async () => {
    const queryClient = makeTestQueryClient();
    queryClient.setQueryData(["enrichment-jobs", "active"], jobBody(null));
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderWithProviders(<Library />, { queryClient });

    // Allow effects + the active-job query to settle.
    await waitFor(() => {
      expect(invalidateSpy.mock.calls.length).toBeGreaterThanOrEqual(0);
    });
    await new Promise((r) => setTimeout(r, 30));

    expect(countBooksGlobalInvalidations(invalidateSpy)).toBe(0);
  });

  it("does NOT fire invalidateQueries(['books']) on initial mount with running job", async () => {
    // First-render transition is undefined -> running. The effect must
    // NOT treat this as a terminal transition.
    const queryClient = makeTestQueryClient();
    queryClient.setQueryData(
      ["enrichment-jobs", "active"],
      jobBody(makeJob({ status: "running" })),
    );
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderWithProviders(<Library />, { queryClient });

    await waitFor(() => {
      expect(invalidateSpy.mock.calls.length).toBeGreaterThanOrEqual(0);
    });
    await new Promise((r) => setTimeout(r, 30));

    expect(countBooksGlobalInvalidations(invalidateSpy)).toBe(0);
  });
});
