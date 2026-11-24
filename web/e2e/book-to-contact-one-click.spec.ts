import { readFile } from "node:fs/promises";
import { createHash } from "node:crypto";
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
            libraryId: 1,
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

  test("BookDetail downloads and removes one uploaded EPUB while the print loan remains visible", async ({
    page,
  }) => {
    const assetId = "b9f8ac83-ade4-4138-a641-dfe84b89ea9c";
    const otherAssetId = "b9f8ac83-ade4-4138-a641-dfe84b89ea9d";
    const fileBytes = "fixture EPUB bytes";
    let assetIds = [assetId, otherAssetId];
    const removeRequests: (string | null)[] = [];
    let releaseRemoval!: () => void;
    const delayedRemoval = new Promise<void>((resolve) => {
      releaseRemoval = resolve;
    });
    await seedAuthenticatedSession(page, {
      instanceAdmin: false,
      libraryRoles: { "1": "library_admin" },
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route(`**/api/books/${BOOK_ID}`, (route) =>
      route.fulfill({
        json: {
          data: {
            id: BOOK_ID,
            libraryId: 1,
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
              {
                id: 3,
                bookId: BOOK_ID,
                sourceId: "",
                isPhysical: false,
                format: "epub",
              },
            ],
          },
        },
      }),
    );
    await page.route("**/api/book-epub-assets?*", async (route) => {
      const request = route.request();
      if (request.method() === "DELETE") {
        expect(request.headers().authorization).toMatch(/^Bearer /);
        const removed = new URL(request.url()).searchParams.get("assetId");
        removeRequests.push(removed);
        await delayedRemoval;
        assetIds = assetIds.filter((id) => id !== removed);
        return route.fulfill({ status: 204 });
      }
      return route.fulfill({
        json: {
          data: assetIds.map((id) => ({
            id,
            editionId: id === assetId ? 1 : 3,
            libraryId: 1,
            format: "epub",
            sizeBytes: fileBytes.length,
            publishedAt: "2026-11-24T15:05:00Z",
          })),
          meta: { total: assetIds.length, limit: assetIds.length, offset: 0 },
        },
      });
    });
    await page.route("**/api/book-epub-asset-download?*", async (route) => {
      const request = route.request();
      expect(request.headers().authorization).toMatch(/^Bearer /);
      expect(new URL(request.url()).searchParams.get("assetId")).toBe(
        assetIds[0],
      );
      await route.fulfill({
        contentType: "application/epub+zip",
        headers: {
          "Content-Disposition": "attachment; filename*=UTF-8''Caf%C3%A9.epub",
        },
        body: fileBytes,
      });
    });

    await page.goto(`/books/${BOOK_ID}`);
    const epubEdition = page.getByTestId("edition-row-1");
    const retainedEdition = page.getByTestId("edition-row-3");
    const copy = epubEdition.getByRole("button", {
      name: "Download uploaded EPUB copy 1",
      exact: true,
    });
    await expect(
      retainedEdition.getByRole("button", {
        name: "Remove uploaded EPUB copy 2",
        exact: true,
      }),
    ).toBeVisible();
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

    const remove = epubEdition.getByRole("button", {
      name: "Remove uploaded EPUB copy 1",
      exact: true,
    });
    await activateByKeyboard(page, remove);
    const dialog = page.getByRole("dialog", { name: "Remove uploaded EPUB?" });
    const cancel = dialog.getByRole("button", { name: "Cancel" });
    await expect(cancel).toBeFocused();
    await cancel.click();
    await expect(dialog).toHaveCount(0);
    await expect(remove).toBeFocused();
    expect(removeRequests).toEqual([]);
    await remove.click();
    await expect(dialog).toContainText("Uploaded EPUB copy 1");
    await dialog.getByRole("button", { name: "Remove EPUB" }).click();
    try {
      await expect(dialog.getByRole("status")).toBeFocused();
      const close = dialog.getByRole("button", { name: "Close" });
      const stopWaiting = dialog.getByRole("button", { name: "Stop waiting" });
      await page.keyboard.press("Tab");
      await expect(stopWaiting).toBeFocused();
      await page.keyboard.press("Tab");
      await expect(close).toBeFocused();
      await page.keyboard.press("Tab");
      await expect(stopWaiting).toBeFocused();
      await page.keyboard.press("Shift+Tab");
      await expect(close).toBeFocused();
    } finally {
      releaseRemoval();
    }
    await expect(dialog).toHaveCount(0);
    await expect(
      page.getByText("EPUB copy removed.", { exact: true }),
    ).toBeFocused();
    expect(removeRequests).toEqual([assetId]);
    await expect(epubEdition.getByRole("listitem")).toHaveCount(0);
    await expect(retainedEdition.getByRole("listitem")).toHaveCount(1);
    const retainedDownload = page.waitForEvent("download");
    await retainedEdition
      .getByRole("button", { name: "Download uploaded EPUB" })
      .click();
    expect(await readFile(await (await retainedDownload).path(), "utf8")).toBe(
      fileBytes,
    );
    await expect(page.getByTestId("edition-row-2")).toContainText("paperback");
    await expect(
      page
        .getByTestId("book-loan-history")
        .locator(`a[href="/contacts/${CONTACT_ID}"]`),
    ).toBeVisible();
  });

  test("BookDetail keeps recovery for ambiguous reservation responses", async ({
    page,
  }) => {
    const reservationIds: (string | null)[] = [];
    await page.route("**/api/upload-sessions?*", async (route) => {
      reservationIds.push(
        new URL(route.request().url()).searchParams.get("uploadId"),
      );
      await route.fulfill({
        status: 503,
        json:
          reservationIds.length === 1
            ? {
                error: {
                  code: 503,
                  message: "local upload staging is unavailable",
                },
              }
            : { message: "Gateway unavailable" },
      });
    });
    await page.goto(`/books/${BOOK_ID}`);
    await page.getByRole("button", { name: "Upload EPUB" }).click();
    await page.getByLabel("EPUB file").setInputFiles({
      name: "test.epub",
      mimeType: "application/epub+zip",
      buffer: Buffer.from("fixture EPUB"),
    });
    const stage = page.getByRole("button", { name: "Stage EPUB" });
    await stage.click();
    await expect(page.getByRole("alert")).toContainText(
      "Local EPUB staging is unavailable on this server.",
    );
    await expect(stage).toBeEnabled();
    await expect(page.getByText(/^Upload ID /)).toHaveCount(0);

    await page.evaluate(() => {
      const setItem = Storage.prototype.setItem;
      Storage.prototype.setItem = function (key: string, value: string) {
        if (key.startsWith("lit-ledger.epub-upload.")) {
          throw new DOMException("Storage is full", "QuotaExceededError");
        }
        setItem.call(this, key, value);
      };
    });
    await stage.click();
    await expect(
      page.getByRole("button", { name: "Retry upload" }),
    ).toBeEnabled();
    expect(reservationIds).toHaveLength(2);
    expect(reservationIds[0]).not.toBe(reservationIds[1]);
    await expect(
      page.getByText(`Upload ID ${reservationIds[1]}`),
    ).toBeVisible();
    await expect(page.getByLabel("Saved uploads")).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Discard upload" }),
    ).toBeEnabled();
  });

  test("a refused initial reservation preserves another tab's recovery record", async ({
    page,
    context,
  }) => {
    let reservation: Route | undefined;
    let recoveredId: string | null = null;
    let serverHasReservation = true;
    await page.route("**/api/upload-sessions?*", async (route) => {
      if (route.request().method() === "PUT") {
        reservation = route;
        return;
      }
      recoveredId = new URL(route.request().url()).searchParams.get("uploadId");
      if (!serverHasReservation) {
        await route.fulfill({ status: 404 });
        return;
      }
      await route.fulfill({
        json: {
          data: {
            id: recoveredId,
            libraryId: 1,
            status: "uploading",
            fileName: "test.epub",
            sizeBytes: 12,
            sha256: createHash("sha256").update("fixture EPUB").digest("hex"),
          },
        },
      });
    });
    await page.goto(`/books/${BOOK_ID}`);
    const upload = page.getByRole("button", { name: "Upload EPUB" });
    await upload.click();
    await page.getByLabel("EPUB file").setInputFiles({
      name: "test.epub",
      mimeType: "application/epub+zip",
      buffer: Buffer.from("fixture EPUB"),
    });
    await page.getByRole("button", { name: "Stage EPUB" }).click();
    await expect.poll(() => reservation !== undefined).toBe(true);
    const id = new URL(reservation!.request().url()).searchParams.get(
      "uploadId",
    );

    const secondTab = await context.newPage();
    await secondTab.route("**/epub-recovery-fixture", (route) =>
      route.fulfill({ body: "", contentType: "text/html" }),
    );
    await secondTab.goto("/epub-recovery-fixture");
    await secondTab.evaluate((id) => {
      // A recovered request records its own pointer before sending its PUT.
      localStorage.setItem(`lit-ledger.epub-upload.1.1.${id}`, "");
    }, id);
    await reservation!.fulfill({
      status: 409,
      json: {
        error: {
          code: 409,
          message: "the library's upload staging capacity is full",
        },
      },
    });
    await expect(page.getByRole("alert")).toContainText("staging is full");
    await page.reload();
    await upload.click();
    await expect(
      page.getByText("The server is waiting for the file."),
    ).toBeVisible();
    expect(recoveredId).toBe(id);

    serverHasReservation = false;
    await page.reload();
    await upload.click();
    await expect(page.getByRole("alert")).toContainText(
      "The server hasn't found the saved upload.",
    );
    const saved = page.getByLabel("Saved uploads");
    await expect(saved).toHaveValue("");
    await expect(saved.locator("option", { hasText: id! })).toHaveCount(1);
    await expect(
      page.getByRole("button", { name: "Stage EPUB" }),
    ).toBeVisible();
  });

  test("BookDetail retries a private EPUB transfer with the original upload ID", async ({
    page,
  }) => {
    const libraryId = 7;
    const fileName = "A new copy.epub";
    const bytes = Buffer.from("fixture EPUB");
    const sha256 = createHash("sha256").update(bytes).digest("hex");
    const reservations: string[] = [];
    const transfers: string[] = [];
    const discarded: string[] = [];
    let discardAttempts = 0;
    let interruptedTransfer: Route | undefined;
    let recoveryRequest: Route | undefined;
    let publicationRequests = 0;
    await page.setViewportSize({ width: 390, height: 844 });
    const otherBookId = BOOK_ID + 1;
    await page.route(`**/api/books/${otherBookId}/relationships`, (route) =>
      route.fulfill({ json: { authors: [], categoryIds: [], tagIds: [] } }),
    );
    await page.route(
      new RegExp(`/api/books/(${BOOK_ID}|${otherBookId})$`),
      (route) =>
        route.fulfill({
          json: {
            data: {
              id: Number(
                new URL(route.request().url()).pathname.split("/").at(-1),
              ),
              libraryId,
              title: "Test Book",
              source: "manual",
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          },
        }),
    );
    const uploadID = (route: Route) => {
      const request = route.request();
      expect(request.headers().authorization).toMatch(/^Bearer /);
      const params = new URL(request.url()).searchParams;
      expect(params.get("libraryId")).toBe(String(libraryId));
      const id = params.get("uploadId");
      expect(id).toMatch(/^[a-f0-9-]{36}$/);
      return id!;
    };
    const session = (id: string, status: "uploading" | "uploaded") => ({
      id,
      libraryId,
      status,
      fileName,
      sha256,
      sizeBytes: bytes.length,
      createdAt: "2026-11-24T00:00:00Z",
      updatedAt: "2026-11-24T00:00:00Z",
    });
    await page.route("**/api/upload-sessions?*", async (route) => {
      const id = uploadID(route);
      if (route.request().method() === "DELETE") {
        if (++discardAttempts === 1) {
          await route.fulfill({ status: 404 });
          return;
        }
        discarded.push(id);
        await route.fulfill({ status: 204 });
        return;
      }
      if (route.request().method() === "GET") {
        if (transfers.length < 2) {
          recoveryRequest = route;
          return;
        }
        await route.fulfill({
          json: {
            data: {
              ...session(id, "uploaded"),
              epubMetadata: { title: "Verified EPUB title" },
              scanStatus: "clean",
            },
          },
        });
        return;
      }
      expect(route.request().method()).toBe("PUT");
      expect(route.request().postDataJSON()).toEqual({
        fileName,
        sha256,
        sizeBytes: bytes.length,
      });
      reservations.push(id);
      if (reservations.length === 1) await route.abort("failed");
      else await route.fulfill({ json: { data: session(id, "uploading") } });
    });
    await page.route("**/api/upload-session-content?*", async (route) => {
      const id = uploadID(route);
      expect(route.request().headers()["content-type"]).toBe(
        "application/octet-stream",
      );
      expect(route.request().postDataBuffer()).toEqual(bytes);
      transfers.push(id);
      if (transfers.length === 1) interruptedTransfer = route;
      else await route.fulfill({ json: { data: session(id, "uploaded") } });
    });
    await page.route("**/api/upload-session-publication?*", async (route) => {
      publicationRequests++;
      await route.fulfill({ status: 500 });
    });

    await page.goto(`/books/${BOOK_ID}`);
    const upload = page.getByRole("button", { name: "Upload EPUB" });
    await upload.click();
    await page.getByLabel("EPUB file").setInputFiles({
      name: fileName,
      mimeType: "application/epub+zip",
      buffer: bytes,
    });
    const stage = page.getByRole("button", { name: "Stage EPUB" });
    await stage.focus();
    await page.keyboard.press("Enter");
    const retry = page.getByRole("button", { name: "Retry upload" });
    await expect(retry).toBeEnabled();
    await expect(page.getByRole("dialog").getByRole("status")).toBeFocused();
    await page.getByRole("button", { name: "Discard upload" }).click();
    await expect(page.getByRole("alert")).toBeVisible();
    await expect(retry).toBeEnabled();
    await retry.click();
    await expect.poll(() => transfers.length).toBe(1);
    await page.getByRole("button", { name: "Stop upload" }).click();
    await expect(page.getByRole("alert")).toContainText("Upload interrupted");
    await interruptedTransfer?.abort("failed");
    await expect(retry).toBeEnabled();
    await page.keyboard.press("Escape");
    await expect(upload).toBeFocused();
    await page.goto(`/books/${otherBookId}`);
    await upload.click();
    await expect.poll(() => recoveryRequest !== undefined).toBe(true);
    const dialog = page.getByRole("dialog");
    const close = dialog.getByRole("button", { name: "Close" });
    await expect(dialog).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(close).toBeFocused();
    await page.keyboard.press("Shift+Tab");
    await expect(close).toBeFocused();
    await recoveryRequest?.fulfill({
      json: { data: session(reservations[0], "uploading") },
    });
    await expect(
      page.getByText("The server is waiting for the file."),
    ).toBeVisible();
    await expect(retry).toBeDisabled();
    await page.getByLabel("EPUB file").setInputFiles({
      name: fileName,
      mimeType: "application/epub+zip",
      buffer: Buffer.from("different bytes"),
    });
    await retry.click();
    await expect(page.getByRole("alert")).toContainText(
      "Select the original EPUB",
    );
    await page.getByLabel("EPUB file").setInputFiles({
      name: fileName,
      mimeType: "application/epub+zip",
      buffer: bytes,
    });
    await retry.click();
    await expect(
      page.getByText("EPUB staged privately. Awaiting format check."),
    ).toBeVisible();
    await page.getByRole("button", { name: "Check status" }).click();
    await expect(page.getByText("Verified EPUB title")).toBeVisible();
    await page.getByRole("button", { name: "Discard upload" }).click();
    await expect(stage).toBeDisabled();
    await page.reload();
    await upload.click();
    await expect(stage).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Check status" }),
    ).toHaveCount(0);
    expect(reservations.length).toBeGreaterThanOrEqual(2);
    expect(transfers).toHaveLength(2);
    expect(new Set([...reservations, ...transfers]).size).toBe(1);
    expect(discarded).toEqual([reservations[0]]);
    expect(publicationRequests).toBe(0);
  });
});
