import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Library from "@/pages/Library";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import type { Book, ListResponse } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 101,
    libraryId: 1,
    title: "Dense Row Book",
    subtitle: "A row contract",
    source: "",
    language: "en",
    pageCount: 321,
    createdAt: "2026-04-26T00:00:00Z",
    updatedAt: "2026-04-26T00:00:00Z",
    ...overrides,
  };
}

function stubBooks(response: ListResponse<Book>) {
  server.use(http.get("/api/books", () => HttpResponse.json(response)));
}

describe("Library list body", () => {
  it("renders list view as a named responsive density table", async () => {
    stubBooks({
      data: [makeBook()],
      meta: { total: 1, limit: 12, offset: 0 },
    });

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    await userEvent.click(
      await screen.findByRole("button", { name: /list view/i }),
    );

    const table = await screen.findByRole("table", {
      name: /library books/i,
    });
    expect(table).toHaveAttribute("data-testid", "library-list-table");
    expect(table).toHaveAttribute("data-density", "comfortable");
    expect(table).toHaveClass("min-w-[52rem]");
    expect(screen.getByText("Library books")).toHaveClass("sr-only");

    const row = await screen.findByTestId("library-list-row-101");
    expect(row).toHaveAttribute("data-density", "comfortable");
    expect(row).toHaveClass("h-14");
    expect(row).toHaveAttribute("data-selected", "false");

    const titleCell = screen.getByText("Dense Row Book").closest("td");
    expect(titleCell).toHaveAttribute("data-column", "title");
    expect(titleCell).toHaveClass("py-2");
  });
});
