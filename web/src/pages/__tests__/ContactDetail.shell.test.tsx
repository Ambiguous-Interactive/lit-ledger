import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import ContactDetail from "@/pages/ContactDetail";
import { renderWithProviders, screen, within } from "@/test/test-utils";
import { server } from "@/test/msw-server";

describe("ContactDetail page shell", () => {
  it("renders the loaded contact inside the production page shell", async () => {
    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/1"],
      routePath: "/contacts/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: "Sample Contact",
    });
    const shell = screen.getByTestId("contact-detail-root");
    expect(shell).toHaveAttribute("data-page-shell", "contact-detail");
    const header = container.querySelector(
      '[data-page-header="contact-detail"]',
    );
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Contact detail")).toHaveClass("ll-eyebrow");
    expect(headerScope.getByRole("heading", { name: "Sample Contact" })).toBe(
      heading,
    );
    expect(heading).toHaveClass("ll-serif");
    expect(heading).not.toHaveClass("text-3xl");
    expect(
      headerScope.getByRole("link", { name: /back to contacts/i }),
    ).toHaveAttribute("href", "/contacts");
    expect(headerScope.getByRole("button", { name: /edit/i })).toBeInTheDocument();
  });

  it("keeps contact email and phone in the page-shell description", async () => {
    server.use(
      http.get("/api/contacts/42", () =>
        HttpResponse.json({
          data: {
            id: 42,
            name: "Ada Lovelace",
            email: "ada@example.test",
            phone: "555-0100",
            createdAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
    );

    const { container } = renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/42"],
      routePath: "/contacts/:id",
    });

    await screen.findByRole("heading", { name: "Ada Lovelace" });
    const header = container.querySelector(
      '[data-page-header="contact-detail"]',
    );
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(await headerScope.findByText("ada@example.test")).toBeInTheDocument();
    expect(headerScope.getByText("555-0100")).toBeInTheDocument();
  });
});
