import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";
import BookDetail from "@/pages/BookDetail";
import realtimeManager, { type RealtimeEvent } from "@/lib/realtime";

interface MockEventSource {
  url: string;
  onopen: ((this: EventSource, ev: Event) => unknown) | null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null;
  listeners: Map<string, Set<(ev: Event) => void>>;
  readyState: number;
  close: () => void;
  addEventListener: (type: string, handler: (ev: Event) => void) => void;
  removeEventListener: (type: string, handler: (ev: Event) => void) => void;
  dispatchEvent: () => boolean;
  fireMessage: (type: string, data: unknown) => void;
}

const defaultEventSource = globalThis.EventSource;
const mockEventSources: MockEventSource[] = [];

function makeMockEventSource(url: string | URL): MockEventSource {
  const listeners = new Map<string, Set<(ev: Event) => void>>();
  const es: MockEventSource = {
    url: url.toString(),
    onopen: null,
    onmessage: null,
    onerror: null,
    listeners,
    readyState: 0,
    close() {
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
    fireMessage(type, data) {
      const payload = typeof data === "string" ? data : JSON.stringify(data);
      const ev = new MessageEvent(type, { data: payload });
      if (type === "message") {
        this.onmessage?.call(this as unknown as EventSource, ev);
        return;
      }
      for (const handler of listeners.get(type) ?? []) {
        handler(ev);
      }
    },
  };
  return es;
}

class MockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init;
    const es = makeMockEventSource(url);
    mockEventSources.push(es);
    return es as unknown as MockEventSourceCtor;
  }
}

function latestEventSource(): MockEventSource {
  const es = mockEventSources[mockEventSources.length - 1];
  if (!es) throw new Error("no mock EventSource was constructed");
  return es;
}

function realtimeEvent(overrides: Partial<RealtimeEvent>): RealtimeEvent {
  return {
    v: 1,
    topic: "loans",
    action: "updated",
    ts: "2026-05-24T00:00:00Z",
    seq: 1,
    ...overrides,
  };
}

let covers: CapturedCoverRequests;

beforeEach(() => {
  mockEventSources.length = 0;
  realtimeManager.__resetForTests();
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  covers = captureCoverRequests();
});

afterEach(() => {
  realtimeManager.__resetForTests();
  vi.stubGlobal("EventSource", defaultEventSource);
});

function bookResponse(overrides: Record<string, unknown>) {
  return {
    data: {
      id: 1,
      title: "Sample Book",
      source: "calibre",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookDetail", () => {
  it("renders without crashing at /books/:id", () => {
    const { container } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    expect(container.firstChild).toBeTruthy();
  });

  it("shows loading affordance before data resolves", () => {
    // Before the query resolves BookDetail renders a skeleton wrapper.
    const { container } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // There must be some DOM — the page must not throw synchronously.
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("loads a fully-qualified remote cover directly", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "https://example.com/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    // The endpoint would only 302 to this host, and the authenticated fetch
    // has to read the redirected cross-origin body (CORS cover CDNs do not
    // send). The URL is validated to the server's own rule before use.
    expect(img.getAttribute("src")).toBe("https://example.com/cover.jpg");
    expect(img).toHaveAttribute("referrerPolicy", "no-referrer");
    expect(covers.urls).toHaveLength(0);
  });

  it("refuses a non-absolute cover url and falls back to the endpoint", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "//evil.example/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    // The request carries a `?v=<bust>` cache-bust segment (Fix 2) — the bust
    // derivation itself is covered in BookCover.test.tsx.
    expect(await covers.nth(0)).toMatch(/^\/api\/books\/1\/cover\?v=[^&]+$/);
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(covers.urls.join(" ")).not.toContain("evil.example");
  });

  it("renders the cover via /api/books/:id/cover when only coverImagePath is set", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImagePath: "Author/Book/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    expect(await covers.nth(0)).toMatch(/^\/api\/books\/1\/cover\?v=[^&]+$/);
    expect(img.getAttribute("src")).toMatch(/^blob:/);
  });

  it("shows the placeholder when neither cover source is set", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await waitFor(() => {
      expect(screen.getByTestId("cover-placeholder")).toBeInTheDocument();
    });
  });

  it("falls back to placeholder on cover image load error", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "https://example.com/missing.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = (await screen.findByAltText("Sample Book")) as HTMLImageElement;
    // Simulate the browser's error event on the <img>.
    img.dispatchEvent(new Event("error"));
    await waitFor(() => {
      expect(screen.getByTestId("cover-placeholder")).toBeInTheDocument();
    });
  });

  it("renders formats when present", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            formats: [
              {
                id: 10,
                bookId: 1,
                format: "epub",
                sizeBytes: 2048,
                createdAt: "2024-01-01T00:00:00Z",
              },
              {
                id: 11,
                bookId: 1,
                format: "pdf",
                sizeBytes: 4096,
                createdAt: "2024-01-01T00:00:00Z",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Badges render with uppercase CSS but the DOM text is lowercase.
    await screen.findByText("epub");
    expect(screen.getByText("pdf")).toBeInTheDocument();
    // Two format rows → two download controls. These are buttons, not links:
    // the download endpoint needs a bearer session and a browser-issued
    // navigation cannot carry one, so the bytes are fetched and saved from a
    // blob. `DownloadFormatButton.test.tsx` pins the request itself.
    expect(
      screen.getAllByRole("button", { name: /Download/i }).length,
    ).toBeGreaterThanOrEqual(2);
    expect(
      screen.getByRole("button", { name: "Download epub" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Download pdf" }),
    ).toBeInTheDocument();
  });

  it("shows 'No editions yet' when the formats list is empty", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await waitFor(() => {
      expect(screen.getByText(/No editions yet/i)).toBeInTheDocument();
    });
  });

  // -------------------------------------------------------------------------
  // PR-4 Workstream 4c — cross-source "Available as" strip.
  // -------------------------------------------------------------------------

  it("renders the Available-as strip with both digital and physical editions", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 10,
                bookId: 1,
                sourceId: "calibre",
                isPhysical: false,
                format: "epub",
              },
              {
                id: 11,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    expect(screen.getByTestId("edition-row-10")).toBeInTheDocument();
    expect(screen.getByTestId("edition-row-11")).toBeInTheDocument();
    // M-3: calibre / librarything sources carry unambiguous media
    // type via SourceBadge, so the physical/digital pill is hidden
    // to avoid three signals for two bits of information.
    expect(
      screen.queryByTestId("edition-media-digital"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-physical"),
    ).not.toBeInTheDocument();
  });

  it("renders a single edition row when only one is present", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 20,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    expect(screen.getByTestId("edition-row-20")).toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-digital"),
    ).not.toBeInTheDocument();
  });

  // L-2: a single-edition LT row must not render redundant labels:
  // the SourceBadge already conveys "physical" for librarything and the
  // 'paperback' format badge is the only other needed signal. The
  // media-type pill must be suppressed.
  it("suppresses the redundant media-type pill for a single LT edition", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 30,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    const row = screen.getByTestId("edition-row-30");
    expect(row).toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-physical"),
    ).not.toBeInTheDocument();
    // No Download button on a physical edition.
    expect(row.querySelector("a[download]")).toBeNull();
  });

  // M-4: an edition whose format is 'other' must not render a Download
  // button because no matching book_formats row exists — the link would
  // 404 at /api/books/:id/formats/other/download.
  it("hides the Download button for format='other' digital editions", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 40,
                bookId: 1,
                sourceId: "calibre",
                isPhysical: false,
                format: "other",
              },
            ],
            // Also carries no book_formats — the rendering path for
            // book.formats is a separate card ("Editions & Copies")
            // and must not show a download here.
            formats: [],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    const row = screen.getByTestId("edition-row-40");
    expect(row.querySelector("a[download]")).toBeNull();
    // And format==='other' must hide the format badge itself (M-3).
    expect(row.textContent).not.toMatch(/other/i);
  });

  it("renders a Loan History card whose header links to /loans", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const card = await screen.findByTestId("book-loan-history");
    const viewAll = within(card).getByRole("link", { name: /View all loans/i });
    expect(viewAll.getAttribute("href")).toBe("/loans");
  });

  it("refreshes loan history when a loans realtime event arrives", async () => {
    let loansRequests = 0;
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
      http.get("/api/books/:id/loans", () => {
        loansRequests += 1;
        const contactId = loansRequests === 1 ? 1 : 2;
        return HttpResponse.json({
          data: [
            {
              id: contactId,
              bookInstanceId: 1,
              contactId,
              type: "loan",
              dateOut: "2024-01-01T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    await screen.findByText("Contact #1");
    latestEventSource().fireMessage("loans", realtimeEvent({ topic: "loans" }));

    await screen.findByText("Contact #2");
    expect(loansRequests).toBeGreaterThanOrEqual(2);
  });

  it("opens the Calibre history dialog when the trigger is clicked on a Calibre-sourced book", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
      http.get("/api/calibre/books/:bookId/presence", () =>
        HttpResponse.json({
          data: { bookId: 1, observations: [], tombstones: [] },
        }),
      ),
      http.get("/api/calibre/books/:bookId/versions", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const trigger = await screen.findByTestId("book-calibre-history-trigger");
    await userEvent.click(trigger);
    await screen.findByTestId("calibre-book-history-dialog");
    // Timeline heading renders inside the dialog body.
    expect(screen.getByText(/^timeline$/i)).toBeInTheDocument();
  });

  it("auto-opens the Calibre history dialog when ?history=open is present (Phase 3 redirect target)", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
      http.get("/api/calibre/books/:bookId/presence", () =>
        HttpResponse.json({
          data: { bookId: 1, observations: [], tombstones: [] },
        }),
      ),
      http.get("/api/calibre/books/:bookId/versions", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1?history=open"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("calibre-book-history-dialog");
  });

  it("hides the Calibre history trigger for non-Calibre books", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ source: "manual" })),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Let the page render fully before asserting absence.
    await screen.findByText(/Book Details/i);
    expect(
      screen.queryByTestId("book-calibre-history-trigger"),
    ).not.toBeInTheDocument();
  });

  it("hides the Available-as strip when editions is empty or missing", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ editions: [] })),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Wait for content to render, then assert absence.
    await waitFor(() => {
      expect(screen.getByText(/No editions yet/i)).toBeInTheDocument();
    });
    expect(screen.queryByTestId("available-as-strip")).not.toBeInTheDocument();
  });
});
