import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import BookDetail from "@/pages/BookDetail";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  within,
} from "@/test/test-utils";

function bookResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      title: "Delete Me",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

describe("BookDetail delete dialog", () => {
  it("surfaces delete failures through the shared error banner", async () => {
    let deleteRequests = 0;
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse())),
      http.delete("/api/books/:id", () => {
        deleteRequests += 1;
        return HttpResponse.json(
          { error: { code: 500, message: "Delete failed" } },
          { status: 500 },
        );
      }),
    );
    const user = userEvent.setup();

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    await user.click(await screen.findByRole("button", { name: /^delete$/i }));
    const dialog = await screen.findByRole("dialog", { name: /delete book/i });
    await user.click(within(dialog).getByRole("button", { name: /^delete$/i }));

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent("Failed to delete book. Please try again.");
    expect(alert).toHaveClass("border-destructive/30", "bg-destructive/10");
    expect(alert.querySelector('[data-banner-title="true"]')).toHaveTextContent(
      "Failed to delete book. Please try again.",
    );
    expect(dialog).toHaveTextContent(
      "Are you sure you want to delete “Delete Me”? This action cannot be undone.",
    );
    expect(
      within(dialog).getByRole("button", { name: /cancel/i }),
    ).toBeEnabled();
    const retry = within(dialog).getByRole("button", { name: /^delete$/i });
    expect(retry).toBeEnabled();

    await user.click(retry);
    expect(deleteRequests).toBe(2);
  });
});
