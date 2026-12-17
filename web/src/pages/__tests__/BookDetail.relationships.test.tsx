import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookDetail from "@/pages/BookDetail";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  waitFor,
  within,
} from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      title: "Relationship Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

function listResponse<T>(data: T[]) {
  return {
    data,
    meta: { total: data.length, limit: data.length, offset: 0 },
  };
}

describe("BookDetail relationship body", () => {
  it("keeps the relationship card visible while relationships load", async () => {
    let releaseRelationships: () => void = () => {};
    const pendingRelationships = new Promise<void>((resolve) => {
      releaseRelationships = resolve;
    });
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", async () => {
        await pendingRelationships;
        return HttpResponse.json({
          authors: [],
          categoryIds: [],
          tagIds: [],
        });
      }),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    try {
      await screen.findByRole("heading", { name: "Relationship Book" });
      const title = screen.getByText("Authors, Categories & Tags");
      const card = title.closest('[data-card-root="true"]');
      expect(card).toBeInTheDocument();
      const loading = within(card as HTMLElement).getByTestId(
        "book-relationships-loading",
      );
      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(within(loading).getByText("Authors")).toBeInTheDocument();
      expect(within(loading).getByText("Categories")).toBeInTheDocument();
      expect(within(loading).getByText("Tags")).toBeInTheDocument();
    } finally {
      releaseRelationships();
    }
  });

  it("renders relationship load errors in the relationship card", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Relationships failed" } },
          { status: 500 },
        ),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const error = await screen.findByText(
      "Couldn't load authors, categories, and tags.",
    );
    const card = error.closest('[data-card-root="true"]');
    expect(card).toBeInTheDocument();
    expect(within(card as HTMLElement).getByRole("status")).toHaveTextContent(
      "Couldn't load authors, categories, and tags.",
    );
    expect(
      within(card as HTMLElement).getByRole("button", { name: /retry/i }),
    ).toBeInTheDocument();
  });

  it("keeps stale relationship data visible after a failed background refetch", async () => {
    let relationshipRequests = 0;
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", () => {
        relationshipRequests += 1;
        if (relationshipRequests === 1) {
          return HttpResponse.json({
            authors: [{ bookId: 1, authorId: 99, role: "author" }],
            categoryIds: [],
            tagIds: [],
          });
        }
        return HttpResponse.json(
          { error: { code: 500, message: "Relationships failed" } },
          { status: 500 },
        );
      }),
      http.get("/api/authors", () => HttpResponse.json(listResponse([]))),
    );

    const { queryClient } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    expect(await screen.findByText("Author #99")).toBeInTheDocument();

    await queryClient.invalidateQueries({
      queryKey: ["books", 1, "relationships"],
    });
    await waitFor(() => expect(relationshipRequests).toBeGreaterThan(1));

    expect(screen.getByText("Author #99")).toBeInTheDocument();
    expect(
      screen.queryByText("Couldn't load authors, categories, and tags."),
    ).not.toBeInTheDocument();
  });

  it("renders linked authors, categories, and tags as semantic lists", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", () =>
        HttpResponse.json({
          authors: [{ bookId: 1, authorId: 1, role: "author" }],
          categoryIds: [2],
          tagIds: [3],
        }),
      ),
      http.get("/api/authors", () =>
        HttpResponse.json(listResponse([{ id: 1, name: "Ursula K. Le Guin" }])),
      ),
      http.get("/api/categories", () =>
        HttpResponse.json(
          listResponse([{ id: 2, name: "Fiction", slug: "fiction" }]),
        ),
      ),
      http.get("/api/tags", () =>
        HttpResponse.json(
          listResponse([{ id: 3, name: "Hugo", color: "#444" }]),
        ),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    const authors = await screen.findByRole("list", {
      name: /linked authors/i,
    });
    expect(authors).toHaveAttribute("role", "list");
    expect(within(authors).getAllByRole("listitem")).toHaveLength(1);
    expect(
      await within(authors).findByText("Ursula K. Le Guin"),
    ).toBeInTheDocument();

    const categories = await screen.findByRole("list", {
      name: /linked categories/i,
    });
    expect(categories).toHaveAttribute("role", "list");
    expect(within(categories).getAllByRole("listitem")).toHaveLength(1);
    expect(await within(categories).findByText("Fiction")).toBeInTheDocument();

    const tags = await screen.findByRole("list", { name: /linked tags/i });
    expect(tags).toHaveAttribute("role", "list");
    expect(within(tags).getAllByRole("listitem")).toHaveLength(1);
    expect(await within(tags).findByText("Hugo")).toBeInTheDocument();
    expect(tags.querySelector("span[style]")).toHaveStyle({
      backgroundColor: "#444",
    });
  });

  it("preserves fallback relationship labels", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", () =>
        HttpResponse.json({
          authors: [{ bookId: 1, authorId: 99, role: "author" }],
          categoryIds: [88],
          tagIds: [77],
        }),
      ),
      http.get("/api/authors", () => HttpResponse.json(listResponse([]))),
      http.get("/api/categories", () => HttpResponse.json(listResponse([]))),
      http.get("/api/tags", () => HttpResponse.json(listResponse([]))),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    expect(await screen.findByText("Author #99")).toBeInTheDocument();
    expect(await screen.findByText("Category #88")).toBeInTheDocument();
    expect(await screen.findByText("Tag #77")).toBeInTheDocument();
  });

  it("preserves empty relationship copy", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.get("/api/books/:id/relationships", () =>
        HttpResponse.json({
          authors: [],
          categoryIds: [],
          tagIds: [],
        }),
      ),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    expect(await screen.findByText("No authors linked.")).toBeInTheDocument();
    expect(screen.getByText("No categories linked.")).toBeInTheDocument();
    expect(screen.getByText("No tags linked.")).toBeInTheDocument();
  });
});
