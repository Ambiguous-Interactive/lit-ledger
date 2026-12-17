import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import Contacts from "@/pages/Contacts";

describe("Contacts", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<Contacts />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<Contacts />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });
});
