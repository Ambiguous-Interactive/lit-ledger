import { test, expect, type Page, type Route } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
import { seedAuthenticatedSession } from "./helpers/auth";

// E2E coverage for the second-stage onboarding gate (LibrarySeedWizard).
// Mirrors the network-stub approach used by `wizard-completion.spec.ts`:
// vite preview + no backend; all `/api/**` traffic is intercepted at the
// route layer.

interface SeedState {
  librarySeeded: boolean;
  totalBooks: number;
}

async function stubApi(page: Page, state: SeedState) {
  // Generic API catch-all: empty list / no-op write so dependent pages
  // don't 500. Register broad routes first because Playwright evaluates
  // route handlers in LIFO order.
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

  // Generic config fallback for non-gate keys.
  await page.route("**/api/config/**", async (route: Route) => {
    const url = new URL(route.request().url());
    const key = decodeURIComponent(url.pathname.split("/").pop() ?? "");
    if (route.request().method() === "GET") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: { key, value: "" } }),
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

  // Books: respect totalBooks for the OnboardGate count check.
  await page.route("**/api/books**", async (route: Route) => {
    const method = route.request().method();
    if (method !== "GET") {
      await route.fallback();
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [],
        meta: { total: state.totalBooks, limit: 1, offset: 0 },
      }),
    });
  });

  // Wizard_completed: always true so the first-stage gate immediately
  // delegates to OnboardGate.
  await page.route("**/api/config/wizard_completed", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: { key: "wizard_completed", value: "true" },
      }),
    });
  });

  // Library_seeded: 404 until flipped to true; then the PUT mirrors the
  // setConfig contract.
  await page.route("**/api/config/library_seeded", async (route: Route) => {
    if (route.request().method() === "PUT") {
      state.librarySeeded = true;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: { key: "library_seeded", value: "true" },
        }),
      });
      return;
    }
    if (state.librarySeeded) {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: { key: "library_seeded", value: "true" },
        }),
      });
      return;
    }
    await route.fulfill({
      status: 404,
      contentType: "application/json",
      body: JSON.stringify({ error: { code: 404, message: "not found" } }),
    });
  });

  await seedAuthenticatedSession(page);
}

test.describe("Library seed wizard flow", () => {
  test("redirects empty library to /onboard", async ({ page }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/");
    await expect(page).toHaveURL(/\/onboard$/);
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
  });

  test("Add a book offer routes to /books/new", async ({ page }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
    await page.getByTestId("seed-offer-manual").click();
    await expect(page).toHaveURL(/\/books\/new$/);
  });

  test("Connect Calibre offer routes to /calibre/libraries", async ({
    page,
  }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
    await page.getByTestId("seed-offer-calibre").click();
    await expect(page).toHaveURL(/\/calibre\/libraries$/);
  });

  test("Import offer routes to /import-export", async ({ page }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
    await page.getByTestId("seed-offer-import").click();
    await expect(page).toHaveURL(/\/import-export$/);
  });

  test("Skip routes to / and dashboard renders", async ({ page }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
    await page.getByTestId("seed-skip-button").click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByTestId("dashboard-root")).toBeVisible({
      timeout: 5_000,
    });
  });

  test("library_seeded persists across reload", async ({ page }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await page.getByTestId("seed-skip-button").click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByTestId("dashboard-root")).toBeVisible();

    // Reloading must not bounce the user back to /onboard because
    // library_seeded is now true on the server side.
    await page.reload();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByTestId("dashboard-root")).toBeVisible();
  });

  test("wizard page has no critical or serious axe violations", async ({
    page,
  }) => {
    const state: SeedState = { librarySeeded: false, totalBooks: 0 };
    await stubApi(page, state);
    await page.goto("/onboard");
    await expect(page.getByTestId("library-seed-wizard-root")).toBeVisible();
    await page.waitForLoadState("networkidle");

    const results = await new AxeBuilder({ page }).analyze();
    const blocking = results.violations.filter(
      (v) => v.impact === "serious" || v.impact === "critical",
    );
    expect(
      blocking,
      `serious/critical axe violations on /onboard: ${JSON.stringify(
        blocking.map((v) => ({ id: v.id, nodes: v.nodes.length })),
      )}`,
    ).toEqual([]);
  });
});
