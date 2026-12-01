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

test("a librarian can return a loan from contact history on a phone", async ({
  page,
}) => {
  await stubVisualRouteApi(page, visualThemes[0].definition);
  await page.route("**/api/contacts/82", (route) =>
    route.fulfill({ json: { data: { id: 82, name: "Sam Borrower" } } }),
  );

  const loan = {
    id: 1,
    bookInstanceId: 42,
    contactId: 82,
    type: "lend",
    dateOut: "2026-11-01T00:00:00Z",
    expectedReturnDate: "2099-01-01T00:00:00Z",
    actualReturnDate: null as string | null,
  };
  await page.route("**/api/contacts/82/loans", (route) =>
    route.fulfill({
      json: { data: [loan], meta: { total: 1, limit: 1, offset: 0 } },
    }),
  );
  await page.route("**/api/loans/1/return", (route) => {
    expect(route.request().method()).toBe("POST");
    loan.actualReturnDate = "2026-11-02T00:00:00Z";
    return route.fulfill({ json: { data: loan } });
  });

  await page.goto("/contacts/82");
  const history = page.getByRole("table", { name: "Contact loans" });
  await history.scrollIntoViewIfNeeded();
  const returnButton = history.getByRole("button", { name: "Return" });

  for (const detail of [
    history.getByText(/2099/),
    history.getByText("Active", { exact: true }),
    returnButton,
  ]) {
    await expect(detail).toBeInViewport({ ratio: 1 });
  }

  await returnButton.tap();
  await expect(history.getByText("Returned", { exact: true })).toBeVisible();
  await expect(returnButton).toHaveCount(0);
});
