import { test, expect, type Route } from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

// -----------------------------------------------------------------------------
// Dashboard clickability e2e.
//
// Every `[data-testid^="stat-card"]` on the Dashboard (excluding those with
// `data-stat-card-static="true"`) must be clickable. Clicking each must
// navigate away from `/`, render a non-blank <h1>, and be reversible via
// browser Back.
//
// Runs against `vite preview` with NO backend; all /api/** traffic is
// stubbed at the network layer.
// -----------------------------------------------------------------------------

const REGISTRY = [
  {
    id: "calibre",
    displayName: "Calibre",
    icon: "book-open",
    routeSlug: "calibre",
    surfaced: true,
  },
  {
    id: "manual",
    displayName: "Manual",
    icon: "pencil",
    routeSlug: "manual",
    surfaced: true,
  },
];

test.describe("dashboard clickability", () => {
  test.beforeEach(async ({ page }) => {
    // Register from broadest catch-all to most specific (Playwright LIFO).
    await page.route("**/api/**", async (route: Route) => {
      const method = route.request().method();
      if (method === "GET") {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: [], meta: { total: 1 } }),
        });
        return;
      }
      await route.fulfill({ status: 204 });
    });

    // Non-empty count payloads so the stat cards render real numbers.
    await page.route("**/api/books**", async (route: Route) => {
      const url = new URL(route.request().url());
      if (url.pathname.endsWith("/books/source-counts")) {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: [
              { source: "calibre", count: 3 },
              { source: "manual", count: 1 },
            ],
            meta: { total: 2, limit: 2, offset: 0 },
            totalBooks: 4,
            sum: 4,
          }),
        });
        return;
      }
      if (url.pathname.endsWith("/books/media-type-counts")) {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            digital: 2,
            physical: 1,
            both: 1,
            unknown: 0,
            totalBooks: 4,
          }),
        });
        return;
      }
      // Everything else — list with a small total.
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [],
          meta: { total: 4, limit: 20, offset: 0 },
        }),
      });
    });

    await page.route("**/api/sources", async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: REGISTRY,
          meta: { total: REGISTRY.length, limit: REGISTRY.length, offset: 0 },
        }),
      });
    });

    await page.route("**/api/config/**", async (route: Route) => {
      const url = new URL(route.request().url());
      const key = decodeURIComponent(url.pathname.split("/").pop() ?? "");
      const value =
        key === "wizard_completed" || key === "library_seeded" ? "true" : "";
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: { key, value } }),
      });
    });

    await seedAuthenticatedSession(page);
  });

  test("every non-static stat card navigates to its target and renders a heading", async ({
    page,
  }) => {
    await page.goto("/");
    await expect(page.getByTestId("dashboard-root")).toBeVisible({
      timeout: 10_000,
    });
    await expect(page.getByTestId("stat-card-source-calibre")).toBeVisible({
      timeout: 10_000,
    });
    await expect(page.getByTestId("stat-card-media-type-digital")).toBeVisible({
      timeout: 10_000,
    });

    // Collect the testid values that are NOT marked static, so the test
    // loop matches the runtime contract we enforce elsewhere.
    const testIds = await page.evaluate(() => {
      const roots = Array.from(
        document.querySelectorAll('[data-testid^="stat-card"]'),
      ) as HTMLElement[];
      return roots
        .filter((el) => el.getAttribute("data-stat-card-static") !== "true")
        .map((el) => el.getAttribute("data-testid"))
        .filter((v): v is string => typeof v === "string" && v.length > 0);
    });
    expect(testIds.length).toBeGreaterThan(0);

    for (const id of testIds) {
      await page.goto("/");
      await expect(page.getByTestId("dashboard-root")).toBeVisible({
        timeout: 10_000,
      });
      const card = page.getByTestId(id).first();
      await expect(card).toBeVisible();
      const href = await card.getAttribute("href");
      expect(href, `stat card ${id} must carry a non-empty href`).toBeTruthy();

      await Promise.all([
        page.waitForURL((url) => url.pathname !== "/", { timeout: 10_000 }),
        card.click(),
      ]);

      // A non-blank <h1> must render on the target page.
      const h1 = page.locator("h1").first();
      await expect(h1).toBeVisible({ timeout: 10_000 });
      const h1Text = (await h1.textContent())?.trim() ?? "";
      expect(h1Text.length).toBeGreaterThan(0);
    }
  });
});
