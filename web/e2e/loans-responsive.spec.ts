import { expect, test } from "@playwright/test";
import { stubVisualRouteApi, visualThemes } from "./helpers/visual-fixtures";

test.use({
  viewport: { width: 390, height: 844 },
  hasTouch: true,
  timezoneId: "UTC",
});

test("the active loan status and return button fit on a phone", async ({
  page,
}) => {
  await stubVisualRouteApi(page, visualThemes[0].definition);
  await page.route("**/api/loans?*", (route) =>
    route.fulfill({
      json: {
        data: [
          {
            id: 1,
            bookInstanceId: 42,
            contactId: 82,
            type: "lend",
            dateOut: "2026-11-01T00:00:00Z",
            expectedReturnDate: "2099-01-01T00:00:00Z",
          },
        ],
        meta: { total: 1, limit: 20, offset: 0 },
      },
    }),
  );

  await page.goto("/loans");
  const loans = page.getByRole("table", { name: "Active loans" });
  const contact = page.getByRole("link", { name: "Contact #82" });
  const loan = loans.getByRole("row").filter({ has: contact });
  await expect(loan).toBeVisible();

  for (const detail of [
    contact,
    loan.getByText(/2099/),
    loan.getByText("Active", { exact: true }),
    loan.getByRole("button", { name: "Mark Returned" }),
  ]) {
    // Checking viewport intersection before interacting catches controls that
    // Playwright would otherwise scroll into view automatically.
    await expect(detail).toBeInViewport({ ratio: 1 });
  }

  await contact.focus();
  await page.keyboard.press("Tab");
  await expect(
    loan.getByRole("button", { name: "Mark Returned" }),
  ).toBeFocused();
});
