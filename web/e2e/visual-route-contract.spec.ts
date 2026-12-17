import { expect, test } from "@playwright/test";

import {
  stubVisualRouteApi,
  VISUAL_LATENCY_ROUTE,
  visualThemes,
} from "./helpers/visual-fixtures";
import {
  disableMotion,
  emulateReducedMotion,
  expectNoDocumentOverflow,
  expectNoUnexpectedApiRequests,
  expectThemeApplied,
  expectVisibleBox,
  waitForVisualStability,
} from "./helpers/visual";

const VIEWPORTS = [
  { name: "mobile", width: 390, height: 844 },
  { name: "desktop", width: 1280, height: 900 },
] as const;

const ROUTES = [
  {
    name: "dashboard",
    path: "/",
    readyTestId: "dashboard-root",
    heading: /^dashboard$/i,
  },
  {
    name: "library",
    path: "/library",
    readyTestId: "library-root",
    heading: /^library$/i,
  },
  {
    name: "book detail",
    path: "/books/42",
    readyTestId: "book-detail-root",
    heading: /visual contract book/i,
  },
  {
    name: "memberships",
    path: "/settings/memberships",
    readyTestId: "memberships-root",
    heading: /memberships/i,
  },
  {
    name: "activity",
    path: "/activity",
    readyTestId: "activity-root",
    heading: /^activity$/i,
  },
  {
    name: "observability",
    path: "/admin/observability",
    readyTestId: "observability-root",
    heading: /^observability$/i,
  },
  {
    name: "settings",
    path: "/settings",
    readyTestId: "settings-root",
    heading: /^settings$/i,
  },
] as const;

test.describe("critical route visual contracts", () => {
  for (const viewport of VIEWPORTS) {
    for (const theme of visualThemes) {
      test(`${theme.name} theme renders critical routes at ${viewport.name} width`, async ({
        page,
      }) => {
        await page.setViewportSize(viewport);
        await emulateReducedMotion(page);
        const api = await stubVisualRouteApi(page, theme.definition);

        for (const route of ROUTES) {
          await test.step(route.name, async () => {
            const unexpectedStart = api.unexpectedApiRequests.length;

            await page.goto(route.path);
            await disableMotion(page);
            await waitForVisualStability(page);

            await expectThemeApplied(page, theme.name, theme.expected);
            await expect(
              page.getByRole("heading", { name: route.heading }),
            ).toBeVisible();
            await expectVisibleBox(
              page.getByTestId(route.readyTestId),
              `${route.name} root`,
            );

            if (route.name === "book detail") {
              await expect(
                page.getByRole("button", { name: "Download uploaded EPUB" }),
              ).toBeVisible();
            }

            if (route.name === "observability") {
              await page.getByTestId("latency-group-by").selectOption("route");
              const routeLegend = page
                .locator(`[data-group="${VISUAL_LATENCY_ROUTE}"]`)
                .first();
              await expect(routeLegend).toBeVisible();
              await page.evaluate((routeName) => {
                const legend = Array.from(
                  document.querySelectorAll<HTMLElement>("[data-group]"),
                ).find((element) => element.dataset.group === routeName);
                if (!legend) {
                  throw new Error(`Latency legend not found: ${routeName}`);
                }
                legend.click();
              }, VISUAL_LATENCY_ROUTE);
              await waitForVisualStability(page);
              await expect(
                page.getByTestId("latency-route-filter"),
              ).toBeVisible();
              await expect(
                page.getByTestId("latency-route-filter"),
                "selected route filter should include the long route label",
              ).toContainText(VISUAL_LATENCY_ROUTE);
              await expectVisibleBox(
                page.getByTestId("latency-route-filter"),
                "latency selected-route filter",
              );
            }

            await expectNoDocumentOverflow(page);
            expectNoUnexpectedApiRequests(
              api.unexpectedApiRequests.slice(unexpectedStart),
              route.name,
            );
          });
        }
      });
    }
  }
});
