import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Library from "@/pages/Library";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  within,
} from "@/test/test-utils";
import type { Book, ListResponse } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 130,
    libraryId: 1,
    title: "Responsive Controls",
    source: "",
    createdAt: "2026-04-27T00:00:00Z",
    updatedAt: "2026-04-27T00:00:00Z",
    ...overrides,
  };
}

function stubBooks(response: ListResponse<Book>) {
  server.use(http.get("/api/books", () => HttpResponse.json(response)));
}

describe("Library responsive controls", () => {
  it("keeps search and view controls mobile-safe in catalog mode", async () => {
    stubBooks({
      data: [makeBook()],
      meta: { total: 24, limit: 12, offset: 0 },
    });

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    const searchForm = await screen.findByRole("search", {
      name: "Search library books",
    });
    expect(searchForm).toHaveAttribute("data-testid", "library-search-form");
    expect(searchForm).toHaveClass(
      "flex-col",
      "sm:flex-row",
      "sm:items-center",
    );
    expect(
      within(searchForm).getByRole("searchbox", { name: "Search books" }),
    ).toHaveAttribute("type", "search");
    expect(
      within(searchForm).getByTestId("library-search-input-wrap"),
    ).toHaveClass("min-w-0", "w-full", "sm:flex-1");

    const toolbar = screen.getByTestId("library-view-toolbar");
    expect(toolbar).toHaveClass(
      "flex-col",
      "gap-2",
      "sm:flex-row",
      "sm:items-center",
      "sm:justify-between",
    );
    const viewToggle = screen.getByRole("group", {
      name: "Library view mode",
    });
    expect(viewToggle).toHaveAttribute("data-testid", "library-view-toggle");
    expect(viewToggle).toHaveClass("shrink-0");
    const gridViewButton = within(viewToggle).getByRole("button", {
      name: "Grid view",
    });
    const listViewButton = within(viewToggle).getByRole("button", {
      name: "List view",
    });
    expect(gridViewButton).toHaveAttribute("aria-pressed", "true");
    expect(listViewButton).toHaveAttribute("aria-pressed", "false");
    await userEvent.click(listViewButton);
    expect(await screen.findByTestId("library-list-table")).toBeInTheDocument();
    expect(gridViewButton).toHaveAttribute("aria-pressed", "false");
    expect(listViewButton).toHaveAttribute("aria-pressed", "true");
    expect(await screen.findByTestId("library-pagination-summary")).toHaveClass(
      "text-left",
      "sm:text-right",
    );
    expect(screen.getByTestId("library-pagination-controls")).toHaveClass(
      "flex-wrap",
    );
  });

  it("keeps search-mode controls mobile-safe without rendering an empty view placeholder", async () => {
    server.use(
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [makeBook({ id: 131, title: "Search Result" })],
          meta: { total: 1, limit: 12, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=result"],
      routePath: "/library",
    });

    const searchForm = await screen.findByRole("search", {
      name: "Search library books",
    });
    expect(searchForm).toHaveClass("flex-col", "sm:flex-row");
    expect(
      within(searchForm).getByRole("searchbox", { name: "Search books" }),
    ).toHaveAttribute("type", "search");
    expect(screen.getByRole("button", { name: "Clear search" })).toHaveClass(
      "self-end",
      "sm:self-auto",
    );

    const toolbar = screen.getByTestId("library-view-toolbar");
    expect(toolbar).toHaveAttribute("data-search-mode", "true");
    expect(screen.queryByTestId("library-view-toggle")).not.toBeInTheDocument();
    expect(
      await screen.findByTestId("library-pagination-summary"),
    ).toHaveTextContent("Showing 1\u20131 of 1 books");
  });
});
