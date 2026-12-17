import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  clickWhenEnabled,
  renderWithProviders,
  screen,
  typeInto,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { builtInThemes } from "@/lib/themes";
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

function createDeferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

describe("SetupWizard", () => {
  it("renders without crashing at /setup", async () => {
    const { container } = renderWithProviders(<SetupWizard />, {
      initialEntries: ["/setup"],
    });
    expect(container.firstChild).toBeTruthy();
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: /welcome to lit ledger/i,
    });
    expect(
      container.querySelector('[data-onboarding-shell="setup"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Lit Ledger")).toHaveClass("ll-eyebrow");
    expect(heading).toHaveClass("ll-serif");
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<SetupWizard />, {
      initialEntries: ["/setup"],
    });
    expect(
      container.querySelector('[data-onboarding-shell="setup"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Lit Ledger")).toHaveClass("ll-eyebrow");
    expect(screen.getByText(/loading setup wizard/i)).toBeInTheDocument();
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
      expect(screen.getByTestId("path-input-browse-btn")).toBeInTheDocument();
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
        http.put("/api/config/data_directory_override", async ({ request }) => {
          putBody = await request.json();
          return HttpResponse.json({
            data: { key: "data_directory_override", value: "/newloc" },
          });
        }),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const input = (await screen.findByLabelText(
        /^override$/i,
      )) as HTMLInputElement;
      await typeInto(user, input, "/newloc");

      const saveBtn = screen.getByRole("button", { name: /save override/i });
      await clickWhenEnabled(user, saveBtn);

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
      await clickWhenEnabled(user, clearBtn);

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
      await typeInto(user, input, "/bogus");
      const saveBtn = screen.getByRole("button", { name: /save override/i });
      await clickWhenEnabled(user, saveBtn);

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

  describe("design-system onboarding controls", () => {
    it("renders import source choices as keyboard-reachable buttons", async () => {
      installWizardAt("import");
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /import existing data/i });
      expect(
        screen.getByRole("button", { name: /librarything tsv/i }),
      ).toBeEnabled();
      expect(screen.getByRole("button", { name: /csv file/i })).toBeEnabled();
      expect(
        screen.getByRole("button", { name: /json backup/i }),
      ).toBeEnabled();
    });

    it("renders available LLM model choices as pressed-state buttons", async () => {
      installWizardAt("llm");
      server.use(
        http.get("/api/llm/status", () =>
          HttpResponse.json({
            data: {
              available: true,
              url: "http://localhost:11434",
              activeModel: "llama3",
              embedModel: "nomic-embed-text",
              models: ["llama3", "mistral"],
            },
          }),
        ),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /llm setup/i });
      expect(
        await screen.findByRole("button", { name: /llama3/i }),
      ).toHaveAttribute("aria-pressed", "true");
      expect(
        await screen.findByRole("button", { name: /mistral/i }),
      ).toHaveAttribute("aria-pressed", "false");
    });

    it("renders theme choices as pressed-state buttons", async () => {
      installWizardAt("theme");
      installConfigDefaults();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /choose your theme/i });
      expect(screen.getByRole("button", { name: /warm/i })).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      expect(screen.getByRole("button", { name: /paper/i })).toHaveAttribute(
        "aria-pressed",
        "false",
      );
      expect(screen.getByRole("button", { name: /dusk/i })).toHaveAttribute(
        "aria-pressed",
        "false",
      );
    });
  });

  describe("setup flow race guards", () => {
    it("does not advance when wizard navigation persistence fails", async () => {
      server.use(
        http.put("/api/wizard/:step", ({ params }) => {
          if (params.step === "data_directory") {
            return HttpResponse.json(
              { error: { code: 500, message: "wizard progress failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { currentStep: String(params.step), completed: false },
          });
        }),
      );
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await user.click(
        await screen.findByRole("button", { name: /get started/i }),
      );

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/failed to save setup progress/i);
      expect(alert).toHaveTextContent(/wizard progress failed/i);
      expect(
        screen.getByRole("heading", { name: /welcome to lit ledger/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /data directory/i }),
      ).not.toBeInTheDocument();
    });

    it("keeps Calibre actions disabled until the persisted enabled state loads", async () => {
      installWizardAt("calibre");
      installConfigDefaults();
      server.use(
        http.get("/api/config/calibre_enabled", () => new Promise(() => {})),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /calibre integration/i });
      expect(screen.getByText(/loading calibre settings/i)).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: /^continue$/i }),
      ).toBeDisabled();
      expect(screen.getByRole("button", { name: /^skip$/i })).toBeDisabled();
    });

    it("retries Calibre dependency-mode persistence on Continue after an eager mode write fails", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let modePutCount = 0;
      server.use(
        http.put("/api/config/dep.calibre.mode", async ({ request }) => {
          modePutCount += 1;
          const body = (await request.json()) as { value: string };
          if (modePutCount === 1) {
            return HttpResponse.json(
              { error: { code: 500, message: "mode write failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { key: "dep.calibre.mode", value: body.value },
          });
        }),
        http.post("/api/calibre/libraries", () =>
          HttpResponse.json({
            data: {
              id: 25,
              name: "Retry mode",
              libraryPath: "/cal/lib",
              isActive: true,
              lastSyncAt: null,
            },
          }),
        ),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await user.click(await screen.findByTestId("dep-mode-external"));
      await waitFor(() => {
        expect(modePutCount).toBe(1);
      });
      await typeInto(
        user,
        (await screen.findByLabelText(/library path/i)) as HTMLInputElement,
        "/cal/lib",
      );
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

      await waitFor(() => {
        expect(modePutCount).toBe(2);
      });
    });

    it("retries Ollama dependency-mode persistence on Continue after an eager mode write fails", async () => {
      installWizardAt("llm");
      installConfigDefaults();
      const user = userEvent.setup();
      let modePutCount = 0;
      server.use(
        http.put("/api/config/dep.ollama.mode", async ({ request }) => {
          modePutCount += 1;
          const body = (await request.json()) as { value: string };
          if (modePutCount === 1) {
            return HttpResponse.json(
              { error: { code: 500, message: "mode write failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { key: "dep.ollama.mode", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await user.click(await screen.findByTestId("dep-mode-external"));
      await waitFor(() => {
        expect(modePutCount).toBe(1);
      });
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /^continue$/i }),
      );

      await waitFor(() => {
        expect(modePutCount).toBe(2);
      });
      await screen.findByRole("heading", { name: /choose your theme/i });
    });

    it("does not let delayed External API success advance after navigating back", async () => {
      installWizardAt("external_apis");
      installConfigDefaults({ google_books_api_key: "" });
      const user = userEvent.setup();
      server.use(
        http.put("/api/config/google_books_api_key", async ({ request }) => {
          const body = (await request.json()) as { value: string };
          return HttpResponse.json({
            data: { key: "google_books_api_key", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const apiKeyInput = (await screen.findByPlaceholderText(
        /aiza/i,
      )) as HTMLInputElement;
      await typeInto(user, apiKeyInput, "test-key");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /import existing data/i });

      await new Promise((resolve) => setTimeout(resolve, 700));
      expect(
        screen.getByRole("heading", { name: /import existing data/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /llm setup/i }),
      ).not.toBeInTheDocument();
    });

    it("does not let pending External API success advance after navigating back", async () => {
      installWizardAt("external_apis");
      installConfigDefaults({ google_books_api_key: "" });
      const save = createDeferred();
      const user = userEvent.setup();
      let saveStarted = false;
      server.use(
        http.put("/api/config/google_books_api_key", async ({ request }) => {
          saveStarted = true;
          const body = (await request.json()) as { value: string };
          await save.promise;
          return HttpResponse.json({
            data: { key: "google_books_api_key", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      const apiKeyInput = (await screen.findByPlaceholderText(
        /aiza/i,
      )) as HTMLInputElement;
      await typeInto(user, apiKeyInput, "test-key");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      await waitFor(() => {
        expect(saveStarted).toBe(true);
      });
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /import existing data/i });

      save.resolve();
      await new Promise((resolve) => setTimeout(resolve, 700));
      expect(
        screen.getByRole("heading", { name: /import existing data/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /llm setup/i }),
      ).not.toBeInTheDocument();
    });

    it("does not let delayed LLM success advance after navigating back", async () => {
      installWizardAt("llm");
      const user = userEvent.setup();
      server.use(
        http.get("/api/llm/status", () =>
          HttpResponse.json({
            data: {
              available: true,
              url: "http://localhost:11434",
              activeModel: "llama3",
              embedModel: "nomic-embed-text",
              models: ["llama3"],
            },
          }),
        ),
        http.put("/api/config/llm_model", async ({ request }) => {
          const body = (await request.json()) as { value: string };
          return HttpResponse.json({
            data: { key: "llm_model", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /llm setup/i });
      await screen.findByRole("button", { name: /llama3/i });
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      await screen.findByText(/model preference saved/i);
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /external apis/i });

      await new Promise((resolve) => setTimeout(resolve, 700));
      expect(
        screen.getByRole("heading", { name: /external apis/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /choose your theme/i }),
      ).not.toBeInTheDocument();
    });

    it("does not let pending LLM model success advance after navigating back", async () => {
      installWizardAt("llm");
      const save = createDeferred();
      const user = userEvent.setup();
      let saveStarted = false;
      server.use(
        http.get("/api/llm/status", () =>
          HttpResponse.json({
            data: {
              available: true,
              url: "http://localhost:11434",
              activeModel: "llama3",
              embedModel: "nomic-embed-text",
              models: ["llama3"],
            },
          }),
        ),
        http.put("/api/config/llm_model", async ({ request }) => {
          saveStarted = true;
          const body = (await request.json()) as { value: string };
          await save.promise;
          return HttpResponse.json({
            data: { key: "llm_model", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /llm setup/i });
      await screen.findByRole("button", { name: /llama3/i });
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      await waitFor(() => {
        expect(saveStarted).toBe(true);
      });
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /external apis/i });

      save.resolve();
      await new Promise((resolve) => setTimeout(resolve, 700));
      expect(
        screen.getByRole("heading", { name: /external apis/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /choose your theme/i }),
      ).not.toBeInTheDocument();
    });

    it("does not let pending LLM Continue success advance after navigating back", async () => {
      installWizardAt("llm");
      installConfigDefaults();
      const modeResolves: Array<() => void> = [];
      const user = userEvent.setup();
      let modePutCount = 0;
      server.use(
        http.put("/api/config/dep.ollama.mode", async ({ request }) => {
          modePutCount += 1;
          const save = createDeferred();
          modeResolves.push(save.resolve);
          const body = (await request.json()) as { value: string };
          await save.promise;
          return HttpResponse.json({
            data: { key: "dep.ollama.mode", value: body.value },
          });
        }),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await user.click(await screen.findByTestId("dep-mode-external"));
      await waitFor(() => {
        expect(modePutCount).toBe(1);
      });
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /^continue$/i }),
      );
      await waitFor(() => {
        expect(modePutCount).toBe(2);
      });
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /external apis/i });

      for (const resolve of modeResolves) {
        resolve();
      }
      await new Promise((resolve) => setTimeout(resolve, 100));
      expect(
        screen.getByRole("heading", { name: /external apis/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /choose your theme/i }),
      ).not.toBeInTheDocument();
    });

    it("does not let delayed Theme success advance after navigating back", async () => {
      installWizardAt("theme");
      installConfigDefaults();
      const user = userEvent.setup();
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /choose your theme/i });
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      expect(
        await screen.findByRole("button", { name: /saved/i }),
      ).toBeDisabled();
      expect(screen.getByRole("button", { name: "Paper" })).toBeDisabled();
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /llm setup/i });

      await new Promise((resolve) => setTimeout(resolve, 500));
      expect(
        screen.getByRole("heading", { name: /llm setup/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /you're all set/i }),
      ).not.toBeInTheDocument();
    });

    it.each(["failed write", "different stored theme"] as const)(
      "keeps the submitted theme selected and allows retry after a %s",
      async (failureKind) => {
        installWizardAt("theme");
        installConfigDefaults();
        let storedTheme = "";
        const firstSave = createDeferred();
        const writes: string[] = [];
        const themeResponse = () =>
          HttpResponse.json({ data: { key: "theme", value: storedTheme } });
        server.use(
          http.get("/api/config/theme", themeResponse),
          http.put("/api/config/theme", async ({ request }) => {
            const { value } = (await request.json()) as { value: string };
            writes.push(JSON.parse(value).name);
            if (writes.length === 1) {
              await firstSave.promise;
              if (failureKind === "failed write") {
                return HttpResponse.json(
                  { error: { message: "Write unavailable" } },
                  { status: 503 },
                );
              }
              storedTheme = JSON.stringify(
                builtInThemes.find((theme) => theme.name === "Dusk"),
              );
              return themeResponse();
            }
            storedTheme = value;
            return themeResponse();
          }),
        );

        const user = userEvent.setup();
        const wizard = renderWithProviders(<SetupWizard />, {
          initialEntries: ["/setup"],
        });
        const themeHeading = await screen.findByRole("heading", {
          name: /choose your theme/i,
        });
        const warm = screen.getByRole("button", { name: "Warm" });
        const paper = screen.getByRole("button", { name: "Paper" });
        const save = () =>
          screen.getByRole("button", { name: /save & continue/i });

        await clickWhenEnabled(user, save());
        try {
          await waitFor(() => expect(writes).toEqual(["Warm"]));
          expect(paper).toBeDisabled();
          await user.click(paper);
          expect(warm).toHaveAttribute("aria-pressed", "true");
          expect(paper).toHaveAttribute("aria-pressed", "false");
          expect(screen.getByRole("button", { name: /^back$/i })).toBeEnabled();
        } finally {
          firstSave.resolve();
        }

        const failure = await screen.findByRole("alert");
        expect(failure).toHaveTextContent(
          "Failed to save theme. Please try again.",
        );
        expect(themeHeading).toBeInTheDocument();
        expect(warm).toHaveAttribute("aria-pressed", "true");
        await user.click(paper);
        expect(paper).toHaveAttribute("aria-pressed", "true");
        await clickWhenEnabled(user, save());
        expect(
          await screen.findByRole("heading", { name: /you're all set/i }),
        ).toBeInTheDocument();
        expect(writes).toEqual(["Warm", "Paper"]);

        wizard.unmount();
        renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
        await waitFor(() =>
          expect(screen.getByRole("button", { name: "Paper" })).toHaveAttribute(
            "aria-pressed",
            "true",
          ),
        );
      },
    );

    it.each([
      { reopen: false, fails: false, scenario: "goes back" },
      { reopen: true, fails: false, scenario: "reopens before success" },
      { reopen: true, fails: true, scenario: "reopens before failure" },
    ])(
      "retains the submitted theme when the user $scenario",
      async ({ reopen, fails }) => {
        installWizardAt("theme");
        installConfigDefaults();
        let storedTheme = JSON.stringify(
          builtInThemes.find((theme) => theme.name === "Paper"),
        );
        const themeResponse = () =>
          HttpResponse.json({ data: { key: "theme", value: storedTheme } });
        const save = createDeferred();
        const user = userEvent.setup();
        const writes: string[] = [];
        server.use(
          http.get("/api/config/theme", themeResponse),
          http.put("/api/config/theme", async ({ request }) => {
            const { value } = (await request.json()) as { value: string };
            writes.push(JSON.parse(value).name);
            await save.promise;
            if (fails && writes.length === 1) {
              return HttpResponse.json(
                { error: { message: "Write unavailable" } },
                { status: 503 },
              );
            }
            storedTheme = value;
            return themeResponse();
          }),
        );
        renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

        await screen.findByRole("heading", { name: /choose your theme/i });
        await waitFor(() =>
          expect(screen.getByRole("button", { name: "Paper" })).toHaveAttribute(
            "aria-pressed",
            "true",
          ),
        );
        await user.click(screen.getByRole("button", { name: "Warm" }));
        await clickWhenEnabled(
          user,
          screen.getByRole("button", { name: /save & continue/i }),
        );
        await waitFor(() => {
          expect(writes).toEqual(["Warm"]);
        });
        await user.click(screen.getByRole("button", { name: /^back$/i }));
        await screen.findByRole("heading", { name: /llm setup/i });

        try {
          if (reopen) {
            await user.click(screen.getByRole("button", { name: /^skip$/i }));
            await screen.findByRole("heading", { name: /choose your theme/i });
            expect(
              screen.getByRole("button", { name: "Paper" }),
            ).toBeDisabled();
            expect(
              screen.getByRole("button", { name: /saving/i }),
            ).toBeDisabled();
            expect(
              screen.getByRole("button", { name: "Warm" }),
            ).toHaveAttribute("aria-pressed", "true");
          }
        } finally {
          save.resolve();
        }
        if (reopen) {
          await waitFor(() =>
            expect(screen.getByRole("button", { name: "Paper" })).toBeEnabled(),
          );
        }
        await new Promise((resolve) => setTimeout(resolve, 500));
        expect(
          screen.getByRole("heading", {
            name: reopen ? /choose your theme/i : /llm setup/i,
          }),
        ).toBeInTheDocument();
        expect(
          screen.queryByRole("heading", { name: /you're all set/i }),
        ).not.toBeInTheDocument();
        if (fails) {
          expect(screen.getByRole("alert")).toHaveTextContent(
            "Failed to save theme. Please try again.",
          );
          expect(screen.getByRole("button", { name: "Warm" })).toHaveAttribute(
            "aria-pressed",
            "true",
          );
          await clickWhenEnabled(
            user,
            screen.getByRole("button", { name: /save & continue/i }),
          );
          expect(
            await screen.findByRole("heading", { name: /you're all set/i }),
          ).toBeInTheDocument();
          expect(writes).toEqual(["Warm", "Warm"]);
        }
      },
    );

    it("does not let delayed Calibre success advance after navigating back", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      server.use(
        http.post("/api/calibre/libraries", () =>
          HttpResponse.json({
            data: {
              id: 42,
              name: "Back test",
              libraryPath: "/cal/lib",
              isActive: true,
              lastSyncAt: null,
            },
          }),
        ),
      );
      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await typeInto(
        user,
        (await screen.findByLabelText(/library path/i)) as HTMLInputElement,
        "/cal/lib",
      );
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );
      await screen.findByText(/calibre library registered successfully/i);
      await user.click(screen.getByRole("button", { name: /^back$/i }));
      await screen.findByRole("heading", { name: /data directory/i });

      await new Promise((resolve) => setTimeout(resolve, 700));
      expect(
        screen.getByRole("heading", { name: /data directory/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /import existing data/i }),
      ).not.toBeInTheDocument();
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

    it("names the Calibre draft status badge while creation is pending", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const create = createDeferred();
      const user = userEvent.setup();
      let createStarted = false;
      server.use(
        http.post("/api/calibre/libraries", async () => {
          createStarted = true;
          await create.promise;
          return HttpResponse.json({
            data: {
              id: 51,
              name: "My Calibre Library",
              libraryPath: "/cal/lib",
              isActive: true,
              lastSyncAt: null,
            },
          });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await typeInto(
        user,
        (await screen.findByLabelText(/library path/i)) as HTMLInputElement,
        "/cal/lib",
      );
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

      try {
        await waitFor(() => {
          expect(createStarted).toBe(true);
        });
        expect(screen.getByText("Pending")).toHaveAccessibleName(
          "Calibre library 1 status pending",
        );
      } finally {
        create.resolve();
      }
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
      // "Save & Continue" is `disabled={... || (enabled && !libraryPath.trim())}`,
      // so wait for the typed path to register and the button to enable before
      // clicking — otherwise a slow runner clicks a disabled button (no-op) and
      // no library is ever created.
      await typeInto(user, pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await clickWhenEnabled(user, btn);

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
        http.post("/api/calibre/libraries/:id/sync", ({ params }) => {
          syncCallCount += 1;
          syncedId = Number(params.id);
          return HttpResponse.json(
            { data: { accepted: true } },
            { status: 202 },
          );
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await typeInto(user, pathInput, "/cal/lib");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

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
      await typeInto(user, pathInput, "/cal/lib");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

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
      await typeInto(user, pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await clickWhenEnabled(user, btn);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/bad library/i);
      // The error element should be referenced by aria-describedby on the path input.
      expect(alert.id).toBeTruthy();
      expect(pathInput.getAttribute("aria-describedby")).toBe(alert.id);
    });

    it("does not create a library or advance when calibre_enabled persistence fails", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let createCalled = false;
      server.use(
        http.put("/api/config/calibre_enabled", () =>
          HttpResponse.json(
            { error: { code: 500, message: "flag write failed" } },
            { status: 500 },
          ),
        ),
        http.post("/api/calibre/libraries", () => {
          createCalled = true;
          return HttpResponse.json({ data: { id: 1 } });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await typeInto(user, pathInput, "/cal/lib");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/failed to save calibre_enabled/i);
      expect(alert).toHaveTextContent(/flag write failed/i);
      expect(createCalled).toBe(false);
      expect(screen.queryByText("Pending")).toBeNull();
      expect(
        screen.getByRole("heading", { name: /calibre integration/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /import existing data/i }),
      ).not.toBeInTheDocument();
    });

    it("does not create a library or advance when Calibre wizard step persistence fails", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "true" });
      const user = userEvent.setup();
      let createCalled = false;
      server.use(
        http.put("/api/wizard/:step", ({ params }) => {
          if (params.step === "calibre") {
            return HttpResponse.json(
              { error: { code: 500, message: "wizard step write failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { currentStep: String(params.step), completed: false },
          });
        }),
        http.post("/api/calibre/libraries", () => {
          createCalled = true;
          return HttpResponse.json({ data: { id: 1 } });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      const pathInput = (await screen.findByLabelText(
        /library path/i,
      )) as HTMLInputElement;
      await typeInto(user, pathInput, "/cal/lib");
      await clickWhenEnabled(
        user,
        screen.getByRole("button", { name: /save & continue/i }),
      );

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/failed to save calibre wizard step/i);
      expect(alert).toHaveTextContent(/wizard step write failed/i);
      expect(createCalled).toBe(false);
      expect(screen.queryByText("Pending")).toBeNull();
      expect(
        screen.getByRole("heading", { name: /calibre integration/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /import existing data/i }),
      ).not.toBeInTheDocument();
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
      await typeInto(user, pathInput, "/cal/lib");

      const btn = screen.getByRole("button", { name: /save & continue/i });
      await clickWhenEnabled(user, btn);

      // A warning/status banner appears about "already registered; continuing".
      await waitFor(() => {
        const statuses = screen.queryAllByRole("status");
        expect(
          statuses.some((el) =>
            /already registered/i.test(el.textContent ?? ""),
          ),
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

    it("Skip surfaces disabled Calibre wizard step persistence errors and does not advance", async () => {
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
        http.put("/api/wizard/:step", ({ params }) => {
          if (params.step === "calibre") {
            return HttpResponse.json(
              { error: { code: 500, message: "wizard step write failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { currentStep: String(params.step), completed: false },
          });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      await screen.findByRole("heading", { name: /calibre integration/i });
      await user.click(screen.getByRole("button", { name: /skip/i }));

      const alert = await screen.findByRole("alert");
      expect(flagWritten).toBe("false");
      expect(alert).toHaveTextContent(
        /failed to save disabled calibre wizard step/i,
      );
      expect(alert).toHaveTextContent(/wizard step write failed/i);
      expect(
        screen.getByRole("heading", { name: /calibre integration/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /import existing data/i }),
      ).not.toBeInTheDocument();
    });

    it("Continue with Calibre disabled surfaces flag persistence errors and does not advance", async () => {
      installWizardAt("calibre");
      installConfigDefaults({ calibre_enabled: "false" });
      const user = userEvent.setup();
      let wizardStepCalled = false;
      server.use(
        http.put("/api/config/calibre_enabled", () =>
          HttpResponse.json(
            { error: { code: 500, message: "flag write failed" } },
            { status: 500 },
          ),
        ),
        http.put("/api/wizard/:step", () => {
          wizardStepCalled = true;
          return HttpResponse.json({
            data: { currentStep: "import", completed: false },
          });
        }),
      );

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });
      await screen.findByRole("heading", { name: /calibre integration/i });
      await user.click(screen.getByRole("button", { name: /^continue$/i }));

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/failed to save calibre_enabled/i);
      expect(alert).toHaveTextContent(/flag write failed/i);
      expect(wizardStepCalled).toBe(false);
      expect(
        screen.getByRole("heading", { name: /calibre integration/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: /import existing data/i }),
      ).not.toBeInTheDocument();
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

  describe("Complete step", () => {
    it("names final summary badges by setup step", async () => {
      installWizardAt("complete", {
        data_directory: "completed",
        calibre: "skipped",
        import: "skipped",
        external_apis: "completed",
        llm: "skipped",
        theme: "completed",
      });

      renderWithProviders(<SetupWizard />, { initialEntries: ["/setup"] });

      await screen.findByRole("heading", { name: /you're all set/i });
      expect(
        screen.getByLabelText("Data Directory setup done"),
      ).toHaveTextContent("Done");
      expect(screen.getByLabelText("Calibre setup skipped")).toHaveTextContent(
        "Skipped",
      );
    });

    it("surfaces finish persistence errors and does not mark the wizard complete", async () => {
      installWizardAt("complete", {
        data_directory: "completed",
        calibre: "skipped",
        import: "skipped",
        external_apis: "skipped",
        llm: "skipped",
        theme: "completed",
      });
      const user = userEvent.setup();
      server.use(
        http.put("/api/wizard/:step", ({ params }) => {
          if (params.step === "complete") {
            return HttpResponse.json(
              { error: { code: 500, message: "complete write failed" } },
              { status: 500 },
            );
          }
          return HttpResponse.json({
            data: { currentStep: String(params.step), completed: false },
          });
        }),
      );

      const { queryClient } = renderWithProviders(<SetupWizard />, {
        initialEntries: ["/setup"],
      });
      await screen.findByRole("heading", { name: /you're all set/i });
      await user.click(
        screen.getByRole("button", { name: /go to dashboard/i }),
      );

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/failed to complete setup/i);
      expect(alert).toHaveTextContent(/complete write failed/i);
      expect(
        screen.getByRole("heading", { name: /you're all set/i }),
      ).toBeInTheDocument();
      expect(
        queryClient.getQueryData(["config", "wizard_completed"]),
      ).toBeUndefined();
    });
  });
});
