import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import { renderWithProviders, screen } from "@/test/test-utils";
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
});
