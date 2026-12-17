import { describe, expect, it } from "vitest";

import { FormField } from "@/components/ui/form-field";
import { renderWithProviders, screen } from "@/test/test-utils";

describe("FormField", () => {
  it("wires label, description, required state, and error to the control", () => {
    const { container } = renderWithProviders(
      <FormField
        id="book-title"
        label="Title"
        description="Shown on the book record."
        error="Title is required."
        required
      >
        <input />
      </FormField>,
      { authenticated: false },
    );

    const field = container.querySelector('[data-form-field="book-title"]');
    expect(field).toBeInTheDocument();

    const input = screen.getByLabelText(/title/i);
    expect(input).toHaveAttribute("id", "book-title");
    expect(input).toBeRequired();
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAccessibleDescription(
      "Shown on the book record. Title is required.",
    );
    expect(screen.getByText("required")).toHaveClass("sr-only");
    expect(screen.getByRole("alert")).toHaveTextContent("Title is required.");
  });

  it("preserves existing aria-describedby references", () => {
    renderWithProviders(
      <>
        <p id="external-help">External help.</p>
        <FormField id="book-language" label="Language">
          <input aria-describedby="external-help" />
        </FormField>
      </>,
      { authenticated: false },
    );

    expect(screen.getByLabelText("Language")).toHaveAttribute(
      "aria-describedby",
      "external-help",
    );
  });

  it("announces required state when it comes from the child control", () => {
    renderWithProviders(
      <FormField id="child-required" label="Child required">
        <input required />
      </FormField>,
      { authenticated: false },
    );

    expect(screen.getByLabelText(/child required/i)).toBeRequired();
    expect(screen.getByText("required")).toHaveClass("sr-only");
  });
});
