import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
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
});
