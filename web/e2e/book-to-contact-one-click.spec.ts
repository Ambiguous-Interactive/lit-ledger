import { activateByKeyboard, weeklyJourney } from "./helpers/weekly-evidence";
import { test, expect, type Route } from "@playwright/test";
import { seedAuthenticatedSession } from "./helpers/auth";

// -----------------------------------------------------------------------------
// Book → contact reachability.
//
// From `/books/:id` a user with an active loan on this book MUST be able
// to reach the borrowing contact in one click. A generic `/loans` escape
// hatch is useful, but it does not satisfy this workflow.
// -----------------------------------------------------------------------------

const BOOK_ID = 42;
const CONTACT_ID = 7;

test.describe("book to contact one click", () => {
  test.beforeEach(async ({ page }) => {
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

    await page.route(
      `**/api/books/${BOOK_ID}/relationships`,
      async (route: Route) => {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            authors: [],
            categoryIds: [],
            tagIds: [],
          }),
        });
      },
    );

    await page.route(`**/api/books/${BOOK_ID}/loans`, async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            {
              id: 1,
              bookInstanceId: BOOK_ID,
              contactId: CONTACT_ID,
              type: "lend",
              dateOut: "2024-01-01T00:00:00Z",
              createdAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      });
    });

    await page.route(`**/api/contacts/${CONTACT_ID}`, async (route: Route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: {
            id: CONTACT_ID,
            name: "Borrowing Contact",
            createdAt: "2024-01-01T00:00:00Z",
          },
        }),
      });
    });

    await page.route(
      `**/api/contacts/${CONTACT_ID}/loans`,
      async (route: Route) => {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ data: [], meta: { total: 0 } }),
        });
      },
    );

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

  test("BookDetail links directly to the borrowing contact", async ({
    page,
  }) => {
    await page.goto(`/books/${BOOK_ID}`);
    await page.waitForLoadState("networkidle");

    const link = page.locator(`a[href="/contacts/${CONTACT_ID}"]`).first();
    await link.click();
    await expect(page).toHaveURL(new RegExp(`/contacts/${CONTACT_ID}$`));
    await expect(
      page.getByRole("heading", { name: "Borrowing Contact" }),
    ).toBeVisible();
  });

  test("BookDetail borrower link can be reached and followed by keyboard", async ({
    page,
  }) => {
    await page.goto(`/books/${BOOK_ID}`);
    await page.waitForLoadState("networkidle");
    await weeklyJourney(
      page,
      "borrower-navigation",
      "Follow the active loan to its borrower",
      async (step) => {
        step("Activate borrower link by keyboard");
        const link = page.locator(`a[href="/contacts/${CONTACT_ID}"]`).first();
        await activateByKeyboard(page, link);
        step("Find the borrower on the destination page");
        await expect(page).toHaveURL(new RegExp(`/contacts/${CONTACT_ID}$`));
        await expect(
          page.getByRole("heading", { name: "Borrowing Contact" }),
        ).toBeVisible();
        return "Tab reached the active-loan link and Enter opened the matching borrower heading";
      },
    );
  });
});
