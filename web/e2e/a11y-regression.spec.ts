import { test, expect, type Route } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
import { seedAuthenticatedSession } from "./helpers/auth";

// -----------------------------------------------------------------------------
// Accessibility regression gate for the three critical pages under this
// pass: Dashboard (`/`), Library (`/library`), and a stubbed BookDetail
// (`/books/<stubId>`).
//
// Fails on any axe violation whose impact is "serious" or "critical".
// Minor / moderate violations are visible in the attached report but do
// not fail the gate. The inline allow-list below is the documented
// escape hatch — every entry MUST carry a rationale + tracking reference.
//
// Known-acceptable rules:
//   (none yet — add here with a TODO(issue-link) if a genuine false
//    positive blocks a release).
// -----------------------------------------------------------------------------

const ALLOWED_VIOLATION_IDS: readonly string[] = [];

const BOOK_ID = 42;

async function stubApi(page: import("@playwright/test").Page) {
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
      key === "wizard_completed" || key === "library_seeded" ? "true" : "";
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: { key, value } }),
    });
  });

  await page.route(`**/api/books/${BOOK_ID}`, async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: {
          id: BOOK_ID,
          title: "Test Book",
          source: "manual",
          createdAt: "2024-01-01T00:00:00Z",
          updatedAt: "2024-01-01T00:00:00Z",
        },
      }),
    });
  });

  await seedAuthenticatedSession(page);
}

const PAGES: { name: string; url: string }[] = [
  { name: "dashboard", url: "/" },
  { name: "library", url: "/library" },
  { name: "book detail", url: `/books/${BOOK_ID}` },
];

test.describe("axe a11y regression", () => {
  for (const p of PAGES) {
    test(`${p.name} has no serious/critical axe violations`, async ({
      page,
    }) => {
      await stubApi(page);
      await page.goto(p.url);
      await page.waitForLoadState("networkidle");

      const results = await new AxeBuilder({ page }).analyze();
      const blocking = results.violations.filter(
        (v) =>
          (v.impact === "serious" || v.impact === "critical") &&
          !ALLOWED_VIOLATION_IDS.includes(v.id),
      );
      expect(
        blocking,
        `serious/critical axe violations on ${p.url}: ${JSON.stringify(
          blocking.map((v) => ({ id: v.id, nodes: v.nodes.length })),
        )}`,
      ).toEqual([]);
    });
  }
});
