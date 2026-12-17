import { describe, expect, it } from "vitest";

import Loans from "@/pages/Loans";
import { renderWithProviders, screen, within } from "@/test/test-utils";

describe("Loans page shell", () => {
  it("renders active loans inside the production page shell", async () => {
    const { container } = renderWithProviders(<Loans />);

    const shell = await screen.findByTestId("loans-root");
    expect(shell).toHaveAttribute("data-page-shell", "loans");
    const header = container.querySelector('[data-page-header="loans"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Loan tracking")).toHaveClass("ll-eyebrow");
    const heading = headerScope.getByRole("heading", { name: "Active Loans" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading).not.toHaveClass("text-3xl");
    expect(
      await headerScope.findByText(
        "0 active loans. Returned loans can be viewed on individual contact pages.",
      ),
    ).toBeInTheDocument();
  });
});
