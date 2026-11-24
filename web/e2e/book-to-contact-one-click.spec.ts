import { readFile } from "node:fs/promises";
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

  test("BookDetail downloads the uploaded EPUB while the print loan remains visible", async ({
    page,
  }) => {
    const assetId = "b9f8ac83-ade4-4138-a641-dfe84b89ea9c";
    const fileBytes = "fixture EPUB bytes";
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route(`**/api/books/${BOOK_ID}`, (route) =>
      route.fulfill({
        json: {
          data: {
            id: BOOK_ID,
            title: "Test Book",
            source: "manual",
            mediaType: "both",
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
            editions: [
              {
                id: 1,
                bookId: BOOK_ID,
                sourceId: "",
                isPhysical: false,
                format: "epub",
              },
              {
                id: 2,
                bookId: BOOK_ID,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          },
        },
      }),
    );
    await page.route("**/api/book-epub-assets?*", (route) =>
      route.fulfill({
        json: {
          data: [
            {
              id: assetId,
              editionId: 1,
              libraryId: 1,
              format: "epub",
              sizeBytes: fileBytes.length,
              publishedAt: "2026-11-24T15:05:00Z",
            },
          ],
          meta: { total: 1, limit: 1, offset: 0 },
        },
      }),
    );
    await page.route("**/api/book-epub-asset-download?*", async (route) => {
      const request = route.request();
      expect(request.headers().authorization).toMatch(/^Bearer /);
      expect(new URL(request.url()).searchParams.get("assetId")).toBe(assetId);
      await route.fulfill({
        contentType: "application/epub+zip",
        headers: {
          "Content-Disposition": "attachment; filename*=UTF-8''Caf%C3%A9.epub",
        },
        body: fileBytes,
      });
    });

    await page.goto(`/books/${BOOK_ID}`);
    const copy = page
      .getByTestId("edition-row-1")
      .getByRole("button", { name: "Download uploaded EPUB" });
    await expect(page.getByTestId("edition-row-2")).toContainText("paperback");
    await expect(
      page
        .getByTestId("book-loan-history")
        .locator(`a[href="/contacts/${CONTACT_ID}"]`),
    ).toBeVisible();
    const downloaded = page.waitForEvent("download");
    await activateByKeyboard(page, copy);
    const file = await downloaded;
    expect(file.suggestedFilename()).toBe("Café.epub");
    expect(await readFile(await file.path(), "utf8")).toBe(fileBytes);
  });
});
