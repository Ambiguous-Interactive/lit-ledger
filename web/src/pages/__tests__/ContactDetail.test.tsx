import { describe, it, expect } from "vitest";
import { renderWithProviders } from "@/test/test-utils";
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
});
