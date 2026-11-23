import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer, type AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test } from "@playwright/test";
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
