import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Contacts from "@/pages/Contacts";
import { server } from "@/test/msw-server";
import {
  fireEvent,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function makeContact(id: number) {
  return {
    id,
    name: `Contact ${id}`,
    email: `contact-${id}@example.test`,
    createdAt: "2024-01-01T00:00:00Z",
  };
}

function expectExactText(element: HTMLElement, expected: string) {
  expect(element.textContent?.replace(/\s+/g, " ").trim()).toBe(expected);
}

describe("Contacts pagination", () => {
  it("renders pagination as a named nav and preserves page controls", async () => {
    const requests: Array<{ limit: string | null; offset: string | null }> = [];

    server.use(
      http.get("/api/contacts", ({ request }) => {
        const url = new URL(request.url);
        const rawLimit = url.searchParams.get("limit");
        const rawOffset = url.searchParams.get("offset");
        const limit = Number(rawLimit ?? "20");
        const offset = Number(rawOffset ?? "0");
        requests.push({ limit: rawLimit, offset: rawOffset });
        const pageSize = offset >= 20 ? 5 : 20;

        return HttpResponse.json({
          data: Array.from({ length: pageSize }, (_, index) =>
            makeContact(offset + index + 1),
          ),
          meta: { total: 25, limit, offset },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Contacts />);

    const pagination = await screen.findByRole("navigation", {
      name: /contacts pagination/i,
    });
    expect(pagination).toHaveAttribute("data-testid", "contacts-pagination");

    const status = within(pagination).getByRole("status");
    expect(status).toHaveAttribute("data-testid", "contacts-pagination-status");
    expectExactText(status, "Showing 1\u201320 of 25 contacts");
    expect(requests).toContainEqual({ limit: "20", offset: "0" });

    const actions = within(pagination).getByRole("group", {
      name: /contacts pagination actions/i,
    });
    const previous = within(actions).getByRole("button", { name: /previous/i });
    const next = within(actions).getByRole("button", { name: /next/i });

    expect(previous).toBeDisabled();
    expect(next).toBeEnabled();

    await user.click(next);

    await waitFor(() => {
      expect(requests).toContainEqual({ limit: "20", offset: "20" });
    });
    await waitFor(() => {
      expectExactText(
        screen.getByTestId("contacts-pagination-status"),
        "Showing 21\u201325 of 25 contacts",
      );
    });
    const updatedActions = within(
      screen.getByRole("navigation", { name: /contacts pagination/i }),
    ).getByRole("group", { name: /contacts pagination actions/i });
    expect(
      within(updatedActions).getByRole("button", { name: /previous/i }),
    ).toBeEnabled();
    expect(
      within(updatedActions).getByRole("button", { name: /next/i }),
    ).toBeDisabled();
  });

  it("keeps pagination mounted and disables controls during page fetches", async () => {
    const requests: Array<{ limit: string | null; offset: string | null }> = [];
    let releaseNextPage: () => void = () => {};
    const pendingNextPage = new Promise<void>((resolve) => {
      releaseNextPage = resolve;
    });

    server.use(
      http.get("/api/contacts", async ({ request }) => {
        const url = new URL(request.url);
        const rawLimit = url.searchParams.get("limit");
        const rawOffset = url.searchParams.get("offset");
        const limit = Number(rawLimit ?? "20");
        const offset = Number(rawOffset ?? "0");
        requests.push({ limit: rawLimit, offset: rawOffset });

        if (offset === 20) {
          await pendingNextPage;
        }

        const pageSize = offset >= 20 ? 5 : 20;
        return HttpResponse.json({
          data: Array.from({ length: pageSize }, (_, index) =>
            makeContact(offset + index + 1),
          ),
          meta: { total: 25, limit, offset },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Contacts />);

    const pagination = await screen.findByRole("navigation", {
      name: /contacts pagination/i,
    });
    await screen.findByText("Contact 1");
    const actions = within(pagination).getByRole("group", {
      name: /contacts pagination actions/i,
    });

    await user.click(within(actions).getByRole("button", { name: /next/i }));
    await waitFor(() => {
      expect(requests).toContainEqual({ limit: "20", offset: "20" });
    });

    expect(screen.getByTestId("contacts-pagination")).toHaveAttribute(
      "aria-busy",
      "true",
    );
    expectExactText(
      screen.getByTestId("contacts-pagination-status"),
      "Showing 21\u201325 of 25 contacts",
    );
    expect(screen.getByTestId("contacts-loading")).toHaveAttribute(
      "aria-busy",
      "true",
    );
    expect(screen.queryByText("Contact 1")).toBeNull();

    const loadingActions = within(
      screen.getByRole("navigation", { name: /contacts pagination/i }),
    ).getByRole("group", { name: /contacts pagination actions/i });
    expect(
      within(loadingActions).getByRole("button", { name: /previous/i }),
    ).toBeDisabled();
    expect(
      within(loadingActions).getByRole("button", { name: /next/i }),
    ).toBeDisabled();

    releaseNextPage();
    await screen.findByText("Contact 21");
  });

  it("hides pagination while filtering with trimmed search text", async () => {
    const requests: Array<{ limit: string | null; offset: string | null }> = [];

    server.use(
      http.get("/api/contacts", ({ request }) => {
        const url = new URL(request.url);
        const rawLimit = url.searchParams.get("limit");
        const rawOffset = url.searchParams.get("offset");
        const limit = Number(rawLimit ?? "20");
        const offset = Number(rawOffset ?? "0");
        requests.push({ limit: rawLimit, offset: rawOffset });

        return HttpResponse.json({
          data: Array.from({ length: 20 }, (_, index) =>
            makeContact(offset + index + 1),
          ),
          meta: { total: 25, limit, offset },
        });
      }),
    );

    renderWithProviders(<Contacts />);

    await screen.findByRole("navigation", {
      name: /contacts pagination/i,
    });

    fireEvent.change(
      screen.getByRole("searchbox", { name: /filter contacts/i }),
      { target: { value: " Contact 2 " } },
    );

    expect(
      screen.queryByRole("navigation", { name: /contacts pagination/i }),
    ).toBeNull();
    await waitFor(() => {
      expect(requests).toContainEqual({ limit: "100", offset: "0" });
    });
    expect(await screen.findByText("Contact 2")).toBeInTheDocument();
  });
});
