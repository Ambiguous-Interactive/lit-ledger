import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";

import {
  renderWithProviders,
  screen,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Dashboard from "@/pages/Dashboard";

// -----------------------------------------------------------------------------
// "Failed to load" must NEVER appear in rendered DOM, regardless of state.
//
// The new severity ladder (`.llm/skills/ui-empty-error-states/SKILL.md`) routes
// every fetch-error surface through `<DataErrorState>`, whose copy is
// "Couldn't load this. Try again." The literal "Failed to load" is forbidden
// in production source by the `lit-ledger/no-raw-data-error-text` ESLint
// rule, but lint catches only static strings. This runtime guard
// complements lint by walking the actual rendered DOM under loading,
// success, error, and empty conditions — catching dynamic injection paths
// (e.g. error.message proxied through a `{...}` expression) that the
// linter cannot.
// -----------------------------------------------------------------------------

function expectNoFailedToLoadText(container: HTMLElement) {
  const matches = within(container).queryAllByText(/failed to load/i);
  if (matches.length > 0) {
    throw new Error(
      `Found ${matches.length} 'Failed to load' instance(s); ` +
        `use the <DataErrorState> primitive instead.`,
    );
  }
}

function emptyList(total = 0) {
  return HttpResponse.json({ data: [], meta: { total, limit: 1, offset: 0 } });
}

function loadingForever() {
  return async () => {
    await delay("infinite");
    return HttpResponse.json({ data: [], meta: { total: 0 } });
  };
}

function emptySourceCounts() {
  return HttpResponse.json({
    data: [
      { source: "calibre", count: 0 },
      { source: "librarything", count: 0 },
      { source: "csv", count: 0 },
      { source: "json", count: 0 },
      { source: "manual", count: 0 },
      { source: "ebook_sync", count: 0 },
    ],
    meta: { total: 6, limit: 6, offset: 0 },
    totalBooks: 0,
    sum: 0,
  });
}

function emptyMediaTypeCounts() {
  return HttpResponse.json({
    digital: 0,
    physical: 0,
    both: 0,
    unknown: 0,
    totalBooks: 0,
  });
}

function error500() {
  return HttpResponse.json({ error: "boom" }, { status: 500 });
}

describe("Dashboard never renders 'Failed to load' text", () => {
  it("loading state: no 'Failed to load' text", async () => {
    server.use(
      http.get("/api/books", loadingForever()),
      http.get("/api/authors", loadingForever()),
      http.get("/api/loans", loadingForever()),
      http.get("/api/contacts", loadingForever()),
      http.get("/api/reading-status/counts", loadingForever()),
      http.get("/api/books/source-counts", loadingForever()),
      http.get("/api/books/media-type-counts", loadingForever()),
    );

    const { container } = renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expectNoFailedToLoadText(container);
  });

  it("success+data state: no 'Failed to load' text", async () => {
    const booksData = [
      {
        id: 1,
        title: "Sample Book",
        source: "manual",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      },
    ];
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({
          data: booksData,
          meta: { total: 1, limit: 5, offset: 0 },
        }),
      ),
      http.get("/api/authors", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 3, limit: 1, offset: 0 },
        }),
      ),
      http.get("/api/loans", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 2, limit: 1, offset: 0 },
        }),
      ),
      http.get("/api/contacts", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 4, limit: 1, offset: 0 },
        }),
      ),
      http.get("/api/reading-status/counts", () =>
        HttpResponse.json({ reading: 1, want_to_read: 2 }),
      ),
      http.get("/api/books/source-counts", () =>
        HttpResponse.json({
          data: [
            { source: "calibre", count: 1 },
            { source: "librarything", count: 0 },
            { source: "csv", count: 0 },
            { source: "json", count: 0 },
            { source: "manual", count: 0 },
            { source: "ebook_sync", count: 0 },
          ],
          meta: { total: 6, limit: 6, offset: 0 },
          totalBooks: 1,
          sum: 1,
        }),
      ),
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 1,
          physical: 0,
          both: 0,
          unknown: 0,
          totalBooks: 1,
        }),
      ),
    );

    const { container } = renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toHaveTextContent("1");
    });
    expectNoFailedToLoadText(container);
  });

  it("error state: no 'Failed to load' text (DataErrorState uses 'Couldn't load')", async () => {
    server.use(
      http.get("/api/books", () => error500()),
      http.get("/api/authors", () => error500()),
      http.get("/api/loans", () => error500()),
      http.get("/api/contacts", () => error500()),
      http.get("/api/reading-status/counts", () => error500()),
      http.get("/api/books/source-counts", () => error500()),
      http.get("/api/books/media-type-counts", () => error500()),
    );

    const { container } = renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    // Wait for at least one error-state element so we know rendering has
    // settled into the failure path before the assertion fires.
    await waitFor(() => {
      const errorStates = container.querySelectorAll(
        '[data-error-state="true"]',
      );
      expect(errorStates.length).toBeGreaterThan(0);
    });
    expectNoFailedToLoadText(container);
  });

  it("success+empty state: no 'Failed to load' text", async () => {
    server.use(
      http.get("/api/books", () => emptyList(0)),
      http.get("/api/authors", () => emptyList(0)),
      http.get("/api/loans", () => emptyList(0)),
      http.get("/api/contacts", () => emptyList(0)),
      http.get("/api/reading-status/counts", () => HttpResponse.json({})),
      http.get("/api/books/source-counts", () => emptySourceCounts()),
      http.get("/api/books/media-type-counts", () => emptyMediaTypeCounts()),
    );

    const { container } = renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });
    expectNoFailedToLoadText(container);
  });
});
