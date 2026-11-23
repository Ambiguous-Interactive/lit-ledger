import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Library from "@/pages/Library";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";
import type { Book, ListResponse } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 202,
    libraryId: 1,
    title: "Responsive Grid Book",
    subtitle: "A card contract",
    source: "",
    language: "en",
    createdAt: "2026-04-26T00:00:00Z",
    updatedAt: "2026-04-26T00:00:00Z",
    ...overrides,
  };
}

function stubBooks(response: ListResponse<Book>) {
  server.use(http.get("/api/books", () => HttpResponse.json(response)));
}

describe("Library grid body", () => {
  it("renders grid view with responsive card-grid density hooks", async () => {
    stubBooks({
      data: [makeBook()],
      meta: { total: 1, limit: 12, offset: 0 },
    });

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    const grid = await screen.findByTestId("library-grid");
    expect(grid).toHaveAttribute("data-density", "comfortable");
    expect(grid).toHaveClass(
      "grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))]",
      "gap-4",
      "sm:gap-6",
    );

    const card = await screen.findByTestId("library-grid-card-202");
    expect(card).toHaveAttribute("data-density", "comfortable");
    expect(card).toHaveAttribute("data-selected", "false");
    expect(card).toHaveClass("min-w-0");
    expect(within(card).getByTestId("book-card-surface")).toBeInTheDocument();
  });
});
