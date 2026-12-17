import { describe, expect, it } from "vitest";

import Contacts from "@/pages/Contacts";
import { renderWithProviders, screen, within } from "@/test/test-utils";

describe("Contacts page shell", () => {
  it("renders contacts inside the production page shell", async () => {
    const { container } = renderWithProviders(<Contacts />);

    const shell = await screen.findByTestId("contacts-root");
    expect(shell).toHaveAttribute("data-page-shell", "contacts");
    const header = container.querySelector('[data-page-header="contacts"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Contact management")).toHaveClass(
      "ll-eyebrow",
    );
    const heading = headerScope.getByRole("heading", { name: "Contacts" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading).not.toHaveClass("text-3xl");
    expect(
      headerScope.getByRole("button", { name: /add contact/i }),
    ).toBeInTheDocument();
  });
});
