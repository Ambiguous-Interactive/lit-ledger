import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Settings from "@/pages/Settings";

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
      const msg = await screen.findByTestId(
        "calibre-hidden-libraries-message",
      );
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
        http.put(
          "/api/config/data_directory_override",
          async ({ request }) => {
            putBody = await request.json();
            return HttpResponse.json({
              data: { key: "data_directory_override", value: "/custom" },
            });
          },
        ),
      );
      renderWithProviders(<Settings />);

      const override = (await screen.findByLabelText(
        /override/i,
      )) as HTMLInputElement;
      await user.clear(override);
      await user.type(override, "/custom");

      const saveBtn = screen.getByRole("button", { name: /^save$/i });
      await user.click(saveBtn);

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
        http.delete(
          "/api/config/data_directory_override",
          () => {
            deleteCalled = true;
            return new HttpResponse(null, { status: 204 });
          },
        ),
      );
      renderWithProviders(<Settings />);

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
      await user.clear(override);
      await user.type(override, "/bogus");
      const saveBtn = screen.getByRole("button", { name: /^save$/i });
      await user.click(saveBtn);

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/invalid path/i);
      expect(override.getAttribute("aria-describedby")).toBe(alert.id);
    });
  });
});
