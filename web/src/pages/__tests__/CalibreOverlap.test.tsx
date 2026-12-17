import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import CalibreOverlap from "@/pages/CalibreOverlap";

describe("CalibreOverlap", () => {
  it("renders the empty state when no rows exist", async () => {
    server.use(
      http.get("/api/calibre/overlap", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<CalibreOverlap />);
    expect(
      await screen.findByText(/no books appear in more than one library/i),
    ).toBeInTheDocument();
  });

  it("renders overlap rows with library badges and a View history action", async () => {
    server.use(
      http.get("/api/calibre/overlap", () =>
        HttpResponse.json({
          data: [{ bookId: 42, libraryIds: [1, 2], libraryCount: 2 }],
          meta: { total: 1, limit: 1, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              name: "Home",
              libraryPath: "/a",
              isActive: true,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
            {
              id: 2,
              name: "Backup",
              libraryPath: "/b",
              isActive: true,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 2, offset: 0 },
        }),
      ),
      http.get("/api/books/42", () =>
        HttpResponse.json({
          data: {
            id: 42,
            title: "Shared Book",
            source: "calibre",
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
    );
    renderWithProviders(<CalibreOverlap />);
    expect(await screen.findByText("Shared Book")).toBeInTheDocument();
    expect(screen.getByText("2")).toHaveAccessibleName(
      "Shared Book appears in 2 Calibre libraries (book 42)",
    );
    expect(screen.getByText("Home")).toHaveAccessibleName(
      "Shared Book is present in Home (library 1, book 42)",
    );
    expect(screen.getByText("Backup")).toHaveAccessibleName(
      "Shared Book is present in Backup (library 2, book 42)",
    );
    const link = screen.getByRole("link", {
      name: "View history for Shared Book (book 42)",
    });
    expect(link).toBeInTheDocument();
    expect(link).toHaveAttribute("href", "/books/42?history=open");
  });
});
