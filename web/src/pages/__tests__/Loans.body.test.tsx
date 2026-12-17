import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Loans from "@/pages/Loans";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  within,
} from "@/test/test-utils";

describe("Loans body", () => {
  it("renders active loans loading as a named busy status", async () => {
    let releaseLoans: () => void = () => {};
    const pendingLoans = new Promise<void>((resolve) => {
      releaseLoans = resolve;
    });

    server.use(
      http.get("/api/loans", async () => {
        await pendingLoans;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Loans />);

    try {
      const body = await screen.findByTestId("loans-body");
      const loading = within(body).getByRole("status", {
        name: /loading active loans/i,
      });

      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute("data-testid", "loans-loading");
    } finally {
      releaseLoans();
    }
  });

  it("renders empty active loans through the shared empty state", async () => {
    renderWithProviders(<Loans />);

    const emptyCopy = await screen.findByText("No active loans");
    const body = emptyCopy.closest('[data-testid="loans-body"]');
    expect(body).toBeInTheDocument();
    const empty = within(body as HTMLElement).getByRole("status");

    expect(empty).toHaveAttribute("data-empty-state", "true");
    expect(empty).toHaveTextContent("No active loans");
  });

  it("renders populated active loans as a named table", async () => {
    server.use(
      http.get("/api/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 50,
              bookInstanceId: 22,
              contactId: 7,
              type: "loan",
              dateOut: "2024-03-04T00:00:00Z",
              expectedReturnDate: "2099-04-04T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-03-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Loans />);

    const table = await screen.findByRole("table", { name: /active loans/i });
    expect(table).toHaveAttribute("data-testid", "loans-table");
    expect(within(table).getByRole("columnheader", { name: "Type" }));
    expect(within(table).getByText("#22")).toBeInTheDocument();
    expect(
      within(table).getByRole("link", { name: /contact #7/i }),
    ).toHaveAttribute("href", "/contacts/7");
    expect(within(table).getByText("Active")).toBeInTheDocument();
    expect(
      within(table).getByRole("button", { name: /mark returned/i }),
    ).toBeInTheDocument();
  });

  it("renders return failures through the shared error banner", async () => {
    server.use(
      http.get("/api/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 50,
              bookInstanceId: 22,
              contactId: 7,
              type: "loan",
              dateOut: "2024-03-04T00:00:00Z",
              expectedReturnDate: "2099-04-04T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-03-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.post("/api/loans/50/return", () =>
        HttpResponse.json({ error: "return failed" }, { status: 500 }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<Loans />);

    const table = await screen.findByRole("table", { name: /active loans/i });
    await user.click(
      within(table).getByRole("button", { name: /mark returned/i }),
    );

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(
      "Failed to mark loan as returned. Please try again.",
    );
    expect(
      alert.querySelector('[data-banner-title="true"]'),
    ).toBeInTheDocument();
  });
});
