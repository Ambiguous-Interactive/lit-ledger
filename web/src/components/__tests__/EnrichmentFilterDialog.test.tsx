import { describe, expect, it, vi } from "vitest";
import { fireEvent } from "@testing-library/react";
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

  it("renders confidence-floor stepper and merge-strategy radios", () => {
    server.use(
      http.post("/api/enrichment/jobs/preview", () =>
        HttpResponse.json({ data: { count: 1 } }),
      ),
    );
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} bookIds={[1]} />,
    );
    const input = screen.getByTestId(
      "confidence-floor-input",
    ) as HTMLInputElement;
    expect(input).toBeTruthy();
    // The composite SliderWithInput uses type="text" + inputMode="decimal"
    // (not type="number") so half-typed values like "0." don't get
    // sanitized away by the browser's numeric input parser before our
    // commit-on-blur handler can see them. The role="slider" element
    // is the paired control.
    expect(input.getAttribute("inputmode")).toBe("decimal");
    expect(screen.getByRole("slider")).toBeTruthy();
    expect(screen.getByTestId("merge-strategy-fieldset")).toBeTruthy();
  });

  it("seeds the policy controls from /api/config", async () => {
    server.use(
      http.get("/api/config/enrichment.bulk.confidence_floor", () =>
        HttpResponse.json({ data: { key: "x", value: "0.92" } }),
      ),
      http.get("/api/config/enrichment.bulk.merge_strategy", () =>
        HttpResponse.json({
          data: { key: "x", value: "confident-overwrite" },
        }),
      ),
      http.post("/api/enrichment/jobs/preview", () =>
        HttpResponse.json({ data: { count: 1 } }),
      ),
    );
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} bookIds={[1]} />,
    );
    const input = screen.getByTestId(
      "confidence-floor-input",
    ) as HTMLInputElement;
    await waitFor(() => {
      expect(input.value).toBe("0.92");
    });
    const overwriteRadio = screen.getByLabelText(
      /Overwrite curated values/i,
    ) as HTMLInputElement;
    await waitFor(() => {
      expect(overwriteRadio.checked).toBe(true);
    });
  });

  it("posts overrides only when changed by the user", async () => {
    let lastBody: Record<string, unknown> = {};
    server.use(
      http.get("/api/config/enrichment.bulk.confidence_floor", () =>
        HttpResponse.json({ data: { key: "x", value: "0.85" } }),
      ),
      http.get("/api/config/enrichment.bulk.merge_strategy", () =>
        HttpResponse.json({ data: { key: "x", value: "blank-wins" } }),
      ),
      http.post("/api/enrichment/jobs/preview", () =>
        HttpResponse.json({ data: { count: 1 } }),
      ),
      http.post("/api/enrichment/jobs", async ({ request }) => {
        lastBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: { jobId: 9 } });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} bookIds={[1]} />,
    );

    // Submit without touching anything: body must NOT carry overrides.
    await waitFor(() => {
      expect(screen.getByTestId("preview-count")).toHaveTextContent(
        "Will enrich 1 books",
      );
    });
    await user.click(screen.getByRole("button", { name: /Start enrichment/i }));
    await waitFor(() => {
      expect(lastBody).toEqual({ filter: { bookIds: [1] } });
    });
  });

  it("Reset to default after manual override omits confidenceFloor from enqueue POST", async () => {
    let lastBody: Record<string, unknown> = {};
    server.use(
      http.get("/api/config/enrichment.bulk.confidence_floor", () =>
        HttpResponse.json({ data: { key: "x", value: "0.85" } }),
      ),
      http.get("/api/config/enrichment.bulk.merge_strategy", () =>
        HttpResponse.json({ data: { key: "x", value: "blank-wins" } }),
      ),
      http.post("/api/enrichment/jobs/preview", () =>
        HttpResponse.json({ data: { count: 1 } }),
      ),
      http.post("/api/enrichment/jobs", async ({ request }) => {
        lastBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: { jobId: 11 } });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentFilterDialog open onOpenChange={() => {}} bookIds={[1]} />,
    );

    // Wait for the seeded value (0.85) to land in the input so we
    // know the floor query has resolved before we override it.
    const input = screen.getByTestId(
      "confidence-floor-input",
    ) as HTMLInputElement;
    await waitFor(() => {
      expect(input.value).toBe("0.85");
    });

    // 1) Manually override the confidence floor to a non-default value.
    //    Use fireEvent.change/blur (not user.type) because the
    //    SliderWithInput composite commits ONLY on blur — userEvent's
    //    per-keystroke clear+type sequence triggers spurious focus
    //    movement that re-syncs the input from the prop mid-edit.
    fireEvent.change(input, { target: { value: "0.42" } });
    fireEvent.blur(input);
    await waitFor(() => {
      expect(input.value).toBe("0.42");
    });

    // 2) Click the Reset button to restore the server-default sentinel
    //    (`floor` state goes 0.42 → null inside the dialog).
    await user.click(screen.getByRole("button", { name: /Reset to default/i }));
    await waitFor(() => {
      // After Reset, the input snaps back to the resolved default
      // (0.85) because the dialog falls back to the resolvedFloor when
      // its own `floor` override is null.
      expect(input.value).toBe("0.85");
    });

    // 3) Submit the form. Because the override sentinel is null again,
    //    the wire body must omit `confidenceFloor` entirely (matches
    //    the unchanged-no-override path's contract).
    await user.click(screen.getByRole("button", { name: /Start enrichment/i }));
    await waitFor(() => {
      expect(lastBody).toEqual({ filter: { bookIds: [1] } });
    });
    // Defense-in-depth: the override key must not have leaked through
    // even as `null`. The current wire shape strips both the key and
    // the value when the user did not actually change it.
    const body = lastBody as Record<string, unknown>;
    expect(body).not.toHaveProperty("confidenceFloor");
    expect(body).not.toHaveProperty("mergeStrategy");
  });
});
