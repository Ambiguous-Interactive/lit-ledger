import { test, expect, type Route } from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

// -----------------------------------------------------------------------------
// Back-link / breadcrumb invariant on detail pages.
//
// For each parametrized detail URL the page MUST render at least one of:
//   - a <nav aria-label="...breadcrumb..."> landmark, OR
//   - a <Link>/<a> whose text matches /back/i or /←/,
// so a deep-linked user can navigate up.
// -----------------------------------------------------------------------------

const LIBRARY_ID = 1;
const BOOK_ID = 42;
const CONTACT_ID = 7;

async function stubCommon(page: import("@playwright/test").Page) {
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
    const value =
      key === "wizard_completed" || key === "library_seeded"
        ? "true"
        : key === "calibre_enabled"
          ? "true"
          : "";
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: { key, value } }),
    });
  });

  await page.route("**/api/books/*", async (route: Route) => {
    const url = new URL(route.request().url());
    const last = url.pathname.split("/").pop() ?? "";
    if (!/^\d+$/.test(last)) {
      await route.fallback();
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          id: Number(last),
          title: "Test Book",
          source: "manual",
          createdAt: "2024-01-01T00:00:00Z",
          updatedAt: "2024-01-01T00:00:00Z",
        },
      }),
    });
  });

  await page.route("**/api/books/*/relationships", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        authors: [],
        categoryIds: [],
        tagIds: [],
      }),
    });
  });

  await page.route("**/api/contacts/*", async (route: Route) => {
    const url = new URL(route.request().url());
    const last = url.pathname.split("/").pop() ?? "";
    if (!/^\d+$/.test(last)) {
      await route.fallback();
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          id: Number(last),
          name: "Test Contact",
          createdAt: "2024-01-01T00:00:00Z",
        },
      }),
    });
  });

  await page.route("**/api/calibre/libraries", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [
          {
            id: LIBRARY_ID,
            name: "Test Library",
            libraryPath: "/calibre",
            isActive: true,
            lastSyncAt: null,
          },
        ],
        meta: { total: 1, limit: 1, offset: 0 },
      }),
    });
  });

  await page.route(
    `**/api/calibre/libraries/${LIBRARY_ID}`,
    async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            id: LIBRARY_ID,
            name: "Test Library",
            libraryPath: "/calibre",
            isActive: true,
            lastSyncAt: null,
          },
        }),
      });
    },
  );

  await seedAuthenticatedSession(page);
}

const CASES: { name: string; url: string }[] = [
  { name: "book detail", url: `/books/${BOOK_ID}` },
  { name: "contact detail", url: `/contacts/${CONTACT_ID}` },
  { name: "calibre library detail", url: `/calibre/libraries/${LIBRARY_ID}` },
  // Phase 4 retired `/backup/calibre`; the page now redirects into
  // `/settings#backups` and there's no standalone detail surface to
  // back-link from.
];

test.describe("detail-page back-link / breadcrumb", () => {
  for (const c of CASES) {
    test(`${c.name} renders a back-link or breadcrumb`, async ({ page }) => {
      await stubCommon(page);
      await page.goto(c.url);
      await page.waitForLoadState("networkidle");

      // Breadcrumb landmark?
      const breadcrumb = page.locator('nav[aria-label*="breadcrumb" i]');
      const breadcrumbCount = await breadcrumb.count();

      // Link whose text matches /back/i or /←/.
      const backTextLinks = page.locator(
        'a:has-text("Back"), a:has-text("←"), a[aria-label*="Back" i]',
      );
      const backCount = await backTextLinks.count();

      expect(
        breadcrumbCount + backCount,
        `expected a breadcrumb <nav> or a back-text anchor on ${c.url}`,
      ).toBeGreaterThan(0);
    });
  }
});
