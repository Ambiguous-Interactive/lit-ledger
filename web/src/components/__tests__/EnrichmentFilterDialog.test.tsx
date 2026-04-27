import { describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import EnrichmentFilterDialog from "@/components/EnrichmentFilterDialog";

describe("EnrichmentFilterDialog", () => {
  it("posts the assembled filter to /api/enrichment/jobs/preview", async () => {
    let lastBody: unknown = null;
    server.use(
      http.get("/api/sources", () =>
        HttpResponse.json({
          data: [
            {
              id: "manual",
              displayName: "Manual",
              icon: "x",
              routeSlug: "manual",
              surfaced: true,
            },
          ],
          meta: { total: 1, limit: 1, offset: 0 },
        }),
      ),
      http.post("/api/enrichment/jobs/preview", async ({ request }) => {
        lastBody = await request.json();
        return HttpResponse.json({ data: { count: 7 } });
      }),
    );
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} />,
    );
    await waitFor(() => {
      expect(screen.getByTestId("preview-count")).toHaveTextContent(
        "Will enrich 7 books",
      );
    });
    expect(lastBody).toEqual({ filter: {} });
  });

  it("short-circuits to the bookIds payload in multi-select mode", async () => {
    let lastBody: unknown = null;
    server.use(
      http.post("/api/enrichment/jobs/preview", async ({ request }) => {
        lastBody = await request.json();
        return HttpResponse.json({ data: { count: 2 } });
      }),
    );
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} bookIds={[5, 9]} />,
    );
    await waitFor(() => {
      expect(screen.getByTestId("preview-count")).toHaveTextContent(
        "Will enrich 2 books",
      );
    });
    expect(lastBody).toEqual({ filter: { bookIds: [5, 9] } });
  });

  it("debounces preview to one call across rapid keystrokes", async () => {
    let previewCalls = 0;
    server.use(
      http.get("/api/sources", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
      http.post("/api/enrichment/jobs/preview", () => {
        previewCalls += 1;
        return HttpResponse.json({ data: { count: 3 } });
      }),
    );
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} />,
    );
    // Wait for the initial empty-filter preview to settle.
    await waitFor(() => {
      expect(previewCalls).toBeGreaterThanOrEqual(1);
    });
    const baseline = previewCalls;
    const user = userEvent.setup();
    const input = screen.getByPlaceholderText("e.g. ring");
    // Fast typing; without debounce this would fire one preview per char.
    await user.type(input, "ring");
    await waitFor(
      () => {
        expect(previewCalls).toBe(baseline + 1);
      },
      { timeout: 2000 },
    );
  });

  it("invokes onEnqueued with the new job id", async () => {
    server.use(
      http.post("/api/enrichment/jobs/preview", () =>
        HttpResponse.json({ data: { count: 1 } }),
      ),
      http.post("/api/enrichment/jobs", () =>
        HttpResponse.json({ data: { jobId: 42 } }),
      ),
    );
    const onEnqueued = vi.fn();
    renderWithProviders(
      <EnrichmentFilterDialog
        open
        onOpenChange={() => {}}
        bookIds={[5]}
        onEnqueued={onEnqueued}
      />,
    );
    await waitFor(() => {
      expect(screen.getByTestId("preview-count")).toHaveTextContent(
        "Will enrich 1 books",
      );
    });
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /Start enrichment/i }));
    await waitFor(() => {
      expect(onEnqueued).toHaveBeenCalledWith(42);
    });
  });
});
