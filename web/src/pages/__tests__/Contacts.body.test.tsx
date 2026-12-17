import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Contacts from "@/pages/Contacts";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  typeInto,
  userEvent,
  within,
} from "@/test/test-utils";

function contactsResponse() {
  return {
    data: [
      {
        id: 1,
        name: "Ada Lovelace",
        email: "ada@example.test",
        phone: "555-0100",
        notes: "Analytical engine collaborator",
        createdAt: "2024-01-01T00:00:00Z",
      },
      {
        id: 2,
        name: "Grace Hopper",
        email: "grace@example.test",
        createdAt: "2024-01-02T00:00:00Z",
      },
      {
        id: 3,
        name: "Katherine Johnson",
        phone: "555-0100-EXT-12345678901234567890",
        createdAt: "2024-01-03T00:00:00Z",
      },
      {
        id: 4,
        name: "No Detail Contact",
        createdAt: "2024-01-04T00:00:00Z",
      },
    ],
    meta: { total: 4, limit: 20, offset: 0 },
  };
}

describe("Contacts body", () => {
  it("renders contacts loading as a named busy status", async () => {
    let releaseContacts: () => void = () => {};
    const pendingContacts = new Promise<void>((resolve) => {
      releaseContacts = resolve;
    });

    server.use(
      http.get("/api/contacts", async () => {
        await pendingContacts;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Contacts />);

    try {
      const body = await screen.findByTestId("contacts-body");
      const loading = within(body).getByRole("status", {
        name: /loading contacts/i,
      });

      expect(loading).toHaveAttribute("aria-busy", "true");
      expect(loading).toHaveAttribute("data-testid", "contacts-loading");
    } finally {
      releaseContacts();
    }
  });

  it("renders empty contacts through the shared empty state inside the body", async () => {
    renderWithProviders(<Contacts />);

    const emptyCopy = await screen.findByText("No contacts yet");
    const body = emptyCopy.closest('[data-testid="contacts-body"]');
    expect(body).toBeInTheDocument();
    const empty = within(body as HTMLElement).getByRole("status");

    expect(empty).toHaveAttribute("data-empty-state", "true");
    expect(empty).toHaveTextContent("No contacts yet");
  });

  it("renders the contacts filter as a named search form field", async () => {
    renderWithProviders(<Contacts />);

    const searchForm = await screen.findByRole("search", {
      name: /filter contacts/i,
    });
    expect(searchForm).toHaveAttribute("data-testid", "contacts-filter-form");
    expect(
      searchForm.querySelector('[data-form-field="contacts-filter"]'),
    ).toBeInTheDocument();

    const searchBox = within(searchForm).getByRole("searchbox", {
      name: /filter contacts/i,
    });
    expect(searchBox).toHaveAttribute("id", "contacts-filter");
    expect(searchBox).toHaveAttribute(
      "placeholder",
      "Filter contacts by name...",
    );
  });

  it("renders and filters contacts in a named grid", async () => {
    server.use(
      http.get("/api/contacts", () => HttpResponse.json(contactsResponse())),
    );

    renderWithProviders(<Contacts />);

    const grid = await screen.findByRole("list", { name: /contacts/i });
    expect(grid).toHaveAttribute("data-testid", "contacts-grid");
    expect(within(grid).getAllByRole("listitem")).toHaveLength(4);
    expect(within(grid).getByText("Ada Lovelace")).toBeInTheDocument();
    expect(
      within(grid).getByRole("link", { name: /view details for ada/i }),
    ).toHaveAttribute("href", "/contacts/1");

    const user = userEvent.setup();
    await typeInto(
      user,
      screen.getByPlaceholderText("Filter contacts by name..."),
      "grace",
    );

    expect(within(grid).queryByText("Ada Lovelace")).not.toBeInTheDocument();
    expect(within(grid).getByText("Grace Hopper")).toBeInTheDocument();
  });

  it("renders contact card details through shared key/value lists", async () => {
    server.use(
      http.get("/api/contacts", () => HttpResponse.json(contactsResponse())),
    );

    renderWithProviders(<Contacts />);

    const grid = await screen.findByRole("list", { name: /contacts/i });
    const adaCard = within(grid)
      .getByText("Ada Lovelace")
      .closest('[role="listitem"]');
    expect(adaCard).toBeInTheDocument();

    const adaDetails = (adaCard as HTMLElement).querySelector(
      '[data-testid="contact-card-details-1"]',
    );
    expect(adaDetails).toBeInTheDocument();
    expect((adaDetails as HTMLElement).tagName).toBe("DL");
    expect(adaDetails).toHaveAttribute(
      "aria-label",
      "Ada Lovelace contact details",
    );
    expect(within(adaDetails as HTMLElement).getByText("Email"));
    expect(within(adaDetails as HTMLElement).getByText("Phone"));
    expect(within(adaDetails as HTMLElement).getByText("Notes"));
    expect(within(adaDetails as HTMLElement).getByText("ada@example.test"));
    expect(within(adaDetails as HTMLElement).getByText("555-0100"));
    expect(
      within(adaDetails as HTMLElement).getByText(
        "Analytical engine collaborator",
      ),
    );

    const graceCard = within(grid)
      .getByText("Grace Hopper")
      .closest('[role="listitem"]');
    expect(graceCard).toBeInTheDocument();
    const graceDetails = (graceCard as HTMLElement).querySelector(
      '[data-testid="contact-card-details-2"]',
    );
    expect(graceDetails).toHaveAttribute(
      "aria-label",
      "Grace Hopper contact details",
    );
    expect(within(graceDetails as HTMLElement).getByText("Email"));
    expect(
      within(graceDetails as HTMLElement).queryByText("Phone"),
    ).not.toBeInTheDocument();
    expect(
      within(graceDetails as HTMLElement).queryByText("Notes"),
    ).not.toBeInTheDocument();

    const katherineCard = within(grid)
      .getByText("Katherine Johnson")
      .closest('[role="listitem"]');
    expect(katherineCard).toBeInTheDocument();
    const katherineDetails = (katherineCard as HTMLElement).querySelector(
      '[data-testid="contact-card-details-3"]',
    );
    const longPhone = "555-0100-EXT-12345678901234567890";
    const phoneValue = within(katherineDetails as HTMLElement).getByText(
      longPhone,
    );
    expect(phoneValue).toHaveClass("truncate");
    expect(phoneValue).toHaveAttribute("title", longPhone);

    const noDetailCard = within(grid)
      .getByText("No Detail Contact")
      .closest('[role="listitem"]');
    expect(noDetailCard).toBeInTheDocument();
    expect(
      (noDetailCard as HTMLElement).querySelector(
        '[data-testid="contact-card-details-4"]',
      ),
    ).toBeNull();
  });

  it("renders filtered empty contacts through the shared empty state", async () => {
    server.use(
      http.get("/api/contacts", () => HttpResponse.json(contactsResponse())),
    );

    renderWithProviders(<Contacts />);
    await screen.findByText("Ada Lovelace");

    const user = userEvent.setup();
    await typeInto(
      user,
      screen.getByPlaceholderText("Filter contacts by name..."),
      "nobody",
    );

    const emptyCopy = await screen.findByText("No contacts match your search");
    const body = emptyCopy.closest('[data-testid="contacts-body"]');
    expect(body).toBeInTheDocument();
    const empty = within(body as HTMLElement).getByRole("status");
    expect(empty).toHaveAttribute("data-empty-state", "true");
  });
});
