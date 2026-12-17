import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookDetail from "@/pages/BookDetail";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      title: "Fallback Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

function expectShellBackAction(shell: HTMLElement) {
  expect(shell).toHaveAttribute("data-page-shell", "book-detail");
  const actions = shell.querySelector('[data-page-actions="true"]');
  expect(actions).toBeInTheDocument();
  expect(
    within(actions as HTMLElement).getByRole("link", {
      name: /back to library/i,
    }),
  ).toHaveAttribute("href", "/library");
}

describe("BookDetail fallback states", () => {
  it("renders the loading skeleton inside the production page shell", async () => {
    let releaseBook: () => void = () => {};
    const pendingBook = new Promise<void>((resolve) => {
      releaseBook = resolve;
    });
    server.use(
      http.get("/api/books/:id", async () => {
        await pendingBook;
        return HttpResponse.json(bookResponse());
      }),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/101"],
      routePath: "/books/:id",
    });

    try {
      const shell = await screen.findByTestId("book-detail-root");
      expectShellBackAction(shell);
      expect(
        screen.getByRole("heading", { name: /loading book/i }),
      ).toHaveClass("ll-serif");
      const loadingSkeleton = screen.getByTestId(
        "book-detail-loading-skeleton",
      );
      expect(loadingSkeleton).toHaveAttribute("aria-busy", "true");
      expect(
        loadingSkeleton.querySelectorAll(".animate-pulse").length,
      ).toBeGreaterThan(0);
    } finally {
      releaseBook();
    }
  });

  it("renders load errors inside the production page shell", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Book load failed" } },
          { status: 500 },
        ),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/102"],
      routePath: "/books/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /book unavailable/i,
    });
    const shell = screen.getByTestId("book-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(screen.getByText("Couldn't load book details.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /retry/i })).toBeInTheDocument();
  });

  it("renders invalid book IDs inside the production page shell", async () => {
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/not-a-number"],
      routePath: "/books/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /book not found/i,
    });
    const shell = screen.getByTestId("book-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(screen.getByText("Book not found.")).toBeInTheDocument();
  });

  it("renders missing book payloads inside the production page shell", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json({ data: null })),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/103"],
      routePath: "/books/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /book not found/i,
    });
    const shell = screen.getByTestId("book-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(screen.getByText("Book not found.")).toBeInTheDocument();
  });
});
