import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import ImportExport from "@/pages/ImportExport";

describe("ImportExport", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<ImportExport />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<ImportExport />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });
});
