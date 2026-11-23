import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { CalibreBookHistoryDialog } from "@/components/CalibreBookHistoryDialog";

function seedHandlers(bookId: number) {
  server.use(
    http.get(`/api/books/${bookId}`, () =>
      HttpResponse.json({
        data: {
          id: bookId,
          title: "My Example Book",
          source: "calibre",
          createdAt: "2024-01-01T00:00:00Z",
          updatedAt: "2024-01-01T00:00:00Z",
        },
      }),
    ),
    http.get(`/api/calibre/books/${bookId}/presence`, () =>
      HttpResponse.json({
        data: {
          bookId,
          observations: [
            {
              id: 1,
              syncLogId: 10,
              libraryId: 1,
              calibreBookId: 1001,
              bookId,
              fileHash:
                "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
              observedAt: "2025-02-01T00:00:00Z",
            },
          ],
          tombstones: [
            {
              id: 5,
              libraryId: 2,
              calibreBookId: 2002,
              bookId,
              lastHash:
                "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
              firstSeenAt: "2025-01-01T00:00:00Z",
              lastSeenAt: "2025-01-15T00:00:00Z",
              removedAt: "2025-01-20T00:00:00Z",
            },
          ],
        },
      }),
    ),
    http.get(`/api/calibre/books/${bookId}/versions`, () =>
      HttpResponse.json({
        data: [
          {
            hash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
            firstSeenAt: "2025-02-01T00:00:00Z",
            lastSeenAt: "2025-02-10T00:00:00Z",
            libraryIds: [1],
          },
        ],
        meta: { total: 1, limit: 1, offset: 0 },
      }),
    ),
  );
}

describe("CalibreBookHistoryDialog", () => {
  it("renders versions and timeline sections when open with data present", async () => {
    const bookId = 42;
    seedHandlers(bookId);

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={true}
        onOpenChange={() => {}}
      />,
    );

    expect(await screen.findByText("My Example Book")).toBeInTheDocument();
    expect(screen.getByText(/^versions$/i)).toBeInTheDocument();
    expect(screen.getByText(/^timeline$/i)).toBeInTheDocument();
    expect(await screen.findByText(/observed/i)).toBeInTheDocument();
    expect(screen.getAllByText(/tombstone/i).length).toBeGreaterThan(0);
  });

  it("renders nothing visible when open is false", () => {
    const bookId = 7;
    seedHandlers(bookId);

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={false}
        onOpenChange={() => {}}
      />,
    );
    expect(
      screen.queryByTestId("calibre-book-history-dialog"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/timeline/i)).not.toBeInTheDocument();
  });

  it("invokes onOpenChange(false) when the close button is clicked", async () => {
    const bookId = 3;
    seedHandlers(bookId);
    let lastValue: boolean | null = null;

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={true}
        onOpenChange={(next) => {
          lastValue = next;
        }}
      />,
    );

    // Wait for the dialog body to render.
    await screen.findByTestId("calibre-book-history-dialog");
    const closeButton = screen.getByRole("button", { name: /close/i });
    await userEvent.click(closeButton);
    await waitFor(() => {
      expect(lastValue).toBe(false);
    });
  });
});
