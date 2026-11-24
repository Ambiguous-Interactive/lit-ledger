import { expect, test, type Page } from "@playwright/test";
import { stubVisualRouteApi, visualThemes } from "./helpers/visual-fixtures";

const stamp = "2026-11-24T20:00:00Z";

async function openAsReader(page: Page) {
  await stubVisualRouteApi(page, visualThemes[0].definition, {
    instanceAdmin: false,
    libraryRoles: { "1": "reader" },
  });
  await page.route("**/api/libraries?*", (route) =>
    route.fulfill({
      json: {
        data: [
          { id: 1, name: "Family Library", createdAt: stamp, updatedAt: stamp },
        ],
        meta: { total: 1, limit: 100, offset: 0 },
      },
    }),
  );
}

test("a reader creates a KOReader credential and revokes the right duplicate", async ({
  page,
}) => {
  await openAsReader(page);
  const credential = {
    id: "57265af3-e337-4e19-9f5e-c3249427b225",
    libraryId: 1,
    label: "KOReader",
    createdAt: stamp,
  };
  const other = { ...credential, id: "afa04795-f99e-40f3-bf9d-c830d39fd541" };
  const secret = "ll_opds_OneTimeFixturePassword";
  let exists = false;
  let revocations = 0;
  await page.route("**/api/opds-credentials**", (route) => {
    const request = route.request();
    expect(request.headers().authorization).toMatch(/^Bearer /);
    if (request.method() === "POST") {
      expect(request.postDataJSON()).toEqual({
        libraryId: 1,
        label: "KOReader",
      });
      exists = true;
      return route.fulfill({
        status: 201,
        json: {
          data: { ...credential, username: "lit-ledger", token: secret },
        },
      });
    }
    if (request.method() === "DELETE") {
      expect(new URL(request.url()).searchParams.get("credentialId")).toBe(
        credential.id,
      );
      exists = false;
      revocations++;
      return route.fulfill({ status: 204 });
    }
    return route.fulfill({
      json: {
        data: exists ? [credential, other] : [other],
        meta: { total: exists ? 2 : 1, limit: 20, offset: 0 },
      },
    });
  });

  await page.goto("/");
  await page.getByRole("link", { name: "Reading devices" }).click();
  await expect(
    page.getByRole("heading", { name: "Reading devices" }),
  ).toBeVisible();
  await page.getByRole("combobox", { name: "Library" }).selectOption("1");
  await page.getByRole("textbox", { name: "Credential name" }).fill("KOReader");
  await page.getByRole("button", { name: "Create credential" }).click();
  await expect(
    page.getByRole("textbox", { name: "OPDS password" }),
  ).toHaveValue(secret);
  await expect(
    page.getByRole("textbox", { name: "OPDS username" }),
  ).toHaveValue("lit-ledger");
  await expect(page.getByRole("textbox", { name: "Catalog URL" })).toHaveValue(
    /\/opds$/,
  );
  await page.reload();

  await expect(
    page.getByRole("textbox", { name: "OPDS password" }),
  ).toHaveCount(0);
  const revoke = page.getByRole("button", {
    name: `Revoke KOReader (${credential.id})`,
  });
  const revokeOther = page.getByRole("button", {
    name: `Revoke KOReader (${other.id})`,
  });
  await expect(revokeOther).toBeVisible();
  await revoke.click();
  const dialog = page.getByRole("dialog", { name: "Revoke credential?" });
  await expect(dialog).toContainText(credential.id);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(revoke).toBeFocused();
  expect(revocations).toBe(0);
  await revoke.click();
  await dialog.getByRole("button", { name: "Revoke credential" }).click();
  await expect(
    page.getByText("Credential revoked.", { exact: true }),
  ).toBeVisible();
  await expect(revoke).toHaveCount(0);
  await expect(revokeOther).toBeVisible();
  expect(revocations).toBe(1);
});

test("a lost issuance response refreshes page one with the newest credential", async ({
  page,
}) => {
  await openAsReader(page);
  const credential = {
    libraryId: 1,
    label: "KOReader",
    createdAt: stamp,
  };
  const existing = Array.from({ length: 21 }, (_, index) => ({
    ...credential,
    id: `00000000-0000-4000-8000-${String(21 - index).padStart(12, "0")}`,
  }));
  const created = {
    ...credential,
    id: "57265af3-e337-4e19-9f5e-c3249427b225",
    createdAt: "2026-11-24T20:01:00Z",
  };
  let issued = false;
  await page.route("**/api/opds-credentials**", (route) => {
    if (route.request().method() === "POST") {
      issued = true;
      return route.abort("failed");
    }
    const offset = Number(
      new URL(route.request().url()).searchParams.get("offset"),
    );
    const data = issued ? [created, ...existing] : existing;
    return route.fulfill({
      json: {
        data: data.slice(offset, offset + 20),
        meta: { total: data.length, limit: 20, offset },
      },
    });
  });

  await page.goto("/settings/reading-devices");
  await page.getByRole("button", { name: "Next" }).click();
  await expect(
    page.getByRole("button", { name: `Revoke KOReader (${existing[20].id})` }),
  ).toBeVisible();
  await page.getByRole("combobox", { name: "Library" }).selectOption("1");
  await page.getByRole("textbox", { name: "Credential name" }).fill("KOReader");
  await page.getByRole("button", { name: "Create credential" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Couldn't create the credential.",
  );
  await expect(page.getByRole("button", { name: "Previous" })).toBeDisabled();
  await expect(
    page.getByRole("button", { name: `Revoke KOReader (${created.id})` }),
  ).toBeVisible();
  await expect(
    page.getByRole("textbox", { name: "OPDS password" }),
  ).toHaveCount(0);
});
