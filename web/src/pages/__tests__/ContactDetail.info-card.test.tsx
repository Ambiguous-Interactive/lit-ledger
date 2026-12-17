import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import ContactDetail from "@/pages/ContactDetail";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function populatedContactResponse() {
  return {
    data: {
      id: 77,
      name: "Ada Lovelace",
      email: "ada@example.test",
      phone: "555-0100",
      address: "12 St James Square",
      notes: "Prefers annotated first editions.",
      createdAt: "2024-01-01T00:00:00Z",
    },
  };
}

describe("ContactDetail information card", () => {
  it("renders contact information through a semantic key/value list", async () => {
    server.use(
      http.get("/api/contacts/77", () =>
        HttpResponse.json(populatedContactResponse()),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/77"],
      routePath: "/contacts/:id",
    });

    const card = await screen.findByTestId("contact-info-card");
    expect(
      within(card).getByRole("heading", { name: /contact information/i }),
    ).toBeInTheDocument();

    const list = within(card).getByTestId("contact-info-list");
    expect(list.tagName).toBe("DL");
    expect(list).toHaveAttribute("aria-label", "Contact information");

    const terms = Array.from(list.querySelectorAll("dt")).map((term) =>
      term.textContent?.trim(),
    );
    const definitions = Array.from(list.querySelectorAll("dd")).map(
      (definition) => definition.textContent?.trim(),
    );

    expect(terms).toEqual(["Name", "Email", "Phone", "Address", "Notes"]);
    expect(definitions).toEqual([
      "Ada Lovelace",
      "ada@example.test",
      "555-0100",
      "12 St James Square",
      "Prefers annotated first editions.",
    ]);
    expect(list.querySelectorAll("dd")[4]).toHaveClass("text-left");
  });

  it("omits optional key/value rows when contact fields are absent", async () => {
    server.use(
      http.get("/api/contacts/78", () =>
        HttpResponse.json({
          data: {
            id: 78,
            name: "Name Only",
            createdAt: "2024-01-02T00:00:00Z",
          },
        }),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/78"],
      routePath: "/contacts/:id",
    });

    const list = await screen.findByTestId("contact-info-list");
    const terms = Array.from(list.querySelectorAll("dt")).map((term) =>
      term.textContent?.trim(),
    );
    const definitions = Array.from(list.querySelectorAll("dd")).map(
      (definition) => definition.textContent?.trim(),
    );

    expect(terms).toEqual(["Name"]);
    expect(definitions).toEqual(["Name Only"]);
  });
});
