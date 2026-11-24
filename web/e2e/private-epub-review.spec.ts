import { expect, test, type Route } from "@playwright/test";
import type { UploadEditionReview } from "@lit-ledger/domain";
import { stubVisualRouteApi, visualThemes } from "./helpers/visual-fixtures";

const uploadId = "7afb6626-a842-4b04-8f29-91101ad1eed9";
const otherUploadId = "8afb6626-a842-4b04-8f29-91101ad1eed9";

test("a contributor saves an existing or distinct edition while the EPUB stays private", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await stubVisualRouteApi(page, visualThemes[0].definition, {
    instanceAdmin: false,
    libraryRoles: { "1": "contributor" },
  });
  await page.addInitScript((id) => {
    window.localStorage.setItem(`lit-ledger.epub-upload.1.1.${id}`, "");
  }, uploadId);
  const book = {
    id: 42,
    libraryId: 1,
    title: "Catalog title",
    source: "manual",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    editions: [
      {
        id: 11,
        bookId: 42,
        sourceId: "calibre",
        externalId: "17",
        isPhysical: false,
        format: "epub",
      },
      {
        id: 12,
        bookId: 42,
        sourceId: "manual",
        isPhysical: true,
        format: "paperback",
      },
      {
        id: 13,
        bookId: 42,
        sourceId: "manual",
        isPhysical: false,
        format: "pdf",
      },
    ],
  };
  let clean = false;
  let saved: UploadEditionReview | undefined;
  let failNextSave = true;
  let conflictNextDistinctSave = true;
  let removeEditionOnSave = false;
  const catalogRefreshes: Route[] = [];
  let publishRequests = 0;
  const choices: UploadEditionReview[] = [];
  const session = (id = uploadId) => ({
    data: {
      id,
      libraryId: 1,
      fileName: "reading.epub",
      status: "uploaded",
      scanStatus: clean ? "clean" : "scanning",
      epubMetadata: { title: "Title from EPUB", creator: "EPUB Creator" },
      editionReview: id === uploadId ? saved : undefined,
      sizeBytes: 12,
      sha256: "a".repeat(64),
      createdAt: book.createdAt,
      updatedAt: book.updatedAt,
    },
  });

  await page.route("**/api/books/42", async (route) => {
    if (removeEditionOnSave) {
      catalogRefreshes.push(route);
      return;
    }
    await route.fulfill({ json: { data: book } });
  });
  await page.route("**/api/books/43", (route) =>
    route.fulfill({
      json: { data: { ...book, id: 43, title: "Another book", editions: [] } },
    }),
  );
  await page.route("**/api/books/43/relationships", (route) =>
    route.fulfill({
      json: {
        authors: [{ authorId: 8, role: "author" }],
        categoryIds: [],
        tagIds: [],
      },
    }),
  );
  await page.route("**/api/books/43/loans*", (route) =>
    route.fulfill({
      json: { data: [], meta: { total: 0, limit: 0, offset: 0 } },
    }),
  );
  await page.route("**/api/upload-sessions?*", (route) => {
    const id = new URL(route.request().url()).searchParams.get("uploadId");
    return route.fulfill({ json: session(id ?? uploadId) });
  });
  await page.route("**/api/upload-session-review?*", async (route) => {
    const request = route.request();
    expect(request.method()).toBe("PUT");
    expect(request.headers().authorization).toMatch(/^Bearer /);
    const query = new URL(request.url()).searchParams;
    expect(query.get("libraryId")).toBe("1");
    expect(query.get("uploadId")).toBe(uploadId);
    const choice = request.postDataJSON() as UploadEditionReview;
    choices.push(choice);
    if (failNextSave) {
      failNextSave = false;
      await route.abort("failed");
      return;
    }
    if (choice.newEdition && conflictNextDistinctSave) {
      conflictNextDistinctSave = false;
      clean = false;
      await route.fulfill({ status: 409 });
      return;
    }
    if (removeEditionOnSave) {
      await route.fulfill({ status: 404 });
      return;
    }
    saved = choice;
    await route.fulfill({ json: session() });
  });
  await page.route("**/api/upload-session-publication?*", (route) => {
    publishRequests++;
    return route.fulfill({ status: 500 });
  });

  await page.goto("/books/42");
  const upload = page.getByRole("button", { name: "Upload EPUB" });
  await upload.click();
  const dialog = page.getByRole("dialog");
  const edition = dialog.getByRole("combobox", { name: "EPUB edition" });
  const save = dialog.getByRole("button", { name: "Save edition choice" });
  await expect(dialog.getByText("Malware scan in progress.")).toBeVisible();
  await expect(save).toHaveCount(0);
  clean = true;
  await dialog.getByRole("button", { name: "Check status" }).click();
  await expect(
    dialog.getByText("Title from EPUB · EPUB Creator"),
  ).toBeVisible();
  await expect(
    dialog.getByText("Catalog title", { exact: true }),
  ).toBeVisible();
  await expect(dialog.getByText("Ada Reader")).toBeVisible();
  await expect(edition.getByRole("option")).toHaveCount(3);
  await expect(save).toBeDisabled();
  await edition.selectOption("11");
  await save.click();
  await expect(dialog.getByRole("alert")).toContainText(
    "Couldn't save the edition choice",
  );
  await expect(edition.locator("option:checked")).toHaveText(/Calibre.*17/);
  await save.click();
  await expect(dialog.getByRole("status")).toContainText(
    "Edition choice saved privately.",
  );
  await expect(save).toBeDisabled();

  await page.reload();
  await upload.click();
  await expect(edition.locator("option:checked")).toHaveText(/Calibre.*17/);
  await page.goto("/books/43");
  await upload.click();
  await expect(
    dialog.getByText("An edition choice is saved for another book.", {
      exact: false,
    }),
  ).toBeVisible();
  await expect(edition).toHaveValue("");
  await expect(save).toBeDisabled();
  await expect(
    dialog.getByText("Catalog author information is incomplete."),
  ).toBeVisible();
  await edition.selectOption({ label: "Create a distinct EPUB edition" });
  await save.click();
  await expect(dialog.getByRole("alert")).toContainText(
    "Check the upload status",
  );
  await expect(save).toHaveCount(0);
  await dialog.getByRole("button", { name: "Check status" }).click();
  await expect(dialog.getByText("Malware scan in progress.")).toBeVisible();
  await expect(save).toHaveCount(0);
  clean = true;
  await dialog.getByRole("button", { name: "Check status" }).click();
  await expect(edition).toHaveValue("");
  await edition.selectOption({ label: "Create a distinct EPUB edition" });
  await save.click();
  await expect(dialog.getByRole("status")).toContainText(
    "Edition choice saved privately.",
  );
  expect(choices).toEqual([
    { bookId: 42, editionId: 11 },
    { bookId: 42, editionId: 11 },
    { bookId: 43, newEdition: true },
    { bookId: 43, newEdition: true },
  ]);

  await page.evaluate((id) => {
    window.localStorage.setItem(`lit-ledger.epub-upload.1.1.${id}`, "");
  }, otherUploadId);
  await page.goto("/books/42");
  await upload.click();
  await expect(edition).toHaveValue("");
  await edition.selectOption("11");
  removeEditionOnSave = true;
  await save.click();
  await expect.poll(() => catalogRefreshes.length).toBe(1);
  const check = dialog.getByRole("button", { name: "Check status" });
  await expect(check).toBeDisabled();
  await catalogRefreshes[0].fulfill({ status: 500 });
  await expect(dialog).toBeVisible();
  await expect(check).toBeEnabled();
  await expect(save).toHaveCount(0);
  await dialog
    .getByRole("combobox", { name: "Saved uploads" })
    .selectOption(otherUploadId);
  await expect.poll(() => catalogRefreshes.length).toBe(2);
  await catalogRefreshes[1].fulfill({ status: 500 });
  await expect(dialog.getByRole("alert")).toContainText(
    "Couldn't refresh the editions",
  );
  await expect(save).toHaveCount(0);
  clean = false;
  await check.click();
  await expect.poll(() => catalogRefreshes.length).toBe(3);
  await expect(check).toBeDisabled();
  await catalogRefreshes[2].fulfill({ status: 500 });
  await expect(dialog.getByText("Malware scan in progress.")).toBeVisible();
  await expect(save).toHaveCount(0);
  clean = true;
  await check.click();
  await expect.poll(() => catalogRefreshes.length).toBe(4);
  await expect(check).toBeDisabled();
  book.editions = book.editions.filter(({ id }) => id !== 11);
  await catalogRefreshes[3].fulfill({
    json: { data: book },
  });
  removeEditionOnSave = false;
  await expect(edition.getByRole("option")).toHaveCount(2);
  await expect(save).toBeDisabled();
  expect(publishRequests).toBe(0);
});
