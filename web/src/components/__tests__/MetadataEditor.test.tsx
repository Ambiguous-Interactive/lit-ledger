import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import MetadataEditor from "@/components/MetadataEditor";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";

function listResponse<T>(data: T[]) {
  return {
    data,
    meta: { total: data.length, limit: data.length, offset: 0 },
  };
}

function relationshipsResponse(
  overrides: Partial<{
    authors: { bookId: number; authorId: number; role: string }[];
    categoryIds: number[];
    tagIds: number[];
  }> = {},
) {
  return { authors: [], categoryIds: [], tagIds: [], ...overrides };
}

function expectErrorBanner(alert: HTMLElement, message: string) {
  expect(alert).toHaveTextContent(message);
  expect(alert).toHaveClass("border-destructive/30", "bg-destructive/10");
  expect(alert.querySelector('[data-banner-title="true"]')).toHaveTextContent(
    message,
  );
}

function stubMetadataOptions(
  relationships: ReturnType<
    typeof relationshipsResponse
  > = relationshipsResponse(),
) {
  server.use(
    http.get("/api/books/:id/relationships", () =>
      HttpResponse.json(relationships),
    ),
    http.get("/api/authors", () =>
      HttpResponse.json(
        listResponse([
          { id: 1, name: "Ursula K. Le Guin" },
          { id: 2, name: "Octavia Butler" },
        ]),
      ),
    ),
    http.get("/api/categories", () =>
      HttpResponse.json(
        listResponse([{ id: 3, name: "Fiction", slug: "fiction" }]),
      ),
    ),
    http.get("/api/tags", () =>
      HttpResponse.json(listResponse([{ id: 4, name: "Hugo", color: "#444" }])),
    ),
  );
}

describe("MetadataEditor", () => {
  it("wires metadata controls through shared form fields", async () => {
    stubMetadataOptions();

    renderWithProviders(<MetadataEditor bookId={42} />);

    const authorSelect = await screen.findByRole("combobox", {
      name: /add author/i,
    });
    expect(
      authorSelect.closest('[data-form-field="metadata-author-select"]'),
    ).toBeInTheDocument();
    expect(authorSelect).toHaveAccessibleDescription(
      "Link an existing author to this book.",
    );

    const quickAdd = screen.getByLabelText(/quick add author/i);
    expect(
      quickAdd.closest('[data-form-field="metadata-author-new"]'),
    ).toBeInTheDocument();
    expect(quickAdd).toHaveAccessibleDescription(
      "Create an author and link them to this book.",
    );

    const categorySelect = screen.getByRole("combobox", {
      name: /add category/i,
    });
    expect(
      categorySelect.closest('[data-form-field="metadata-category-select"]'),
    ).toBeInTheDocument();
    expect(categorySelect).toHaveAccessibleDescription(
      "Link an existing category to this book.",
    );

    const tagSelect = screen.getByRole("combobox", { name: /add tag/i });
    expect(
      tagSelect.closest('[data-form-field="metadata-tag-select"]'),
    ).toBeInTheDocument();
    expect(tagSelect).toHaveAccessibleDescription(
      "Link an existing tag to this book.",
    );
  });

  it("renders linked relationships as lists with shared remove icon buttons", async () => {
    stubMetadataOptions(
      relationshipsResponse({
        authors: [{ bookId: 42, authorId: 1, role: "author" }],
        categoryIds: [3],
        tagIds: [4],
      }),
    );

    renderWithProviders(<MetadataEditor bookId={42} />);

    const authors = await screen.findByRole("list", {
      name: /linked authors/i,
    });
    const removeAuthor = await screen.findByRole("button", {
      name: /remove ursula k\. le guin/i,
    });
    expect(authors).toHaveTextContent("Ursula K. Le Guin");
    expect(removeAuthor).toHaveAttribute("title", "Remove Ursula K. Le Guin");
    expect(removeAuthor).toHaveClass("h-8", "w-8");

    const categories = screen.getByRole("list", {
      name: /linked categories/i,
    });
    await screen.findByRole("button", { name: /remove fiction/i });
    expect(categories).toHaveTextContent("Fiction");
    expect(
      screen.getByRole("button", { name: /remove fiction/i }),
    ).toHaveAttribute("title", "Remove Fiction");

    const tags = screen.getByRole("list", { name: /linked tags/i });
    await screen.findByRole("button", { name: /remove hugo/i });
    expect(tags).toHaveTextContent("Hugo");
    expect(screen.getByRole("button", { name: /remove hugo/i })).toHaveClass(
      "h-8",
      "w-8",
    );
  });

  it("submits remove payloads and disables controls while the save is pending", async () => {
    stubMetadataOptions(
      relationshipsResponse({
        authors: [
          { bookId: 42, authorId: 1, role: "author" },
          { bookId: 42, authorId: 2, role: "author" },
        ],
        categoryIds: [3],
        tagIds: [4],
      }),
    );
    let submitted: unknown;
    let releaseSave: () => void = () => {};
    const savePending = new Promise<void>((resolve) => {
      releaseSave = resolve;
    });
    server.use(
      http.put("/api/books/:id/relationships", async ({ request }) => {
        submitted = await request.json();
        await savePending;
        return HttpResponse.json(
          relationshipsResponse({
            authors: [{ bookId: 42, authorId: 2, role: "author" }],
            categoryIds: [3],
            tagIds: [4],
          }),
        );
      }),
    );
    const user = userEvent.setup();

    renderWithProviders(<MetadataEditor bookId={42} />);

    try {
      await user.click(
        await screen.findByRole("button", {
          name: /remove ursula k\. le guin/i,
        }),
      );

      await waitFor(() =>
        expect(submitted).toEqual({
          authorIds: [2],
          categoryIds: [3],
          tagIds: [4],
        }),
      );
      expect(
        await screen.findByRole("button", { name: /remove octavia butler/i }),
      ).toBeDisabled();
      expect(
        screen.getByRole("combobox", { name: /add author/i }),
      ).toBeDisabled();
      expect(
        screen.getByRole("combobox", { name: /add category/i }),
      ).toBeDisabled();
      expect(screen.getByRole("combobox", { name: /add tag/i })).toBeDisabled();
    } finally {
      releaseSave();
    }

    await waitFor(() =>
      expect(
        screen.getByRole("combobox", { name: /add author/i }),
      ).not.toBeDisabled(),
    );
  });

  it("surfaces relationship save failures through the shared error banner", async () => {
    stubMetadataOptions();
    server.use(
      http.put("/api/books/:id/relationships", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Relationship save failed" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();

    renderWithProviders(<MetadataEditor bookId={42} />);

    await user.selectOptions(
      await screen.findByRole("combobox", { name: /add author/i }),
      "1",
    );

    expectErrorBanner(
      await screen.findByRole("alert"),
      "Relationship save failed",
    );
  });

  it("surfaces quick-add author failures through the shared error banner", async () => {
    stubMetadataOptions();
    server.use(
      http.post("/api/authors", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Author create failed" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();

    renderWithProviders(<MetadataEditor bookId={42} />);

    await user.type(
      await screen.findByLabelText(/quick add author/i),
      "New Writer",
    );
    await user.click(screen.getByRole("button", { name: /add new author/i }));

    expectErrorBanner(await screen.findByRole("alert"), "Author create failed");
  });
});
