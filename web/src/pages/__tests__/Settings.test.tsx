import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";

import {
  act,
  clickWhenEnabled,
  fireEvent,
  renderWithProviders,
  screen,
  seedAuthenticatedSession,
  typeInto,
  userEvent,
  waitFor,
  makeTestQueryClient,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Settings from "@/pages/Settings";
import { AppBody } from "@/App";
import { AuthProvider } from "@/lib/auth-context";
import { buildCustomTheme, builtInThemes } from "@/lib/themes";

function installConfig(overrides: Record<string, string> = {}) {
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

function deferredResponse() {
  let finish!: () => void;
  const response = new Promise<void>((resolve) => {
    finish = resolve;
  });
  return { response, finish };
}

describe("Settings", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<Settings />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<Settings />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("preserves source appearance when building a custom theme from an appearance theme", () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch");
    const warm = builtInThemes.find((theme) => theme.name === "Warm");
    expect(dispatch).toBeDefined();
    expect(warm).toBeDefined();

    const customDispatch = buildCustomTheme(dispatch!, {
      ...dispatch!.colors,
      primary: "#ff5033",
    });
    expect(customDispatch).toEqual({
      name: "Custom",
      colors: { ...dispatch!.colors, primary: "#ff5033" },
      appearance: dispatch!.appearance,
    });

    const customWarm = buildCustomTheme(warm!, {
      ...warm!.colors,
      primary: "#7a3f1c",
    });
    expect(customWarm).toEqual({
      name: "Custom",
      colors: { ...warm!.colors, primary: "#7a3f1c" },
    });
  });

  it("keeps the active theme appearance while live-previewing custom color edits", async () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch");
    expect(dispatch).toBeDefined();
    installConfig({ theme: JSON.stringify(dispatch) });

    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    await screen.findByRole("heading", { name: /^settings$/i });
    await waitFor(() => {
      expect(
        document.documentElement.style.getPropertyValue("--font-sans"),
      ).toContain("Geist");
      expect(
        document.documentElement.style.getPropertyValue("--ll-chart-1"),
      ).toBe("#5b8def");
    });

    await user.click(screen.getByRole("button", { name: /customize colors/i }));
    const primaryPicker = document.getElementById(
      "color-primary",
    ) as HTMLInputElement | null;
    expect(primaryPicker).not.toBeNull();

    fireEvent.change(primaryPicker!, { target: { value: "#ff5033" } });

    await waitFor(() => {
      expect(
        document.documentElement.style.getPropertyValue("--color-primary"),
      ).toBe("#ff5033");
      expect(
        document.documentElement.style.getPropertyValue("--font-sans"),
      ).toContain("Geist");
      expect(document.documentElement.style.getPropertyValue("--ll-r-md")).toBe(
        "6px",
      );
      expect(
        document.documentElement.style.getPropertyValue(
          "--ll-heading-transform",
        ),
      ).toBe("lowercase");
      expect(
        document.documentElement.style.getPropertyValue("--ll-heading-weight"),
      ).toBe("500");
      expect(
        document.documentElement.style.getPropertyValue("--ll-chart-1"),
      ).toBe("#5b8def");
    });
  });

  it("lets keyboard users identify, correct, and save a custom color", async () => {
    const warm = builtInThemes.find((theme) => theme.name === "Warm")!;
    installConfig({ theme: JSON.stringify(warm) });
    let savedTheme: unknown;
    server.use(
      http.put("/api/config/theme", async ({ request }) => {
        const { value } = (await request.json()) as { value: string };
        savedTheme = JSON.parse(value);
        return HttpResponse.json({ data: { key: "theme", value } });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Settings />);
    const customize = await screen.findByRole("button", {
      name: /customize colors/i,
    });
    customize.focus();
    await user.keyboard("{Enter}");
    expect(customize).toHaveAttribute("aria-expanded", "true");

    const picker = screen.getByLabelText("Pick Primary color");
    const hex = screen.getByRole("textbox", { name: "Primary" });
    await user.tab();
    expect(picker).toHaveFocus();
    await user.tab();
    expect(hex).toHaveFocus();

    const save = screen.getByRole("button", { name: "Save Custom Theme" });
    await user.clear(hex);
    await user.type(hex, "red");
    expect(hex).toHaveAttribute("aria-invalid", "true");
    expect(hex).toHaveAccessibleDescription(
      "Enter a hex color like #abc or #aabbcc.",
    );
    expect(save).toBeDisabled();

    await user.clear(hex);
    await user.type(hex, "#abc");
    expect(hex).not.toHaveAttribute("aria-invalid");
    expect(picker).toHaveValue("#aabbcc");
    await clickWhenEnabled(user, save);
    await waitFor(() => {
      expect(savedTheme).toMatchObject({
        name: "Custom",
        colors: { primary: "#abc" },
      });
    });
  });

  it("does not overwrite custom color previews after reloading a custom appearance theme", async () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch");
    expect(dispatch).toBeDefined();
    installConfig({
      theme: JSON.stringify(
        buildCustomTheme(dispatch!, {
          ...dispatch!.colors,
          primary: "#ff4023",
        }),
      ),
    });

    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    await screen.findByRole("heading", { name: /^settings$/i });
    await user.click(screen.getByRole("button", { name: /customize colors/i }));

    const primaryPicker = document.getElementById(
      "color-primary",
    ) as HTMLInputElement | null;
    expect(primaryPicker).not.toBeNull();
    fireEvent.change(primaryPicker!, { target: { value: "#ff5033" } });

    await waitFor(() => {
      expect(
        document.documentElement.style.getPropertyValue("--color-primary"),
      ).toBe("#ff5033");
      expect(
        document.documentElement.style.getPropertyValue("--font-sans"),
      ).toContain("Geist");
    });
  });

  it("keeps a failed custom theme save retryable and reloads the successful retry", async () => {
    const warm = builtInThemes.find((theme) => theme.name === "Warm")!;
    let storedTheme = JSON.stringify(warm);
    let attempts = 0;
    let rejectRead = false;
    let failedReads = 0;
    const themeResponse = () =>
      HttpResponse.json({ data: { key: "theme", value: storedTheme } });
    server.use(
      http.get("/api/config/theme", () => {
        if (!rejectRead) return themeResponse();
        failedReads++;
        return HttpResponse.json(
          { error: { message: "Read unavailable" } },
          { status: 503 },
        );
      }),
      http.put("/api/config/theme", async ({ request }) => {
        attempts++;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { message: "Write unavailable" } },
            { status: 503 },
          );
        }
        const { value } = (await request.json()) as { value: string };
        storedTheme = value;
        return themeResponse();
      }),
    );

    const user = userEvent.setup();
    const openColors = async () => {
      await user.click(
        await screen.findByRole("button", { name: /customize colors/i }),
      );
      return screen.getByRole("textbox", { name: "Primary" });
    };
    const view = renderWithProviders(<Settings />);
    const primary = await openColors();
    fireEvent.change(primary, { target: { value: "#884422" } });
    const save = screen.getByRole("button", { name: "Save Custom Theme" });
    await clickWhenEnabled(user, save);

    const failure = await screen.findByText(
      "Failed to save theme. Please try again.",
    );
    expect(failure.closest('[role="alert"]')).toBeInTheDocument();
    expect(save.closest("[data-card-root]")).toContainElement(failure);
    expect(screen.queryByText("Custom theme saved.")).not.toBeInTheDocument();
    expect(primary).toHaveValue("#884422");
    expect(
      document.documentElement.style.getPropertyValue("--color-primary"),
    ).toBe("#884422");
    expect(save).toBeEnabled();

    rejectRead = true;
    await clickWhenEnabled(user, save);
    expect(await screen.findByText("Custom theme saved.")).toBeInTheDocument();
    await waitFor(() => expect(failedReads).toBe(1));
    expect(failure).not.toBeInTheDocument();
    expect(save).toBeDisabled();
    expect(attempts).toBe(2);

    rejectRead = false;
    view.unmount();
    renderWithProviders(<Settings />);
    const reloaded = await openColors();
    await waitFor(() => expect(reloaded).toHaveValue("#884422"));
    expect(screen.getByText("Custom theme saved.")).toBeInTheDocument();
  });

  it.each([
    { reopen: false, scenario: "in the same Settings view" },
    { reopen: true, scenario: "after reopening Settings" },
  ])(
    "keeps edits made while a custom theme save is in flight $scenario",
    async ({ reopen }) => {
      const warm = builtInThemes.find((theme) => theme.name === "Warm")!;
      installConfig({ library_seeded: "true" });
      let storedTheme = JSON.stringify(warm);
      const firstSave = deferredResponse();
      const writes: string[] = [];
      server.use(
        http.get("/api/config/theme", () =>
          HttpResponse.json({ data: { key: "theme", value: storedTheme } }),
        ),
        http.put("/api/config/theme", async ({ request }) => {
          const { value } = (await request.json()) as { value: string };
          storedTheme = value;
          writes.push(JSON.parse(value).colors.primary);
          if (writes.length === 1) {
            await firstSave.response;
          }
          return HttpResponse.json({ data: { key: "theme", value } });
        }),
      );

      const user = userEvent.setup();
      const openColors = async () => {
        await user.click(
          await screen.findByRole("button", { name: /customize colors/i }),
        );
        return screen.getByRole("textbox", { name: "Primary" });
      };
      const saveButton = () =>
        screen.getByRole("button", { name: "Save Custom Theme" });
      const openLibrary = async () => {
        await user.click(screen.getAllByRole("link", { name: "Library" })[0]);
        await waitFor(() =>
          expect(screen.queryByTestId("settings-root")).not.toBeInTheDocument(),
        );
      };

      renderWithProviders(<AppBody />, { initialEntries: ["/settings"] });
      let primary = await openColors();
      let save = saveButton();
      fireEvent.change(primary, { target: { value: "#884422" } });
      await clickWhenEnabled(user, save);
      try {
        await waitFor(() => expect(writes).toEqual(["#884422"]));
        if (reopen) {
          await openLibrary();
          await user.click(
            screen.getAllByRole("link", { name: "Settings" })[0],
          );
          primary = await openColors();
          save = saveButton();
        }
        fireEvent.change(primary, { target: { value: "#995533" } });
        expect(save).toBeDisabled();
        expect(screen.getByRole("button", { name: "Paper" })).toBeDisabled();
        expect(
          screen.queryByText("Custom theme saved."),
        ).not.toBeInTheDocument();
      } finally {
        firstSave.finish();
      }

      await waitFor(() => expect(save).toBeEnabled());
      expect(screen.getByRole("button", { name: "Paper" })).toBeEnabled();
      expect(primary).toHaveValue("#995533");
      expect(
        document.documentElement.style.getPropertyValue("--color-primary"),
      ).toBe("#995533");
      expect(screen.queryByText("Custom theme saved.")).not.toBeInTheDocument();
      await clickWhenEnabled(user, save);
      expect(
        await screen.findByText("Custom theme saved."),
      ).toBeInTheDocument();
      expect(writes).toEqual(["#884422", "#995533"]);

      fireEvent.change(primary, { target: { value: "#553399" } });
      await openLibrary();
      expect(
        document.documentElement.style.getPropertyValue("--color-primary"),
      ).toBe("#995533");
    },
  );

  it("refreshes the stored theme when a PUT reply contains an earlier palette", async () => {
    const warm = builtInThemes.find((theme) => theme.name === "Warm")!;
    installConfig({ library_seeded: "true" });
    let storedTheme = JSON.stringify(warm);
    const writeStarted = deferredResponse();
    const putReply = deferredResponse();
    const refreshed = deferredResponse();
    let postponeRead = false;
    let refreshes = 0;
    server.use(
      http.get("/api/config/theme", async () => {
        if (postponeRead) {
          refreshes++;
          await refreshed.response;
        }
        return HttpResponse.json({
          data: { key: "theme", value: storedTheme },
        });
      }),
      http.put("/api/config/theme", async ({ request }) => {
        const { value } = (await request.json()) as { value: string };
        // Another tab writes after this response snapshot is taken.
        storedTheme = JSON.stringify(
          buildCustomTheme(warm, { ...warm.colors, primary: "#995533" }),
        );
        writeStarted.finish();
        await putReply.response;
        return HttpResponse.json({ data: { key: "theme", value } });
      }),
    );

    const user = userEvent.setup();
    const { queryClient } = renderWithProviders(<AppBody />, {
      initialEntries: ["/settings"],
    });
    await user.click(
      await screen.findByRole("button", { name: /customize colors/i }),
    );
    const primary = screen.getByRole("textbox", { name: "Primary" });
    fireEvent.change(primary, { target: { value: "#884422" } });
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: "Save Custom Theme" }),
    );
    try {
      await writeStarted.response;
      // A config event has already refreshed the cache with the newer palette.
      await act(async () => {
        await queryClient.invalidateQueries({ queryKey: ["config", "theme"] });
      });
      postponeRead = true;
      putReply.finish();
      expect(
        await screen.findByText("Custom theme saved."),
      ).toBeInTheDocument();
      expect(primary).toHaveValue("#995533");
      await waitFor(() => expect(refreshes).toBe(1));
    } finally {
      putReply.finish();
      refreshed.finish();
    }
  });

  it("restores the default after leaving an unsaved preview with an invalid stored theme", async () => {
    installConfig({ theme: "{invalid", library_seeded: "true" });
    const user = userEvent.setup();
    renderWithProviders(<AppBody />, { initialEntries: ["/settings"] });
    await user.click(
      await screen.findByRole("button", { name: /customize colors/i }),
    );
    const primary = screen.getByRole("textbox", { name: "Primary" });
    const defaultPrimary = (primary as HTMLInputElement).value;
    fireEvent.change(primary, { target: { value: "#884422" } });
    expect(
      document.documentElement.style.getPropertyValue("--color-primary"),
    ).toBe("#884422");

    await user.click(screen.getAllByRole("link", { name: "Library" })[0]);
    await waitFor(() =>
      expect(
        document.documentElement.style.getPropertyValue("--color-primary"),
      ).toBe(defaultPrimary),
    );
  });

  describe("Calibre master toggle", () => {
    it("collapses section when calibre_enabled=false", async () => {
      installConfig({ calibre_enabled: "false" });
      renderWithProviders(<Settings />);

      // Wait for toggle to load. Title text matches multiple spans so we
      // rely on the label text directly.
      const toggle = (await screen.findByLabelText(
        /enable calibre integration/i,
      )) as HTMLInputElement;
      expect(toggle.checked).toBe(false);
      expect(screen.queryByRole("button", { name: /add library/i })).toBeNull();
      expect(
        screen.getByText(/calibre integration is currently disabled/i),
      ).toBeInTheDocument();
    });

    it("shows full UI when calibre_enabled=true", async () => {
      installConfig({ calibre_enabled: "true" });
      renderWithProviders(<Settings />);

      const toggle = (await screen.findByLabelText(
        /enable calibre integration/i,
      )) as HTMLInputElement;
      await waitFor(() => {
        expect(toggle.checked).toBe(true);
      });
      expect(
        screen.getByRole("button", { name: /add library/i }),
      ).toBeInTheDocument();
    });

    it("Add Library dialog uses PathInputWithBrowser (not raw Input)", async () => {
      installConfig({ calibre_enabled: "true" });
      const user = userEvent.setup();
      renderWithProviders(<Settings />);

      const addBtn = await screen.findByRole("button", {
        name: /add library/i,
      });
      await user.click(addBtn);
      await screen.findByText(/add calibre library/i);
      // PathInputWithBrowser renders a Browse button next to the input.
      // Multiple such inputs exist on the page (data-dir + library path);
      // the important thing is the dialog contains at least one.
      const browseButtons = screen.getAllByTestId("path-input-browse-btn");
      expect(browseButtons.length).toBeGreaterThanOrEqual(2);
      // The library path field also exists as a labelled element.
      expect(screen.getByLabelText(/library path/i)).toBeInTheDocument();
    });

    it("collapsed state shows hidden-libraries count when N > 0", async () => {
      installConfig({ calibre_enabled: "false" });
      server.use(
        http.get("/api/calibre/libraries", () =>
          HttpResponse.json({
            data: [
              {
                id: 1,
                name: "Lib A",
                libraryPath: "/a",
                isActive: true,
                lastSyncAt: null,
              },
              {
                id: 2,
                name: "Lib B",
                libraryPath: "/b",
                isActive: true,
                lastSyncAt: null,
              },
            ],
            meta: { total: 2, limit: 20, offset: 0 },
          }),
        ),
      );
      renderWithProviders(<Settings />);
      const msg = await screen.findByTestId("calibre-hidden-libraries-message");
      expect(msg).toHaveTextContent(/2 libraries are configured but hidden/i);
    });

    it("collapsed state shows empty message when no libraries exist", async () => {
      installConfig({ calibre_enabled: "false" });
      server.use(
        http.get("/api/calibre/libraries", () =>
          HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 20, offset: 0 },
          }),
        ),
      );
      renderWithProviders(<Settings />);
      await screen.findByTestId("calibre-hidden-libraries-empty");
    });

    it("surfaces error when toggling calibre_enabled fails", async () => {
      installConfig({ calibre_enabled: "false" });
      server.use(
        http.put("/api/config/calibre_enabled", () =>
          HttpResponse.json(
            { error: { code: 400, message: "toggle failed" } },
            { status: 400 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderWithProviders(<Settings />);

      const toggle = (await screen.findByLabelText(
        /enable calibre integration/i,
      )) as HTMLInputElement;
      await user.click(toggle);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/toggle failed/i);
      // aria-describedby on the checkbox matches the error element id.
      expect(toggle.getAttribute("aria-describedby")).toBe(alert.id);
    });
  });

  describe("Data Directory card", () => {
    it("displays current active value", async () => {
      installConfig({ data_directory: "/var/data" });
      renderWithProviders(<Settings />);

      await screen.findByText(/^data directory$/i);
      expect(await screen.findByTestId("data-dir-current")).toHaveTextContent(
        "/var/data",
      );
    });

    it("Save persists override and shows restart banner", async () => {
      installConfig({
        data_directory: "/data",
        data_directory_override: "",
      });
      const user = userEvent.setup();
      let putBody: unknown = null;
      server.use(
        http.put("/api/config/data_directory_override", async ({ request }) => {
          putBody = await request.json();
          return HttpResponse.json({
            data: { key: "data_directory_override", value: "/custom" },
          });
        }),
      );
      renderWithProviders(<Settings />);

      const override = (await screen.findByLabelText(
        /override/i,
      )) as HTMLInputElement;
      // The Save button is `disabled={... || dataDirValue === persistedOverride}`,
      // so it stays disabled until the typed override differs from the persisted
      // value. Wait for the value to register and the button to enable before
      // clicking — a bare type-then-click races the controlled-state flush on
      // slow runners and silently no-ops the click.
      await typeInto(user, override, "/custom");

      const saveBtn = screen.getByRole("button", { name: /^save$/i });
      await clickWhenEnabled(user, saveBtn);

      await waitFor(() => {
        expect(putBody).toMatchObject({ value: "/custom" });
      });
      const banner = await screen.findByTestId("data-dir-restart-banner");
      expect(banner).toHaveTextContent(/takes effect on next restart/i);
    });

    it("Clear deletes the override and shows cleared banner wording", async () => {
      installConfig({
        data_directory: "/data",
        data_directory_override: "/old",
      });
      const user = userEvent.setup();
      let deleteCalled = false;
      server.use(
        http.delete("/api/config/data_directory_override", () => {
          deleteCalled = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      renderWithProviders(<Settings />);

      const clearBtn = await screen.findByRole("button", { name: /clear/i });
      await clickWhenEnabled(user, clearBtn);

      await waitFor(() => {
        expect(deleteCalled).toBe(true);
      });
      const banner = await screen.findByTestId("data-dir-restart-banner");
      expect(banner).toHaveTextContent(/override cleared/i);
    });

    it("shows error and wires aria-describedby on PUT 400", async () => {
      installConfig({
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
      renderWithProviders(<Settings />);

      const override = (await screen.findByLabelText(
        /override/i,
      )) as HTMLInputElement;
      await typeInto(user, override, "/bogus");
      const saveBtn = screen.getByRole("button", { name: /^save$/i });
      await clickWhenEnabled(user, saveBtn);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/invalid path/i);
      expect(override.getAttribute("aria-describedby")).toBe(alert.id);
    });
  });

  // Phase 4: the Backups surface unified manual database backups with
  // Calibre-scheduled directory backups under a single `#backups` anchor.
  // The two use different APIs, so the UI stacks two cards rather than
  // force-merging into one ambiguous table.
  describe("Backups section (#backups anchor)", () => {
    it('exposes an id="backups" anchor on a labelled region for deep links', async () => {
      installConfig();
      const { container } = renderWithProviders(<Settings />);
      await screen.findByText(/^settings$/i);
      const section = container.querySelector(
        'section#backups[aria-labelledby="backups-heading"]',
      );
      expect(section).not.toBeNull();
    });

    describe("hash-scroll behavior", () => {
      let scrollSpy: ReturnType<typeof vi.spyOn>;
      beforeEach(() => {
        scrollSpy = vi.spyOn(Element.prototype, "scrollIntoView");
      });
      afterEach(() => {
        scrollSpy.mockRestore();
      });

      it("scrolls the #backups section into view when URL hash targets it", async () => {
        installConfig();
        renderWithProviders(<Settings />, {
          initialEntries: ["/settings#backups"],
        });
        await screen.findByText(/^settings$/i);
        await waitFor(() => {
          expect(scrollSpy).toHaveBeenCalled();
        });
      });
    });

    it("renders the Database Backups card with create/download/verify/delete affordances", async () => {
      installConfig();
      server.use(
        http.get("/api/backups", () =>
          HttpResponse.json({
            data: [
              {
                id: 1,
                filename: "db-2026-01-01.sqlite",
                sizeBytes: 2048,
                status: "completed",
                type: "manual",
                startedAt: "2026-01-01T00:00:00Z",
              },
            ],
            meta: { total: 1, limit: 10, offset: 0 },
          }),
        ),
      );
      renderWithProviders(<Settings />);
      // Two nodes match /database backups/i: the CardTitle on the
      // Database Backups card and the CardDescription on the Calibre
      // Library Backups card ("...Full Calibre library directory
      // backup..."). `findAllByText` rules out a render regression
      // without being brittle to the description wording.
      const titles = await screen.findAllByText(/database backups/i);
      expect(titles.length).toBeGreaterThan(0);
      await screen.findByText("db-2026-01-01.sqlite");
      // A button rather than a link: the backup download endpoint needs a
      // bearer session, which a browser-issued navigation cannot carry.
      // `Settings.backup-download.test.tsx` pins the request it issues.
      const downloadControl = screen.getByTitle(/download backup/i);
      expect(downloadControl.tagName).toBe("BUTTON");
      expect(downloadControl).toHaveAccessibleName("Download backup");
      expect(screen.getByTitle(/verify integrity/i)).toBeInTheDocument();
      expect(screen.getByTitle(/delete backup/i)).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: /create backup/i }),
      ).toBeInTheDocument();
    });

    it("renders the Calibre Library Backups card with run/config/history lifecycle", async () => {
      installConfig();
      server.use(
        http.get("/api/backup/calibre/status", () =>
          HttpResponse.json({
            data: {
              config: {
                enabled: true,
                sourcePath: "/lib",
                destinationPath: "/backup",
                frequency: "manual",
                time: "02:00",
                dayOfWeek: "sunday",
                verifyAfterBackup: true,
                verifyFileHashes: false,
                hashSamplePercentage: 10,
                retentionCount: 5,
                retentionDays: 30,
                compression: false,
                notifyOnSuccess: false,
                notifyOnFailure: true,
                maxBandwidthMbps: 0,
              },
              lastBackup: {
                id: 9,
                status: "completed",
                startedAt: "2026-01-02T00:00:00Z",
              },
            },
          }),
        ),
        http.get("/api/backup/calibre/history", () =>
          HttpResponse.json({
            data: [
              {
                id: 9,
                sourcePath: "/lib",
                destinationPath: "/backup",
                backupType: "full",
                status: "completed",
                totalFiles: 10,
                totalSize: 1024,
                filesCopied: 10,
                bytesCopied: 1024,
                filesSkipped: 0,
                metadataDbBackedUp: true,
                startedAt: "2026-01-02T00:00:00Z",
                completedAt: "2026-01-02T00:10:00Z",
                durationMs: 600000,
              },
            ],
            meta: { total: 1, limit: 10, offset: 0 },
          }),
        ),
      );
      renderWithProviders(<Settings />);
      await screen.findByText(/calibre library backups/i);
      // Config inputs (source + destination + enable toggle) surfaced.
      expect(await screen.findByLabelText(/source path/i)).toBeInTheDocument();
      expect(
        await screen.findByLabelText(/destination path/i),
      ).toBeInTheDocument();
      expect(
        await screen.findByLabelText(/enable scheduled backups/i),
      ).toBeInTheDocument();
      // History row renders with verify/restore/delete action buttons.
      expect(
        await screen.findByTitle(/verify backup integrity/i),
      ).toBeInTheDocument();
      expect(
        await screen.findByTitle(/restore from this backup/i),
      ).toBeInTheDocument();
      expect(
        await screen.findByTitle(/delete backup record/i),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: /run backup now/i }),
      ).toBeInTheDocument();
    });

    it("Calibre Library Backup Restore dialog opens with a Target Path PathInputWithBrowser", async () => {
      installConfig();
      server.use(
        http.get("/api/backup/calibre/history", () =>
          HttpResponse.json({
            data: [
              {
                id: 42,
                sourcePath: "/lib",
                destinationPath: "/backup",
                backupType: "full",
                status: "completed",
                totalFiles: 10,
                totalSize: 1024,
                filesCopied: 10,
                bytesCopied: 1024,
                filesSkipped: 0,
                metadataDbBackedUp: true,
                startedAt: "2026-01-02T00:00:00Z",
                completedAt: "2026-01-02T00:10:00Z",
                durationMs: 600000,
              },
            ],
            meta: { total: 1, limit: 10, offset: 0 },
          }),
        ),
      );
      const user = userEvent.setup();
      renderWithProviders(<Settings />);
      const restoreBtn = await screen.findByTitle(/restore from this backup/i);
      await user.click(restoreBtn);
      const target = (await screen.findByLabelText(
        /target path/i,
      )) as HTMLInputElement;
      expect(target).toBeInTheDocument();
    });
  });

  describe("Calibre Integration card cross-link", () => {
    it('renders a "Manage Calibre libraries" link to /calibre/libraries', async () => {
      installConfig();
      renderWithProviders(<Settings />);
      const link = await screen.findByRole("link", {
        name: /manage calibre libraries/i,
      });
      expect(link.getAttribute("href")).toBe("/calibre/libraries");
    });
  });
});

// ---------------------------------------------------------------------------
// App-level: `/backup/calibre` must redirect to `/settings#backups` so that
// legacy bookmarks from the retired CalibreLibraryBackup page land on the
// unified backups surface.
// ---------------------------------------------------------------------------

function LocationProbe() {
  const location = useLocation();
  useEffect(() => {
    document.body.setAttribute(
      "data-test-location",
      `${location.pathname}${location.search}${location.hash}`,
    );
  }, [location.pathname, location.search, location.hash]);
  return null;
}

function mountApp(initialEntries: string[]) {
  // The global auth gate now wraps AppBody; seed an authenticated session so
  // the redirect route under test resolves past `RequireAuth`.
  seedAuthenticatedSession();
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <AuthProvider>
          <LocationProbe />
          {children}
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  return render(<AppBody />, { wrapper: Wrapper });
}

describe("/backup/calibre redirect contract", () => {
  afterEach(() => {
    document.body.removeAttribute("data-test-location");
    server.resetHandlers();
  });

  it("/backup/calibre redirects to /settings#backups", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
    );
    mountApp(["/backup/calibre"]);
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe(
        "/settings#backups",
      );
    });
  });
});
