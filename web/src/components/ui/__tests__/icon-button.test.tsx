import { describe, it, expect, vi } from "vitest";
import { Plus } from "lucide-react";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { IconButton } from "../icon-button";

describe("IconButton", () => {
  it("exposes the required label as the accessible name", () => {
    renderWithProviders(
      <IconButton label="Add book">
        <Plus aria-hidden="true" />
      </IconButton>,
      { authenticated: false },
    );
    expect(
      screen.getByRole("button", { name: "Add book" }),
    ).toBeInTheDocument();
  });

  it("reflects the label as a hover title", () => {
    renderWithProviders(
      <IconButton label="Add book">
        <Plus aria-hidden="true" />
      </IconButton>,
      { authenticated: false },
    );
    expect(
      screen.getByRole("button", { name: "Add book" }),
    ).toHaveAttribute("title", "Add book");
  });

  it("fires onClick when enabled", async () => {
    const onClick = vi.fn();
    renderWithProviders(
      <IconButton label="Refresh" onClick={onClick}>
        <Plus aria-hidden="true" />
      </IconButton>,
      { authenticated: false },
    );
    await userEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(onClick).toHaveBeenCalledOnce();
  });

  it("does not fire onClick when disabled", async () => {
    const onClick = vi.fn();
    renderWithProviders(
      <IconButton label="Refresh" disabled onClick={onClick}>
        <Plus aria-hidden="true" />
      </IconButton>,
      { authenticated: false },
    );
    const button = screen.getByRole("button", { name: "Refresh" });
    expect(button).toBeDisabled();
    await userEvent.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("applies the icon size by default and shrinks for the sm size", () => {
    const { rerender } = renderWithProviders(
      <IconButton label="Default">
        <Plus aria-hidden="true" />
      </IconButton>,
      { authenticated: false },
    );
    expect(screen.getByRole("button", { name: "Default" }).className).toMatch(
      /\bh-11\b/,
    );
    rerender(
      <IconButton label="Small" size="sm">
        <Plus aria-hidden="true" />
      </IconButton>,
    );
    expect(screen.getByRole("button", { name: "Small" }).className).toMatch(
      /\bh-8\b/,
    );
  });

  it("renders as the child element with asChild while preserving the label", () => {
    renderWithProviders(
      <IconButton label="Open settings" asChild>
        <a href="/settings">
          <Plus aria-hidden="true" />
        </a>
      </IconButton>,
      { authenticated: false },
    );
    const link = screen.getByRole("link", { name: "Open settings" });
    expect(link).toHaveAttribute("href", "/settings");
  });
});
