import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Sources from "@/pages/settings/Sources";
import { renderWithProviders, screen } from "@/test/test-utils";
import { server } from "@/test/msw-server";

describe("Sources", () => {
  it("exposes config-specific enabled status names", async () => {
    server.use(
      http.get("/api/source-connectors", () =>
        HttpResponse.json({
          data: [
            {
              id: "librarything",
              displayName: "LibraryThing",
              icon: "book-open",
              capabilities: ["one_shot_import", "test_connection"],
              settingsSchema: {},
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/source-configs", () =>
        HttpResponse.json({
          data: [
            {
              id: 31,
              libraryId: 7,
              sourceId: "librarything",
              label: "LibraryThing Primary",
              settings: {},
              enabled: true,
              createdAt: "2026-04-26T00:00:00Z",
              updatedAt: "2026-04-26T00:00:00Z",
            },
            {
              id: 32,
              libraryId: 7,
              sourceId: "librarything",
              label: "LibraryThing Primary",
              settings: {},
              enabled: false,
              createdAt: "2026-04-27T00:00:00Z",
              updatedAt: "2026-04-27T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Sources />);

    expect(await screen.findAllByText("LibraryThing Primary")).toHaveLength(2);
    expect(
      screen.getByLabelText(
        "Source LibraryThing Primary status enabled (config 31)",
      ),
    ).toHaveTextContent("Enabled");
    expect(
      screen.getByLabelText(
        "Source LibraryThing Primary status disabled (config 32)",
      ),
    ).toHaveTextContent("Disabled");
  });

  it("exposes config-specific action names", async () => {
    server.use(
      http.get("/api/source-connectors", () =>
        HttpResponse.json({
          data: [
            {
              id: "librarything",
              displayName: "LibraryThing",
              icon: "book-open",
              capabilities: [
                "one_shot_import",
                "test_connection",
                "continuous_sync",
              ],
              settingsSchema: {},
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/source-configs", () =>
        HttpResponse.json({
          data: [
            {
              id: 41,
              libraryId: 7,
              sourceId: "librarything",
              label: "LibraryThing Primary",
              settings: {},
              enabled: true,
              createdAt: "2026-04-26T00:00:00Z",
              updatedAt: "2026-04-26T00:00:00Z",
            },
            {
              id: 42,
              libraryId: 7,
              sourceId: "librarything",
              label: "LibraryThing Primary",
              settings: {},
              enabled: true,
              createdAt: "2026-04-27T00:00:00Z",
              updatedAt: "2026-04-27T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Sources />);

    expect(await screen.findAllByText("LibraryThing Primary")).toHaveLength(2);
    expect(
      screen.getByRole("button", {
        name: "Test LibraryThing Primary connection (config 41)",
      }),
    ).toHaveTextContent("Test");
    expect(
      screen.getByRole("button", {
        name: "Sync LibraryThing Primary (config 41)",
      }),
    ).toHaveTextContent("Sync");
    expect(
      screen.getByLabelText("Import file for LibraryThing Primary (config 41)"),
    ).toHaveAttribute("type", "file");
    expect(
      screen.getByRole("button", {
        name: "Delete LibraryThing Primary source (config 41)",
      }),
    ).toBeInTheDocument();
  });
});
