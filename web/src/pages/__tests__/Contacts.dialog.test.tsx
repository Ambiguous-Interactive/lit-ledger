import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Contacts from "@/pages/Contacts";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  fireEvent,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

function getHeaderAddContactButton() {
  const root = screen.getByTestId("contacts-root");
  const header = root.querySelector('[data-page-header="contacts"]');
  expect(header).toBeInTheDocument();
  return within(header as HTMLElement).getByRole("button", {
    name: /add contact/i,
  });
}

describe("Contacts add-contact dialog", () => {
  it("renders add-contact controls through shared form fields", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Contacts />);

    await user.click(getHeaderAddContactButton());

    const dialog = await screen.findByRole("dialog", { name: /add contact/i });
    for (const fieldId of [
      "contact-name",
      "contact-email",
      "contact-phone",
      "contact-address",
      "contact-notes",
    ]) {
      expect(
        dialog.querySelector(`[data-form-field="${fieldId}"]`),
      ).toBeInTheDocument();
    }

    expect(within(dialog).getByLabelText(/name/i)).toHaveAttribute(
      "id",
      "contact-name",
    );
    expect(within(dialog).getByLabelText(/name/i)).toBeRequired();
    expect(within(dialog).getByText("required")).toHaveClass("sr-only");
    expect(within(dialog).getByLabelText("Email")).toHaveAttribute(
      "id",
      "contact-email",
    );
    expect(within(dialog).getByLabelText("Phone")).toHaveAttribute(
      "id",
      "contact-phone",
    );
    expect(within(dialog).getByLabelText("Address")).toHaveAttribute(
      "id",
      "contact-address",
    );
    expect(within(dialog).getByLabelText("Notes")).toHaveAttribute(
      "id",
      "contact-notes",
    );
  });

  it("renders create failures through the shared error banner", async () => {
    server.use(
      http.post("/api/contacts", () =>
        HttpResponse.json({ error: "create failed" }, { status: 500 }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<Contacts />);

    await user.click(getHeaderAddContactButton());
    const dialog = await screen.findByRole("dialog", { name: /add contact/i });
    fireEvent.change(within(dialog).getByLabelText(/name/i), {
      target: { value: "Ada" },
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Add Contact" }),
    );

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent(
      "Failed to create contact. Please try again.",
    );
    expect(
      alert.querySelector('[data-banner-title="true"]'),
    ).toBeInTheDocument();
  });

  it("submits current values and resets after successful create", async () => {
    let postedContact: unknown;
    server.use(
      http.post("/api/contacts", async ({ request }) => {
        postedContact = await request.json();
        return HttpResponse.json({
          data: {
            id: 99,
            name: "Ada",
            createdAt: "2024-01-01T00:00:00Z",
          },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Contacts />);

    await user.click(getHeaderAddContactButton());
    const dialog = await screen.findByRole("dialog", { name: /add contact/i });
    fireEvent.change(within(dialog).getByLabelText(/name/i), {
      target: { value: "Ada" },
    });
    fireEvent.change(within(dialog).getByLabelText("Email"), {
      target: { value: "ada@example.test" },
    });
    fireEvent.change(within(dialog).getByLabelText("Phone"), {
      target: { value: "555-0100" },
    });
    fireEvent.change(within(dialog).getByLabelText("Address"), {
      target: { value: "London" },
    });
    fireEvent.change(within(dialog).getByLabelText("Notes"), {
      target: { value: "Annotated" },
    });

    await user.click(
      within(dialog).getByRole("button", { name: "Add Contact" }),
    );

    await waitFor(() => {
      expect(postedContact).toEqual({
        name: "Ada",
        email: "ada@example.test",
        phone: "555-0100",
        address: "London",
        notes: "Annotated",
      });
    });
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: /add contact/i })).toBeNull();
    });

    await user.click(getHeaderAddContactButton());
    const reopenedDialog = await screen.findByRole("dialog", {
      name: /add contact/i,
    });
    expect(within(reopenedDialog).getByLabelText(/name/i)).toHaveValue("");
    expect(within(reopenedDialog).getByLabelText("Email")).toHaveValue("");
    expect(within(reopenedDialog).getByLabelText("Phone")).toHaveValue("");
    expect(within(reopenedDialog).getByLabelText("Address")).toHaveValue("");
    expect(within(reopenedDialog).getByLabelText("Notes")).toHaveValue("");
  });
});
