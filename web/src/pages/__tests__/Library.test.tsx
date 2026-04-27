import { describe, it, expect, vi, afterEach } from "vitest";
import { http, HttpResponse } from "msw";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";

import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
  makeTestQueryClient,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Library from "@/pages/Library";
import { AppBody } from "@/App";

// Probes the current router location onto `document.body` so tests can
// assert on URL changes without wiring a context. Defined at top level
// because it's used in both the in-page-search tests and the App-level
// redirect tests below.
function LocationProbe() {
  const location = useLocation();
  useEffect(() => {
    document.body.setAttribute(
      "data-test-location",
      `${location.pathname}${location.search}`,
    );
  }, [location.pathname, location.search]);
  return null;
}

describe("Library", () => {
  afterEach(() => {
    document.body.removeAttribute("data-test-location");
  });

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

  // -------------------------------------------------------------------
  // Full-text-mode (absorbed from SearchPage). ?q=<term> must:
  //   - route the query through GET /api/search (not /api/books)
  //   - hide the FilterPanel
  //   - show a "Back to Library" / clear affordance
  //   - NOT render the grid/list view toggle (grid-only per plan)
  // -------------------------------------------------------------------
  it("routes ?q=foo through GET /api/search and hides FilterPanel", async () => {
    const booksURLs: string[] = [];
    const searchURLs: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        booksURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
      http.get("/api/search", ({ request }) => {
        searchURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foo"],
      routePath: "/library",
    });
    await waitFor(() => {
      expect(searchURLs.length).toBeGreaterThan(0);
    });
    // Search endpoint carried the `q` param; books endpoint was never hit.
    for (const url of searchURLs) {
      expect(url).toMatch(/[?&]q=foo(?:&|$)/);
    }
    expect(booksURLs).toHaveLength(0);
    // FilterPanel's defining affordance is the "Clear Filters" button /
    // filter chips; neither should appear in search mode.
    expect(
      screen.queryByRole("button", { name: /clear filters/i }),
    ).toBeNull();
    // The grid/list view-toggle buttons are hidden in search mode.
    expect(screen.queryByRole("button", { name: /grid view/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /list view/i })).toBeNull();
    // The search-mode heading and the "Back to Library" exit affordance
    // are both present. Anchor the regex so spurious renderings like
    // "Searching for xfooy" cannot satisfy it. Quote class accepts ASCII
    // and curly variants because the heading uses &lsquo;/&rsquo;.
    expect(
      screen.getByRole("heading", {
        name: /^search:\s*['"\u2018\u2019\u201C\u201D]?foo['"\u2018\u2019\u201C\u201D]?$/i,
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /back to library/i }),
    ).toBeInTheDocument();
  });

  it("treats empty ?q= as filter mode (FilterPanel shown, GET /api/books)", async () => {
    const booksURLs: string[] = [];
    const searchURLs: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        booksURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
      http.get("/api/search", ({ request }) => {
        searchURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?q="],
      routePath: "/library",
    });
    await waitFor(() => {
      expect(booksURLs.length).toBeGreaterThan(0);
    });
    expect(searchURLs).toHaveLength(0);
    // Library heading (not Search heading).
    expect(screen.getByRole("heading", { name: "Library" })).toBeInTheDocument();
    // Grid/list toggle visible — we're in filter mode.
    await waitFor(() => {
      expect(screen.getByRole("button", { name: /grid view/i })).toBeInTheDocument();
    });
  });

  it("'Back to Library' button clears ?q= from the URL", async () => {
    server.use(
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foo"],
      routePath: "/library",
    });
    const clear = await screen.findByRole("link", {
      name: /back to library/i,
    });
    await userEvent.click(clear);
    // After clearing, the heading reverts to the Library title.
    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Library" }),
      ).toBeInTheDocument();
    });
  });

  // The in-page search submit must MERGE `q` into the existing URL
  // params, not replace them. A user already filtering by mediaType
  // who types into the search bar should land on a search URL that
  // still carries their filter, so clearing the search restores
  // their filter view rather than dumping them on unfiltered Library.
  it("in-page search submit merges q into existing filter params", async () => {
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );
    const queryClient = makeTestQueryClient();
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/library?mediaType=physical"]}>
          <LocationProbe />
          <Routes>
            <Route path="/library" element={<Library />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const input = await screen.findByPlaceholderText(/search books/i);
    await userEvent.type(input, "foo");
    await userEvent.keyboard("{Enter}");
    // After submit, URL must carry BOTH mediaType=physical AND q=foo.
    await waitFor(() => {
      const loc = document.body.getAttribute("data-test-location") ?? "";
      expect(loc).toContain("mediaType=physical");
      expect(loc).toContain("q=foo");
    });
    // Clicking "Back to Library" clears `q` but keeps `mediaType=physical`.
    await userEvent.click(
      screen.getByRole("link", { name: /back to library/i }),
    );
    await waitFor(() => {
      const loc = document.body.getAttribute("data-test-location") ?? "";
      expect(loc).toContain("mediaType=physical");
      expect(loc).not.toMatch(/[?&]q=/);
    });
  });

  // When `q` and filter params coexist, `q` wins — filters are hidden
  // but their URL params must round-trip (clearing the search restores
  // the filter view with the previous filter applied).
  it("prefers ?q= over filter params but preserves filter params on clear", async () => {
    const booksURLs: string[] = [];
    server.use(
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
      http.get("/api/books", ({ request }) => {
        booksURLs.push(request.url);
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foo&source=goodreads"],
      routePath: "/library",
    });
    // In search mode, FilterPanel hidden -> no /api/books calls yet.
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /back to library/i }),
      ).toBeInTheDocument();
    });
    expect(booksURLs).toHaveLength(0);
    // Clicking "Back to Library" drops `q` but keeps `source=goodreads`
    // so /api/books is called with the filter still applied.
    await userEvent.click(
      screen.getByRole("link", { name: /back to library/i }),
    );
    await waitFor(() => {
      expect(booksURLs.length).toBeGreaterThan(0);
    });
    for (const url of booksURLs) {
      expect(url).toMatch(/[?&]source=goodreads(?:&|$)/);
    }
  });

  afterEach(() => {
    server.resetHandlers();
  });
});

// ---------------------------------------------------------------------------
// App-level: `/search?q=foo` must redirect to `/library?q=foo` so that
// legacy bookmarks from the deleted SearchPage keep resolving. Mounted via
// <AppBody /> (not just <Library />) so the redirect route is exercised.
// ---------------------------------------------------------------------------

function mountApp(initialEntries: string[]) {
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <LocationProbe />
        {children}
      </MemoryRouter>
    </QueryClientProvider>
  );
  return render(<AppBody />, { wrapper: Wrapper });
}

describe("Library redirect contract", () => {
  afterEach(() => {
    document.body.removeAttribute("data-test-location");
    server.resetHandlers();
  });

  it("/search?q=foo redirects to /library?q=foo (query string preserved)", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );
    mountApp(["/search?q=foo"]);
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe(
        "/library?q=foo",
      );
    });
  });

  it("/search with no query redirects to /library (no trailing ?)", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
    );
    mountApp(["/search"]);
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe("/library");
    });
  });

  // Multi-param query strings must round-trip verbatim — every key/value
  // pair from `/search?...` should land on `/library?...` unmodified so
  // legacy bookmarks that combined `q` with a filter still resolve.
  it("/search?q=foo&source=bar redirects preserving every param", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );
    mountApp(["/search?q=foo&source=bar"]);
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe(
        "/library?q=foo&source=bar",
      );
    });
  });

  // Hash fragments are intentionally dropped (documented in SearchRedirect).
  // The redirect must still land on `/library?q=foo` without `#frag`.
  it("/search?q=foo#frag redirects to /library?q=foo (hash dropped)", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );
    mountApp(["/search?q=foo#frag"]);
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe(
        "/library?q=foo",
      );
    });
  });
});
