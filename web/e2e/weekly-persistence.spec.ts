import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer, type AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import { expect, test, type Page } from "@playwright/test";
import type { AuthPrincipalPayload } from "@lit-ledger/domain";
import { weekly, weeklyJourney } from "./helpers/weekly-evidence";

async function availablePort() {
  const probe = createServer();
  probe.listen(0, "127.0.0.1");
  await once(probe, "listening");
  const { port } = probe.address() as AddressInfo;
  await new Promise<void>((resolve, reject) =>
    probe.close((err) => (err ? reject(err) : resolve())),
  );
  return port;
}

// Echo announces its own bound listener. A different process can answer a health
// probe between releasing the port reservation and starting our Go server.
async function startWeeklyServer(binary: string, dir: string) {
  const maxAttempts = 3;
  for (let attempt = 1; ; attempt++) {
    const port = await availablePort();
    const server = spawn(binary, [], {
      cwd: dir,
      env: {
        DATA_DIR: dir,
        DB_PATH: join(dir, "weekly.db"),
        PORT: String(port),
      },
      stdio: ["ignore", "pipe", "pipe"],
    });
    let diagnostics = "";
    let listening = false;
    let closed = false;
    function collect(chunk: string) {
      diagnostics = (diagnostics + chunk).slice(-8192);
      listening ||= diagnostics.includes("http server started on");
    }
    server.stdout.setEncoding("utf8").on("data", collect);
    server.stderr.setEncoding("utf8").on("data", collect);
    server.once("error", (err) => collect(err.message));
    const stopped = new Promise<void>((resolve) =>
      server.once("close", () => {
        closed = true;
        resolve();
      }),
    );
    async function stop() {
      server.kill("SIGTERM");
      await stopped;
    }
    try {
      await expect
        .poll(() => closed || listening, {
          message: "Wait for the weekly server to bind",
        })
        .toBe(true);
      if (!closed) return { origin: `http://127.0.0.1:${port}`, stop };
      if (
        attempt === maxAttempts ||
        !/listen tcp[^\n]*bind: address already in use/i.test(diagnostics)
      ) {
        throw new Error(
          `Weekly server startup failed on attempt ${attempt}: ${diagnostics.trim()}`,
        );
      }
    } catch (err) {
      await stop();
      throw err;
    }
  }
}

test("weekly SQLite add, reload and search", async ({ page, request }) => {
  test.skip(!weekly, "Uses the isolated weekly Go server");
  const binary = process.env.WEEKLY_SERVER_BINARY;
  if (!binary)
    throw new Error("Set WEEKLY_SERVER_BINARY to the built Go server");
  // The Go server embeds the built web app, so every browser call uses its real API.
  const dir = await mkdtemp(join(tmpdir(), "lit-ledger-weekly-"));
  let server: Awaited<ReturnType<typeof startWeeklyServer>> | undefined;
  try {
    server = await startWeeklyServer(binary, dir);
    const { origin } = server;
    await expect(await request.get(origin + "/api/health")).toBeOK();
    const bootstrap = await request.post(origin + "/api/auth/bootstrap", {
      data: { displayName: "Weekly Reader" },
    });
    expect(bootstrap.status()).toBe(201);
    const { data: account } = await bootstrap.json();
    const headers = { Authorization: `Bearer ${account.sessionToken}` };
    for (const key of ["wizard_completed", "library_seeded"]) {
      expect(
        (
          await request.put(`${origin}/api/config/${key}`, {
            headers,
            data: { value: "true" },
          })
        ).ok(),
      ).toBe(true);
    }
    await page.addInitScript(
      ({ token, expiresAt, absoluteExpiresAt }) => {
        localStorage.setItem(
          "lit-ledger.session",
          JSON.stringify({ token, expiresAt, absoluteExpiresAt }),
        );
      },
      {
        token: account.sessionToken,
        expiresAt: account.session.expiresAt,
        absoluteExpiresAt: account.session.absoluteExpiresAt,
      },
    );
    await page.goto(origin + "/books/new");
    await weeklyJourney(
      page,
      "book-persistence",
      "Save a book and find its original ID through library search after reload",
      async (step) => {
        const title = "Weekly Persistence Atlas";
        step("Create a synthetic book in the UI");
        await page.getByPlaceholder("Book title", { exact: true }).fill(title);
        const [created] = await Promise.all([
          page.waitForResponse(
            (r) =>
              new URL(r.url()).pathname === "/api/books" &&
              r.request().method() === "POST",
            { timeout: 5000 },
          ),
          page
            .getByTestId("book-form-root")
            .getByRole("button", { name: "Add Book", exact: true })
            .click(),
        ]);
        step(`POST /api/books returned ${created.status()}; expect 201`);
        expect(created.status()).toBe(201);
        const { data: book } = await created.json();
        expect(book.id).toBeGreaterThan(0);
        await expect(page).toHaveURL(origin + `/books/${book.id}`);
        step("Reload and read the persisted book");
        await page.reload();
        await expect(page.getByRole("heading", { name: title })).toBeVisible();
        step("Search for the same persisted book");
        await page.goto(origin + "/library");
        const search = page.getByRole("searchbox", { name: "Search books" });
        await search.fill(title);
        const [found] = await Promise.all([
          page.waitForResponse(
            (response) => {
              const url = new URL(response.url());
              return (
                url.pathname === "/api/search" &&
                url.searchParams.get("q") === title
              );
            },
            { timeout: 5000 },
          ),
          search.press("Enter"),
        ]);
        step(
          `GET /api/search returned ${found.status()}; find the created book ID in the response`,
        );
        expect(found.status()).toBe(200);
        expect((await found.json()).data).toContainEqual(
          expect.objectContaining({ id: book.id, title }),
        );
        step("Verify search displays the matching book link");
        await expect(page).toHaveURL(/\?q=/);
        await expect(
          page
            .locator(`a[href="/books/${book.id}"]`)
            .filter({ hasText: title })
            .first(),
        ).toBeVisible();
        return `POST /api/books returned 201 and ID ${book.id}; reload displayed the title; GET /api/search returned 200 with the same ID and the matching link rendered`;
      },
    );
  } finally {
    try {
      await server?.stop();
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  }
});

function deferredSignal<T = void>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: Error) => void;
  const promise = new Promise<T>((done, failed) => {
    resolve = done;
    reject = failed;
  });
  return { promise, resolve, reject };
}

function waitForLoanStream(page: Page, status = 200) {
  return page.waitForResponse((response) => {
    const url = new URL(response.url());
    const topics = url.searchParams.get("topics");
    return (
      url.pathname === "/api/events" &&
      response.status() === status &&
      (!topics || topics.split(",").includes("loans"))
    );
  });
}

function seedBrowserSession(
  page: Page,
  token: string,
  expiresAt: string,
  absoluteExpiresAt: string,
) {
  return page.addInitScript(
    (session) => {
      const key = "lit-ledger.session";
      if (!localStorage.getItem(key) && location.pathname !== "/login") {
        localStorage.setItem(key, JSON.stringify(session));
      }
    },
    { token, expiresAt, absoluteExpiresAt },
  );
}

test("weekly SQLite loan updates follow signed-in browser sessions", async ({
  browser,
  page,
  request,
}) => {
  test.skip(!weekly, "Uses the isolated weekly Go server");
  const binary = process.env.WEEKLY_SERVER_BINARY;
  if (!binary)
    throw new Error("Set WEEKLY_SERVER_BINARY to the built Go server");
  const dir = await mkdtemp(join(tmpdir(), "lit-ledger-realtime-"));
  let server: Awaited<ReturnType<typeof startWeeklyServer>> | undefined;
  const librarian = await browser.newPage();
  const secondTab = await page.context().newPage();
  const exportTab = await page.context().newPage();
  const openingTab = await page.context().newPage();
  try {
    server = await startWeeklyServer(binary, dir);
    const { origin } = server;
    const bootstrap = await request.post(origin + "/api/auth/bootstrap", {
      data: { displayName: "Weekly Librarian" },
    });
    await expect(bootstrap).toBeOK();
    type GrantedSession = AuthPrincipalPayload & { sessionToken: string };
    const { data: observer } = (await bootstrap.json()) as {
      data: GrantedSession;
    };
    const headers = { Authorization: `Bearer ${observer.sessionToken}` };
    for (const key of ["wizard_completed", "library_seeded"]) {
      await expect(
        await request.put(`${origin}/api/config/${key}`, {
          headers,
          data: { value: "true" },
        }),
      ).toBeOK();
    }
    const created = await request.post(origin + "/api/books", {
      headers,
      data: { title: "Weekly Lending Atlas", mediaType: "physical" },
    });
    await expect(created).toBeOK();
    const { data: book } = (await created.json()) as { data: { id: number } };

    const now = Date.now();
    const librarianToken = "weekly-independent-session";
    const librarianExpiry = now + 7_200_000;
    const librarianCap = now + 14_400_000;
    {
      // The catalog has no general physical-copy creation API yet.
      using database = new DatabaseSync(join(dir, "weekly.db"));
      database.exec("PRAGMA foreign_keys=ON");
      database
        .prepare(
          `
        INSERT INTO sessions (user_id, session_token_hash, expires_at, absolute_expires_at, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?)
      `,
        )
        .run(
          observer.user.id,
          `sha256:${createHash("sha256").update(librarianToken).digest("hex")}`,
          librarianExpiry,
          librarianCap,
          now,
          now,
        );
      const edition = database
        .prepare(
          `
        INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'paperback', 1) RETURNING id
      `,
        )
        .get(book.id);
      if (!edition || typeof edition.id !== "number")
        throw new Error("Missing fixture edition");
      for (const number of [1, 2, 3, 4]) {
        const copy = database
          .prepare(
            "INSERT INTO book_instances (edition_id) VALUES (?) RETURNING id",
          )
          .get(edition.id);
        const contact = database
          .prepare(
            "INSERT INTO contacts (name, created_at) VALUES (?, ?) RETURNING id",
          )
          .get(`Reader ${number}`, now);
        if (
          !copy ||
          typeof copy.id !== "number" ||
          !contact ||
          typeof contact.id !== "number"
        ) {
          throw new Error("Missing fixture copy or contact");
        }
        database
          .prepare(
            `
          INSERT INTO loans (book_instance_id, contact_id, type, date_out, expected_return_date, created_at)
          VALUES (?, ?, 'lend', ?, ?, ?)
        `,
          )
          .run(copy.id, contact.id, now - 86_400_000, now + 604_800_000, now);
      }
    }

    await page.clock.install({ time: new Date(now) });
    await seedBrowserSession(
      page,
      observer.sessionToken,
      new Date(now + 120_000).toISOString(),
      observer.session.absoluteExpiresAt ?? "",
    );
    await seedBrowserSession(
      librarian,
      librarianToken,
      new Date(librarianExpiry).toISOString(),
      new Date(librarianCap).toISOString(),
    );

    async function returnLoan(contact: number) {
      await librarian.goto(`${origin}/contacts/${contact}`);
      const history = librarian.getByRole("table", { name: "Contact loans" });
      await history
        .getByRole("button", { name: "Return", exact: true })
        .click();
      await expect(
        history.getByText("Returned", { exact: true }),
      ).toBeVisible();
    }

    await weeklyJourney(
      page,
      "realtime-loans",
      "Return a loan in another signed-in browser",
      async (step) => {
        step("Open contact history and observe its authenticated loan stream");
        await Promise.all([
          waitForLoanStream(page),
          page.goto(origin + "/contacts/1"),
        ]);
        const history = page.getByRole("table", { name: "Contact loans" });
        await expect(
          history.getByText("Active", { exact: true }),
        ).toBeVisible();
        await returnLoan(1);
        await expect(
          history.getByText("Returned", { exact: true }),
        ).toBeVisible();

        step("Keep a second tab open while the first tab renews its session");
        await Promise.all([
          waitForLoanStream(page),
          page.goto(`${origin}/books/${book.id}`),
        ]);
        const [secondTabStream] = await Promise.all([
          waitForLoanStream(secondTab),
          secondTab.goto(`${origin}/books/${book.id}`),
        ]);
        const bookHistory = page.getByRole("list", { name: "Loan history" });
        const secondTabHistory = secondTab.getByRole("list", {
          name: "Loan history",
        });
        await expect(
          bookHistory.getByText("Active", { exact: true }),
        ).toHaveCount(3);
        await expect(
          secondTabHistory.getByText("Active", { exact: true }),
        ).toHaveCount(3);

        await exportTab.goto(origin + "/import-export");
        const exportButton = exportTab.getByRole("button", {
          name: "Download StoryGraph CSV",
        });
        await expect(exportButton).toBeEnabled();

        const rotatedOnServer = deferredSignal<GrantedSession>();
        const deliverSuccessor = deferredSignal();
        // Delay refresh delivery at the browser boundary after the Go server
        // has retired the original credential.
        await page.context().route(
          "**/api/auth/session/refresh",
          async (route) => {
            const response = await route.fetch();
            if (response.status() === 201) {
              const { data } = (await response.json()) as {
                data: GrantedSession;
              };
              rotatedOnServer.resolve(data);
              await deliverSuccessor.promise;
            } else {
              rotatedOnServer.reject(
                new Error(`Session renewal returned ${response.status()}`),
              );
            }
            await route.fulfill({ response });
          },
          { times: 1 },
        );
        const reconnected = waitForLoanStream(page);
        const secondTabReconnected = waitForLoanStream(secondTab);
        const newTabValidation = openingTab.waitForResponse("**/api/auth/me");
        const binaryResponse = exportTab.waitForResponse(
          "**/api/profile/export/storygraph",
        );
        const download = exportTab.waitForEvent("download");
        try {
          // Trigger the focus refresh without advancing unrelated polling timers
          // in the browser context or firing the other tab's scheduled refresh.
          await page.clock.setSystemTime(new Date(now + 70_000));
          await page.evaluate(() => window.dispatchEvent(new Event("focus")));
          await rotatedOnServer.promise;
          await openingTab.goto(origin + "/import-export");
          await exportButton.click();
          const oldStreamEnded = secondTab.waitForEvent("requestfinished", {
            predicate: (finished) => finished === secondTabStream.request(),
          });
          await returnLoan(2);
          await oldStreamEnded;
          // The library server has retired the bearer, but neither tab has
          // received the refresh response to learn its replacement yet.
          await expect
            .poll(() =>
              secondTab.evaluate(async () =>
                (await navigator.locks.query()).pending?.some(
                  ({ name, mode }) =>
                    name === "lit-ledger.session-refresh" && mode === "shared",
                ),
              ),
            )
            .toBe(true);
        } finally {
          deliverSuccessor.resolve();
        }
        const successor = await rotatedOnServer.promise;
        for (const response of await Promise.all([
          newTabValidation,
          binaryResponse,
        ])) {
          expect(response.status(), new URL(response.url()).pathname).toBe(200);
          const headers = await response.request().allHeaders();
          expect(
            headers.authorization === `Bearer ${successor.sessionToken}`,
          ).toBe(true);
        }
        expect((await download).suggestedFilename()).toBe(
          "lit-ledger-storygraph.csv",
        );
        await expect(
          openingTab.getByRole("heading", { name: "Import / Export" }),
        ).toBeVisible();
        for (const response of await Promise.all([
          reconnected,
          secondTabReconnected,
        ])) {
          const headers = await response.request().allHeaders();
          expect(
            headers.authorization === `Bearer ${successor.sessionToken}`,
          ).toBe(true);
        }
        await expect(
          bookHistory.getByText("Returned", { exact: true }),
        ).toHaveCount(2);
        await expect(
          secondTabHistory.getByText("Returned", { exact: true }),
        ).toHaveCount(2);

        step("Check live Book Detail updates after renewal");
        await returnLoan(3);
        await expect(
          bookHistory.getByText("Returned", { exact: true }),
        ).toHaveCount(3);
        await expect(
          secondTabHistory.getByText("Returned", { exact: true }),
        ).toHaveCount(3);

        step(
          "Revoke the observer's session and verify its reconnect is rejected",
        );
        const rejected = Promise.any([
          waitForLoanStream(page, 401),
          waitForLoanStream(secondTab, 401),
        ]);
        await expect(
          await request.post(origin + "/api/auth/logout", {
            headers: { Authorization: `Bearer ${successor.sessionToken}` },
          }),
        ).toBeOK();
        await returnLoan(4);
        await rejected;
        await expect(page).toHaveURL(/\/login/);
        await expect(secondTab).toHaveURL(/\/login/);

        step("Sign out in the other browser and verify it aborts the stream");
        const [librarianStream] = await Promise.all([
          waitForLoanStream(librarian),
          librarian.reload(),
        ]);
        const aborted = librarian.waitForEvent("requestfailed", {
          predicate: (failed) => failed === librarianStream.request(),
        });
        await librarian.getByRole("button", { name: "Sign out" }).click();
        await aborted;
        await expect(librarian).toHaveURL(/\/login/);
        return "Contact and book loan histories refreshed in place. Session renewal reopened the stream, revoked credentials failed to reconnect, and sign-out aborted the stream.";
      },
    );
  } finally {
    await Promise.all([
      librarian.close(),
      secondTab.close(),
      exportTab.close(),
      openingTab.close(),
    ]);
    try {
      await page.close();
      await server?.stop();
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  }
});

test("weekly SQLite queued writes stay with their original browser login", async ({
  page,
  request,
}) => {
  test.skip(!weekly, "Uses the isolated weekly Go server");
  const binary = process.env.WEEKLY_SERVER_BINARY;
  if (!binary)
    throw new Error("Set WEEKLY_SERVER_BINARY to the built Go server");
  const dir = await mkdtemp(join(tmpdir(), "lit-ledger-renewal-"));
  let server: Awaited<ReturnType<typeof startWeeklyServer>> | undefined;
  const accountSwitch = await page.context().newPage();
  const deliverSuccessor = deferredSignal();
  try {
    server = await startWeeklyServer(binary, dir);
    const { origin } = server;
    const bootstrap = await request.post(origin + "/api/auth/bootstrap", {
      data: { displayName: "Original Librarian" },
    });
    await expect(bootstrap).toBeOK();
    type GrantedSession = AuthPrincipalPayload & { sessionToken: string };
    const { data: original } = (await bootstrap.json()) as {
      data: GrantedSession;
    };
    const headers = { Authorization: `Bearer ${original.sessionToken}` };
    for (const key of ["wizard_completed", "library_seeded"]) {
      await expect(
        await request.put(`${origin}/api/config/${key}`, {
          headers,
          data: { value: "true" },
        }),
      ).toBeOK();
    }
    const libraries = await request.get(origin + "/api/libraries", { headers });
    await expect(libraries).toBeOK();
    const {
      data: [library],
    } = (await libraries.json()) as {
      data: { id: number }[];
    };
    expect(library).toBeDefined();

    const invitation = await request.post(origin + "/api/auth/invitations", {
      headers,
      data: {
        role: "contributor",
        label: "Replacement",
        libraryScope: `library:${library.id}`,
      },
    });
    await expect(invitation).toBeOK();
    const {
      data: { invitationToken },
    } = (await invitation.json()) as {
      data: { invitationToken: string };
    };
    const now = Date.now();
    await page.clock.install({ time: new Date(now) });
    await seedBrowserSession(
      page,
      original.sessionToken,
      new Date(now + 120_000).toISOString(),
      original.session.absoluteExpiresAt ?? "",
    );
    await page.goto(origin + "/books/new");
    await accountSwitch.goto(
      `${origin}/invite#token=${encodeURIComponent(invitationToken)}`,
    );
    await accountSwitch.getByLabel(/^Display name/).fill("Replacement Reader");
    await page
      .getByRole("textbox", { name: "Title required" })
      .fill("Queued book");
    const addBook = page
      .getByRole("main")
      .getByRole("button", { name: "Add Book", exact: true });
    await expect(addBook).toBeEnabled();

    const renewed = deferredSignal<GrantedSession>();
    await page.route(
      "**/api/auth/session/refresh",
      async (route) => {
        const response = await route.fetch();
        if (response.status() !== 201) {
          renewed.reject(
            new Error(`Session renewal returned ${response.status()}`),
          );
          await route.fulfill({ response });
          return;
        }
        const { data } = (await response.json()) as { data: GrantedSession };
        renewed.resolve(data);
        await deliverSuccessor.promise;
        await route.fulfill({ response });
      },
      { times: 1 },
    );

    const writes: string[] = [];
    page.on("request", (sent) => {
      if (
        sent.method() === "POST" &&
        new URL(sent.url()).pathname === "/api/books"
      ) {
        writes.push(sent.method());
      }
    });
    await page.clock.setSystemTime(new Date(now + 70_000));
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    const successor = await renewed.promise;
    await addBook.click();
    await expect(
      page.getByRole("button", { name: "Adding..." }),
    ).toBeDisabled();
    await expect
      .poll(() =>
        page.evaluate(async () =>
          (await navigator.locks.query()).pending?.some(
            ({ name, mode }) =>
              name === "lit-ledger.session-refresh" && mode === "shared",
          ),
        ),
      )
      .toBe(true);

    const replacementValidated = page.waitForResponse("**/api/auth/me");
    const [redeemed] = await Promise.all([
      accountSwitch.waitForResponse("**/api/auth/invitations/redeem"),
      accountSwitch.getByRole("button", { name: "Redeem invitation" }).click(),
    ]);
    expect(redeemed.status()).toBe(201);
    const { data: replacement } = (await redeemed.json()) as {
      data: GrantedSession;
    };
    expect(replacement.user.id).not.toBe(original.user.id);
    await expect
      .poll(() =>
        accountSwitch.evaluate((replacementId) => {
          const stored = localStorage.getItem("lit-ledger.session");
          return (
            stored !== null && JSON.parse(stored).loginId === replacementId
          );
        }, replacement.session.id),
      )
      .toBe(true);
    deliverSuccessor.resolve();

    const validation = await replacementValidated;
    expect(validation.status()).toBe(200);
    const { data: principal } = (await validation.json()) as {
      data: AuthPrincipalPayload;
    };
    expect(principal.user.id).toBe(replacement.user.id);
    expect(writes).toEqual([]);
    await expect(
      await request.get(origin + "/api/auth/me", {
        headers: { Authorization: `Bearer ${successor.sessionToken}` },
      }),
    ).toBeOK();
    const list = await request.get(origin + "/api/books", {
      headers: { Authorization: `Bearer ${replacement.sessionToken}` },
    });
    await expect(list).toBeOK();
    expect(((await list.json()) as { data: unknown[] }).data).toHaveLength(0);
  } finally {
    deliverSuccessor.resolve();
    try {
      await Promise.all([page.close(), accountSwitch.close()]);
      await server?.stop();
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  }
});
