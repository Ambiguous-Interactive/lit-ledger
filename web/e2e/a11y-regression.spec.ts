import { expect, test } from "@playwright/test";
import { weekly } from "./helpers/weekly-evidence";
import { stubVisualRouteApi, visualThemes } from "./helpers/visual-fixtures";
import { expectNoSeriousOrCriticalAxeViolations } from "./helpers/a11y";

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

const PAGES: { name: string; url: string; root: string }[] = [
  { name: "dashboard", url: "/", root: "dashboard-root" },
  { name: "library", url: "/library", root: "library-root" },
  { name: "book detail", url: "/books/42", root: "book-detail-root" },
];

test("Settings color picker shows keyboard focus in forced colors", async ({
  page,
}) => {
  await page.emulateMedia({ forcedColors: "active" });
  await page.setViewportSize({ width: 390, height: 844 });
  await stubVisualRouteApi(page, visualThemes[0].definition);
  await page.goto("/settings");

  const customize = page.getByRole("button", { name: /customize colors/i });
  await customize.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");

  const picker = page.getByLabel("Pick Primary color");
  await expect(picker).toBeFocused();
  await expect(picker).toHaveCSS("outline-style", "solid");
  await expect(picker).toHaveCSS("outline-width", "2px");
  await page.keyboard.press("Tab");
  const hex = page.getByRole("textbox", { name: "Primary", exact: true });
  await expect(hex).toBeFocused();
  await expect(hex).toHaveCSS("outline-style", "solid");
  await expect(hex).toHaveCSS("outline-width", "2px");
});

test("mobile directory picker tabs to a visible control", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await stubVisualRouteApi(page, visualThemes[0].definition);
  await page.route("**/api/fs/roots", (route) =>
    route.fulfill({
      json: { data: [{ label: "Test root", path: "/parent" }] },
    }),
  );
  await page.route("**/api/fs/browse?*", (route) =>
    route.fulfill({
      json: { data: { path: "/parent/child", parent: "/parent", entries: [] } },
    }),
  );
  await page.route("**/api/fs/stat?*", (route) =>
    route.fulfill({
      json: {
        data: {
          name: "child",
          path: "/parent/child",
          isDir: true,
          writable: true,
          readable: true,
        },
      },
    }),
  );
  await page.goto("/settings");
  const card = page
    .locator("[data-card-root]")
    .filter({ has: page.getByTestId("data-dir-current") });
  await card.getByTestId("path-input-browse-btn").click();
  const dialog = page.getByRole("dialog", { name: "Choose data directory" });
  const root = dialog.getByTestId("fs-root-0");
  await expect(root).toHaveCount(1);
  await expect(root).toBeHidden();
  const goUp = dialog.getByRole("button", { name: "Go up one directory" });
  await expect(goUp).toBeEnabled();
  await expect(dialog).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(goUp).toBeFocused();
});

test.describe("axe a11y regression", () => {
  for (const p of PAGES) {
    for (const width of weekly && p.url !== "/" ? [1280, 390] : [1280]) {
      test(`${p.name} at ${width}px has no serious/critical axe violations`, async ({
        page,
      }) => {
        await page.setViewportSize({
          width,
          height: width === 390 ? 844 : 900,
        });
        await stubVisualRouteApi(page, visualThemes[0].definition);
        await page.goto(p.url);
        await expect(page.getByTestId(p.root)).toBeVisible();
        await expect(page).toHaveURL(p.url);
        await page.waitForLoadState("networkidle");

        await expectNoSeriousOrCriticalAxeViolations(
          page,
          p.url,
          ALLOWED_VIOLATION_IDS,
        );
      });
    }
  }
});
