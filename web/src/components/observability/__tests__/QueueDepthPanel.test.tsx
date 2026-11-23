import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { QueueDepthPanel } from "@/components/observability/QueueDepthPanel";

function activityResponse(
  data: Array<{
    type: string;
    id: string;
    title: string;
    status: string;
    progress: number;
    startedAt: string;
  }>,
) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: 0, offset: 0 },
  });
}

describe("QueueDepthPanel", () => {
  it("renders the empty state when no jobs are active", async () => {
    server.use(http.get("/api/activity", () => activityResponse([])));
    renderWithProviders(<QueueDepthPanel />);
    await waitFor(() => {
      expect(screen.getByText(/No active jobs/i)).toBeInTheDocument();
    });
  });

  it("renders one row per active job with its progress bar", async () => {
    server.use(
      http.get("/api/activity", () =>
        activityResponse([
          {
            type: "enrichment_job",
            id: "42",
            title: "Bulk enrichment",
            status: "running",
            progress: 0.5,
            startedAt: "2026-04-29T12:00:00Z",
          },
          {
            type: "calibre_sync",
            id: "lib-1",
            title: "Calibre library sync",
            status: "queued",
            progress: 0.0,
            startedAt: "2026-04-29T12:01:00Z",
          },
        ]),
      ),
    );
    renderWithProviders(<QueueDepthPanel />);
    await waitFor(() => {
      expect(screen.getByText(/Bulk enrichment/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/Calibre library sync/i)).toBeInTheDocument();
    expect(screen.getByText(/^running$/i)).toHaveAccessibleName(
      "Bulk enrichment status running",
    );
    expect(screen.getByText(/^queued$/i)).toHaveAccessibleName(
      "Calibre library sync status queued",
    );
    // Progress label for the first job (50%).
    expect(screen.getByText("50%")).toBeInTheDocument();
    const firstBar = screen.getByRole("progressbar", {
      name: "Bulk enrichment progress",
    });
    expect(firstBar).toHaveAttribute("aria-valuenow", "50");
    expect(firstBar).toHaveAttribute("aria-valuemax", "100");
    const secondBar = screen.getByRole("progressbar", {
      name: "Calibre library sync progress",
    });
    expect(secondBar).toHaveAttribute("aria-valuenow", "0");
  });

  it("surfaces the error state on a failed fetch", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<QueueDepthPanel />);
    await waitFor(() => {
      expect(screen.getByText(/Retry/i)).toBeInTheDocument();
    });
  });
});
