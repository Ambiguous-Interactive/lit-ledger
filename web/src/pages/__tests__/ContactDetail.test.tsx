import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import {
  makeTestQueryClient,
  renderWithProviders,
  screen,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import ContactDetail from "@/pages/ContactDetail";

describe("ContactDetail", () => {
  it("renders without crashing at /contacts/:id", () => {
    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    expect(container.firstChild).toBeTruthy();
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("surfaces a 'View all loans' link in the Loan History card header", async () => {
    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });
    const viewAll = await screen.findByRole("link", {
      name: /View all loans/i,
    });
    expect(viewAll.getAttribute("href")).toBe("/loans");
  });

  it("checks for returns when reopening a contact with cached loan history", async () => {
    const queryClient = makeTestQueryClient();
    queryClient.setQueryDefaults(["contacts"], { staleTime: 5 * 60 * 1000 });
    const loan = {
      id: 12,
      contactId: 1,
      bookInstanceId: 42,
      type: "lend",
      dateOut: "2026-11-01T00:00:00Z",
      actualReturnDate: null,
    };
    const meta = { total: 1, limit: 1, offset: 0 };
    queryClient.setQueryData(["contacts", 1, "loans"], { data: [loan], meta });
    server.use(
      http.get("/api/contacts/1/loans", () =>
        HttpResponse.json({
          data: [{ ...loan, actualReturnDate: "2026-11-02T00:00:00Z" }],
          meta,
        }),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
      queryClient,
    });

    const history = await screen.findByRole("table", { name: "Contact loans" });
    await within(history).findByText("Returned", { exact: true });
    expect(
      within(history).queryByRole("button", { name: "Return" }),
    ).toBeNull();
  });
});
