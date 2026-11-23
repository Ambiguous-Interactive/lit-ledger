import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookForm from "@/pages/BookForm";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown>) {
  return {
    data: {
      id: 1,
      title: "Editable Shell Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookForm page shell", () => {
  it("renders edit mode inside the production page shell", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ subtitle: "Revision notes" })),
      ),
    );

    const { container } = renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });

    const shell = await screen.findByTestId("book-form-root");
    expect(shell).toHaveAttribute("data-page-shell", "book-form");
    const header = container.querySelector('[data-page-header="book-form"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Book form")).toHaveClass("ll-eyebrow");
    const heading = headerScope.getByRole("heading", { name: "Edit Book" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading.className).not.toContain("text-3xl");
    expect(headerScope.getByText("Editable Shell Book")).toBeInTheDocument();
    expect(
      headerScope.getByRole("link", { name: /back to book/i }),
    ).toHaveAttribute("href", "/books/1");
  });

  it("renders create mode inside the production page shell", async () => {
    const { container } = renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    const shell = await screen.findByTestId("book-form-root");
    expect(shell).toHaveAttribute("data-page-shell", "book-form");
    const header = container.querySelector('[data-page-header="book-form"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Book form")).toHaveClass("ll-eyebrow");
    const heading = headerScope.getByRole("heading", {
      name: "Add New Book",
    });
    expect(heading).toHaveClass("ll-serif");
    expect(
      headerScope.queryByText("Editable Shell Book"),
    ).not.toBeInTheDocument();
    expect(
      headerScope.getByRole("link", { name: /back to library/i }),
    ).toHaveAttribute("href", "/library");
  });
});
