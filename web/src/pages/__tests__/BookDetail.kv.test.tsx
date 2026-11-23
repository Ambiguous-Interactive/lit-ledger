import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, within } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import BookDetail from "@/pages/BookDetail";
import { formatDate } from "@/lib/format";

function bookResponse(overrides: Record<string, unknown>) {
  return {
    data: {
      id: 1,
      title: "Sample Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-02-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookDetail metadata key/value list", () => {
  it("renders core metadata as a semantic key/value list", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            title: "KV Book",
            subtitle: "A structured detail view",
            language: "en",
            pageCount: 321,
            publicationDate: "2020-01-02T00:00:00Z",
          }),
        ),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const list = await screen.findByTestId("book-detail-kv-list");
    expect(list.tagName).toBe("DL");

    const terms = Array.from(list.querySelectorAll("dt")).map((term) =>
      term.textContent?.trim(),
    );
    expect(terms).toEqual([
      "Title",
      "Subtitle",
      "Language",
      "Page Count",
      "Publication Date",
      "Added",
      "Updated",
    ]);

    const scoped = within(list);
    const definitions = Array.from(list.querySelectorAll("dd"));
    expect(
      definitions.map((definition) => definition.textContent?.trim()),
    ).toEqual([
      "KV Book",
      "A structured detail view",
      "en",
      "321",
      formatDate("2020-01-02T00:00:00Z"),
      formatDate("2024-01-01T00:00:00Z"),
      formatDate("2024-02-01T00:00:00Z"),
    ]);
    expect(scoped.getByText("321")).toHaveClass("font-mono");
  });
});
