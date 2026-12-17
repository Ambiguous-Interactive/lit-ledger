import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import { Button } from "../button";

describe("Button", () => {
  it("applies cursor-pointer class by default", () => {
    renderWithProviders(<Button>Click me</Button>);
    const btn = screen.getByRole("button", { name: "Click me" });
    expect(btn.className).toMatch(/\bcursor-pointer\b/);
  });

  it("applies disabled:cursor-not-allowed class when disabled", () => {
    renderWithProviders(<Button disabled>Blocked</Button>);
    const btn = screen.getByRole("button", { name: "Blocked" });
    // The compiled class list should include the disabled-variant class so
    // the browser picks up cursor: not-allowed for the disabled state.
    expect(btn.className).toMatch(/disabled:cursor-not-allowed/);
    expect(btn).toBeDisabled();
  });
});
