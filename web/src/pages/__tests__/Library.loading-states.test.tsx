import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Library from "@/pages/Library";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function emptyBooksResponse() {
  return {
    data: [],
    meta: { total: 0, limit: 12, offset: 0 },
  };
}

async function releaseBooksAndAwaitSettled(releaseBooks: () => void) {
  releaseBooks();
  await waitFor(() => {
    expect(
      screen.queryByTestId("library-loading-state"),
    ).not.toBeInTheDocument();
  });
}

describe("Library loading states", () => {
  it("wraps the grid skeleton in an accessible loading region", async () => {
    let releaseBooks: () => void = () => {};
    const pendingBooks = new Promise<void>((resolve) => {
      releaseBooks = resolve;
    });
    server.use(
      http.get("/api/books", async () => {
        await pendingBooks;
        return HttpResponse.json(emptyBooksResponse());
      }),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    try {
      const loading = await screen.findByTestId("library-loading-state");
      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute("aria-live", "polite");
      expect(loading).toHaveAttribute("data-view-mode", "grid");
      expect(
        within(loading).getByText("Loading library books grid"),
      ).toHaveClass("sr-only");
      expect(within(loading).getByTestId("library-grid-skeleton")).toHaveClass(
        "grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))]",
        "gap-4",
        "sm:gap-6",
      );
      expect(loading.querySelectorAll(".animate-pulse").length).toBeGreaterThan(
        0,
      );
    } finally {
      await releaseBooksAndAwaitSettled(releaseBooks);
    }
  });

  it("wraps the list skeleton in the same accessible loading contract", async () => {
    let releaseBooks: () => void = () => {};
    const pendingBooks = new Promise<void>((resolve) => {
      releaseBooks = resolve;
    });
    server.use(
      http.get("/api/books", async () => {
        await pendingBooks;
        return HttpResponse.json(emptyBooksResponse());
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
      const loading = await screen.findByTestId("library-loading-state");
      await waitFor(() => {
        expect(loading).toHaveAttribute("data-view-mode", "list");
      });
      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute("aria-live", "polite");
      expect(
        within(loading).getByText("Loading library books list"),
      ).toHaveClass("sr-only");
      expect(within(loading).getByText("Title")).toBeInTheDocument();
    } finally {
      await releaseBooksAndAwaitSettled(releaseBooks);
    }
  });
});
