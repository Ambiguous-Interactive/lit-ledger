import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import CalibreLibraries from "@/pages/CalibreLibraries";

describe("CalibreLibraries", () => {
  it("renders the empty state when no libraries are registered", async () => {
    renderWithProviders(<CalibreLibraries />);
    expect(
      await screen.findByText(/no calibre libraries yet/i),
    ).toBeInTheDocument();
  });

  it("renders header links to overlap analysis and settings (global backup config)", async () => {
    renderWithProviders(<CalibreLibraries />);
    const overlap = await screen.findByRole("link", {
      name: /overlap analysis/i,
    });
    expect(overlap.getAttribute("href")).toBe("/calibre/overlap");
    const settings = screen.getByRole("link", {
      name: /global backup config/i,
    });
    expect(settings.getAttribute("href")).toBe("/settings#backups");
  });

  it("renders a library card when one library exists", async () => {
    server.use(
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              name: "Home Library",
              libraryPath: "/data/calibre",
              isActive: true,
              lastSyncAt: "2025-01-01T00:00:00Z",
              createdAt: "2024-12-01T00:00:00Z",
              updatedAt: "2025-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries/1/schedules", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<CalibreLibraries />);
    expect(await screen.findByText("Home Library")).toBeInTheDocument();
    expect(screen.getByText("/data/calibre")).toBeInTheDocument();
  });

  it("exposes row-specific status names in grid and list views", async () => {
    server.use(
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              ownerLibraryId: 7,
              name: "Home Library",
              libraryPath: "/data/calibre-a",
              isActive: true,
              lastSyncAt: "2025-01-01T00:00:00Z",
              createdAt: "2024-12-01T00:00:00Z",
              updatedAt: "2025-01-01T00:00:00Z",
            },
            {
              id: 2,
              ownerLibraryId: 7,
              name: "Home Library",
              libraryPath: "/data/calibre-b",
              isActive: true,
              createdAt: "2024-12-02T00:00:00Z",
              updatedAt: "2025-01-02T00:00:00Z",
            },
            {
              id: 3,
              ownerLibraryId: 7,
              name: "Archive",
              libraryPath: "/data/archive",
              isActive: false,
              createdAt: "2024-12-03T00:00:00Z",
              updatedAt: "2025-01-03T00:00:00Z",
            },
          ],
          meta: { total: 3, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries/:id/schedules", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<CalibreLibraries />);

    expect(await screen.findAllByText("Home Library")).toHaveLength(2);
    expect(
      screen.getByLabelText("Home Library status synced (library 1)"),
    ).toHaveTextContent("Synced");
    expect(
      screen.getByLabelText("Home Library status never synced (library 2)"),
    ).toHaveTextContent("Never synced");
    expect(
      screen.getByLabelText("Archive status inactive (library 3)"),
    ).toHaveTextContent("Inactive");
    expect(
      screen.getByLabelText("Sync Home Library now (library 1)"),
    ).toHaveTextContent("Sync now");
    expect(
      screen.getByLabelText("Sync Home Library now (library 2)"),
    ).toHaveTextContent("Sync now");

    await user.click(screen.getByRole("button", { name: /list view/i }));

    expect(
      screen.getByLabelText("Home Library status synced (library 1)"),
    ).toHaveTextContent("Synced");
    expect(
      screen.getByLabelText("Home Library status never synced (library 2)"),
    ).toHaveTextContent("Never synced");
    expect(
      screen.getByLabelText("Archive status inactive (library 3)"),
    ).toHaveTextContent("Inactive");
    expect(
      screen.getByLabelText("Sync Home Library now (library 1)"),
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText("Sync Home Library now (library 2)"),
    ).toBeInTheDocument();
  });
});
