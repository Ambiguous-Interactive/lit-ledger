import { test, expect, type Route } from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

// Runs against `vite preview` with NO backend; all /api/** traffic is stubbed
// at the network layer. Verifies the setup wizard completion flow does NOT
// flash between /setup and / and does not land on an empty screen.

test.describe("Setup wizard completion flow", () => {
  test("clicking Finish navigates to / without flashing back to /setup", async ({
    page,
  }) => {
    let wizardCompleted = false;
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });

    const urlTransitions: string[] = [];
    page.on("framenavigated", (frame) => {
      if (frame === page.mainFrame()) {
        urlTransitions.push(new URL(frame.url()).pathname);
      }
    });

    // Register broad routes first because Playwright evaluates route handlers
    // in LIFO order.
    await page.route("**/api/**", async (route: Route) => {
      const method = route.request().method();
      if (method === "GET") {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: [], meta: { total: 0 } }),
        });
        return;
      }
      await route.fulfill({ status: 204 });
    });

    await page.route("**/api/config/**", async (route: Route) => {
      const url = new URL(route.request().url());
      const key = decodeURIComponent(url.pathname.split("/").pop() ?? "");
      if (route.request().method() === "GET") {
        const value = key === "library_seeded" ? "true" : "";
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: { key, value } }),
        });
        return;
      }
      if (route.request().method() === "PUT") {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: { key, value: "" } }),
        });
        return;
      }
      if (route.request().method() === "DELETE") {
        await route.fulfill({ status: 204 });
        return;
      }
      await route.fallback();
    });

    await page.route("**/api/config/wizard_completed", async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            key: "wizard_completed",
            value: wizardCompleted ? "true" : "false",
          },
        }),
      });
    });

    await page.route("**/api/wizard", async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            currentStep: "complete",
            completed: false,
            stepData: {},
          },
        }),
      });
    });

    await page.route("**/api/wizard/**", async (route: Route) => {
      const url = route.request().url();
      if (url.includes("/api/wizard/complete")) {
        wizardCompleted = true;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            currentStep: "complete",
            completed: wizardCompleted,
            stepData: {},
          },
        }),
      });
    });

    await seedAuthenticatedSession(page);

    await page.goto("/setup");
    await expect(page).toHaveURL(/\/setup$/);

    const finishBtn = page.getByTestId("wizard-finish-button");
    await finishBtn.waitFor({ state: "visible", timeout: 10_000 });
    await finishBtn.click();

    await expect(page).toHaveURL(/\/$/, { timeout: 10_000 });

    // Hold for a beat to catch any route ping-pong.
    await page.waitForTimeout(500);
    await expect(page).toHaveURL(/\/$/);

    // Dashboard-identifying element should be visible.
    await expect(page.getByTestId("dashboard-root")).toBeVisible({
      timeout: 5_000,
    });

    // After first arrival at "/", there must be no subsequent "/setup" visit.
    const firstRootIdx = urlTransitions.findIndex((p) => p === "/");
    expect(firstRootIdx).toBeGreaterThanOrEqual(0);
    const afterRoot = urlTransitions.slice(firstRootIdx + 1);
    expect(afterRoot).not.toContain("/setup");

    expect(consoleErrors).toEqual([]);
  });
});
