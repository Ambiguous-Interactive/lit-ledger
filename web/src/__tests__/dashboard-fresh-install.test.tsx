import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Dashboard from "@/pages/Dashboard";

// -----------------------------------------------------------------------------
// Dashboard "fresh-install" contract.
//
// A new install must paint a clean, welcoming Dashboard regardless of which
// queries return empty / errored data. The invariant is:
//
//   1. All-empty   → Books shows 0 (showWhenZero); Authors / Loans / Contacts
//                    are hidden (hideWhenZero); the source + media-type
//                    strips collapse entirely; reading shelves and recent
//                    sections render <EmptyState>; ZERO error states; ZERO
//                    "Failed to load" text anywhere.
//
//   2. All-error   → Every section renders <DataErrorState> (muted, with a
//                    Retry button); ZERO "Failed to load" text and ZERO
//                    `text-destructive` classNames inside the error
//                    primitives (the new copy is "Couldn't load…").
//
//   3. Mixed       → Sections with data render data; zero-count sections
//                    hide; errored sections render <DataErrorState>; the
//                    page remains coherent.
//
// We mount <Dashboard /> directly (not <AppBody />) so the OnboardGate
// redirect is bypassed — `library_seeded=true` is still the safe default
// from the MSW handlers, but the gate isn't in the render tree here.
// -----------------------------------------------------------------------------

function emptyList(total = 0) {
  return HttpResponse.json({ data: [], meta: { total, limit: 1, offset: 0 } });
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

function error500() {
  return HttpResponse.json({ error: "boom" }, { status: 500 });
}

function expectNoFailedToLoadText() {
  const matches = screen.queryAllByText(/failed to load/i);
  if (matches.length > 0) {
    throw new Error(
      `Found ${matches.length} 'Failed to load' instance(s) in DOM; ` +
        `use the <DataErrorState> primitive instead (copy is "Couldn't load…").`,
    );
  }
}

describe("dashboard fresh-install contract", () => {
  it("all empty: renders cleanly with zero error states and zero noise", async () => {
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

    // Wait for the dashboard to mount and Books StatCard to resolve.
    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });

    // Books renders with `0` (showWhenZero).
    const booksCard = screen.getByTestId("stat-card-books");
    expect(booksCard).toHaveTextContent("0");

    // Authors / Loans / Contacts cards do NOT render (hideWhenZero).
    expect(screen.queryByTestId("stat-card-authors")).toBeNull();
    expect(screen.queryByTestId("stat-card-loans")).toBeNull();
    expect(screen.queryByTestId("stat-card-contacts")).toBeNull();

    // The source strip should collapse (no source has any books, query is
    // resolved + not erroring).
    await waitFor(() => {
      expect(screen.queryByTestId("dashboard-source-strip")).toBeNull();
    });

    // The media-type strip should collapse identically.
    await waitFor(() => {
      expect(screen.queryByTestId("dashboard-media-type-strip")).toBeNull();
    });

    // Currently Reading + Want to Read + Recently Added + Recent Loans all
    // render an <EmptyState> on success-empty.
    await waitFor(() => {
      const emptyStates = container.querySelectorAll<HTMLElement>(
        '[data-empty-state="true"]',
      );
      // Four cards: Currently Reading, Want to Read, Recently Added,
      // Recent Loans.
      expect(emptyStates.length).toBeGreaterThanOrEqual(4);
    });

    // Recently Added carries the "Add Book" CTA. Two such links can render
    // (dashboard header + EmptyState CTA) — assert at least one exists.
    const addBookLinks = screen.getAllByRole("link", { name: /add book/i });
    expect(addBookLinks.length).toBeGreaterThanOrEqual(1);

    // "No loans yet" copy appears for the Recent Loans empty state.
    expect(screen.getByText(/no loans yet/i)).toBeInTheDocument();

    // Crucially: zero `[data-error-state="true"]` elements.
    const errorStates = container.querySelectorAll('[data-error-state="true"]');
    expect(errorStates.length).toBe(0);

    // Crucially: no "Failed to load" text anywhere.
    expectNoFailedToLoadText();
  });

  it("all errors: every section renders <DataErrorState> with Retry, no red noise", async () => {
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

    // Wait for at least one error-state element to land.
    await waitFor(() => {
      const errorStates = container.querySelectorAll(
        '[data-error-state="true"]',
      );
      expect(errorStates.length).toBeGreaterThan(0);
    });

    // Every <DataErrorState> with `onRetry` provides a Retry button.
    const retryButtons = screen.getAllByRole("button", { name: /retry/i });
    expect(retryButtons.length).toBeGreaterThan(0);

    // No literal "Failed to load" text — the new primitive copy is
    // "Couldn't load this. Try again."
    expectNoFailedToLoadText();

    // The new primitive is muted, not destructive: no `text-destructive`
    // className inside an error display.
    const errorEls = Array.from(
      container.querySelectorAll<HTMLElement>('[data-error-state="true"]'),
    );
    for (const el of errorEls) {
      // Walk the subtree (including the wrapper itself) and assert no
      // descendant carries the destructive token.
      const destructiveDescendants = el.querySelectorAll(
        "[class*='text-destructive']",
      );
      expect(destructiveDescendants.length).toBe(0);
      expect(el.className).not.toMatch(/text-destructive/);
    }
  });

  it("mixed: data + empty + error renders coherently", async () => {
    // books succeeds with 5 entries; authors/contacts succeed empty; loans
    // returns 500. Source + media-type counts succeed with non-zero books
    // so the Books summary stays coherent.
    const booksData = Array.from({ length: 5 }, (_, i) => ({
      id: i + 1,
      title: `Book ${i + 1}`,
      source: "manual",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
    }));
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({
          data: booksData,
          meta: { total: 5, limit: 5, offset: 0 },
        }),
      ),
      http.get("/api/authors", () => emptyList(0)),
      http.get("/api/loans", () => error500()),
      http.get("/api/contacts", () => emptyList(0)),
      http.get("/api/reading-status/counts", () => HttpResponse.json({})),
      http.get("/api/books/source-counts", () => emptySourceCounts()),
      http.get("/api/books/media-type-counts", () => emptyMediaTypeCounts()),
    );

    const { container } = renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });

    // Books shows 5.
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toHaveTextContent("5");
    });

    // Authors and Contacts hide (hideWhenZero) once their queries resolve
    // to zero.
    await waitFor(() => {
      expect(screen.queryByTestId("stat-card-authors")).toBeNull();
      expect(screen.queryByTestId("stat-card-contacts")).toBeNull();
    });

    // Loans card should render as an error state — `isError` keeps the
    // tile visible (hide-when-zero only fires on resolved-success).
    await waitFor(() => {
      expect(screen.getByTestId("stat-card-loans")).toBeInTheDocument();
    });

    // At least one DataErrorState somewhere on the page (Loans card +
    // Recent Loans section both error).
    await waitFor(() => {
      const errorStates = container.querySelectorAll(
        '[data-error-state="true"]',
      );
      expect(errorStates.length).toBeGreaterThan(0);
    });

    // Coherence check: still no "Failed to load" text.
    expectNoFailedToLoadText();
  });
});
