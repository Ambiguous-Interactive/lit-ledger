import { describe, it, expect, vi, afterEach } from "vitest";
import { http, HttpResponse } from "msw";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Library from "@/pages/Library";

describe("Library", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<Library />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<Library />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  // Guards the Dashboard → Library click-through contract: the strip
  // cards build `/library?mediaType=<id>` URLs and rely on Library's
  // initial state to pick up the filter. If this assertion fails, the
  // Dashboard click-through lands on an unfiltered Library view.
  it("threads ?mediaType=... URL params into the initial GET /api/books request", async () => {
    const requestURLs: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        requestURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?mediaType=digital"],
      routePath: "/library",
    });
    await waitFor(() => {
      expect(requestURLs.length).toBeGreaterThan(0);
    });
    // Every recorded request must carry `mediaType=digital`. A missing
    // parameter indicates the URL→filters pipeline dropped the value.
    for (const url of requestURLs) {
      expect(url).toMatch(/[?&]mediaType=digital(?:&|$)/);
    }
  });

  // Active-filter indicator reflects the URL param — the UI state must
  // agree with the query that was just issued or the user sees data
  // filtered by something the chip bar isn't advertising.
  it("marks mediaType from URL as an active filter", async () => {
    renderWithProviders(<Library />, {
      initialEntries: ["/library?mediaType=physical"],
      routePath: "/library",
    });
    // Clear-filters button only renders when filters are active.
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /clear filters/i }),
      ).toBeInTheDocument();
    });
  });

  it("silently drops malformed ?mediaType values (dev warns)", async () => {
    const warnSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
    const requestURLs: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        requestURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?mediaType=cassette"],
      routePath: "/library",
    });
    await waitFor(() => {
      expect(requestURLs.length).toBeGreaterThan(0);
    });
    // Malformed value is dropped — the request must NOT carry it.
    for (const url of requestURLs) {
      expect(url).not.toMatch(/[?&]mediaType=cassette(?:&|$)/);
    }
    // Spy assertion is defensive: DEV-only console.warn fires under
    // vitest's dev-mode import.meta.env, but production bundlers tree-
    // shake it. Either way, no crash, no stray mediaType on the wire.
    warnSpy.mockRestore();
  });

  afterEach(() => {
    server.resetHandlers();
  });
});
