import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Sources from "@/pages/settings/Sources";

describe("Sources page", () => {
  it("renders the empty state when no configs exist", async () => {
    renderWithProviders(<Sources />);
    expect(
      await screen.findByText(/no sources configured yet/i),
    ).toBeInTheDocument();
  });

  it("lists configured source rows with labels", async () => {
    server.use(
      http.get("/api/source-configs", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              sourceId: "librarything",
              label: "My LT",
              settings: {},
              enabled: true,
              createdAt: "2025-01-01T00:00:00Z",
              updatedAt: "2025-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/source-connectors", () =>
        HttpResponse.json({
          data: [
            {
              id: "librarything",
              displayName: "LibraryThing",
              icon: "library",
              capabilities: ["one_shot_import", "test_connection"],
              settingsSchema: {
                type: "object",
                properties: { username: { type: "string" } },
              },
            },
          ],
          meta: { total: 1, limit: 1, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Sources />);
    expect(await screen.findByText("My LT")).toBeInTheDocument();
    expect(screen.getByText("LibraryThing")).toBeInTheDocument();
  });

  it("submits a new LibraryThing source via the add flow", async () => {
    // M8: end-to-end happy-path for the add-source dialog. Picks
    // LibraryThing, fills the label, submits, and asserts the handler
    // issued a POST /api/source-configs with the right body AND that the
    // configs list was re-fetched afterwards.
    server.use(
      http.get("/api/source-connectors", () =>
        HttpResponse.json({
          data: [
            {
              id: "librarything",
              displayName: "LibraryThing",
              icon: "library",
              capabilities: ["one_shot_import", "test_connection"],
              settingsSchema: {
                type: "object",
                properties: {
                  username: { type: "string" },
                },
              },
            },
          ],
          meta: { total: 1, limit: 1, offset: 0 },
        }),
      ),
    );

    let capturedBody: unknown = null;
    let listRefetchCount = 0;
    server.use(
      http.get("/api/source-configs", () => {
        listRefetchCount++;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        });
      }),
      http.post("/api/source-configs", async ({ request }) => {
        capturedBody = await request.json();
        return HttpResponse.json(
          {
            data: {
              id: 42,
              sourceId: "librarything",
              label: "My LT",
              settings: { username: "alice" },
              enabled: true,
              createdAt: "2025-01-01T00:00:00Z",
              updatedAt: "2025-01-01T00:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Sources />);
    // Wait for initial list load.
    await screen.findByText(/no sources configured/i);
    const initialRefetchCount = listRefetchCount;

    await user.click(screen.getByRole("button", { name: /add source/i }));
    // Picker dialog -- click the LibraryThing button.
    const picker = await screen.findByRole("heading", { name: /add source/i });
    expect(picker).toBeInTheDocument();
    const ltButton = await screen.findByRole("button", {
      name: /librarything/i,
    });
    await user.click(ltButton);

    // Form renders -- fill label and submit.
    const labelInput = await screen.findByLabelText(/^label$/i);
    await user.type(labelInput, "My LT");
    await user.type(screen.getByLabelText(/username/i), "alice");
    await user.click(screen.getByRole("button", { name: /create/i }));

    // Assert the POST body carried sourceId + label + the form-collected
    // settings object.
    await waitFor(() => {
      expect(capturedBody).toEqual(
        expect.objectContaining({
          sourceId: "librarything",
          label: "My LT",
          enabled: true,
          settings: expect.objectContaining({ username: "alice" }),
        }),
      );
    });

    // Assert the configs list was re-fetched so the UI reflects the new
    // row (the mutation's onSuccess invalidates the configs query).
    await waitFor(() => {
      expect(listRefetchCount).toBeGreaterThan(initialRefetchCount);
    });
  });

  it("shows the add-source picker populated from connectors", async () => {
    server.use(
      http.get("/api/source-connectors", () =>
        HttpResponse.json({
          data: [
            {
              id: "calibre",
              displayName: "Calibre",
              icon: "book-open",
              capabilities: [
                "continuous_sync",
                "test_connection",
                "multiple_accounts",
              ],
              settingsSchema: { type: "object", properties: {} },
            },
            {
              id: "librarything",
              displayName: "LibraryThing",
              icon: "library",
              capabilities: ["one_shot_import", "test_connection"],
              settingsSchema: { type: "object", properties: {} },
            },
          ],
          meta: { total: 2, limit: 2, offset: 0 },
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<Sources />);
    await screen.findByText(/no sources configured/i);
    await user.click(screen.getByRole("button", { name: /add source/i }));
    expect(
      await screen.findByRole("heading", { name: /add source/i }),
    ).toBeInTheDocument();

    const expectedConnectorButtons = [/calibre/i, /librarything/i] as const;
    for (const connectorName of expectedConnectorButtons) {
      expect(
        await screen.findByRole("button", { name: connectorName }),
      ).toBeInTheDocument();
    }
  });
});
