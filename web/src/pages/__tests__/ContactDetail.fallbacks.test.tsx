import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import ContactDetail from "@/pages/ContactDetail";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, within } from "@/test/test-utils";

function contactResponse(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      id: 1,
      name: "Fallback Contact",
      createdAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

function expectShellBackAction(shell: HTMLElement) {
  expect(shell).toHaveAttribute("data-page-shell", "contact-detail");
  expect(
    shell.querySelector('[data-page-header="contact-detail"]'),
  ).toBeInTheDocument();
  const actions = shell.querySelector('[data-page-actions="true"]');
  expect(actions).toBeInTheDocument();
  expect(
    within(actions as HTMLElement).getByRole("link", {
      name: /back to contacts/i,
    }),
  ).toHaveAttribute("href", "/contacts");
}

describe("ContactDetail fallback states", () => {
  it("renders the loading skeleton inside the production page shell", async () => {
    let releaseContact: () => void = () => {};
    const pendingContact = new Promise<void>((resolve) => {
      releaseContact = resolve;
    });
    server.use(
      http.get("/api/contacts/101", async () => {
        await pendingContact;
        return HttpResponse.json(contactResponse({ id: 101 }));
      }),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/101"],
      routePath: "/contacts/:id",
    });

    try {
      const shell = await screen.findByTestId("contact-detail-root");
      expectShellBackAction(shell);
      expect(
        screen.getByRole("heading", { name: /loading contact/i }),
      ).toHaveClass("ll-serif");
      const loadingSkeleton = screen.getByTestId(
        "contact-detail-loading-skeleton",
      );
      expect(loadingSkeleton).toHaveAttribute("aria-busy", "true");
      expect(
        loadingSkeleton.querySelectorAll(".animate-pulse").length,
      ).toBeGreaterThan(0);
    } finally {
      releaseContact();
    }
  });

  it("renders load errors inside the production page shell", async () => {
    server.use(
      http.get("/api/contacts/102", () =>
        HttpResponse.json(
          { error: { code: 500, message: "Contact load failed" } },
          { status: 500 },
        ),
      ),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/102"],
      routePath: "/contacts/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /contact unavailable/i,
    });
    const shell = screen.getByTestId("contact-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(
      screen.getByText("Couldn't load contact details."),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /retry/i })).toBeInTheDocument();
  });

  it("renders invalid contact IDs inside the production page shell", async () => {
    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/not-a-number"],
      routePath: "/contacts/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /contact not found/i,
    });
    const shell = screen.getByTestId("contact-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(screen.getByText("Contact not found.")).toBeInTheDocument();
  });

  it("renders missing contact payloads inside the production page shell", async () => {
    server.use(
      http.get("/api/contacts/103", () => HttpResponse.json({ data: null })),
    );

    renderWithProviders(<ContactDetail />, {
      initialEntries: ["/contacts/103"],
      routePath: "/contacts/:id",
    });

    const heading = await screen.findByRole("heading", {
      name: /contact not found/i,
    });
    const shell = screen.getByTestId("contact-detail-root");
    expectShellBackAction(shell);
    expect(heading).toHaveClass("ll-serif");
    expect(screen.getByText("Contact not found.")).toBeInTheDocument();
  });
});
