import { expect, type Locator, type Page } from "@playwright/test";

export async function emulateReducedMotion(page: Page): Promise<void> {
  await page.emulateMedia({ reducedMotion: "reduce" });
}

export async function disableMotion(page: Page): Promise<void> {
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

export async function waitForVisualStability(page: Page): Promise<void> {
  await page.waitForLoadState("domcontentloaded");
  await page.evaluate(async () => {
    await document.fonts?.ready;
  });
  await page.waitForTimeout(50);
}

export function expectNoUnexpectedApiRequests(
  requests: readonly string[],
  label: string,
): void {
  expect(
    requests,
    `${label} should not make unmocked API requests`,
  ).toEqual([]);
}

export async function expectVisibleBox(
  locator: Locator,
  label: string,
): Promise<void> {
  await expect(locator, `${label} should be visible`).toBeVisible();
  const box = await locator.boundingBox();
  expect(box, `${label} should have a rendered bounding box`).not.toBeNull();
  expect(box?.width ?? 0, `${label} width`).toBeGreaterThan(24);
  expect(box?.height ?? 0, `${label} height`).toBeGreaterThan(24);
}

export async function expectNoDocumentOverflow(page: Page): Promise<void> {
  const metrics = await page.evaluate(() => {
    const root = document.documentElement;
    const body = document.body;
    const viewportWidth = window.innerWidth;
    const documentScrollWidth = Math.max(root.scrollWidth, body.scrollWidth);
    const isContainedByScrollWrapper = (element: HTMLElement) => {
      let parent = element.parentElement;
      while (parent && parent !== body && parent !== root) {
        const style = window.getComputedStyle(parent);
        const rect = parent.getBoundingClientRect();
        if (
          /auto|scroll/.test(style.overflowX) &&
          rect.left >= -1 &&
          rect.right <= viewportWidth + 1
        ) {
          return true;
        }
        parent = parent.parentElement;
      }
      return false;
    };
    const selectors = [
      "[data-page-shell]",
      "main",
      "header",
      "table",
      "form",
      "nav",
    ];
    const offenders = selectors.flatMap((selector) =>
      Array.from(document.querySelectorAll<HTMLElement>(selector))
        .filter((element) => {
          const style = window.getComputedStyle(element);
          if (style.display === "none" || style.visibility === "hidden") {
            return false;
          }
          const rect = element.getBoundingClientRect();
          return (
            rect.width > 0 &&
            (rect.left < -1 || rect.right > viewportWidth + 1) &&
            !isContainedByScrollWrapper(element)
          );
        })
        .map((element) => ({
          selector,
          testId: element.getAttribute("data-testid"),
          left: Math.round(element.getBoundingClientRect().left),
          right: Math.round(element.getBoundingClientRect().right),
          width: Math.round(element.getBoundingClientRect().width),
        })),
    );

    return { documentScrollWidth, offenders, viewportWidth };
  });

  expect(metrics.documentScrollWidth).toBeLessThanOrEqual(
    metrics.viewportWidth + 1,
  );
  expect(metrics.offenders).toEqual([]);
}

export async function expectThemeApplied(
  page: Page,
  themeName: string,
  expected: {
    background: string;
    foreground: string;
    primary: string;
    fontSans: string;
  },
): Promise<void> {
  const normalize = (value: string) => value.trim().toLowerCase();
  const expectedTokens = {
    background: normalize(expected.background),
    foreground: normalize(expected.foreground),
    primary: normalize(expected.primary),
    fontSans: expected.fontSans.trim(),
  };

  await expect
    .poll(
      () =>
        page.evaluate(() => {
          const style = window.getComputedStyle(document.documentElement);
          return {
            background: style
              .getPropertyValue("--color-background")
              .trim()
              .toLowerCase(),
            foreground: style
              .getPropertyValue("--color-foreground")
              .trim()
              .toLowerCase(),
            primary: style
              .getPropertyValue("--color-primary")
              .trim()
              .toLowerCase(),
            fontSans: style.getPropertyValue("--font-sans").trim(),
          };
        }),
      { message: `${themeName} theme tokens applied`, timeout: 5_000 },
    )
    .toEqual(expectedTokens);

  expect(expectedTokens.background).not.toBe(expectedTokens.foreground);
}
