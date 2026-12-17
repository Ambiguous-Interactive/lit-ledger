import { createHash } from "node:crypto";
import { expect, test } from "@playwright/test";
import type { UploadEditionReview } from "@lit-ledger/domain";
import { stubVisualRouteApi, visualThemes } from "./helpers/visual-fixtures";

const uploadId = "7afb6626-a842-4b04-8f29-91101ad1eed9";
const otherUploadId = "8afb6626-a842-4b04-8f29-91101ad1eed9";
const assetId = "35d68147-e3a4-467a-94c0-eaacc9c8d579";
const otherAssetId = "45d68147-e3a4-467a-94c0-eaacc9c8d579";
const existing: UploadEditionReview = { bookId: 42, editionId: 11 };
const distinct: UploadEditionReview = { bookId: 42, newEdition: true };

const scenarios = {
  success: "publishes the saved existing edition from Book Detail",
  recovery:
    "recovers browser publication after a stale choice and lost response",
  retagged:
    "refreshes the catalog when the reviewed edition becomes ineligible",
  catalogFailure:
    "keeps publication confirmation after a catalog refresh fails",
  secondPublication:
    "refreshes the catalog for a second upload published elsewhere",
};

for (const [scenario, title] of Object.entries(scenarios)) {
  const lostResponse = scenario === "recovery";
  test(title, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await stubVisualRouteApi(page, visualThemes[0].definition, {
      instanceAdmin: false,
      libraryRoles: { "1": "contributor" },
    });
    await page.addInitScript(
      (ids) => {
        for (const id of ids) {
          window.localStorage.setItem(`lit-ledger.epub-upload.1.1.${id}`, "");
        }
      },
      scenario === "secondPublication" ? [uploadId, otherUploadId] : [uploadId],
    );
    const bytes = Buffer.from("fixture EPUB");
    const sha256 = createHash("sha256").update(bytes).digest("hex");
    const publishedAt = "2026-01-01T00:00:00Z";
    const editionId = lostResponse ? 13 : 11;
    const confirmations: UploadEditionReview[] = [];
    let saved: UploadEditionReview = existing;
    let published = false;
    let otherPublished = false;
    let repaired = false;
    let editionFormat = "epub";
    let catalogAvailable = true;
    const session = (id = uploadId, didPublish = published) => ({
      data: {
        id,
        libraryId: 1,
        fileName: "example.epub",
        sizeBytes: bytes.length,
        sha256,
        status: didPublish ? "published" : "uploaded",
        scanStatus: "clean",
        epubMetadata: { title: "Staged EPUB title" },
        editionReview: didPublish ? undefined : saved,
        createdAt: publishedAt,
        updatedAt: publishedAt,
        publishedAt: didPublish ? publishedAt : undefined,
      },
    });
    const asset = {
      id: assetId,
      libraryId: 1,
      editionId,
      format: "epub",
      sizeBytes: bytes.length,
      publishedAt,
    };

    await page.route("**/api/books/42", (route) =>
      catalogAvailable
        ? route.fulfill({
            json: {
              data: {
                id: 42,
                libraryId: 1,
                title: "Catalog book",
                source: "manual",
                createdAt: publishedAt,
                updatedAt: publishedAt,
                editions: [
                  {
                    id: 11,
                    bookId: 42,
                    sourceId: "manual",
                    isPhysical: false,
                    format: editionFormat,
                  },
                  {
                    id: 12,
                    bookId: 42,
                    sourceId: "manual",
                    isPhysical: true,
                    format: "paperback",
                  },
                  ...(published && lostResponse
                    ? [
                        {
                          id: editionId,
                          bookId: 42,
                          sourceId: "",
                          isPhysical: false,
                          format: "epub",
                        },
                      ]
                    : []),
                ],
              },
            },
          })
        : route.fulfill({ status: 503 }),
    );
    await page.route("**/api/book-epub-assets?*", (route) => {
      const copies = published ? [asset] : [];
      if (otherPublished) copies.push({ ...asset, id: otherAssetId });
      return route.fulfill({
        json: {
          data: copies,
          meta: {
            total: copies.length,
            limit: copies.length,
            offset: 0,
          },
        },
      });
    });
    await page.route("**/api/upload-sessions?*", (route) => {
      const id = new URL(route.request().url()).searchParams.get("uploadId");
      return route.fulfill({
        json: id === otherUploadId ? session(id, otherPublished) : session(),
      });
    });
    await page.route("**/api/upload-session-content?*", (route) => {
      expect(route.request().postDataBuffer()).toEqual(bytes);
      repaired = true;
      return route.fulfill({ json: session() });
    });
    await page.route("**/api/upload-session-publication?*", async (route) => {
      const request = route.request();
      expect(request.method()).toBe("POST");
      expect(request.headers().authorization).toMatch(/^Bearer /);
      const scope = new URL(request.url()).searchParams;
      expect(scope.get("libraryId")).toBe("1");
      expect(scope.get("uploadId")).toBe(uploadId);
      confirmations.push(request.postDataJSON() as UploadEditionReview);
      if (scenario === "retagged") {
        editionFormat = "pdf";
        await route.fulfill({
          status: 409,
          json: {
            error: {
              code: 409,
              message:
                "upload must pass scanning and have a current edition choice before publication",
            },
          },
        });
      } else if (lostResponse && confirmations.length === 1) {
        saved = distinct;
        await route.fulfill({
          status: 409,
          json: {
            error: {
              code: 409,
              message:
                "the saved edition choice changed. Check the upload status and confirm the edition again",
            },
          },
        });
      } else if (lostResponse && !repaired) {
        await route.fulfill({
          status: 409,
          json: {
            error: {
              code: 409,
              message:
                "staged bytes changed or are missing. Resend the reserved EPUB with the same upload ID",
            },
          },
        });
      } else {
        published = true;
        if (scenario === "catalogFailure") catalogAvailable = false;
        if (lostResponse) await route.abort("failed");
        else await route.fulfill({ json: { data: asset } });
      }
    });

    await page.goto("/books/42");
    await page.getByRole("button", { name: "Upload EPUB" }).click();
    const dialog = page.getByRole("dialog");
    const publish = dialog.getByRole("button", { name: "Publish EPUB" });
    const check = dialog.getByRole("button", { name: "Check status" });
    const edition = dialog.getByRole("combobox", { name: "EPUB edition" });
    await expect(edition).toHaveValue("11");
    await edition.selectOption({ label: "Create a distinct EPUB edition" });
    await expect(publish).toHaveCount(0);
    await edition.selectOption("11");
    await publish.click();
    if (scenario === "retagged") {
      await expect(dialog.getByRole("alert")).toContainText(
        "Check the upload status",
      );
      await check.click();
      await expect(
        dialog.getByText("The saved edition is no longer available.", {
          exact: false,
        }),
      ).toBeVisible();
      await expect(publish).toHaveCount(0);
      expect(confirmations).toEqual([existing]);
      return;
    }
    if (lostResponse) {
      await expect(dialog.getByRole("alert")).toContainText(
        "Check the upload status",
      );
      await expect(publish).toHaveCount(0);
      await check.click();
      await expect(edition.locator("option:checked")).toHaveText(
        "Create a distinct EPUB edition",
      );
      await publish.click();
      await expect(dialog.getByRole("alert")).toContainText("original EPUB");
      await dialog.getByLabel("EPUB file").setInputFiles({
        name: "example.epub",
        mimeType: "application/epub+zip",
        buffer: bytes,
      });
      await dialog.getByRole("button", { name: "Retry upload" }).click();
      await publish.click();
      await expect(dialog.getByRole("alert")).toContainText(
        "Check the upload status",
      );
      await expect(publish).toHaveCount(0);
      await check.click();
    }
    if (scenario === "catalogFailure") {
      await expect(
        page.getByRole("heading", { name: "Book unavailable" }),
      ).toBeVisible({ timeout: 20000 });
      await expect(
        page.getByText("EPUB published.", { exact: false }),
      ).toBeVisible();
      catalogAvailable = true;
      await page.getByRole("button", { name: "Retry", exact: true }).click();
    } else {
      await expect(dialog.getByRole("status")).toContainText("EPUB published.");
      if (scenario === "secondPublication") {
        await expect(
          page.getByRole("button", { name: "Download uploaded EPUB" }),
        ).toBeVisible();
        otherPublished = true;
        await dialog
          .getByRole("combobox", { name: "Saved uploads" })
          .selectOption(otherUploadId);
        await expect(
          dialog.getByText(`Upload ID ${otherUploadId}`),
        ).toBeVisible();
        await expect(dialog.getByRole("status")).toContainText(
          "EPUB published.",
        );
      }
      await dialog.getByRole("button", { name: "Close" }).click();
    }
    await expect(
      page.getByTestId(`edition-row-${editionId}`).getByRole("button", {
        name:
          scenario === "secondPublication"
            ? "Download uploaded EPUB copy 2"
            : "Download uploaded EPUB",
      }),
    ).toBeVisible();
    await expect(page.getByTestId("edition-row-12")).toContainText("paperback");
    expect(confirmations).toEqual(
      lostResponse ? [existing, distinct, distinct] : [existing],
    );
  });
}
