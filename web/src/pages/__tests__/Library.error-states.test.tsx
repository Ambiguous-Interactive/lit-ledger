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
import { requireElement } from "@/test/dom-assertions";

function emptyBooksResponse() {
  return {
    data: [],
    meta: { total: 0, limit: 12, offset: 0 },
  };
}

describe("Library error states", () => {
  it("renders catalog fetch errors through the shared DataErrorState and retries", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/books", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { code: 500, message: "boom" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(emptyBooksResponse());
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    const message = await screen.findByText("Couldn't load books.");
    const libraryError = requireElement(
      message.closest<HTMLElement>('[data-testid="library-error-state"]'),
      "library error state wrapper",
    );
    expect(libraryError).toHaveAttribute("data-view-mode", "grid");
    expect(libraryError).toHaveAttribute("data-query-mode", "catalog");

    const dataError = requireElement(
      libraryError.querySelector<HTMLElement>('[data-error-state="true"]'),
      "shared data error state",
    );
    expect(within(dataError).getByRole("status")).toHaveTextContent(
      "Couldn't load books.",
    );
    expect(libraryError.querySelector('[role="alert"]')).toBeNull();
    expect(libraryError.querySelector(".text-destructive")).toBeNull();

    await userEvent.click(
      within(dataError).getByRole("button", { name: /retry/i }),
    );

    expect(
      await screen.findByText("Your library is empty"),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("library-error-state")).toBeNull();
    expect(attempts).toBe(2);
  });

  it("keeps the Library error-state hook aligned with list view", async () => {
    let releaseBooks: () => void = () => {};
    const pendingBooks = new Promise<void>((resolve) => {
      releaseBooks = resolve;
    });
    server.use(
      http.get("/api/books", async () => {
        await pendingBooks;
        return HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        );
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    try {
      await userEvent.click(
        await screen.findByRole("button", { name: /list view/i }),
      );
      releaseBooks();

      const message = await screen.findByText("Couldn't load books.");
      const libraryError = requireElement(
        message.closest<HTMLElement>('[data-testid="library-error-state"]'),
        "library list-view error state wrapper",
      );
      expect(libraryError).toHaveAttribute("data-view-mode", "list");
      expect(libraryError).toHaveAttribute("data-query-mode", "catalog");
    } finally {
      releaseBooks();
    }
  });

  it("keeps filtered catalog failures in catalog mode and retries to filtered empty results", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/books", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { code: 500, message: "boom" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(emptyBooksResponse());
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library?mediaType=physical"],
      routePath: "/library",
    });

    const message = await screen.findByText("Couldn't load books.");
    const libraryError = requireElement(
      message.closest<HTMLElement>('[data-testid="library-error-state"]'),
      "filtered catalog error state wrapper",
    );
    expect(libraryError).toHaveAttribute("data-view-mode", "grid");
    expect(libraryError).toHaveAttribute("data-query-mode", "catalog");

    await userEvent.click(
      within(libraryError).getByRole("button", { name: /retry/i }),
    );

    expect(await screen.findByText("No matching books")).toBeInTheDocument();
    expect(screen.queryByTestId("library-error-state")).toBeNull();
    expect(attempts).toBe(2);
  });

  it("marks search fetch errors as search-mode degraded states", async () => {
    server.use(
      http.get("/api/search", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foundation"],
      routePath: "/library",
    });

    const message = await screen.findByText("Couldn't load books.");
    const libraryError = requireElement(
      message.closest<HTMLElement>('[data-testid="library-error-state"]'),
      "library search error state wrapper",
    );
    expect(libraryError).toHaveAttribute("data-view-mode", "grid");
    expect(libraryError).toHaveAttribute("data-query-mode", "search");
    expect(
      screen.getByRole("link", { name: /back to library/i }),
    ).toBeInTheDocument();
  });

  it("retries search fetch failures to the search empty-results state", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/search", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { code: 500, message: "boom" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(emptyBooksResponse());
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foundation"],
      routePath: "/library",
    });

    const message = await screen.findByText("Couldn't load books.");
    const libraryError = requireElement(
      message.closest<HTMLElement>('[data-testid="library-error-state"]'),
      "retryable library search error state wrapper",
    );
    expect(libraryError).toHaveAttribute("data-query-mode", "search");

    await userEvent.click(
      within(libraryError).getByRole("button", { name: /retry/i }),
    );

    expect(
      await screen.findByText((content) =>
        /^No books found for ['\u2018]foundation['\u2019]$/.test(content),
      ),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("library-error-state")).toBeNull();
    expect(attempts).toBe(2);
  });
});
