import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import { renderWithProviders, screen } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import CalibreBookHistory from "@/pages/CalibreBookHistory";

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
              fileHash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
              observedAt: "2025-02-01T00:00:00Z",
            },
          ],
          tombstones: [
            {
              id: 5,
              libraryId: 2,
              calibreBookId: 2002,
              bookId,
              lastHash: "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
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

describe("CalibreBookHistory", () => {
  it("renders versions and timeline sections when data is present", async () => {
    const bookId = 42;
    seedHandlers(bookId);

    renderWithProviders(<CalibreBookHistory />, {
      initialEntries: [`/calibre/books/${bookId}/history`],
      routePath: "/calibre/books/:bookId/history",
    });

    expect(await screen.findByText("My Example Book")).toBeInTheDocument();
    expect(await screen.findByText(/^versions$/i)).toBeInTheDocument();
    expect(await screen.findByText(/^timeline$/i)).toBeInTheDocument();
    // Observation + tombstone render as distinct badges.
    expect(await screen.findByText(/observed/i)).toBeInTheDocument();
    expect(screen.getByText(/tombstone/i)).toBeInTheDocument();
  });
});
