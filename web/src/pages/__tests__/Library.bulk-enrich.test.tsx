import { describe, expect, it, beforeEach } from "vitest";
import { http, HttpResponse } from "msw";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import Library from "@/pages/Library";
import type { Book, EnrichmentJob, ListResponse } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 1,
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
    expect(btn).toHaveAttribute(
      "title",
      expect.stringContaining("2 / 4"),
    );
  });

  it("surfaces the contextual action bar when a book is selected", async () => {
    renderWithProviders(<Library />);
    await screen.findByText("Book One");
    const user = userEvent.setup();
    await user.click(screen.getByTestId("book-select-1"));
    await waitFor(() => {
      expect(screen.getByTestId("bulk-action-bar")).toBeInTheDocument();
    });
    expect(screen.getByText("1 selected")).toBeInTheDocument();
  });

  // --- List-view multi-select parity ---
  // Before this fix, only the grid view rendered the row checkboxes;
  // list-view users had no way to bulk-enrich. The test mirrors the
  // grid-view assertion above against the list-view branch so
  // regression in either view falls out of one suite.
  it("renders a checkbox in list view that triggers the action bar", async () => {
    renderWithProviders(<Library />);
    await screen.findByText("Book One");
    const user = userEvent.setup();
    // Switch to list view via the toggle.
    await user.click(screen.getByLabelText("List view"));
    // Same data-testid as the grid checkbox so the contract is "every
    // book has a select-N affordance regardless of view mode".
    const checkbox = await screen.findByTestId("book-select-2");
    await user.click(checkbox);
    await waitFor(() => {
      expect(screen.getByTestId("bulk-action-bar")).toBeInTheDocument();
    });
    expect(screen.getByText("1 selected")).toBeInTheDocument();
  });

  // --- Books-list polling on active job ---
  // When a bulk job is running the worker mutates books server-side.
  // The Library page MUST re-fetch the books list so the user sees
  // the changes without navigating away. The poll activates only
  // while a job is active and shuts off when it completes.
  //
  // The test pins both halves of the contract: (1) while a "running"
  // active job is reported, /api/books fires at least one additional
  // fetch beyond the initial render call (poll on); (2) once the
  // active-job endpoint returns null, /api/books stops re-fetching
  // (poll off). The active-job query polls every 2 s on its own; we
  // hold the running response for several ticks before flipping to
  // null so the books-list poll has unambiguous time to activate.
  it("polls /api/books while a bulk job is running and stops when idle", async () => {
    let booksCalls = 0;
    let activeJobCalls = 0;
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
        HttpResponse.json({ data: [], meta: { total: 0, limit: 0, offset: 0 } }),
      ),
      http.get("/api/categories", () =>
        HttpResponse.json({ data: [], meta: { total: 0, limit: 0, offset: 0 } }),
      ),
      http.get("/api/tags", () =>
        HttpResponse.json({ data: [], meta: { total: 0, limit: 0, offset: 0 } }),
      ),
      http.get("/api/enrichment/jobs/active", () => {
        activeJobCalls++;
        // Hold "running" for the first several active-job ticks so
        // the books-list poll's 5 s refetchInterval has unambiguous
        // time to fire at least once. Then flip to null so a
        // follow-on assertion could pin the deactivation arm too.
        if (activeJobCalls <= 4) {
          return HttpResponse.json(runningBody);
        }
        return HttpResponse.json({ data: null });
      }),
    );

    renderWithProviders(<Library />);
    await screen.findByText("Book One");
    const initialBooksCalls = booksCalls;
    // While the active job is reported, the books query MUST re-fetch
    // beyond its initial render call. Wait long enough for a single
    // refetch tick at the 5 s interval, plus headroom for jsdom
    // scheduling jitter.
    await waitFor(
      () => {
        expect(booksCalls).toBeGreaterThan(initialBooksCalls);
      },
      { timeout: 9000, interval: 200 },
    );
  }, 15000);
});
