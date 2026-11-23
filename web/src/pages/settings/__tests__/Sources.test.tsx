import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  act,
  clickWhenEnabled,
  renderWithProviders,
  screen,
  typeInto,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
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

    // Form renders -- fill label and submit. The label + username fields are
    // controlled inputs and the "Create" button is `disabled` until the label
    // has a value, so we must (a) wait for each field to actually hold its
    // typed value and (b) wait for the button to be enabled before clicking.
    // On a fast box React flushes these synchronously, but on a slow CI runner
    // (macOS/Windows) the state update lags: a bare type-then-click clicks a
    // still-disabled button (a no-op) and no POST is ever issued. `typeInto`
    // waits for the value; `clickWhenEnabled` waits for the button.
    await screen.findByLabelText(/^label$/i);
    await typeInto(user, () => screen.getByLabelText(/^label$/i), "My LT");
    // The username field is rendered from the connector's settings schema, so
    // it only exists once the connectors query has resolved — `findByLabelText`
    // waits for that schema-driven render to complete before we type.
    await screen.findByLabelText(/username/i);
    await typeInto(user, () => screen.getByLabelText(/username/i), "alice");
    // Re-query the submit button right before clicking (rather than holding a
    // stale reference across re-renders) and only click once it is enabled.
    await screen.findByRole("button", { name: /create/i });
    await clickWhenEnabled(user, () =>
      screen.getByRole("button", { name: /create/i }),
    );

    // Assert the POST body carried sourceId + label + the form-collected
    // settings object. If this fails, the messages above (input value never
    // registered / button stayed disabled) pinpoint the step; reaching here
    // with a null body means the click landed but the POST was never made.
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

  it("library admins submit source configs for the selected administered library", async () => {
    const steps: string[] = [];
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: {
              "7": "library_admin",
              "11": "library_admin",
              "13": "reader",
            },
          },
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

    let capturedBody: {
      libraryId?: number;
      sourceId?: string;
      label?: string;
      settings?: Record<string, unknown>;
      enabled?: boolean;
    } | null = null;
    server.use(
      http.post("/api/source-configs", async ({ request }) => {
        capturedBody = (await request.json()) as {
          libraryId?: number;
          sourceId?: string;
          label?: string;
          settings?: Record<string, unknown>;
          enabled?: boolean;
        };
        return HttpResponse.json(
          {
            data: {
              id: 42,
              libraryId: capturedBody?.libraryId ?? 0,
              sourceId: capturedBody?.sourceId,
              label: capturedBody?.label,
              settings: capturedBody?.settings ?? {},
              enabled: capturedBody?.enabled !== false,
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
    await screen.findByText(/no sources configured/i);
    steps.push("initial configs loaded");

    await user.click(screen.getByRole("button", { name: /add source/i }));
    steps.push("add source picker opened");
    await user.click(
      await screen.findByRole("button", { name: /librarything/i }),
    );
    steps.push("librarything connector selected");

    const librarySelect = (await screen.findByLabelText(
      /^library$/i,
    )) as HTMLSelectElement;
    // Let the opening frame focus the dialog before interacting with a control.
    await act(async () => {
      await new Promise<number>(requestAnimationFrame);
    });
    await user.selectOptions(librarySelect, "11");
    expect(librarySelect.value).toBe("11");
    // Selecting a library rerenders the dialog. Its open autofocus must not
    // fire again or the next interaction can lose focus mid-type.
    await act(async () => {
      await new Promise<number>(requestAnimationFrame);
    });
    expect(librarySelect).toHaveFocus();
    steps.push(`library selected: ${librarySelect.value}`);

    await screen.findByLabelText(/^label$/i);
    await typeInto(user, () => screen.getByLabelText(/^label$/i), "Shared LT");
    steps.push("label entered");
    await screen.findByLabelText(/username/i);
    await typeInto(user, () => screen.getByLabelText(/username/i), "shared");
    steps.push("username entered");
    await screen.findByRole("button", { name: /create/i });
    await clickWhenEnabled(user, () =>
      screen.getByRole("button", { name: /create/i }),
    );
    steps.push("create clicked");

    await waitFor(() => {
      if (capturedBody === null) {
        throw new Error(
          "source config POST was not captured after create click; " +
            `completed steps: ${steps.join(" -> ")}`,
        );
      }
      expect(capturedBody).toEqual(
        expect.objectContaining({
          libraryId: 11,
          sourceId: "librarything",
          label: "Shared LT",
          enabled: true,
          settings: expect.objectContaining({ username: "shared" }),
        }),
      );
    });
  }, 15000);

  it("non-admins without administered libraries cannot create source configs", async () => {
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: {
              "13": "reader",
            },
          },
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

    const user = userEvent.setup();
    renderWithProviders(<Sources />);
    await screen.findByText(/no sources configured/i);

    await user.click(screen.getByRole("button", { name: /add source/i }));
    await user.click(
      await screen.findByRole("button", { name: /librarything/i }),
    );

    expect(
      await screen.findByText(/library admin access is required/i),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(/^label$/i)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/^library$/i)).not.toBeInTheDocument();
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
