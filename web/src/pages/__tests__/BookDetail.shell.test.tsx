import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookDetail from "@/pages/BookDetail";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown>) {
  return {
    data: {
      id: 1,
      title: "Shell Book",
      source: "calibre",
      mediaType: "digital",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookDetail page shell", () => {
  it("renders book details inside the production page shell", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            subtitle: "A page shell migration",
          }),
        ),
      ),
    );

    const { container } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const heading = await screen.findByRole("heading", { name: "Shell Book" });
    const shell = screen.getByTestId("book-detail-root");
    expect(shell).toHaveAttribute("data-page-shell", "book-detail");
    const header = container.querySelector('[data-page-header="book-detail"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(screen.getByText("Book detail")).toHaveClass("ll-eyebrow");

    expect(heading).toHaveClass("ll-serif");
    expect(heading.className).not.toContain("text-3xl");

    expect(headerScope.getByText("A page shell migration")).toBeInTheDocument();
    expect(headerScope.getByTestId("source-badge")).toHaveAttribute(
      "data-source",
      "calibre",
    );
    expect(headerScope.getByText("Digital")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /back to library/i }),
    ).toHaveAttribute("href", "/library");
    expect(screen.getByRole("link", { name: /edit/i })).toHaveAttribute(
      "href",
      "/books/1/edit",
    );
    expect(
      screen.getByRole("button", { name: /calibre history/i }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /delete/i })).toBeInTheDocument();
  });
});
