import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import ContactDetail from "@/pages/ContactDetail";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  within,
} from "@/test/test-utils";

function contactResponse() {
  return {
    data: {
      id: 1,
      name: "Loan Contact",
      createdAt: "2024-01-01T00:00:00Z",
    },
  };
}

describe("ContactDetail loans body", () => {
  it("renders contact loans loading as a named busy status", async () => {
    let releaseLoans: () => void = () => {};
    const pendingLoans = new Promise<void>((resolve) => {
      releaseLoans = resolve;
    });

    server.use(
      http.get("/api/contacts/1", () => HttpResponse.json(contactResponse())),
      http.get("/api/contacts/1/loans", async () => {
        await pendingLoans;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });

    try {
      const loanCard = await screen.findByTestId("contact-loans-card");
      const loading = within(loanCard).getByRole("status", {
        name: /loading contact loans/i,
      });

      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute("data-testid", "contact-loans-loading");
    } finally {
      releaseLoans();
    }
  });

  it("renders empty contact loans through the shared empty state", async () => {
    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });

    const emptyCopy = await screen.findByText("No loans for this contact.");
    const loanCard = emptyCopy.closest('[data-testid="contact-loans-card"]');
    expect(loanCard).toBeInTheDocument();
    const empty = within(loanCard as HTMLElement).getByRole("status");
    expect(empty).toHaveAttribute("data-empty-state", "true");
    expect(empty).toHaveAttribute("data-compact", "true");
    expect(empty).toHaveTextContent("No loans for this contact.");
  });

  it("renders populated contact loans as a named table", async () => {
    server.use(
      http.get("/api/contacts/1", () => HttpResponse.json(contactResponse())),
      http.get("/api/contacts/1/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 40,
              bookInstanceId: 15,
              contactId: 1,
              type: "loan",
              dateOut: "2024-03-04T00:00:00Z",
              expectedReturnDate: "2024-04-04T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-03-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });

    const table = await screen.findByRole("table", { name: /contact loans/i });
    expect(table).toHaveAttribute("data-testid", "contact-loans-table");
    expect(within(table).getByRole("columnheader", { name: "Type" }));
    expect(within(table).getByText("15")).toBeInTheDocument();
    expect(within(table).getByText("Active")).toBeInTheDocument();
    expect(
      within(table).getByRole("button", { name: /return/i }),
    ).toBeInTheDocument();
  });

  it("renders return failures through the shared error banner", async () => {
    server.use(
      http.get("/api/contacts/1", () => HttpResponse.json(contactResponse())),
      http.get("/api/contacts/1/loans", () =>
        HttpResponse.json({
          data: [
            {
              id: 40,
              bookInstanceId: 15,
              contactId: 1,
              type: "loan",
              dateOut: "2024-03-04T00:00:00Z",
              expectedReturnDate: "2024-04-04T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-03-04T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.post("/api/loans/40/return", () =>
        HttpResponse.json({ error: "return failed" }, { status: 500 }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });

    const loanCard = await screen.findByTestId("contact-loans-card");
    await user.click(within(loanCard).getByRole("button", { name: /return/i }));

    const alert = await within(loanCard).findByRole("alert");
    expect(alert).toHaveTextContent(
      "Failed to mark loan as returned. Please try again.",
    );
    expect(
      alert.querySelector('[data-banner-title="true"]'),
    ).toBeInTheDocument();
  });
});
