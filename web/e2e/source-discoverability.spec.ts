import { test, expect, type Route } from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

// -----------------------------------------------------------------------------
// Source discoverability e2e: every Surfaced=true registry entry must be
// reachable from the Dashboard strip and the Library filter URL, and every
// book card must display a source badge.
//
// This spec runs against `vite preview` with NO backend — all /api/** traffic
// is stubbed at the network layer. Mirrors the hygiene of
// `wizard-completion.spec.ts` (URL transition capture + console error fail).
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
    id: "librarything",
    displayName: "LibraryThing",
    icon: "library",
    routeSlug: "librarything",
    surfaced: true,
  },
  {
    id: "manual",
    displayName: "Manual",
    icon: "pencil",
    routeSlug: "manual",
    surfaced: true,
  },
  {
    id: "ebook_sync",
    displayName: "Ebook Sync",
    icon: "refresh-cw",
    routeSlug: "ebook-sync",
    surfaced: true,
  },
  {
    id: "csv",
    displayName: "CSV Import",
    icon: "file-text",
    routeSlug: "csv",
    surfaced: false,
  },
  {
    id: "json",
    displayName: "JSON Import",
    icon: "file-json",
    routeSlug: "json",
    surfaced: false,
  },
];

const SOURCE_COUNTS = [
  { source: "calibre", count: 12 },
  { source: "librarything", count: 7 },
  { source: "manual", count: 3 },
  { source: "ebook_sync", count: 1 },
  { source: "csv", count: 0 },
  { source: "json", count: 0 },
];

function bookFor(source: string, id: number, title: string) {
  return {
    id,
    title,
    source,
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
  };
}

test.describe("source discoverability", () => {
  test.beforeEach(async ({ page }) => {
    // Playwright dispatches routes in LIFO order: the MOST RECENTLY
    // registered handler wins. So we register the broadest catch-all
    // FIRST and the most specific handlers LAST.

    // Catch-all — benign empty responses.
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

    // Books list — branch on the `source` query param so the Library
    // filter integration can be observed. Registered BEFORE the more
    // specific source-counts route so the source-counts handler wins.
    await page.route("**/api/books*", async (route: Route) => {
      const url = new URL(route.request().url());
      const method = route.request().method();
      if (method !== "GET") {
        await route.fulfill({ status: 204 });
        return;
      }
      if (url.pathname.endsWith("/books/source-counts")) {
        await route.fallback();
        return;
      }
      const sources = url.searchParams.getAll("source");
      const books: ReturnType<typeof bookFor>[] = sources.includes("calibre")
        ? [bookFor("calibre", 101, "The Calibre Book")]
        : sources.includes("librarything")
          ? [
              bookFor("librarything", 201, "LibraryThing One"),
              bookFor("librarything", 202, "LibraryThing Two"),
            ]
          : [
              bookFor("calibre", 101, "The Calibre Book"),
              bookFor("librarything", 201, "LibraryThing One"),
              bookFor("librarything", 202, "LibraryThing Two"),
              bookFor("manual", 301, "Manually Added"),
            ];
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: books,
          meta: { total: books.length, limit: 20, offset: 0 },
        }),
      });
    });

    // Source counts.
    await page.route("**/api/books/source-counts", async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: SOURCE_COUNTS,
          meta: {
            total: SOURCE_COUNTS.length,
            limit: SOURCE_COUNTS.length,
            offset: 0,
          },
          totalBooks: SOURCE_COUNTS.reduce((a, r) => a + r.count, 0),
          sum: SOURCE_COUNTS.reduce((a, r) => a + r.count, 0),
        }),
      });
    });

    // Sources registry.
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

    // Config handler — registered LAST so it wins over the catch-all.
    // AppBody's WizardGate short-circuits on wizard_completed === "true";
    // branch on the key here instead of layering overlapping globs.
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

  test("Library filters by source=calibre and renders a Calibre source badge", async ({
    page,
  }) => {
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });

    await page.goto("/library?source=calibre");
    await expect(page).toHaveURL(/\/library\?source=calibre/);

    // One book with a calibre source badge must render.
    const badge = page
      .locator('[data-testid="source-badge"][data-source="calibre"]')
      .first();
    await expect(badge).toBeVisible({ timeout: 10_000 });
    await expect(badge).toContainText("Calibre");

    // NotificationCenter opens an EventSource against the JSON-stub
    // `/api/notifications/stream` handler; Chromium complains about the
    // wrong MIME type. Filter that out — it is unrelated to the source
    // discoverability invariant under test.
    const unexpected = consoleErrors.filter(
      (err) => !err.includes("EventSource"),
    );
    expect(unexpected).toEqual([]);
  });

  test("Library filter URL propagates for source=librarything and returns the fixture book count", async ({
    page,
  }) => {
    const urlTransitions: string[] = [];
    page.on("framenavigated", (frame) => {
      if (frame === page.mainFrame()) {
        urlTransitions.push(frame.url());
      }
    });

    await page.goto("/library?source=librarything");
    await expect(page).toHaveURL(/source=librarything/);

    const badges = page.locator(
      '[data-testid="source-badge"][data-source="librarything"]',
    );
    await expect(badges).toHaveCount(2, { timeout: 10_000 });

    // The URL must still carry the source filter after the page settles.
    const last = urlTransitions.at(-1) ?? "";
    expect(last).toMatch(/source=librarything/);
  });

  test("Dashboard 'By source' strip shows one card per surfaced source", async ({
    page,
  }) => {
    await page.goto("/");
    await expect(page.getByTestId("dashboard-root")).toBeVisible({
      timeout: 10_000,
    });
    await expect(page.getByTestId("dashboard-source-strip")).toBeVisible();

    for (const s of REGISTRY.filter((r) => r.surfaced)) {
      await expect(page.getByTestId(`stat-card-source-${s.id}`)).toBeVisible();
      await expect(page.getByTestId(`stat-card-source-${s.id}`)).toContainText(
        s.displayName,
      );
    }
    // csv/json are not surfaced; they must not appear on the strip.
    await expect(page.getByTestId("stat-card-source-csv")).toHaveCount(0);
    await expect(page.getByTestId("stat-card-source-json")).toHaveCount(0);
  });
});
