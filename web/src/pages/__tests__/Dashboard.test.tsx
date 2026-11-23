import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import {
  renderWithProviders,
  screen,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Dashboard from "@/pages/Dashboard";
import { requireElement } from "@/test/dom-assertions";

function listWithTotal(total: number) {
  return { data: [], meta: { total, limit: 20, offset: 0 } };
}

describe("Dashboard", () => {
  it("renders without crashing", async () => {
    renderWithProviders(<Dashboard />);
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("renders inside the production page shell", async () => {
    const { container } = renderWithProviders(<Dashboard />);

    const shell = await screen.findByTestId("dashboard-root");
    expect(shell).toHaveAttribute("data-page-shell", "dashboard");
    expect(
      container.querySelector('[data-page-header="dashboard"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Collection overview")).toHaveClass("ll-eyebrow");
    const heading = screen.getByRole("heading", { name: "Dashboard" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading.className).not.toContain("text-[");
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<Dashboard />);
    expect(container.firstChild).toBeTruthy();
  });

  it("every summary stat card wraps an anchor with a routable href", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(42))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(9))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(3))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(7))),
    );
    renderWithProviders(<Dashboard />);

    const books = await screen.findByTestId("stat-card-books");
    const authors = await screen.findByTestId("stat-card-authors");
    const loans = await screen.findByTestId("stat-card-loans");
    const contacts = await screen.findByTestId("stat-card-contacts");

    // Each stat-card root is itself a <Link> (anchor) with a non-empty href.
    for (const card of [books, authors, loans, contacts]) {
      expect(card.tagName).toBe("A");
      expect(card.getAttribute("href")).toBeTruthy();
    }
    expect(books.getAttribute("href")).toBe("/library");
    expect(authors.getAttribute("href")).toBe("/library");
    expect(loans.getAttribute("href")).toBe("/loans");
    expect(contacts.getAttribute("href")).toBe("/contacts");
  });

  it("reading-shelf count badges are wrapped in navigable links", async () => {
    server.use(
      http.get("/api/reading-status/counts", () =>
        HttpResponse.json({ reading: 4, want_to_read: 11 }),
      ),
    );
    renderWithProviders(<Dashboard />);

    // Badges render numeric text; finding the text and asserting the
    // nearest anchor has the right query-scoped href is the robust assertion.
    const readingBadge = await screen.findByText("4");
    const wantBadge = await screen.findByText("11");

    const readingAnchor = requireElement(
      readingBadge.closest("a"),
      "reading shelf link",
    );
    const wantAnchor = requireElement(
      wantBadge.closest("a"),
      "want-to-read link",
    );
    expect(readingAnchor).toHaveAttribute(
      "href",
      "/library?readingStatus=reading",
    );
    expect(wantAnchor).toHaveAttribute(
      "href",
      "/library?readingStatus=want_to_read",
    );
  });

  it("reading-shelf count badge links still render zero counts", async () => {
    server.use(
      http.get("/api/reading-status/counts", () =>
        HttpResponse.json({ reading: 0, want_to_read: 0 }),
      ),
    );
    renderWithProviders(<Dashboard />);

    const readingShelfTitle = await screen.findByText(/Currently Reading/i);
    const wantShelfTitle = await screen.findByText(/Want to Read/i);
    const readingCard = requireElement(
      readingShelfTitle.closest<HTMLElement>('[data-card-root="true"]'),
      "currently reading card",
    );
    const wantCard = requireElement(
      wantShelfTitle.closest<HTMLElement>('[data-card-root="true"]'),
      "want-to-read card",
    );
    const readingBadge = within(readingCard).getByText("0");
    const wantBadge = within(wantCard).getByText("0");

    expect(
      requireElement(readingBadge.closest("a"), "reading zero-count link"),
    ).toHaveAttribute("href", "/library?readingStatus=reading");
    expect(
      requireElement(wantBadge.closest("a"), "want-to-read zero-count link"),
    ).toHaveAttribute("href", "/library?readingStatus=want_to_read");
  });

  it("recent loan rows link to /contacts/:contactId", async () => {
    server.use(
      http.get("/api/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              bookInstanceId: 5,
              contactId: 77,
              type: "lend",
              dateOut: "2024-01-01T00:00:00Z",
              createdAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Dashboard />);

    const rows = await screen.findAllByTestId("linked-list-row");
    // At least one row must link to /contacts/77.
    const hrefs = rows.map((r) => r.getAttribute("href"));
    expect(hrefs).toContain("/contacts/77");
  });

  it("recently added rows link to /books/:id", async () => {
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("sort") === "-created") {
          return HttpResponse.json({
            data: [
              {
                id: 42,
                title: "Recent Book",
                source: "calibre",
                createdAt: "2024-01-01T00:00:00Z",
                updatedAt: "2024-01-01T00:00:00Z",
              },
            ],
            meta: { total: 1, limit: 5, offset: 0 },
          });
        }
        return HttpResponse.json(listWithTotal(1));
      }),
    );
    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByText("Recent Book")).toBeInTheDocument();
    });
    const row = requireElement(
      screen.getByText("Recent Book").closest("a"),
      "recent book link",
    );
    expect(row).toHaveAttribute("href", "/books/42");
  });

  it("media-type strip hides zero-count categories", async () => {
    server.use(
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 5,
          physical: 0,
          both: 2,
          unknown: 0,
          totalBooks: 7,
        }),
      ),
    );
    renderWithProviders(<Dashboard />);

    // Wait for counts to resolve, then assert only the non-zero slots render.
    await waitFor(() => {
      expect(
        screen.queryByTestId("stat-card-media-type-physical"),
      ).not.toBeInTheDocument();
    });
    expect(
      screen.getByTestId("stat-card-media-type-digital"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("stat-card-media-type-both")).toBeInTheDocument();
    expect(
      screen.queryByTestId("stat-card-media-type-unknown"),
    ).not.toBeInTheDocument();
  });

  it("media-type strip is fully hidden when all counts are zero", async () => {
    // Default handler already returns all-zero counts, but be explicit.
    server.use(
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 0,
          physical: 0,
          both: 0,
          unknown: 0,
          totalBooks: 0,
        }),
      ),
    );
    renderWithProviders(<Dashboard />);

    // Wait for the counts query to resolve, then assert the strip is gone.
    // The summary strip always renders, so wait on a summary card first.
    await screen.findByTestId("stat-card-books");
    await waitFor(() => {
      expect(
        screen.queryByTestId("dashboard-media-type-strip"),
      ).not.toBeInTheDocument();
    });
  });

  it("renders the top-right Add Book link", async () => {
    renderWithProviders(<Dashboard />);
    // Two "Add Book" affordances exist in the empty-state path, but the
    // header one is always present; match by role + href.
    const links = await screen.findAllByRole("link", { name: /Add Book/i });
    const hrefs = links.map((a) => a.getAttribute("href"));
    expect(hrefs).toContain("/books/new");
  });

  // Summary-card error branches: each count endpoint fails independently.
  // The card's anchor must still render (nav keeps working) AND the body
  // must surface a DataErrorState (data-error-state="true") so users see
  // the data-layer status. We assert on the data-attribute contract rather
  // than copy so the test survives future message changes.
  const summaryCases = [
    {
      name: "/api/books fails",
      handler: http.get("/api/books", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
      testId: "stat-card-books",
      href: "/library",
    },
    {
      name: "/api/authors fails",
      handler: http.get("/api/authors", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
      testId: "stat-card-authors",
      href: "/library",
    },
    {
      name: "/api/loans fails",
      handler: http.get("/api/loans", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
      testId: "stat-card-loans",
      href: "/loans",
    },
    {
      name: "/api/contacts fails",
      handler: http.get("/api/contacts", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
      testId: "stat-card-contacts",
      href: "/contacts",
    },
  ] as const;

  for (const c of summaryCases) {
    it(`summary card remains a navigable link + surfaces a data-error-state when ${c.name}`, async () => {
      server.use(c.handler);
      const { container } = renderWithProviders(<Dashboard />);
      const card = await screen.findByTestId(c.testId);
      expect(card.tagName).toBe("A");
      expect(card.getAttribute("href")).toBe(c.href);
      await waitFor(() => {
        // The DataErrorState primitive stamps `data-error-state="true"` on
        // its wrapper. At least one such element must appear once the
        // failing endpoint resolves into the error branch.
        expect(
          container.querySelectorAll('[data-error-state="true"]').length,
        ).toBeGreaterThan(0);
      });
    });
  }

  // Zero-policy on summary strip: Authors / Loans / Contacts hide when their
  // count resolves to zero; Books stays visible (showWhenZero) so the
  // headline KPI is always present even on a fresh install.
  it("hides Authors / Loans / Contacts cards when their count is zero, keeps Books", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(0))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(0))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(0))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(0))),
    );
    renderWithProviders(<Dashboard />);

    // Books always renders even at zero.
    expect(await screen.findByTestId("stat-card-books")).toBeInTheDocument();

    // The other three should resolve to zero and disappear.
    await waitFor(() => {
      expect(screen.queryByTestId("stat-card-authors")).not.toBeInTheDocument();
    });
    expect(screen.queryByTestId("stat-card-loans")).not.toBeInTheDocument();
    expect(screen.queryByTestId("stat-card-contacts")).not.toBeInTheDocument();
  });

  it("shows all summary cards when their counts are non-zero", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(5))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(2))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(3))),
    );
    renderWithProviders(<Dashboard />);

    expect(await screen.findByTestId("stat-card-books")).toBeInTheDocument();
    expect(await screen.findByTestId("stat-card-authors")).toBeInTheDocument();
    expect(await screen.findByTestId("stat-card-loans")).toBeInTheDocument();
    expect(await screen.findByTestId("stat-card-contacts")).toBeInTheDocument();
  });

  // Source strip: filters per-card by source count and collapses the entire
  // section when no source has any books.
  it("source strip filters to only sources with > 0 books", async () => {
    server.use(
      http.get("/api/books/source-counts", () =>
        HttpResponse.json({
          data: [
            { source: "calibre", count: 4 },
            { source: "librarything", count: 0 },
            { source: "csv", count: 0 },
            { source: "json", count: 0 },
            { source: "manual", count: 1 },
            { source: "ebook_sync", count: 0 },
          ],
          meta: { total: 6, limit: 6, offset: 0 },
          totalBooks: 5,
          sum: 5,
        }),
      ),
    );
    renderWithProviders(<Dashboard />);

    await screen.findByTestId("dashboard-source-strip");

    expect(
      await screen.findByTestId("stat-card-source-calibre"),
    ).toBeInTheDocument();
    expect(
      await screen.findByTestId("stat-card-source-manual"),
    ).toBeInTheDocument();
    // Sources with zero counts are hidden.
    expect(
      screen.queryByTestId("stat-card-source-librarything"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("stat-card-source-ebook_sync"),
    ).not.toBeInTheDocument();
  });

  it("source strip collapses entirely when no source has books", async () => {
    // Default msw handler already returns all-zero counts; explicitly
    // restate for clarity / future-proofing.
    server.use(
      http.get("/api/books/source-counts", () =>
        HttpResponse.json({
          data: [
            { source: "calibre", count: 0 },
            { source: "librarything", count: 0 },
            { source: "manual", count: 0 },
            { source: "ebook_sync", count: 0 },
          ],
          meta: { total: 4, limit: 4, offset: 0 },
          totalBooks: 0,
          sum: 0,
        }),
      ),
    );
    renderWithProviders(<Dashboard />);

    // Wait for the page to mount via a stable anchor (Books has showWhenZero).
    await screen.findByTestId("stat-card-books");
    await waitFor(() => {
      expect(
        screen.queryByTestId("dashboard-source-strip"),
      ).not.toBeInTheDocument();
    });
  });

  // Empty-state replacements: assert by `[data-empty-state="true"]` rather
  // than literal copy so future text changes don't break tests.
  it("renders an EmptyState in the Recently Added section when no books exist", async () => {
    // All books endpoints return empty lists by default (msw-handlers).
    const { container } = renderWithProviders(<Dashboard />);

    // Wait for query to settle.
    await waitFor(() => {
      expect(
        container.querySelectorAll('[data-empty-state="true"]').length,
      ).toBeGreaterThan(0);
    });
    // The Recently Added section renders the only EmptyState with an action;
    // verify the action wires to /books/new.
    const links = await screen.findAllByRole("link", { name: /Add Book/i });
    const hrefs = links.map((a) => a.getAttribute("href"));
    expect(hrefs).toContain("/books/new");
  });

  it("renders an EmptyState in Recent Loans when no loans exist", async () => {
    const { container } = renderWithProviders(<Dashboard />);

    await waitFor(() => {
      // At least one EmptyState is on the page; the Recent Loans card
      // contributes one of them.
      expect(
        container.querySelectorAll('[data-empty-state="true"]').length,
      ).toBeGreaterThan(0);
    });
    expect(screen.getByText(/No loans yet/i)).toBeInTheDocument();
  });

  // Error-state replacements: assert by `[data-error-state="true"]`.
  it("renders a DataErrorState in Currently Reading when its query fails", async () => {
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("readingStatus") === "reading") {
          return HttpResponse.json({ error: { code: 500 } }, { status: 500 });
        }
        return HttpResponse.json(listWithTotal(0));
      }),
    );
    const { container } = renderWithProviders(<Dashboard />);

    // Find the Currently Reading section by its title text, then assert
    // a DataErrorState renders inside.
    const headingText = await screen.findByText(/Currently Reading/i);
    const card = headingText.closest('[data-card-root="true"]');
    expect(card).not.toBeNull();
    await waitFor(() => {
      expect(
        within(card as HTMLElement).getByText(/Couldn'?t load this/i),
      ).toBeInTheDocument();
    });
    expect(
      container.querySelectorAll('[data-error-state="true"]').length,
    ).toBeGreaterThan(0);
  });

  it("renders a DataErrorState in Recent Loans when its query fails", async () => {
    server.use(
      http.get("/api/loans", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
    );
    const { container } = renderWithProviders(<Dashboard />);

    const headingText = await screen.findByText(/Recent Loans/i);
    const card = headingText.closest('[data-card-root="true"]');
    expect(card).not.toBeNull();
    await waitFor(() => {
      expect(
        within(card as HTMLElement).getByText(/Couldn'?t load this/i),
      ).toBeInTheDocument();
    });
    expect(
      container.querySelectorAll('[data-error-state="true"]').length,
    ).toBeGreaterThan(0);
  });

  it("renders a DataErrorState in the media-type strip when its query fails", async () => {
    server.use(
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
    );
    const { container } = renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("media-type-strip-error")).toBeInTheDocument();
    });
    expect(
      container.querySelectorAll('[data-error-state="true"]').length,
    ).toBeGreaterThan(0);
  });

  it("renders a navigable shell (title, summary strip, shelves) even when recent lists fail", async () => {
    // Break both recent lists. The top-level Dashboard structure must still
    // render — title, summary strip StatCards, and the reading shelf cards.
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        if (
          url.searchParams.get("sort") === "-created" ||
          url.searchParams.get("readingStatus") === "reading" ||
          url.searchParams.get("readingStatus") === "want_to_read"
        ) {
          return HttpResponse.json({ error: { code: 500 } }, { status: 500 });
        }
        return HttpResponse.json(listWithTotal(1));
      }),
      http.get("/api/loans", () =>
        HttpResponse.json({ error: { code: 500 } }, { status: 500 }),
      ),
    );
    renderWithProviders(<Dashboard />);

    // Title + summary strip survive.
    expect(
      await screen.findByRole("heading", { name: /Dashboard/i }),
    ).toBeInTheDocument();
    expect(await screen.findByTestId("stat-card-books")).toBeInTheDocument();

    // Reading shelves still render their titles — the page is not a
    // dead-end even when every list endpoint fails. CardTitle renders as
    // <div>, not an <h*>, so assert by text.
    expect(await screen.findByText(/Currently Reading/i)).toBeInTheDocument();
    expect(await screen.findByText(/Want to Read/i)).toBeInTheDocument();
  });
});
