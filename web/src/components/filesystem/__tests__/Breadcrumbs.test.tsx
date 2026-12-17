import { describe, it, expect, vi } from "vitest";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { Breadcrumbs } from "@/components/filesystem/Breadcrumbs";

describe("Breadcrumbs", () => {
  it("splits a POSIX path into interactive ancestors + a static current", () => {
    renderWithProviders(<Breadcrumbs path="/a/b/c" onNavigate={() => {}} />);
    // Intermediate crumbs are buttons
    expect(screen.getByRole("button", { name: "a" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "b" })).toBeInTheDocument();
    // "c" is the current crumb — rendered as a non-interactive span
    const current = screen.getByTestId("fs-crumb-current");
    expect(current.tagName).toBe("SPAN");
    expect(current).toHaveAttribute("aria-current", "location");
    expect(current).toHaveTextContent("c");
  });

  it("splits a Windows-style path and uses the drive as the first crumb", () => {
    renderWithProviders(
      <Breadcrumbs path="C:\\Users\\alice" onNavigate={() => {}} />,
    );
    expect(screen.getByRole("button", { name: "C:\\" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Users" })).toBeInTheDocument();
    const current = screen.getByTestId("fs-crumb-current");
    expect(current).toHaveTextContent("alice");
  });

  it("uses rootLabel for the first crumb when provided", () => {
    renderWithProviders(
      <Breadcrumbs path="/a/b/c" rootLabel="Home" onNavigate={() => {}} />,
    );
    expect(screen.getByRole("button", { name: "Home" })).toBeInTheDocument();
  });

  it("clicking a crumb calls onNavigate with the accumulated path", async () => {
    const onNavigate = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<Breadcrumbs path="/a/b/c" onNavigate={onNavigate} />);
    await user.click(screen.getByRole("button", { name: "b" }));
    expect(onNavigate).toHaveBeenCalledWith("/a/b");
  });

  it("last crumb is NOT an interactive button", () => {
    renderWithProviders(<Breadcrumbs path="/a/b/c" onNavigate={() => {}} />);
    // There should be no button with the name "c"
    expect(screen.queryByRole("button", { name: "c" })).toBeNull();
  });

  it("returns no nav element for an empty path", () => {
    const { container } = renderWithProviders(
      <Breadcrumbs path="" onNavigate={() => {}} />,
    );
    expect(container.querySelector("nav")).toBeNull();
  });
});
