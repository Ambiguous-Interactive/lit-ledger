import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import ContactDetail from "@/pages/ContactDetail";
import { server } from "@/test/msw-server";
import {
  fireEvent,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function renderContactDetail(contactId = 42) {
  return renderWithProviders(<ContactDetail />, {
    initialEntries: [`/contacts/${contactId}`],
    routePath: "/contacts/:id",
  });
}

function getHeaderEditButton() {
  const root = screen.getByTestId("contact-detail-root");
  const header = root.querySelector('[data-page-header="contact-detail"]');
  expect(header).toBeInTheDocument();
  return within(header as HTMLElement).getByRole("button", { name: /edit/i });
}

describe("ContactDetail edit dialog", () => {
  it("renders edit-contact controls through shared form fields", async () => {
    server.use(
      http.get("/api/contacts/42", () =>
        HttpResponse.json({
          data: {
            id: 42,
            name: "Ada Lovelace",
            email: "ada@example.test",
            phone: "555-0100",
            address: "London",
            notes: "Annotated notes",
            createdAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
    );

    const user = userEvent.setup();
    renderContactDetail();

    await screen.findByRole("heading", { name: "Ada Lovelace" });
    await user.click(getHeaderEditButton());

    const dialog = await screen.findByRole("dialog", {
      name: /edit contact/i,
    });
    for (const fieldId of [
      "contact-edit-name",
      "contact-edit-email",
      "contact-edit-phone",
      "contact-edit-address",
      "contact-edit-notes",
    ]) {
      expect(
        dialog.querySelector(`[data-form-field="${fieldId}"]`),
      ).toBeInTheDocument();
    }

    expect(within(dialog).getByLabelText(/name/i)).toHaveAttribute(
      "id",
      "contact-edit-name",
    );
    expect(within(dialog).getByLabelText(/name/i)).toBeRequired();
    expect(within(dialog).getByText("required")).toHaveClass("sr-only");
    expect(within(dialog).getByLabelText("Email")).toHaveAttribute(
      "id",
      "contact-edit-email",
    );
    expect(within(dialog).getByLabelText("Phone")).toHaveAttribute(
      "id",
      "contact-edit-phone",
    );
    expect(within(dialog).getByLabelText("Address")).toHaveAttribute(
      "id",
      "contact-edit-address",
    );
    expect(within(dialog).getByLabelText("Notes")).toHaveAttribute(
      "id",
      "contact-edit-notes",
    );
    expect(within(dialog).getByLabelText(/name/i)).toHaveValue("Ada Lovelace");
    expect(within(dialog).getByLabelText("Email")).toHaveValue(
      "ada@example.test",
    );
    expect(within(dialog).getByLabelText("Phone")).toHaveValue("555-0100");
    expect(within(dialog).getByLabelText("Address")).toHaveValue("London");
    expect(within(dialog).getByLabelText("Notes")).toHaveValue(
      "Annotated notes",
    );
  });

  it("renders update failures through the shared error banner", async () => {
    server.use(
      http.put("/api/contacts/42", () =>
        HttpResponse.json({ error: "update failed" }, { status: 500 }),
      ),
    );

    const user = userEvent.setup();
    renderContactDetail();

    await screen.findByRole("heading", { name: "Sample Contact" });
    await user.click(getHeaderEditButton());
    const dialog = await screen.findByRole("dialog", {
      name: /edit contact/i,
    });

    await user.click(
      within(dialog).getByRole("button", { name: "Save Changes" }),
    );

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent(
      "Failed to update contact. Please try again.",
    );
    expect(
      alert.querySelector('[data-banner-title="true"]'),
    ).toBeInTheDocument();
  });

  it("submits current values and pre-fills from the refreshed contact", async () => {
    let updatedContact = {
      id: 42,
      name: "Ada Lovelace",
      email: "ada@example.test",
      phone: "555-0100",
      address: "London",
      notes: "Annotated notes",
      createdAt: "2024-01-01T00:00:00Z",
    };
    let submittedContact: unknown;

    server.use(
      http.get("/api/contacts/42", () =>
        HttpResponse.json({ data: updatedContact }),
      ),
      http.put("/api/contacts/42", async ({ request }) => {
        submittedContact = await request.json();
        updatedContact = {
          ...updatedContact,
          ...(submittedContact as typeof updatedContact),
        };
        return HttpResponse.json({ data: updatedContact });
      }),
    );

    const user = userEvent.setup();
    renderContactDetail();

    await screen.findByRole("heading", { name: "Ada Lovelace" });
    await user.click(getHeaderEditButton());
    const dialog = await screen.findByRole("dialog", {
      name: /edit contact/i,
    });

    fireEvent.change(within(dialog).getByLabelText(/name/i), {
      target: { value: "Grace Hopper" },
    });
    fireEvent.change(within(dialog).getByLabelText("Email"), {
      target: { value: "grace@example.test" },
    });
    fireEvent.change(within(dialog).getByLabelText("Phone"), {
      target: { value: "555-0199" },
    });
    fireEvent.change(within(dialog).getByLabelText("Address"), {
      target: { value: "Arlington" },
    });
    fireEvent.change(within(dialog).getByLabelText("Notes"), {
      target: { value: "Compiler pioneer" },
    });

    await user.click(
      within(dialog).getByRole("button", { name: "Save Changes" }),
    );

    await waitFor(() => {
      expect(submittedContact).toEqual({
        name: "Grace Hopper",
        email: "grace@example.test",
        phone: "555-0199",
        address: "Arlington",
        notes: "Compiler pioneer",
      });
    });
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: /edit contact/i }),
      ).toBeNull();
    });

    await screen.findByRole("heading", { name: "Grace Hopper" });
    await user.click(getHeaderEditButton());
    const reopenedDialog = await screen.findByRole("dialog", {
      name: /edit contact/i,
    });

    expect(within(reopenedDialog).getByLabelText(/name/i)).toHaveValue(
      "Grace Hopper",
    );
    expect(within(reopenedDialog).getByLabelText("Email")).toHaveValue(
      "grace@example.test",
    );
    expect(within(reopenedDialog).getByLabelText("Phone")).toHaveValue(
      "555-0199",
    );
    expect(within(reopenedDialog).getByLabelText("Address")).toHaveValue(
      "Arlington",
    );
    expect(within(reopenedDialog).getByLabelText("Notes")).toHaveValue(
      "Compiler pioneer",
    );
  });
});
