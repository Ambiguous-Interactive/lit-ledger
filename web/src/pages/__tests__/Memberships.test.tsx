import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import Memberships from "@/pages/Memberships";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  within,
} from "@/test/test-utils";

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

    await user.selectOptions(
      await screen.findByRole("combobox", {
        name: "Role for Robin Reader (user 45)",
      }),
      "contributor",
    );
    await user.click(
      screen.getByRole("button", {
        name: "Save role for Robin Reader (user 45)",
      }),
    );

    expect(upserts).toEqual([
      { libraryId: 7, userId: 45, role: "contributor" },
    ]);
  });
});
