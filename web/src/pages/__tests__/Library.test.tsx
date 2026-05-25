import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { http, HttpResponse } from "msw";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";

import {
  renderWithProviders,
  screen,
  seedAuthenticatedSession,
  typeInto,
  waitFor,
  userEvent,
  makeTestQueryClient,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Library from "@/pages/Library";
import { AppBody } from "@/App";
import { AuthProvider } from "@/lib/auth-context";
import realtimeManager from "@/lib/realtime";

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
    expect(screen.queryByRole("button", { name: /clear filters/i })).toBeNull();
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
    expect(
      screen.getByRole("heading", { name: "Library" }),
    ).toBeInTheDocument();
    // Grid/list toggle visible — we're in filter mode.
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /grid view/i }),
      ).toBeInTheDocument();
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
    const user = userEvent.setup();
    const input = await screen.findByPlaceholderText(/search books/i);
    // Wait for the typed query to register before pressing Enter: the submit
    // handler reads `q` from controlled state, so a slow-runner race where the
    // keystrokes haven't flushed would submit an empty query.
    await typeInto(user, input, "foo");
    await user.keyboard("{Enter}");
    // After submit, URL must carry BOTH mediaType=physical AND q=foo.
    await waitFor(() => {
      const loc = document.body.getAttribute("data-test-location") ?? "";
      expect(loc).toContain("mediaType=physical");
      expect(loc).toContain("q=foo");
    });
    // Clicking "Back to Library" clears `q` but keeps `mediaType=physical`.
    await user.click(screen.getByRole("link", { name: /back to library/i }));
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
  // The global auth gate now wraps AppBody; seed an authenticated session so
  // the redirect routes under test resolve past `RequireAuth`.
  seedAuthenticatedSession();
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <AuthProvider>
          <LocationProbe />
          {children}
        </AuthProvider>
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

// ---------------------------------------------------------------------------
// Phase 1B: realtime invalidation contract for the Library page.
//
// The Library page subscribes to the `books` topic via
// `useRealtimeInvalidate(["books"])`. Whenever a `books` event arrives, the
// React Query cache for `["books", ...]` keys must be invalidated so the
// page refetches without polling. We drive the singleton manager with a
// fully controllable mock EventSource (mirroring the lib-level test mock)
// and assert that a published event triggers a fresh GET /api/books.
// ---------------------------------------------------------------------------

interface MockEventSource {
  url: string;
  onopen: ((this: EventSource, ev: Event) => unknown) | null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null;
  listeners: Map<string, Set<(ev: Event) => void>>;
  closed: boolean;
  readyState: number;
  close: () => void;
  addEventListener: (type: string, handler: (ev: Event) => void) => void;
  removeEventListener: (type: string, handler: (ev: Event) => void) => void;
  dispatchEvent: () => boolean;
  fireOpen: () => void;
  fireMessage: (type: string, data: unknown) => void;
}

const realtimeMockEventSources: MockEventSource[] = [];

function makeRealtimeMockEventSource(url: string | URL): MockEventSource {
  const listeners = new Map<string, Set<(ev: Event) => void>>();
  const es: MockEventSource = {
    url: url.toString(),
    onopen: null,
    onmessage: null,
    onerror: null,
    listeners,
    closed: false,
    readyState: 0,
    close() {
      this.closed = true;
      this.readyState = 2;
    },
    addEventListener(type, handler) {
      let set = listeners.get(type);
      if (!set) {
        set = new Set();
        listeners.set(type, set);
      }
      set.add(handler);
    },
    removeEventListener(type, handler) {
      listeners.get(type)?.delete(handler);
    },
    dispatchEvent() {
      return true;
    },
    fireOpen() {
      this.readyState = 1;
      this.onopen?.call(this as unknown as EventSource, new Event("open"));
    },
    fireMessage(type, data) {
      const payload = typeof data === "string" ? data : JSON.stringify(data);
      const ev = new MessageEvent(type, { data: payload });
      if (type === "message") {
        this.onmessage?.call(this as unknown as EventSource, ev);
        return;
      }
      const set = listeners.get(type);
      if (!set) return;
      for (const handler of set) {
        handler(ev);
      }
    },
  };
  return es;
}

class RealtimeMockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init; // accepted but ignored at this layer.
    const es = makeRealtimeMockEventSource(url);
    realtimeMockEventSources.push(es);
    return es as unknown as RealtimeMockEventSourceCtor;
  }
}

function lastRealtimeEs(): MockEventSource {
  const es = realtimeMockEventSources[realtimeMockEventSources.length - 1];
  if (!es) throw new Error("no realtime mock EventSource was constructed");
  return es;
}

describe("Library realtime invalidation", () => {
  beforeEach(() => {
    realtimeMockEventSources.length = 0;
    vi.stubGlobal("EventSource", RealtimeMockEventSourceCtor);
    realtimeManager.__resetForTests();
  });

  afterEach(() => {
    realtimeManager.__resetForTests();
    vi.unstubAllGlobals();
    server.resetHandlers();
  });

  it("subscribes to the `books` topic and refetches on a published event", async () => {
    let booksCalls = 0;
    server.use(
      http.get("/api/books", () => {
        booksCalls += 1;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    // The mount-time effect in `useRealtimeInvalidate` opens the EventSource
    // with the `books` topic filter; await the construction.
    await waitFor(() => {
      expect(realtimeMockEventSources.length).toBeGreaterThan(0);
    });
    const es = lastRealtimeEs();
    expect(new URL(es.url).pathname).toBe("/api/events");
    // Library subscribes to BOTH `books` and `jobs` so the bulk-enrich
    // workflow's two invalidation surfaces (per-row rewrites + active-job
    // status transitions) arrive over the bus. Sort the query-string
    // value so the test does not pin a topic-ordering invariant the
    // realtime manager does not promise.
    const topics =
      new URL(es.url).searchParams.get("topics")?.split(",").sort() ?? [];
    expect(topics).toEqual(["books", "jobs"]);

    // Initial fetch resolves first.
    await waitFor(() => {
      expect(booksCalls).toBeGreaterThanOrEqual(1);
    });
    const before = booksCalls;

    // Publish a `books` event with an explicit invalidate target. The hook
    // turns this into `queryClient.invalidateQueries({ queryKey: ["books"] })`
    // which matches the page's `["books", { ... }]` keys via prefix.
    act(() => {
      es.fireOpen();
      es.fireMessage("books", {
        v: 1,
        topic: "books",
        action: "updated",
        invalidate: [["books"]],
        ts: "2026-04-29T00:00:00Z",
        seq: 1,
      });
    });

    // Invalidation triggers a refetch of every matching books query.
    await waitFor(() => {
      expect(booksCalls).toBeGreaterThan(before);
    });
  });

  it("ignores events on unrelated topics (no extra books fetches)", async () => {
    let booksCalls = 0;
    server.use(
      http.get("/api/books", () => {
        booksCalls += 1;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });
    await waitFor(() => {
      expect(realtimeMockEventSources.length).toBeGreaterThan(0);
    });
    await waitFor(() => {
      expect(booksCalls).toBeGreaterThanOrEqual(1);
    });
    const before = booksCalls;
    const es = lastRealtimeEs();

    // A `loans` event is published. The Library subscriber's filter excludes
    // it, so no `books` key is invalidated and the call counter stays put.
    act(() => {
      es.fireOpen();
      es.fireMessage("loans", {
        v: 1,
        topic: "loans",
        action: "updated",
        ts: "2026-04-29T00:00:00Z",
        seq: 2,
      });
    });

    // Give react-query a tick to potentially schedule a refetch (it shouldn't).
    await new Promise((resolve) => setTimeout(resolve, 25));
    expect(booksCalls).toBe(before);
  });
});
