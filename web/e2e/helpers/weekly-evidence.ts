import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { expect, test, type Locator, type Page } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

export const weekly = process.env.WEEKLY_BROWSER_REVIEW === "1";

export async function activateByKeyboard(page: Page, target: Locator) {
  await expect(target).toBeVisible();
  const maxTabs =
    (await page
      .locator("a,button,input,textarea,select,[tabindex],[contenteditable]")
      .count()) + 2;
  for (let tab = 0; tab < maxTabs; tab++) {
    await page.keyboard.press("Tab");
    if (await target.evaluate((element) => element === document.activeElement))
      break;
  }
  await expect(target).toBeFocused({ timeout: 100 });
  expect(
    await target.evaluate((element) => element.matches(":focus-visible")),
  ).toBe(true);
  await page.keyboard.press("Enter");
}

export async function recordCheckpoint(
  page: Page,
  checkpoint: string,
  expected: string,
  observed: string,
  status: "passed" | "failed",
  results: Awaited<ReturnType<AxeBuilder["analyze"]>>,
) {
  const dir = test.info().outputPath(checkpoint);
  await mkdir(dir, { recursive: true });
  const metrics = await page.evaluate(() => ({
    viewport: innerWidth < 768 ? "mobile" : "desktop",
    overflow: document.documentElement.scrollWidth > innerWidth + 1,
  }));
  const screen = {
    checkpoint,
    route: new URL(page.url()).pathname,
    ...metrics,
    expected,
    observed: metrics.overflow
      ? `${observed}; document overflows viewport`
      : observed,
    status: metrics.overflow ? "failed" : status,
    snapshot: (await page.locator("body").ariaSnapshot()).slice(0, 6000),
    violations: results.violations.map(({ id, impact, nodes }) => ({
      id,
      impact,
      elements: nodes.length,
      selector: nodes[0].target.flat(Infinity).join(" > ").slice(0, 200),
    })),
  };
  await page.screenshot({ path: join(dir, "weekly-screen.png") });
  await writeFile(join(dir, "weekly-screen.json"), JSON.stringify(screen));
  expect(metrics.overflow, "Document should fit the viewport").toBe(false);
}

// Capture at the failing step while its browser state is still available.
// Only bounded synthetic descriptions are forwarded. Playwright keeps full errors locally.
export async function weeklyJourney(
  page: Page,
  checkpoint: string,
  expected: string,
  action: (step: (name: string) => void) => Promise<string>,
) {
  let currentStep = "Start journey";
  let observed: string;
  try {
    observed = await action((name) => {
      currentStep = name;
    });
  } catch (error) {
    if (weekly && page.url() !== "about:blank") {
      await recordCheckpoint(
        page,
        checkpoint,
        expected,
        `Failed step: ${currentStep}`,
        "failed",
        await new AxeBuilder({ page }).analyze(),
      );
    }
    throw error;
  }
  if (weekly) {
    await recordCheckpoint(
      page,
      checkpoint,
      expected,
      observed,
      "passed",
      await new AxeBuilder({ page }).analyze(),
    );
  }
}
