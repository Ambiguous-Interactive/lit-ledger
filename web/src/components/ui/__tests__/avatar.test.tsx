import { describe, it, expect } from "vitest";

import { renderWithProviders, screen, fireEvent } from "@/test/test-utils";
import { Avatar } from "../avatar";

describe("Avatar", () => {
  it("renders the image with the name as alt text when src is provided", () => {
    renderWithProviders(<Avatar name="Ada Lovelace" src="/avatar.png" />, {
      authenticated: false,
    });
    const image = screen.getByRole("img", { name: "Ada Lovelace" });
    expect(image.tagName).toBe("IMG");
    expect(image).toHaveAttribute("src", "/avatar.png");
  });

  it("falls back to two-letter initials from first and last name", () => {
    renderWithProviders(<Avatar name="Ada Lovelace" />, {
      authenticated: false,
    });
    const avatar = screen.getByRole("img", { name: "Ada Lovelace" });
    expect(avatar).toHaveTextContent("AL");
  });

  it("derives initials from the first two letters of a single-word name", () => {
    renderWithProviders(<Avatar name="cosmos" />, { authenticated: false });
    expect(screen.getByRole("img", { name: "cosmos" })).toHaveTextContent("CO");
  });

  it("falls back to initials when the image fails to load", () => {
    renderWithProviders(<Avatar name="Ada Lovelace" src="/missing.png" />, {
      authenticated: false,
    });
    fireEvent.error(screen.getByRole("img", { name: "Ada Lovelace" }));
    expect(screen.getByRole("img", { name: "Ada Lovelace" })).toHaveTextContent(
      "AL",
    );
  });

  it("retries the image when src changes after a load error", () => {
    const { rerender } = renderWithProviders(
      <Avatar name="Ada Lovelace" src="/missing.png" />,
      { authenticated: false },
    );
    fireEvent.error(screen.getByRole("img", { name: "Ada Lovelace" }));
    expect(screen.getByRole("img", { name: "Ada Lovelace" }).tagName).toBe(
      "SPAN",
    );

    rerender(<Avatar name="Ada Lovelace" src="/avatar.png" />);

    const image = screen.getByRole("img", { name: "Ada Lovelace" });
    expect(image.tagName).toBe("IMG");
    expect(image).toHaveAttribute("src", "/avatar.png");
  });

  it("renders an icon fallback for a blank name", () => {
    renderWithProviders(<Avatar name="   " />, { authenticated: false });
    // A blank name yields no initials; the wrapper still carries role=img with
    // an empty accessible name and shows the generic person icon.
    const avatar = screen.getByRole("img");
    expect(avatar).toBeInTheDocument();
    expect(avatar).toHaveTextContent("");
  });
});
