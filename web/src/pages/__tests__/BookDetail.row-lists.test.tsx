import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookDetail from "@/pages/BookDetail";
import { formatDate } from "@/lib/format";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      title: "Rows Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookDetail row lists", () => {
  it("renders loan history loading as a named busy status", async () => {
    let releaseLoans: () => void = () => {};
    const pendingLoans = new Promise<void>((resolve) => {
      releaseLoans = resolve;
    });

    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/loans", async () => {
        await pendingLoans;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    try {
      const loanCard = await screen.findByTestId("book-loan-history");
      const loading = within(loanCard).getByRole("status", {
        name: /loading loan history/i,
      });

      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute(
        "data-testid",
        "book-loan-history-loading",
      );
    } finally {
      releaseLoans();
    }
  });

  it("renders available editions and format copies as named markerless lists", async () => {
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
            formats: [
              {
                id: 20,
                bookId: 1,
                format: "epub",
                sizeBytes: 2048,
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

    const availableAs = await screen.findByRole("list", {
      name: /available editions/i,
    });
    expect(availableAs).toHaveAttribute("role", "list");
    expect(within(availableAs).getAllByRole("listitem")).toHaveLength(2);
    // A button rather than a link: the download endpoint needs a bearer
    // session, which a browser-issued navigation cannot carry.
    const availableDownload = within(availableAs).getByRole("button", {
      name: /download/i,
    });
    expect(availableDownload).toHaveAccessibleName("Download epub");
    expect(availableDownload).toHaveClass("h-8", "px-3");

    const copies = screen.getByRole("list", { name: /edition copies/i });
    expect(copies).toHaveAttribute("role", "list");
    expect(within(copies).getAllByRole("listitem")).toHaveLength(1);
    expect(within(copies).getByText("2.0 KB")).toBeInTheDocument();
    expect(
      within(copies).getByRole("button", { name: /download/i }),
    ).toHaveClass("h-8", "px-3");
  });

  it("renders populated loan history as a named markerless list", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 30,
              bookInstanceId: 1,
              contactId: 44,
              type: "loan",
              dateOut: "2024-03-04T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-03-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const loans = await screen.findByRole("list", { name: /loan history/i });
    expect(loans).toHaveAttribute("role", "list");
    expect(within(loans).getAllByRole("listitem")).toHaveLength(1);
    expect(
      within(loans).getByRole("link", { name: /contact #44/i }),
    ).toHaveAttribute("href", "/contacts/44");
    expect(loans).toHaveTextContent(`Checked out ${formatDate("2024-03-04")}`);
    expect(within(loans).getByText("Active")).toBeInTheDocument();
  });

  it("renders empty editions and loan history through shared empty states", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            formats: [],
            editions: [],
          }),
        ),
      ),
      http.get("/api/books/:id/loans", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const editionsCopy = await screen.findByText("No editions yet.");
    const editionsCard = editionsCopy.closest('[data-card-root="true"]');
    expect(editionsCard).toBeInTheDocument();
    const editionsEmpty = within(editionsCard as HTMLElement).getByRole(
      "status",
    );
    expect(editionsEmpty).toHaveAttribute("data-empty-state", "true");
    expect(editionsEmpty).toHaveAttribute("data-compact", "true");
    expect(editionsEmpty).toHaveTextContent("No editions yet.");

    const loanCopy = await screen.findByText(
      "No loan history available for this book yet.",
    );
    const loanCard = loanCopy.closest('[data-card-root="true"]');
    expect(loanCard).toBeInTheDocument();
    const loanEmpty = within(loanCard as HTMLElement).getByRole("status");
    expect(loanEmpty).toHaveAttribute("data-empty-state", "true");
    expect(loanEmpty).toHaveAttribute("data-compact", "true");
    expect(loanEmpty).toHaveTextContent(
      "No loan history available for this book yet.",
    );
  });
});
