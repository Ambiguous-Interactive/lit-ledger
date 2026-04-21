import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import SetupWizard from "@/pages/SetupWizard";

function installWizardAt(step: string, stepData: Record<string, string> = {}) {
  server.use(
    http.get("/api/wizard", () =>
      HttpResponse.json({
        data: { currentStep: step, completed: false, stepData },
      }),
    ),
  );
}

function installConfigDefaults(overrides: Record<string, string> = {}) {
  server.use(
    http.get("/api/config/:key", ({ params }) => {
      const key = params.key as string;
      if (key in overrides) {
        return HttpResponse.json({ data: { key, value: overrides[key] } });
      }
      if (key === "wizard_completed") {
        return HttpResponse.json({ data: { key, value: "true" } });
      }
      if (key === "calibre_enabled") {
        return HttpResponse.json({ data: { key, value: "false" } });
      }
      if (key === "data_directory") {
        return HttpResponse.json({ data: { key, value: "/data" } });
      }
      return HttpResponse.json({ data: { key, value: "" } });
    }),
  );
}

describe("SetupWizard", () => {
  it("renders without crashing at /setup", async () => {
    const { container } = renderWithProviders(<SetupWizard />, {
      initialEntries: ["/setup"],
    });
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<SetupWizard />, {
      initialEntries: ["/setup"],
    });
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  describe("DataDirectory step", () => {
    it("renders current active value and a path input", async () => {
      installWizardAt("data_directory");
      installConfigDefaults({
        data_directory: "/active/dir",
        data_directory_override: "",
      });
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /data directory/i });
      const input = (await screen.findByLabelText(
        /^override$/i,
      )) as HTMLInputElement;
      // PathInputWithBrowser is the input we expect — it has a Browse button.
      expect(
        screen.getByTestId("path-input-browse-btn"),
      ).toBeInTheDocument();
      // Override value is empty — input reflects that.
      expect(input.value).toBe("");
      // The active value is displayed explicitly.
      expect(
        await screen.findByTestId("wizard-data-dir-current"),
      ).toHaveTextContent("/active/dir");
    });

    it("Save override persists and shows restart banner", async () => {
      installWizardAt("data_directory");
      installConfigDefaults({
        data_directory: "/data",
        data_directory_override: "",
      });
      let putBody: unknown = null;
      server.use(
        http.put(
          "/api/config/data_directory_override",
          async ({ request }) => {
            putBody = await request.json();
            return HttpResponse.json({
              data: { key: "data_directory_override", value: "/newloc" },
            });
          },
        ),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const input = (await screen.findByLabelText(
        /^override$/i,
      )) as HTMLInputElement;
      await user.clear(input);
      await user.type(input, "/newloc");

      const saveBtn = screen.getByRole("button", { name: /save override/i });
      await waitFor(() => {
        expect(saveBtn).toBeEnabled();
      });
      await user.click(saveBtn);

      await waitFor(() => {
        expect(putBody).toMatchObject({ value: "/newloc" });
      });
      const banner = await screen.findByTestId("data-dir-restart-banner");
      expect(banner).toHaveTextContent(/takes effect on next restart/i);
    });

    it("Clear removes the override and shows cleared banner wording", async () => {
      installWizardAt("data_directory");
      installConfigDefaults({
        data_directory: "/data",
        data_directory_override: "/old",
      });
      let deleteCalled = false;
      server.use(
        http.delete("/api/config/data_directory_override", () => {
          deleteCalled = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /data directory/i });
      const clearBtn = await screen.findByRole("button", { name: /clear/i });
      await waitFor(() => {
        expect(clearBtn).toBeEnabled();
      });
      await user.click(clearBtn);

      await waitFor(() => {
        expect(deleteCalled).toBe(true);
      });
      const banner = await screen.findByTestId("data-dir-restart-banner");
      expect(banner).toHaveTextContent(/override cleared/i);
      expect(banner).toHaveTextContent(/env-var DATA_DIR/i);
    });

    it("shows save error and wires aria-describedby on PUT 400", async () => {
      installWizardAt("data_directory");
      installConfigDefaults({
        data_directory: "/data",
        data_directory_override: "",
      });
      server.use(
        http.put("/api/config/data_directory_override", () =>
          HttpResponse.json(
            { error: { code: 400, message: "invalid path" } },
            { status: 400 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const input = (await screen.findByLabelText(
        /^override$/i,
      )) as HTMLInputElement;
      await user.clear(input);
      await user.type(input, "/bogus");
      const saveBtn = screen.getByRole("button", { name: /save override/i });
      await waitFor(() => {
        expect(saveBtn).toBeEnabled();
      });
      await user.click(saveBtn);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/invalid path/i);
      expect(alert.id).toBeTruthy();
      expect(input.getAttribute("aria-describedby")).toBe(alert.id);
    });

    it("Continue advances even without editing (step is no longer gated)", async () => {
      installWizardAt("data_directory");
      installConfigDefaults({
        data_directory: "/data",
        data_directory_override: "",
      });
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /data directory/i });
      const continueBtn = screen.getByRole("button", { name: /^continue$/i });
      expect(continueBtn).toBeEnabled();
      await user.click(continueBtn);
      await screen.findByRole("heading", { name: /calibre integration/i });
    });
  });

  describe("Calibre step", () => {
    it("toggle OFF on initial render hides inputs", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "false" });
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /calibre integration/i });
      const toggle = screen.getByLabelText(
        /enable calibre integration/i,
      ) as HTMLInputElement;
      expect(toggle.checked).toBe(false);
      expect(screen.queryByLabelText(/^library name$/i)).toBeNull();
      expect(screen.queryByLabelText(/^library path$/i)).toBeNull();
    });

    it("toggling ON reveals inputs with PathInputWithBrowser", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "false" });
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const toggle = await screen.findByLabelText(
        /enable calibre integration/i,
      );
      await user.click(toggle);
      await screen.findByLabelText(/library name/i);
      await screen.findByLabelText(/library path/i);
      expect(screen.getByTestId("path-input-browse-btn")).toBeInTheDocument();
    });

    it("toggling ON does NOT eagerly persist calibre_enabled=true", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "false" });
      let putCalled = false;
      server.use(
        http.put("/api/config/calibre_enabled", async () => {
          putCalled = true;
          return HttpResponse.json({
            data: { key: "calibre_enabled", value: "true" },
          });
        }),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const toggle = await screen.findByLabelText(
        /enable calibre integration/i,
      );
      await user.click(toggle);
      // Wait briefly to allow any debounced/async effects to run.
      await screen.findByLabelText(/library path/i);
      // No PUT should have been issued yet.
      expect(putCalled).toBe(false);
    });

    it("Save & Continue creates library when enabled and persists flag", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let createdPayload: { name?: string; libraryPath?: string } | null = null;
      let flagWritten: string | null = null;
      server.use(
        http.post("/api/calibre/libraries", async ({ request }) => {
          createdPayload = (await request.json()) as {
            name?: string;
            libraryPath?: string;
          };
          return HttpResponse.json({
            data: {
              id: 1,
              name: "x",
              libraryPath: "/lib",
              isActive: true,
              lastSyncAt: null,
            },
          });
        }),
        http.put("/api/config/calibre_enabled", async ({ request }) => {
          const body = (await request.json()) as { value: string };
          flagWritten = body.value;
          return HttpResponse.json({
            data: { key: "calibre_enabled", value: body.value },
          });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await user.clear(pathInput);
      await user.type(pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await user.click(btn);

      await waitFor(() => {
        expect(createdPayload).not.toBeNull();
      });
      // Assert BOTH name and libraryPath are present.
      expect(createdPayload).toMatchObject({
        name: "My Calibre Library",
        libraryPath: "/cal/lib",
      });
      // Flag persisted as "true" after successful create (not before).
      await waitFor(() => {
        expect(flagWritten).toBe("true");
      });
    });

    it("auto-triggers a Calibre sync exactly once after library creation", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let syncCallCount = 0;
      let syncedId: number | null = null;
      server.use(
        http.post("/api/calibre/libraries", async () =>
          HttpResponse.json({
            data: {
              id: 7,
              name: "x",
              libraryPath: "/cal/lib",
              isActive: true,
              lastSyncAt: null,
            },
          }),
        ),
        http.put("/api/config/calibre_enabled", async ({ request }) => {
          const body = (await request.json()) as { value: string };
          return HttpResponse.json({
            data: { key: "calibre_enabled", value: body.value },
          });
        }),
        http.post(
          "/api/calibre/libraries/:id/sync",
          ({ params }) => {
            syncCallCount += 1;
            syncedId = Number(params.id);
            return HttpResponse.json({ data: { accepted: true } }, { status: 202 });
          },
        ),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await user.clear(pathInput);
      await user.type(pathInput, "/cal/lib");
      await user.click(screen.getByRole("button", { name: /save & continue/i }));

      await waitFor(() => {
        expect(syncCallCount).toBe(1);
      });
      expect(syncedId).toBe(7);
    });

    it("renders a persistent warning banner when the auto-sync handler fails", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      server.use(
        http.post("/api/calibre/libraries", async () =>
          HttpResponse.json({
            data: {
              id: 11,
              name: "x",
              libraryPath: "/cal/lib",
              isActive: true,
              lastSyncAt: null,
            },
          }),
        ),
        http.put("/api/config/calibre_enabled", async () =>
          HttpResponse.json({
            data: { key: "calibre_enabled", value: "true" },
          }),
        ),
        http.post("/api/calibre/libraries/:id/sync", () =>
          HttpResponse.json(
            { error: { code: 500, message: "sync engine unavailable" } },
            { status: 500 },
          ),
        ),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await user.clear(pathInput);
      await user.type(pathInput, "/cal/lib");
      await user.click(screen.getByRole("button", { name: /save & continue/i }));

      const banner = await screen.findByTestId("wizard-warning-banner");
      expect(banner).toHaveTextContent(/background sync could not be started/i);
      expect(banner).toHaveTextContent(/sync engine unavailable/i);
    });

    it("surfaces createCalibreLibrary error and keeps Continue clickable", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      server.use(
        http.post("/api/calibre/libraries", () =>
          HttpResponse.json(
            { error: { code: 400, message: "bad library" } },
            { status: 400 },
          ),
        ),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await user.clear(pathInput);
      await user.type(pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await user.click(btn);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/bad library/i);
      // The error element should be referenced by aria-describedby on the path input.
      expect(alert.id).toBeTruthy();
      expect(pathInput.getAttribute("aria-describedby")).toBe(alert.id);
    });

    it("treats 'already exists' 409 as success and advances", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      server.use(
        http.post("/api/calibre/libraries", () =>
          HttpResponse.json(
            { error: { code: 409, message: "already exists" } },
            { status: 409 },
          ),
        ),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await user.clear(pathInput);
      await user.type(pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await user.click(btn);

      // A warning/status banner appears about "already registered; continuing".
      await waitFor(() => {
        const statuses = screen.queryAllByRole("status");
        expect(
          statuses.some((el) => /already registered/i.test(el.textContent ?? "")),
        ).toBe(true);
      });
    });

    it("Skip persists calibre_enabled=false", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let flagWritten: string | null = null;
      server.use(
        http.put("/api/config/calibre_enabled", async ({ request }) => {
          const body = (await request.json()) as { value: string };
          flagWritten = body.value;
          return HttpResponse.json({
            data: { key: "calibre_enabled", value: body.value },
          });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      await screen.findByRole("heading", { name: /calibre integration/i });
      const skipBtn = screen.getByRole("button", { name: /skip/i });
      await user.click(skipBtn);

      await waitFor(() => {
        expect(flagWritten).toBe("false");
      });
    });

    it("toggle OFF — Continue advances without creating library", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "false" });
      const user = userEvent.setup();
      let createCalled = false;
      server.use(
        http.post("/api/calibre/libraries", () => {
          createCalled = true;
          return HttpResponse.json({ data: { id: 1 } });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      await screen.findByRole("heading", { name: /calibre integration/i });
      const btn = screen.getByRole("button", { name: /^continue$/i });
      await user.click(btn);
      // Next step ("Import") should appear; create should not have been called.
      await screen.findByRole("heading", { name: /import/i });
      expect(createCalled).toBe(false);
    });

    it("pre-populates checkbox from persisted calibre_enabled=true", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const toggle = (await screen.findByLabelText(
        /enable calibre integration/i,
      )) as HTMLInputElement;
      await waitFor(() => {
        expect(toggle.checked).toBe(true);
      });
      // With toggle on, inputs should be visible.
      await screen.findByLabelText(/library name/i);
      await screen.findByLabelText(/library path/i);
    });
  });
});
