import { http, HttpResponse } from "msw/http";
import { expect, it } from "vitest";
import ReadingDevices from "@/pages/ReadingDevices";
import { server } from "@/test/msw-server";
import {
  makeTestQueryClient,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

const createdAt = "2026-01-01T00:00:00Z";
const library = {
  id: 7,
  name: "Family Library",
  createdAt,
  updatedAt: createdAt,
};
const credential = {
  id: "57265af3-e337-4e19-9f5e-c3249427b225",
  libraryId: library.id,
  label: "KOReader",
  createdAt,
};
const password = "ll_opds_FixtureOnlyPassword";

function page<T>(data: T[]) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: 20, offset: 0 },
  });
}

async function prepareCredential() {
  await userEvent.selectOptions(await screen.findByLabelText(/Library/), "7");
  await userEvent.type(screen.getByLabelText(/Credential name/), "KOReader");
}

it.each([
  undefined,
  "https://books.example.test:8443/opds",
  "http://xn--abc.local/opds",
  "http://[::ffff:192.0.2.1]/opds",
])("shows OPDS URLs on the catalog origin (%s)", async (catalogUrl) => {
  server.use(
    http.get("/api/libraries", () => page([library])),
    http.get("/api/opds-credentials", () => page([])),
    http.post("/api/opds-credentials", () =>
      HttpResponse.json(
        {
          data: {
            ...credential,
            username: "lit-ledger",
            token: password,
            catalogUrl,
          },
        },
        { status: 201 },
      ),
    ),
  );
  renderWithProviders(<ReadingDevices />);
  await prepareCredential();
  await userEvent.click(
    screen.getByRole("button", { name: "Create credential" }),
  );
  const expected = catalogUrl ?? new URL("/opds", window.location.origin).href;
  expect(
    await screen.findByRole("textbox", { name: "Catalog URL" }),
  ).toHaveValue(expected);
  expect(screen.getByRole("textbox", { name: "Collections URL" })).toHaveValue(
    `${expected}/browse`,
  );
  expect(
    screen.getByRole("textbox", { name: "KOReader download sync URL" }),
  ).toHaveValue(`${expected}?sort=recent`);
  expect(screen.getByRole("textbox", { name: "OPDS password" })).toHaveValue(
    password,
  );
});

it("issues a progress-capable credential and shows its KOReader server", async () => {
  server.use(
    http.get("/api/libraries", () => page([library])),
    http.get("/api/opds-credentials", () => page([])),
    http.post("/api/opds-credentials", async ({ request }) => {
      expect(await request.json()).toEqual({
        libraryId: 7,
        label: "KOReader",
        progressSync: true,
      });
      return HttpResponse.json(
        {
          data: {
            ...credential,
            username: "lit-ledger",
            token: password,
            progressSync: true,
            catalogUrl: "https://books.example.test:8443/opds",
          },
        },
        { status: 201 },
      );
    }),
  );
  renderWithProviders(<ReadingDevices />);
  await prepareCredential();
  await userEvent.click(
    screen.getByLabelText("Sync reading positions in KOReader"),
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Create credential" }),
  );
  expect(await screen.findByLabelText("Progress sync server")).toHaveValue(
    "https://books.example.test:8443/opds/kosync",
  );
  expect(
    screen.getByLabelText("Sync reading positions in KOReader"),
  ).not.toBeChecked();
});

it("reveals the password locally, restores focus on dismissal, and revokes the selected credential", async () => {
  let items: (typeof credential)[] = [];
  const queryClient = makeTestQueryClient();
  server.use(
    http.get("/api/libraries", () => page([library])),
    http.get("/api/opds-credentials", () => page(items)),
    http.post("/api/opds-credentials", async ({ request }) => {
      expect(await request.json()).toEqual({ libraryId: 7, label: "KOReader" });
      items = [credential];
      return HttpResponse.json(
        { data: { ...credential, username: "lit-ledger", token: password } },
        { status: 201 },
      );
    }),
    http.delete("/api/opds-credentials", ({ request }) => {
      expect(new URL(request.url).searchParams.get("credentialId")).toBe(
        credential.id,
      );
      items = [];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  renderWithProviders(<ReadingDevices />, { queryClient });
  await prepareCredential();
  await userEvent.click(
    screen.getByRole("button", { name: "Create credential" }),
  );
  expect(
    await screen.findByRole("textbox", { name: "OPDS password" }),
  ).toHaveValue(password);
  expect(screen.getByRole("textbox", { name: "OPDS username" })).toHaveValue(
    "lit-ledger",
  );
  expect(
    JSON.stringify(
      queryClient
        .getQueryCache()
        .getAll()
        .map((query) => query.state.data),
    ),
  ).not.toContain(password);
  expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
  await userEvent.click(screen.getByRole("button", { name: "Done" }));
  expect(
    screen.queryByRole("textbox", { name: "OPDS password" }),
  ).not.toBeInTheDocument();
  expect(screen.getByLabelText(/Credential name/)).toHaveFocus();

  const revoke = await screen.findByRole("button", { name: /Revoke KOReader/ });
  await userEvent.click(revoke);
  const dialog = screen.getByRole("dialog", { name: "Revoke credential?" });
  const cancel = within(dialog).getByRole("button", { name: "Cancel" });
  expect(cancel).toHaveFocus();
  await userEvent.keyboard("{Escape}");
  expect(revoke).toHaveFocus();
  await userEvent.click(revoke);
  await userEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Revoke credential",
    }),
  );
  await waitFor(() =>
    expect(screen.getByText("Credential revoked.")).toHaveFocus(),
  );
  expect(await screen.findByText("No OPDS credentials yet.")).toBeVisible();
});

it("allows the reader to retry loading libraries and reports a failed issuance", async () => {
  const count = { libraries: 0 };
  server.use(
    http.get("/api/libraries", () => {
      count.libraries++;
      return count.libraries === 1
        ? new HttpResponse(null, { status: 503 })
        : page([library]);
    }),
    http.get("/api/opds-credentials", () => page([])),
    http.post(
      "/api/opds-credentials",
      () => new HttpResponse(null, { status: 503 }),
    ),
  );
  renderWithProviders(<ReadingDevices />);
  expect(
    await screen.findByText("Couldn't load your libraries."),
  ).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "Retry" }));
  await prepareCredential();
  await userEvent.click(
    screen.getByRole("button", { name: "Create credential" }),
  );
  expect(
    await screen.findByText(
      "Couldn't create the credential. Check the list before trying again.",
    ),
  ).toHaveAttribute("role", "alert");
  expect(
    screen.queryByRole("textbox", { name: "OPDS password" }),
  ).not.toBeInTheDocument();
});
