import {
  test,
  expect,
  type Locator,
  type Page,
  type Route,
} from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

const VIEWPORTS = [
  { name: "mobile", width: 390, height: 844 },
  { name: "tablet", width: 768, height: 900 },
  { name: "desktop", width: 1280, height: 900 },
] as const;

function book(id: number, title: string) {
  return {
    id,
    libraryId: 1,
    title,
    subtitle: "Responsive layout fixture",
    source: "",
    language: "en",
    createdAt: "2026-04-27T00:00:00Z",
    updatedAt: "2026-04-27T00:00:00Z",
  };
}

async function stubLibraryApi(page: Page) {
  await page.route("**/api/**", async (route: Route) => {
    if (route.request().method() === "GET") {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], meta: { total: 0 } }),
      });
      return;
    }
    await route.fulfill({ status: 204 });
  });

  await page.route("**/api/books*", async (route: Route) => {
    if (route.request().method() !== "GET") {
      await route.fulfill({ status: 204 });
      return;
    }

    const books = [
      book(901, "Mobile Grid One"),
      book(902, "Mobile Grid Two"),
      book(903, "Mobile Grid Three"),
    ];
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: books,
        meta: { total: 24, limit: 12, offset: 0 },
      }),
    });
  });

  await page.route("**/api/search*", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [book(904, "Search Result")],
        meta: { total: 1, limit: 12, offset: 0 },
      }),
    });
  });

  await page.route("**/api/enrichment/jobs/active", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: null }),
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
}

async function disableMotion(page: Page) {
  await page.addStyleTag({
    content: `
      *, *::before, *::after {
        animation-duration: 0s !important;
        animation-delay: 0s !important;
        scroll-behavior: auto !important;
        transition-duration: 0s !important;
        transition-delay: 0s !important;
      }
    `,
  });
}

async function expectNoHorizontalDocumentOverflow(page: Page) {
  const metrics = await page.evaluate(() => {
    const root = document.documentElement;
    const body = document.body;
    const viewportWidth = window.innerWidth;
    const documentScrollWidth = Math.max(root.scrollWidth, body.scrollWidth);
    const selectors = [
      '[data-testid="library-root"]',
      '[data-testid="library-search-form"]',
      '[data-testid="library-view-toolbar"]',
      '[data-testid="library-grid"]',
      '[data-testid="library-pagination-controls"]',
    ];
    const offenders = selectors.flatMap((selector) =>
      Array.from(document.querySelectorAll<HTMLElement>(selector))
        .filter((element) => {
          const rect = element.getBoundingClientRect();
          return rect.left < -1 || rect.right > viewportWidth + 1;
        })
        .map((element) => ({
          selector,
          testId: element.getAttribute("data-testid"),
          left: element.getBoundingClientRect().left,
          right: element.getBoundingClientRect().right,
        })),
    );

    return { documentScrollWidth, offenders, viewportWidth };
  });

  expect(metrics.documentScrollWidth).toBeLessThanOrEqual(
    metrics.viewportWidth + 1,
  );
  expect(metrics.offenders).toEqual([]);
}

async function expectListTableWrapper(
  page: Page,
  shouldScrollInsideWrapper: boolean,
) {
  const metrics = await page.evaluate(() => {
    const table = document.querySelector<HTMLElement>(
      '[data-testid="library-list-table"]',
    );
    const wrapper = table?.parentElement;
    return {
      tableWidth: table?.getBoundingClientRect().width ?? 0,
      wrapperOverflowX: wrapper
        ? window.getComputedStyle(wrapper).overflowX
        : "",
      wrapperWidth: wrapper?.getBoundingClientRect().width ?? 0,
    };
  });

  expect(metrics.wrapperOverflowX).toMatch(/auto|scroll/);
  if (shouldScrollInsideWrapper) {
    expect(metrics.tableWidth).toBeGreaterThan(metrics.wrapperWidth);
  } else {
    expect(metrics.tableWidth).toBeLessThanOrEqual(metrics.wrapperWidth + 1);
  }
}

async function clickVisibleCenter(page: Page, locator: Locator) {
  await expect(locator).toBeVisible();
  await expect(locator).toBeEnabled();
  await locator.evaluate((element) => {
    element.scrollIntoView({
      block: "center",
      inline: "nearest",
      behavior: "instant",
    });
  });

  const target = await locator.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    const x = rect.left + rect.width / 2;
    const y = rect.top + rect.height / 2;
    const hit = document.elementFromPoint(x, y);
    return {
      height: rect.height,
      hitMatchesTarget: hit === element || element.contains(hit),
      viewportHeight: window.innerHeight,
      viewportWidth: window.innerWidth,
      width: rect.width,
      x,
      y,
    };
  });

  expect(target.width).toBeGreaterThan(0);
  expect(target.height).toBeGreaterThan(0);
  expect(target.x).toBeGreaterThanOrEqual(0);
  expect(target.x).toBeLessThanOrEqual(target.viewportWidth);
  expect(target.y).toBeGreaterThanOrEqual(0);
  expect(target.y).toBeLessThanOrEqual(target.viewportHeight);
  expect(target.hitMatchesTarget).toBe(true);

  await page.mouse.click(target.x, target.y);
}

test.describe("Library responsive layout", () => {
  for (const viewport of VIEWPORTS) {
    test(`${viewport.name} catalog, search, and list controls avoid page overflow`, async ({
      page,
    }) => {
      await page.setViewportSize(viewport);
      await stubLibraryApi(page);

      await page.goto("/library");
      await disableMotion(page);
      await expect(page.getByTestId("library-root")).toBeVisible({
        timeout: 10_000,
      });
      await expect(page.getByTestId("library-grid")).toBeVisible();
      await expectNoHorizontalDocumentOverflow(page);

      await clickVisibleCenter(
        page,
        page.getByRole("button", { name: "List view" }),
      );
      await expect(page.getByTestId("library-list-table")).toBeVisible();
      await expectListTableWrapper(page, viewport.width < 832);
      await expectNoHorizontalDocumentOverflow(page);

      await page.goto("/library?q=result");
      await disableMotion(page);
      await expect(page.getByTestId("library-search-form")).toBeVisible();
      await expect(page.getByTestId("library-view-toggle")).toHaveCount(0);
      await expectNoHorizontalDocumentOverflow(page);

      // The card's title supplies the link name. Its hit area still covers the book art.
      const cover = page.getByTestId("book-card-cover");
      await cover.scrollIntoViewIfNeeded();
      const box = await cover.boundingBox();
      expect(box).not.toBeNull();
      if (box) {
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      }
      await expect(page).toHaveURL("/books/904");
    });
  }
});
