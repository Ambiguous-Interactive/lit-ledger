import {
  expect,
  test,
  type APIRequestContext,
  type APIResponse,
  type Page,
} from "@playwright/test";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { randomUUID } from "node:crypto";

// Runs against docker/docker-compose.oidc-test.yml through
// playwright.compose.config.ts. The test user's identity comes from the
// defaults of cmd/oidc-test-issuer.
const READER_EMAIL = "reader@example.test";
const NATIVE_REDIRECT = "litledger:///auth/callback";
const SESSION_STORAGE_KEY = "lit-ledger.session";

interface Envelope<T> {
  data: T;
}

async function readData<T>(response: APIResponse, status: number): Promise<T> {
  const body = await response.text();
  expect(response.status(), body).toBe(status);
  return (JSON.parse(body) as Envelope<T>).data;
}

function bearer(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

// The server lets each client start one OIDC flow, and complete one, every
// two seconds (oidcLoginCooldown and oidcCallbackCooldown in
// internal/api/auth.go). It refuses earlier requests before reading them, so
// waiting and sending the same request again is safe.
async function postPastOidcCooldown(
  request: APIRequestContext,
  url: string,
  data: Record<string, unknown>,
): Promise<APIResponse> {
  let response = await request.post(url, { data });
  for (let attempt = 0; response.status() === 429 && attempt < 5; attempt++) {
    await new Promise((resolve) => setTimeout(resolve, 1_000));
    response = await request.post(url, { data });
  }
  return response;
}

// Presses the issuer's sign-in button and returns where the issuer sent the
// browser. Chromium cannot open the app's private-use scheme, so the
// redirect is read from the issuer's response rather than from the page.
async function approveAtIssuer(page: Page): Promise<URL> {
  await expect(page.getByText(READER_EMAIL)).toBeVisible();
  const approval = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/authorize" &&
      response.request().method() === "POST",
  );
  await page.locator("#sign-in").click();
  const response = await approval;
  expect(response.status()).toBe(302);
  const location = response.headers()["location"];
  expect(location, "the issuer must redirect after approval").toBeTruthy();
  return new URL(location ?? "");
}

test("an invited reader signs in through the test issuer on the web and the way the app does", async ({
  page,
  request,
}, testInfo) => {
  const info = await readData<{ auth: Record<string, boolean> }>(
    await request.get("/api/server-info"),
    200,
  );
  expect(info.auth).toMatchObject({ oidc: true, nativeRedirect: true });

  const admin = await readData<{ sessionToken: string }>(
    await request.post("/api/auth/bootstrap", {
      data: { displayName: "E2E Admin" },
    }),
    201,
  );
  const libraries = await readData<{ id: number }[]>(
    await request.get("/api/libraries", {
      headers: bearer(admin.sessionToken),
    }),
    200,
  );
  const libraryId = libraries[0]?.id;
  expect(libraryId, "the server must create a default library").toBeDefined();
  const invitation = await readData<{ invitationToken: string }>(
    await request.post("/api/auth/invitations/oidc", {
      headers: bearer(admin.sessionToken),
      data: {
        targetEmail: READER_EMAIL,
        role: "reader",
        label: "E2E family",
        libraryScope: `library:${String(libraryId)}`,
      },
    }),
    201,
  );

  // Seed the catalog the mobile catalog screens browse and the Maestro
  // captures photograph (M2). The admin session owns the default library,
  // so the seeded rows are visible to the invited reader. Dune also carries
  // a clean published EPUB (M3) that the book detail screen lists and the
  // Maestro flow hands to an external reader.
  let duneId: number | undefined;
  for (const title of ["Dune", "Hyperion", "Ilium"]) {
    const created = await readData<{ id: number }>(
      await request.post("/api/books", {
        headers: bearer(admin.sessionToken),
        data: {
          title,
          source: "manual",
          mediaType: "digital",
          libraryId,
        },
      }),
      201,
    );
    if (title === "Dune") {
      duneId = created.id;
    }
  }
  expect(duneId, "the Dune seed row must exist").toBeDefined();
  await publishDuneEPUB(request, admin.sessionToken, libraryId, duneId ?? 0);

  // Web: the reader accepts the invitation with single sign-on. Redeeming it
  // links the issuer's subject to the new account.
  await page.goto(`/invite#token=${invitation.invitationToken}`);
  await page
    .getByRole("button", { name: "Accept with single sign-on" })
    .click();
  await page.waitForURL((url) => url.port === "9000");
  await page.screenshot({ path: testInfo.outputPath("issuer-consent.png") });
  const webCallback = await approveAtIssuer(page);
  expect(webCallback.pathname).toBe("/auth/callback");
  await page.waitForURL(
    (url) =>
      url.port === "8080" &&
      url.pathname !== "/auth/callback" &&
      !url.pathname.startsWith("/invite"),
  );
  const webSession = await page.waitForFunction(
    (key) => window.localStorage.getItem(key),
    SESSION_STORAGE_KEY,
  );
  const webToken = (
    JSON.parse((await webSession.jsonValue()) ?? "{}") as {
      token?: string;
    }
  ).token;
  expect(webToken, "the web app must store a session").toBeTruthy();
  await expect(page.getByText(READER_EMAIL)).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("web-signed-in.png") });
  const webMe = await readData<{ user: { email: string } }>(
    await request.get("/api/auth/me", { headers: bearer(webToken ?? "") }),
    200,
  );
  expect(webMe.user.email).toBe(READER_EMAIL);

  // App: the same calls the mobile app makes, with the browser standing in
  // for its auth session. The server must accept the app's redirect.
  const start = await readData<{
    authorizationUrl: string;
    nativeHandoffVerifier: string;
  }>(
    await postPastOidcCooldown(request, "/api/auth/oidc/start", {
      redirectUri: NATIVE_REDIRECT,
    }),
    200,
  );
  await page.goto(start.authorizationUrl);
  const nativeCallback = await approveAtIssuer(page);
  expect(
    `${nativeCallback.protocol}//${nativeCallback.host}${nativeCallback.pathname}`,
  ).toBe(NATIVE_REDIRECT);
  const native = await readData<{
    sessionToken: string;
    libraryRoles: Record<string, string>;
  }>(
    await postPastOidcCooldown(request, "/api/auth/oidc/callback", {
      code: nativeCallback.searchParams.get("code"),
      state: nativeCallback.searchParams.get("state"),
      nativeHandoffVerifier: start.nativeHandoffVerifier,
    }),
    201,
  );
  expect(native.libraryRoles).toEqual({ [String(libraryId)]: "reader" });
  const nativeMe = await readData<{ user: { email: string } }>(
    await request.get("/api/auth/me", {
      headers: bearer(native.sessionToken),
    }),
    200,
  );
  expect(nativeMe.user.email).toBe(READER_EMAIL);

  // The invited reader sees the clean published copy on Dune (M3). The
  // server only lists published attachments, so the copy the Maestro flow
  // opens in an external reader is clean and authorized. readData already
  // unwraps the response envelope, so this is the asset list itself.
  const readerAssets = await readData<{ id: string }[]>(
    await request.get(`/api/book-epub-assets?bookId=${String(duneId)}`, {
      headers: bearer(native.sessionToken),
    }),
    200,
  );
  expect(readerAssets.length).toBeGreaterThan(0);

  // The book-detail capture photographs the reading-progress row (M4c), so
  // the member records a position before the app signs in.
  await readData(
    await request.put(`/api/books/${String(duneId)}/progress`, {
      headers: bearer(native.sessionToken),
      data: { percentage: 0.42, device: "Pixel 6", deviceId: "e2e-emulator" },
    }),
    200,
  );
});

/**
 * Publishes the fixture EPUB onto Dune through the private intake: reserve a
 * session, stage the bytes, wait for the validation and scan workers, save
 * the edition choice, and publish. Mirrors smokeEPUBIntake in
 * cmd/server/server_smoke_test.go.
 */
async function publishDuneEPUB(
  request: APIRequestContext,
  adminToken: string,
  libraryId: number,
  bookId: number,
): Promise<void> {
  const epub = await readFile(new URL("./fixtures/dune.epub", import.meta.url));
  const scope = `?libraryId=${String(libraryId)}&uploadId=${randomUUID()}`;

  await readData(
    await request.put(`/api/upload-sessions${scope}`, {
      headers: bearer(adminToken),
      data: {
        fileName: "Dune.epub",
        sizeBytes: epub.length,
        sha256: createHash("sha256").update(epub).digest("hex"),
      },
    }),
    200,
  );
  const staged = await request.put(`/api/upload-session-content${scope}`, {
    headers: {
      ...bearer(adminToken),
      "content-type": "application/octet-stream",
    },
    data: epub,
  });
  expect(staged.status(), await staged.text()).toBe(200);

  // The scan and validation workers run asynchronously; wait until the
  // staged copy is clean and its metadata is parsed before the review.
  interface Session {
    status: string;
    scanStatus?: string;
    validationError?: string;
    epubMetadata?: unknown;
  }
  let session: Session | undefined;
  for (const deadline = Date.now() + 60_000; ;) {
    session = await readData<Session>(
      await request.get(`/api/upload-sessions${scope}`, {
        headers: bearer(adminToken),
      }),
      200,
    );
    if (
      session.status === "uploaded" &&
      session.scanStatus === "clean" &&
      session.epubMetadata !== undefined
    ) {
      break;
    }
    if (Date.now() > deadline) {
      throw new Error(
        `the upload session never became clean: ${JSON.stringify(session)}`,
      );
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }

  const review = { bookId, newEdition: true };
  await readData(
    await request.put(`/api/upload-session-review${scope}`, {
      headers: bearer(adminToken),
      data: review,
    }),
    200,
  );
  const published = await readData<{ id: string; publishedAt: string }>(
    await request.post(`/api/upload-session-publication${scope}`, {
      headers: bearer(adminToken),
      data: review,
    }),
    200,
  );
  expect(published.publishedAt).toBeTruthy();
}
