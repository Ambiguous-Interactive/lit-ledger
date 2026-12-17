import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookForm from "@/pages/BookForm";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  fireEvent,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      title: "Editable Book",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

function expectErrorBanner(alert: HTMLElement, message: string) {
  expect(alert).toHaveTextContent(message);
  expect(alert).toHaveClass("border-destructive/30", "bg-destructive/10");
  expect(alert.querySelector('[data-banner-title="true"]')).toHaveTextContent(
    message,
  );
}

describe("BookForm fields", () => {
  it("sends only a locally changed cover path when editing a book", async () => {
    const submissions: Record<string, unknown>[] = [];
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImagePath: "Original/cover.jpg" }),
        ),
      ),
      http.put("/api/books/:id", async ({ request }) => {
        submissions.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json(
          { error: { code: 500, message: "captured" } },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });
    const cover = await screen.findByLabelText(/cover image path/i, {
      selector: "#book-cover",
    });
    await waitFor(() => expect(cover).toHaveValue("Original/cover.jpg"));
    const title = screen.getByLabelText(/title/i, { selector: "#book-title" });
    await user.type(title, " edited");
    const save = screen.getByRole("button", { name: /save changes/i });
    await user.click(save);
    await waitFor(() => expect(submissions).toHaveLength(1));
    expect(submissions[0]).toEqual({ title: "Editable Book edited" });

    await user.clear(cover);
    await user.type(cover, "Curated/cover.jpg");
    await user.click(save);
    await waitFor(() => expect(submissions).toHaveLength(2));
    expect(submissions[1]).toMatchObject({
      coverImagePath: "Curated/cover.jpg",
    });
  });

  it("renders core controls through shared form fields with a responsive metadata grid", async () => {
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    const title = await screen.findByLabelText(/title/i, {
      selector: "#book-title",
    });
    expect(title.closest('[data-form-field="book-title"]')).toBeInTheDocument();
    expect(title).toBeRequired();

    expect(
      screen
        .getByLabelText(/subtitle/i, { selector: "#book-subtitle" })
        .closest('[data-form-field="book-subtitle"]'),
    ).toBeInTheDocument();
    expect(
      screen
        .getByLabelText(/description/i, { selector: "#book-description" })
        .closest('[data-form-field="book-description"]'),
    ).toBeInTheDocument();

    const pages = screen.getByLabelText(/page count/i, {
      selector: "#book-pages",
    });
    expect(pages.closest('[data-form-field="book-pages"]')).toBeInTheDocument();
    const language = screen.getByLabelText(/language/i, {
      selector: "#book-language",
    });
    expect(
      language.closest('[data-form-field="book-language"]'),
    ).toBeInTheDocument();

    const metadataGrid = screen.getByTestId("book-form-metadata-grid");
    expect(metadataGrid).toHaveClass("sm:grid-cols-2");
    expect(metadataGrid.className.split(/\s+/)).not.toContain("grid-cols-2");

    expect(
      screen
        .getByLabelText(/publication date/i, { selector: "#book-pubdate" })
        .closest('[data-form-field="book-pubdate"]'),
    ).toBeInTheDocument();
    expect(
      screen
        .getByLabelText(/cover image path/i, { selector: "#book-cover" })
        .closest('[data-form-field="book-cover"]'),
    ).toBeInTheDocument();
  });

  it("uses the filesystem browser for the cover image path field", async () => {
    let submitted: Record<string, unknown> | null = null;
    let calibreLibrariesLoaded = false;
    server.use(
      http.get("/api/calibre/libraries", () => {
        calibreLibrariesLoaded = true;
        return HttpResponse.json({
          data: [
            {
              id: 1,
              ownerLibraryId: 1,
              name: "Covers",
              libraryPath: "/libs/calibre-link",
              isActive: true,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        });
      }),
      http.get("/api/fs/stat", ({ request }) => {
        const url = new URL(request.url);
        const path = url.searchParams.get("path") ?? "";
        return HttpResponse.json({
          data: {
            name: path.split("/").filter(Boolean).pop() ?? "/",
            path: path === "/libs/calibre-link" ? "/mnt/calibre" : path,
            isDir: true,
            isSymlink: false,
            size: 0,
            modTime: "2024-01-01T00:00:00Z",
            readable: true,
            writable: true,
          },
        });
      }),
      http.get("/api/fs/roots", () =>
        HttpResponse.json({
          data: [{ path: "/mnt/calibre", label: "Covers" }],
        }),
      ),
      http.get("/api/fs/browse", () =>
        HttpResponse.json({
          data: {
            path: "/mnt/calibre",
            parent: "",
            entries: [
              {
                name: "cover.jpg",
                path: "/mnt/calibre/Author/Book/cover.jpg",
                isDir: false,
                isSymlink: false,
                size: 1024,
                modTime: "2024-01-01T00:00:00Z",
                readable: true,
                writable: false,
              },
            ],
          },
        }),
      ),
      http.post("/api/books", async ({ request }) => {
        submitted = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { error: { code: 500, message: "captured" } },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    const coverField = await screen.findByLabelText(/cover image path/i, {
      selector: "#book-cover",
    });
    expect(
      coverField.closest('[data-form-field="book-cover"]'),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /browse/i })).toBeInTheDocument();

    await waitFor(() => expect(calibreLibrariesLoaded).toBe(true));
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /browse/i }),
      ).not.toBeDisabled(),
    );
    await user.click(screen.getByRole("button", { name: /browse/i }));

    expect(
      await screen.findByRole("dialog", { name: /select cover image/i }),
    ).toBeInTheDocument();

    await user.click(await screen.findByTestId("fs-entry-cover.jpg"));
    const selectButton = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(selectButton).not.toBeDisabled());
    await user.click(selectButton);
    expect(coverField).toHaveValue("Author/Book/cover.jpg");

    await user.type(
      screen.getByLabelText(/title/i, { selector: "#book-title" }),
      "Cover Book",
    );
    await user.click(screen.getByRole("button", { name: /add book/i }));

    await waitFor(() =>
      expect(submitted?.coverImagePath).toBe("Author/Book/cover.jpg"),
    );
  });

  it("opens the cover browser at the active Calibre root in edit mode", async () => {
    const browsePaths: string[] = [];
    let calibreLibrariesLoaded = false;
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImagePath: "Author/Book/cover.jpg" }),
        ),
      ),
      http.get("/api/calibre/libraries", () => {
        calibreLibrariesLoaded = true;
        return HttpResponse.json({
          data: [
            {
              id: 1,
              ownerLibraryId: 1,
              name: "Covers",
              libraryPath: "/covers",
              isActive: true,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        });
      }),
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        const path = url.searchParams.get("path") ?? "";
        browsePaths.push(path);
        return HttpResponse.json({
          data: {
            path,
            parent: "",
            entries: [],
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });

    const coverField = await screen.findByLabelText(/cover image path/i, {
      selector: "#book-cover",
    });
    await waitFor(() =>
      expect(coverField).toHaveValue("Author/Book/cover.jpg"),
    );

    await waitFor(() => expect(calibreLibrariesLoaded).toBe(true));
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /browse/i }),
      ).not.toBeDisabled(),
    );
    await user.click(screen.getByRole("button", { name: /browse/i }));

    expect(
      await screen.findByRole("dialog", { name: /select cover image/i }),
    ).toBeInTheDocument();
    await waitFor(() => expect(browsePaths).toContain("/covers"));
    expect(browsePaths).not.toContain("Author/Book/cover.jpg");
  });

  it("keeps edit-mode cover browsing disabled until the active root resolves", async () => {
    let browseCalled = false;
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImagePath: "Author/Book/cover.jpg" }),
        ),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              ownerLibraryId: 1,
              name: "Covers",
              libraryPath: "/covers",
              isActive: true,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/fs/stat", () => new Promise(() => {})),
      http.get("/api/fs/browse", () => {
        browseCalled = true;
        return HttpResponse.json({
          data: {
            path: "Author/Book/cover.jpg",
            parent: "",
            entries: [],
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });

    await screen.findByLabelText(/cover image path/i, {
      selector: "#book-cover",
    });
    const browseButton = screen.getByRole("button", { name: /browse/i });

    await waitFor(() => expect(browseButton).toBeDisabled());
    await user.click(browseButton);

    expect(
      screen.queryByRole("dialog", { name: /select cover image/i }),
    ).not.toBeInTheDocument();
    expect(browseCalled).toBe(false);
  });

  it("announces absolute cover paths as field errors and blocks submit", async () => {
    let submitted = false;
    server.use(
      http.post("/api/books", async () => {
        submitted = true;
        return HttpResponse.json(bookResponse({ id: 9 }));
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    await user.type(
      await screen.findByLabelText(/title/i, { selector: "#book-title" }),
      "Cover Book",
    );
    const coverField = screen.getByLabelText(/cover image path/i, {
      selector: "#book-cover",
    });
    await user.type(coverField, "/outside/cover.jpg");
    await user.click(screen.getByRole("button", { name: /add book/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /relative to the active calibre library root/i,
    );
    expect(coverField).toHaveAttribute("aria-invalid", "true");
    expect(coverField).toHaveAccessibleDescription(
      "Cover image path must be relative to the active Calibre library root.",
    );
    expect(submitted).toBe(false);
  });

  it.each([
    ["HTTP URL", "https://example.test/cover.jpg"],
    ["file URL", "file:///tmp/cover.jpg"],
    ["FTP URL", "ftp://example.test/cover.jpg"],
    ["data URL", "data:image/png;base64,abc"],
    ["opaque HTTP URL", "https:cover.jpg"],
  ])(
    "announces URL-shaped cover paths as field errors and blocks submit: %s",
    async (_name, coverValue) => {
      let submitted = false;
      server.use(
        http.post("/api/books", async () => {
          submitted = true;
          return HttpResponse.json(bookResponse({ id: 9 }));
        }),
      );
      const user = userEvent.setup();
      renderWithProviders(<BookForm />, {
        initialEntries: ["/books/new"],
        routePath: "/books/new",
      });

      await user.type(
        await screen.findByLabelText(/title/i, { selector: "#book-title" }),
        "Remote Cover Book",
      );
      const coverField = screen.getByLabelText(/cover image path/i, {
        selector: "#book-cover",
      });
      await user.type(coverField, coverValue);
      await user.click(screen.getByRole("button", { name: /add book/i }));

      expect(await screen.findByRole("alert")).toHaveTextContent(
        /calibre-relative path, not a url/i,
      );
      expect(coverField).toHaveAttribute("aria-invalid", "true");
      expect(coverField).toHaveAccessibleDescription(
        "Cover image path must be a Calibre-relative path, not a URL.",
      );
      expect(submitted).toBe(false);
    },
  );

  it("surfaces form-level validation errors through the shared error banner", async () => {
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    const title = await screen.findByLabelText(/title/i, {
      selector: "#book-title",
    });
    fireEvent.submit(title.closest("form")!);

    const alert = await screen.findByRole("alert");
    expectErrorBanner(alert, "Title is required.");
  });

  it("surfaces page count validation errors through the shared error banner", async () => {
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    const title = await screen.findByLabelText(/title/i, {
      selector: "#book-title",
    });
    await user.type(title, "Invalid Pages");
    await user.type(
      screen.getByLabelText(/page count/i, { selector: "#book-pages" }),
      "0",
    );
    fireEvent.submit(title.closest("form")!);

    const alert = await screen.findByRole("alert");
    expectErrorBanner(alert, "Page count must be greater than 0.");
  });

  it("surfaces mutation failures through the shared error banner", async () => {
    server.use(
      http.post("/api/books", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Create failed" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });

    await user.type(
      await screen.findByLabelText(/title/i, { selector: "#book-title" }),
      "Failed Book",
    );
    await user.click(screen.getByRole("button", { name: /add book/i }));

    const alert = await screen.findByRole("alert");
    expectErrorBanner(alert, "Create failed");
  });

  it("surfaces update mutation failures through the shared error banner", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.put("/api/books/:id", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Update failed" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });

    expect(
      await screen.findByLabelText(/title/i, { selector: "#book-title" }),
    ).toHaveValue("Editable Book");
    await user.click(screen.getByRole("button", { name: /save changes/i }));

    const alert = await screen.findByRole("alert");
    expectErrorBanner(alert, "Update failed");
  });

  it("keeps the edit loading skeleton metadata grid mobile-first", async () => {
    server.use(http.get("/api/books/:id", () => new Promise(() => {})));

    renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });

    const metadataGrid = await screen.findByTestId(
      "book-form-skeleton-metadata-grid",
    );
    expect(metadataGrid).toHaveClass("sm:grid-cols-2");
    expect(metadataGrid.className.split(/\s+/)).not.toContain("grid-cols-2");
  });
});
