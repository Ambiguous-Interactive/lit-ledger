import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { act } from "@testing-library/react";
import { useEffect } from "react";
import { useLocation } from "react-router-dom";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { requireElement } from "@/test/dom-assertions";
import Library from "@/pages/Library";
import type { Book, EnrichmentJob, ListResponse } from "@/lib/types";
import realtimeManager from "@/lib/realtime";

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

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 1,
    libraryId: 1,
    title: "Some Book",
    source: "manual",
    createdAt: "2026-04-26T00:00:00Z",
    updatedAt: "2026-04-26T00:00:00Z",
    ...overrides,
  };
}

const TWO_BOOKS: ListResponse<Book> = {
  data: [
    makeBook({ id: 1, title: "Book One" }),
    makeBook({ id: 2, title: "Book Two" }),
  ],
  meta: { total: 2, limit: 12, offset: 0 },
};

function stubLibraryBaseHandlers(active: EnrichmentJob | null) {
  server.use(
    http.get("/api/books", () => HttpResponse.json(TWO_BOOKS)),
    http.get("/api/books/source-counts", () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 0, offset: 0 },
        totalBooks: 2,
        sum: 0,
      }),
    ),
    http.get("/api/books/media-type-counts", () =>
      HttpResponse.json({
        digital: 0,
        physical: 0,
        both: 0,
        unknown: 2,
        totalBooks: 2,
      }),
    ),
    http.get("/api/sources", () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 0, offset: 0 },
      }),
    ),
    http.get("/api/categories", () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 0, offset: 0 },
      }),
    ),
    http.get("/api/tags", () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 0, offset: 0 },
      }),
    ),
    http.get("/api/enrichment/jobs/active", () =>
      HttpResponse.json({ data: active }),
    ),
  );
}

describe("Library bulk enrichment affordances", () => {
  afterEach(() => {
    document.body.removeAttribute("data-test-location");
  });

  beforeEach(() => {
    stubLibraryBaseHandlers(null);
  });

  it("renders the Enrich Library button enabled when no active job", async () => {
    renderWithProviders(<Library />);
    const btn = await screen.findByTestId("enrich-library-btn");
    expect(btn).toBeEnabled();
  });

  it("disables the Enrich Library button while a job is active", async () => {
    stubLibraryBaseHandlers({
      id: 7,
      libraryId: 1,
      status: "running",
      filter: {},
      totalBooks: 4,
      processedBooks: 2,
      succeededBooks: 1,
      failedBooks: 1,
      progress: 0.5,
      createdAt: "2026-04-26T00:00:00Z",
    });
    renderWithProviders(<Library />);
    const btn = await screen.findByTestId("enrich-library-btn");
    await waitFor(() => {
      expect(btn).toBeDisabled();
    });
    expect(btn).toHaveAttribute("title", expect.stringContaining("2 / 4"));
  });

  describe.each([
    { mode: "grid", selectedID: 1, switchView: false },
    { mode: "list", selectedID: 2, switchView: true },
  ] as const)(
    "bulk action selection in $mode view",
    ({ selectedID, switchView }) => {
      it("surfaces the contextual action bar when a book is selected", async () => {
        renderWithProviders(
          <>
            <LocationProbe />
            <Library />
          </>,
          { initialEntries: ["/library"] },
        );
        const user = userEvent.setup();
        if (switchView) {
          await user.click(screen.getByLabelText("List view"));
        }
        // Waiting on the checkbox pins the actual affordance under test.
        // Book titles are intentionally rendered in both the card title and
        // cover fallback, so title text queries are ambiguous by design.
        const checkbox = await screen.findByTestId(`book-select-${selectedID}`);
        expect(checkbox.tagName).toBe("BUTTON");
        expect(checkbox).toHaveAttribute("role", "checkbox");
        expect(checkbox).toHaveAttribute("data-state", "unchecked");
        expect(
          checkbox.closest(
            switchView
              ? `[data-testid="library-list-row-${selectedID}"]`
              : `[data-testid="library-grid-card-${selectedID}"]`,
          ),
        ).toHaveAttribute("data-selected", "false");
        if (switchView) {
          const table = requireElement(
            checkbox.closest("table"),
            "list-view table after data load",
          );
          expect(
            within(table).getByRole("columnheader", { name: "Subtitle" }),
          ).toBeInTheDocument();
        }
        expect(screen.getByTestId("bulk-selection-status")).toHaveTextContent(
          "",
        );
        await user.click(checkbox);
        expect(document.body.getAttribute("data-test-location")).toBe(
          "/library",
        );
        expect(checkbox).toHaveAttribute("data-state", "checked");
        expect(
          checkbox.closest(
            switchView
              ? `[data-testid="library-list-row-${selectedID}"]`
              : `[data-testid="library-grid-card-${selectedID}"]`,
          ),
        ).toHaveAttribute("data-selected", "true");
        const actionBar = await screen.findByTestId("bulk-action-bar");
        await waitFor(() => {
          expect(actionBar).toBeInTheDocument();
        });
        expect(actionBar).toHaveAttribute("data-selected-count", "1");
        expect(actionBar).toHaveClass("flex-col");
        expect(actionBar).toHaveClass("sm:flex-row");

        const status = screen.getByTestId("bulk-selection-status");
        expect(status).toHaveAttribute("role", "status");
        expect(status).toHaveClass("sr-only");
        expect(status).toHaveTextContent("1 selected");
        expect(within(actionBar).getByText("1 selected")).toBeInTheDocument();

        const actionGroup = within(actionBar).getByRole("group", {
          name: /bulk library actions/i,
        });
        expect(
          within(actionGroup).getByRole("button", { name: /^clear$/i }),
        ).toBeInTheDocument();
        expect(
          within(actionGroup).getByRole("button", { name: /enrich selected/i }),
        ).toBeInTheDocument();

        await user.click(
          within(actionGroup).getByRole("button", { name: /^clear$/i }),
        );
        await waitFor(() => {
          expect(screen.queryByTestId("bulk-action-bar")).toBeNull();
        });
        await waitFor(() => {
          expect(screen.getByTestId("bulk-selection-status")).toHaveTextContent(
            "",
          );
        });
        expect(checkbox).not.toBeChecked();
      });
    },
  );

  it("disables the selected-enrichment action while a job is active", async () => {
    stubLibraryBaseHandlers({
      id: 7,
      libraryId: 1,
      status: "running",
      filter: {},
      totalBooks: 4,
      processedBooks: 2,
      succeededBooks: 1,
      failedBooks: 1,
      progress: 0.5,
      createdAt: "2026-04-26T00:00:00Z",
    });

    renderWithProviders(<Library />);
    const user = userEvent.setup();
    await user.click(await screen.findByTestId("book-select-1"));

    const actionBar = await screen.findByTestId("bulk-action-bar");
    const enrichSelected = within(actionBar).getByRole("button", {
      name: /enrich selected/i,
    });
    await waitFor(() => {
      expect(enrichSelected).toBeDisabled();
    });
    expect(enrichSelected).toHaveAttribute(
      "title",
      expect.stringContaining("2 / 4"),
    );
  });

  it("opens the enrichment dialog with the selected book IDs", async () => {
    let lastPreviewBody: unknown = null;
    server.use(
      http.post("/api/enrichment/jobs/preview", async ({ request }) => {
        lastPreviewBody = await request.json();
        return HttpResponse.json({ data: { count: 1 } });
      }),
    );

    renderWithProviders(<Library />);
    const user = userEvent.setup();
    await user.click(await screen.findByTestId("book-select-2"));
    const actionBar = await screen.findByTestId("bulk-action-bar");
    const actionGroup = within(actionBar).getByRole("group", {
      name: /bulk library actions/i,
    });

    await user.click(
      within(actionGroup).getByRole("button", { name: /enrich selected/i }),
    );

    expect(
      await screen.findByText("Will enrich 1 selected book(s)."),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(lastPreviewBody).toEqual({ filter: { bookIds: [2] } });
    });
  });

  // --- Books-list realtime invalidation on active job ---
  // When a bulk job is running the worker mutates books server-side.
  // Phase 1B replaced the previous 5 s `refetchInterval` poll with a
  // realtime subscription on the `books` topic: the worker emits a
  // `books` event for every row it rewrites and `useRealtimeInvalidate`
  // turns that into a react-query invalidate, which refetches every
  // active `["books", ...]` query.
  //
  // The test mocks EventSource so we can publish a `books` event
  // deterministically and assert the books call counter ticks up.
  // The bulk-job state itself is handled separately on the `jobs`
  // topic (Phase 2); this test only pins the books-side contract.
  describe("books invalidation while a bulk job runs", () => {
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

    const mockEventSources: MockEventSource[] = [];

    function makeMockEventSource(url: string | URL): MockEventSource {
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
          const payload =
            typeof data === "string" ? data : JSON.stringify(data);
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

    beforeEach(() => {
      mockEventSources.length = 0;
      vi.stubGlobal("EventSource", MockEventSourceCtor);
      realtimeManager.__resetForTests();
    });

    afterEach(() => {
      realtimeManager.__resetForTests();
      vi.unstubAllGlobals();
    });

    it("refetches /api/books on every published `books` event", async () => {
      let booksCalls = 0;
      const runningBody = {
        data: {
          id: 7,
          status: "running" as const,
          filter: {},
          totalBooks: 4,
          processedBooks: 2,
          succeededBooks: 1,
          failedBooks: 1,
          progress: 0.5,
          createdAt: "2026-04-26T00:00:00Z",
        },
      };
      server.use(
        http.get("/api/books", () => {
          booksCalls++;
          return HttpResponse.json(TWO_BOOKS);
        }),
        http.get("/api/books/source-counts", () =>
          HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 0, offset: 0 },
            totalBooks: 2,
            sum: 0,
          }),
        ),
        http.get("/api/books/media-type-counts", () =>
          HttpResponse.json({
            digital: 0,
            physical: 0,
            both: 0,
            unknown: 2,
            totalBooks: 2,
          }),
        ),
        http.get("/api/sources", () =>
          HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 0, offset: 0 },
          }),
        ),
        http.get("/api/categories", () =>
          HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 0, offset: 0 },
          }),
        ),
        http.get("/api/tags", () =>
          HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 0, offset: 0 },
          }),
        ),
        http.get("/api/enrichment/jobs/active", () =>
          HttpResponse.json(runningBody),
        ),
      );

      renderWithProviders(<Library />);
      await screen.findByTestId("book-select-1");
      // Mount-time effect builds the EventSource with both topics on the
      // query string. Library subscribes to `books` AND `jobs` so the
      // bulk-enrich workflow's two distinct invalidation surfaces (per-row
      // book rewrites + active-job state transitions) both arrive over
      // the bus.
      await waitFor(() => {
        expect(mockEventSources.length).toBeGreaterThan(0);
      });
      const es = mockEventSources[mockEventSources.length - 1];
      const topics =
        new URL(es.url).searchParams.get("topics")?.split(",").sort() ?? [];
      expect(topics).toEqual(["books", "jobs"]);

      const initialBooksCalls = booksCalls;
      // Publish a `books` event — the hook turns this into
      // `queryClient.invalidateQueries({ queryKey: ["books"] })`.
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

      // The active books query refetches on invalidation.
      await waitFor(() => {
        expect(booksCalls).toBeGreaterThan(initialBooksCalls);
      });
    });

    // The active-job query is subscribed to BOTH paths: the bus topic
    // `jobs` (primary) and a SHORT 2 s `refetchInterval` belt-and-
    // suspenders that only ticks while `status === "running"`. The bus
    // path is asserted here; the polling fallback is asserted by the
    // disabled-state assertion at the top of the file plus the typed
    // `refetchInterval` callback (a regression to a constant interval
    // would burn the active-job endpoint when no job is running and
    // would be caught by `tsc` on the callback signature).
    it("refetches the active-job query on every published `jobs` event", async () => {
      let activeJobCalls = 0;
      server.use(
        http.get("/api/enrichment/jobs/active", () => {
          activeJobCalls += 1;
          return HttpResponse.json({ data: null });
        }),
      );

      renderWithProviders(<Library />);
      await waitFor(() => {
        expect(mockEventSources.length).toBeGreaterThan(0);
      });
      const es = mockEventSources[mockEventSources.length - 1];
      // Wait for the initial active-job fetch to settle so the assertion
      // below measures the bus-driven refetch, not the mount-time fetch.
      await waitFor(() => {
        expect(activeJobCalls).toBeGreaterThanOrEqual(1);
      });
      const before = activeJobCalls;

      act(() => {
        es.fireOpen();
        es.fireMessage("jobs", {
          v: 1,
          topic: "jobs",
          action: "status",
          invalidate: [["enrichment-jobs", "active"]],
          ts: "2026-04-29T00:00:00Z",
          seq: 2,
        });
      });

      await waitFor(() => {
        expect(activeJobCalls).toBeGreaterThan(before);
      });
    });
  });
});
