import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import Memberships from "@/pages/Memberships";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function deferred<T>() {
  let resolve!: (value?: T | PromiseLike<T>) => void;
  const promise = new Promise<T>((innerResolve) => {
    resolve = (value) => innerResolve(value as T);
  });
  return { promise, resolve };
}

describe("Memberships", () => {
  it("renders library memberships inside the production page shell", async () => {
    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              description: "Main branch",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", ({ request }) => {
        expect(new URL(request.url).searchParams.get("libraryId")).toBe("7");
        return HttpResponse.json({
          data: [
            {
              libraryId: 7,
              userId: 44,
              role: "library_admin",
              grantedByUserId: 1,
              userDisplayName: "Ada Admin",
              userEmail: "ada@example.test",
              userStatus: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-02T00:00:00Z",
            },
            {
              libraryId: 7,
              userId: 45,
              role: "reader",
              userDisplayName: "Robin Reader",
              userStatus: "disabled",
              createdAt: "2026-01-03T00:00:00Z",
              updatedAt: "2026-01-04T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        });
      }),
    );

    const { container } = renderWithProviders(<Memberships />);

    const shell = await screen.findByTestId("memberships-root");
    expect(shell).toHaveAttribute("data-page-shell", "memberships");
    const header = container.querySelector('[data-page-header="memberships"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);
    expect(headerScope.getByText("Library admin")).toHaveClass("ll-eyebrow");
    expect(
      headerScope.getByRole("heading", { name: "Memberships" }),
    ).toHaveClass("ll-serif");

    expect(
      await screen.findByRole("combobox", { name: "Managed library" }),
    ).toHaveValue("7");

    const table = await screen.findByRole("table", {
      name: "Memberships for Central Library",
    });
    expect(table).toHaveAttribute("data-testid", "memberships-table");
    expect(within(table).getByText("Ada Admin")).toBeInTheDocument();
    expect(within(table).getByText("ada@example.test")).toBeInTheDocument();
    expect(within(table).getAllByText("Library admin").length).toBeGreaterThan(
      0,
    );
    expect(within(table).getByText("Robin Reader")).toBeInTheDocument();
    expect(within(table).getByText("Disabled")).toBeInTheDocument();
  });

  it("saves membership role changes for the selected library", async () => {
    const user = userEvent.setup();
    const upserts: unknown[] = [];

    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [
            {
              libraryId: 7,
              userId: 45,
              role: "reader",
              userDisplayName: "Robin Reader",
              userStatus: "active",
              createdAt: "2026-01-03T00:00:00Z",
              updatedAt: "2026-01-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.put("/api/library-memberships", async ({ request }) => {
        const body = await request.json();
        upserts.push(body);
        return HttpResponse.json({
          data: {
            libraryId: 7,
            userId: 45,
            role: "contributor",
            userDisplayName: "Robin Reader",
            userStatus: "active",
            createdAt: "2026-01-03T00:00:00Z",
            updatedAt: "2026-01-05T00:00:00Z",
          },
        });
      }),
    );

    renderWithProviders(<Memberships />);

    const table = await screen.findByRole(
      "table",
      {
        name: "Memberships for Central Library",
      },
      { timeout: 10_000 },
    );
    await user.selectOptions(
      within(table).getByRole("combobox", {
        name: "Role for Robin Reader (user 45)",
      }),
      "contributor",
    );
    await user.click(
      within(table).getByRole("button", {
        name: "Save role for Robin Reader (user 45)",
      }),
    );

    await waitFor(() => {
      expect(upserts).toEqual([
        { libraryId: 7, userId: 45, role: "contributor" },
      ]);
    });
  });

  it("clears unsaved role drafts when switching managed libraries", async () => {
    const user = userEvent.setup();

    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            {
              id: 8,
              name: "East Branch",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", ({ request }) => {
        const libraryId = new URL(request.url).searchParams.get("libraryId");
        return HttpResponse.json({
          data: [
            {
              libraryId: Number(libraryId),
              userId: 45,
              role: "reader",
              userDisplayName: "Shared User",
              userStatus: "active",
              createdAt: "2026-01-03T00:00:00Z",
              updatedAt: "2026-01-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Memberships />);

    await user.type(
      await screen.findByLabelText(/Email/),
      "pending@example.test",
    );
    await user.selectOptions(
      await screen.findByRole("combobox", {
        name: "Role for Shared User (user 45)",
      }),
      "contributor",
    );

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Managed library" }),
      "8",
    );

    await screen.findByRole("table", { name: "Memberships for East Branch" });
    expect(
      screen.getByRole("combobox", {
        name: "Role for Shared User (user 45)",
      }),
    ).toHaveValue("reader");
    expect(screen.getByLabelText(/Email/)).toHaveValue("");
    expect(
      screen.getByRole("button", {
        name: "Save role for Shared User (user 45)",
      }),
    ).toBeDisabled();
  });

  it("creates a library invitation and shows the one-time token", async () => {
    const user = userEvent.setup();
    const invites: unknown[] = [];

    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.post("/api/auth/invitations", async ({ request }) => {
        const body = await request.json();
        invites.push(body);
        return HttpResponse.json(
          {
            data: {
              id: 91,
              targetEmail: "reader@example.test",
              libraryScope: "library:7",
              role: "contributor",
              invitationToken: "invite-token-91",
              expiresAt: "2026-02-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<Memberships />);

    const invitePanel = await screen.findByTestId("membership-invite-panel");
    await user.type(
      within(invitePanel).getByLabelText(/Email/),
      "reader@example.test",
    );
    await user.selectOptions(
      within(invitePanel).getByRole("combobox", { name: "Role" }),
      "contributor",
    );
    await user.click(
      within(invitePanel).getByRole("button", { name: "Create" }),
    );

    expect(await screen.findByLabelText("Invitation token")).toHaveValue(
      "invite-token-91",
    );
    await waitFor(() => {
      expect(invites).toEqual([
        {
          targetEmail: "reader@example.test",
          libraryScope: "library:7",
          role: "contributor",
        },
      ]);
    });
  });

  it("keeps library selection fixed while an invitation request is pending", async () => {
    const user = userEvent.setup();
    const inviteResponse = deferred<void>();

    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            {
              id: 8,
              name: "East Branch",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.post("/api/auth/invitations", async () => {
        await inviteResponse.promise;
        return HttpResponse.json(
          {
            data: {
              id: 91,
              targetEmail: "reader@example.test",
              libraryScope: "library:7",
              role: "reader",
              invitationToken: "invite-token-91",
              expiresAt: "2026-02-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<Memberships />);

    const librarySelect = await screen.findByRole("combobox", {
      name: "Managed library",
    });
    const invitePanel = await screen.findByTestId("membership-invite-panel");
    await user.type(
      within(invitePanel).getByLabelText(/Email/),
      "reader@example.test",
    );
    await user.click(
      within(invitePanel).getByRole("button", { name: "Create" }),
    );

    await waitFor(() => {
      expect(librarySelect).toBeDisabled();
    });

    inviteResponse.resolve();
    expect(await screen.findByLabelText("Invitation token")).toHaveValue(
      "invite-token-91",
    );
    expect(librarySelect).toBeEnabled();
  });

  it("hides membership administration controls for reader-only libraries", async () => {
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            user: {
              id: 5,
              displayName: "Reader User",
              email: "reader@example.test",
              status: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            session: {
              id: 50,
              userId: 5,
              expiresAt: "2099-01-01T00:00:00Z",
              absoluteExpiresAt: "2099-06-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            instanceAdmin: false,
            libraryRoles: { "7": "reader" },
          },
        }),
      ),
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Memberships />);

    expect(
      await screen.findByText("No membership administration"),
    ).toBeVisible();
    expect(
      screen.queryByTestId("membership-add-existing-panel"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("membership-invite-panel"),
    ).not.toBeInTheDocument();
  });

  it("adds an existing user for a library-admin principal", async () => {
    const user = userEvent.setup();
    const upserts: unknown[] = [];

    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            user: {
              id: 3,
              displayName: "Lib Admin",
              email: "admin@example.test",
              status: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            session: {
              id: 30,
              userId: 3,
              expiresAt: "2099-01-01T00:00:00Z",
              absoluteExpiresAt: "2099-06-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            instanceAdmin: false,
            libraryRoles: { "7": "library_admin" },
          },
        }),
      ),
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.put("/api/library-memberships", async ({ request }) => {
        const body = await request.json();
        upserts.push(body);
        return HttpResponse.json({
          data: {
            libraryId: 7,
            userId: 46,
            role: "reader",
            userDisplayName: "Existing Reader",
            userStatus: "active",
            createdAt: "2026-01-03T00:00:00Z",
            updatedAt: "2026-01-05T00:00:00Z",
          },
        });
      }),
    );

    renderWithProviders(<Memberships />);

    const addPanel = await screen.findByTestId("membership-add-existing-panel");
    expect(await screen.findByTestId("membership-invite-panel")).toBeVisible();
    await user.type(within(addPanel).getByLabelText(/User ID/), "46");
    await user.selectOptions(
      within(addPanel).getByRole("combobox", { name: "Role" }),
      "reader",
    );
    await user.click(within(addPanel).getByRole("button", { name: "Add" }));

    await waitFor(() => {
      expect(upserts).toEqual([{ libraryId: 7, userId: 46, role: "reader" }]);
    });
  });

  it("creates a library invitation for a library-admin principal", async () => {
    const user = userEvent.setup();
    const invites: unknown[] = [];

    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            user: {
              id: 3,
              displayName: "Lib Admin",
              email: "admin@example.test",
              status: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            session: {
              id: 30,
              userId: 3,
              expiresAt: "2099-01-01T00:00:00Z",
              absoluteExpiresAt: "2099-06-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            instanceAdmin: false,
            libraryRoles: { "7": "library_admin" },
          },
        }),
      ),
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.post("/api/auth/invitations", async ({ request }) => {
        const body = await request.json();
        invites.push(body);
        return HttpResponse.json(
          {
            data: {
              id: 92,
              targetEmail: "reader@example.test",
              libraryScope: "library:7",
              role: "reader",
              invitationToken: "invite-token-92",
              expiresAt: "2026-02-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<Memberships />);

    const invitePanel = await screen.findByTestId("membership-invite-panel");
    await user.type(
      within(invitePanel).getByLabelText(/Email/),
      "reader@example.test",
    );
    await user.click(
      within(invitePanel).getByRole("button", { name: "Create" }),
    );

    expect(await screen.findByLabelText("Invitation token")).toHaveValue(
      "invite-token-92",
    );
    await waitFor(() => {
      expect(invites).toEqual([
        {
          targetEmail: "reader@example.test",
          libraryScope: "library:7",
          role: "reader",
        },
      ]);
    });
  });

  it("shows an add-existing-user error when the backend rejects the user", async () => {
    const user = userEvent.setup();

    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/library-memberships", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
      http.put("/api/library-memberships", () =>
        HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        ),
      ),
    );

    renderWithProviders(<Memberships />);

    const addPanel = await screen.findByTestId("membership-add-existing-panel");
    await user.type(within(addPanel).getByLabelText(/User ID/), "404");
    await user.click(within(addPanel).getByRole("button", { name: "Add" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "404: not found",
    );
  });
});
