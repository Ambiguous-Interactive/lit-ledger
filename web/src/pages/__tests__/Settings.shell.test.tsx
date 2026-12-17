import { describe, expect, it } from "vitest";

import Settings from "@/pages/Settings";
import {
  renderWithProviders,
  screen,
  typeInto,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

describe("Settings page shell", () => {
  it("renders settings inside the production page shell", async () => {
    const { container } = renderWithProviders(<Settings />);

    const shell = await screen.findByTestId("settings-root");
    expect(shell).toHaveAttribute("data-page-shell", "settings");
    const header = container.querySelector('[data-page-header="settings"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);

    expect(headerScope.getByText("Instance administration")).toHaveClass(
      "ll-eyebrow",
    );
    const heading = headerScope.getByRole("heading", { name: "Settings" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading).not.toHaveClass("text-3xl");
    expect(headerScope.getByTestId("settings-reset-all")).toBeInTheDocument();
  });

  it("drops the duplicate page-title card in favor of the shell description", async () => {
    renderWithProviders(<Settings />);

    await screen.findByTestId("settings-root");
    expect(screen.queryByText("Application Settings")).not.toBeInTheDocument();
    expect(
      screen.getByText(/Configure your Lit Ledger experience/),
    ).toBeInTheDocument();
  });

  it("renders no-match search results through the shared empty-state primitive", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    await screen.findByTestId("settings-root");
    await typeInto(
      user,
      screen.getByRole("searchbox", { name: "Search settings" }),
      "zzzznomatch",
    );

    const empty = await screen.findByTestId("settings-search-empty");
    const emptyState = empty.querySelector('[data-empty-state="true"]');
    expect(emptyState).toBeInTheDocument();
    expect(emptyState).toHaveAttribute("data-compact", "true");
    expect(emptyState).toHaveAttribute("role", "status");
    expect(
      within(empty).getByText("No settings match ‘zzzznomatch’"),
    ).toBeInTheDocument();
    // Compact rows must wrap: a long echoed query plus the Reset control
    // otherwise overflows the sticky search strip at mobile widths.
    expect(emptyState).toHaveClass("flex-wrap");

    await user.click(
      within(empty).getByRole("button", { name: /reset filter/i }),
    );

    await waitFor(() => {
      expect(
        screen.queryByTestId("settings-search-empty"),
      ).not.toBeInTheDocument();
    });
    expect(
      screen.getByRole("searchbox", { name: "Search settings" }),
    ).toHaveValue("");
  });

  it("exposes theme choices as pressed-state shared buttons", async () => {
    renderWithProviders(<Settings />);

    await screen.findByTestId("settings-root");

    const warm = screen.getByRole("button", { name: "Warm" });
    expect(warm).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Paper" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
    expect(
      screen.getByRole("button", { name: /customize colors/i }),
    ).toHaveAttribute("aria-expanded", "false");
  });
});
