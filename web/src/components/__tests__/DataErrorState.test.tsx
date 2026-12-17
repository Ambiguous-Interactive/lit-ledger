import { describe, it, expect, vi } from "vitest";

import {
  renderWithProviders,
  screen,
  fireEvent,
  userEvent,
} from "@/test/test-utils";
import DataErrorState from "@/components/DataErrorState";
import { requireElement } from "@/test/dom-assertions";

describe("DataErrorState", () => {
  it("renders the default message when none provided", () => {
    renderWithProviders(<DataErrorState />);
    expect(
      screen.getByText("Couldn't load this. Try again."),
    ).toBeInTheDocument();
  });

  it("renders a custom message when provided", () => {
    renderWithProviders(<DataErrorState message="Network is on fire." />);
    expect(screen.getByText("Network is on fire.")).toBeInTheDocument();
    expect(screen.queryByText("Couldn't load this. Try again.")).toBeNull();
  });

  it("renders a retry button when `onRetry` is provided and invokes it on click", () => {
    const onRetry = vi.fn();
    renderWithProviders(<DataErrorState onRetry={onRetry} />);
    const button = screen.getByRole("button", { name: /retry/i });
    expect(button).toBeInTheDocument();
    fireEvent.click(button);
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("invokes `onRetry` when the Retry button is activated via keyboard (Enter)", async () => {
    const onRetry = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<DataErrorState onRetry={onRetry} />);
    const button = screen.getByRole("button", { name: /retry/i });
    await user.tab();
    expect(button).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("does NOT render a retry button when `onRetry` is omitted", () => {
    renderWithProviders(<DataErrorState />);
    expect(screen.queryByRole("button")).toBeNull();
  });

  it('uses role="status" only on the message span, not on the wrapper', () => {
    const { container } = renderWithProviders(
      <DataErrorState onRetry={() => {}} />,
    );
    const root = requireElement(
      container.querySelector("[data-error-state]"),
      "data error state root",
    );
    expect(root.getAttribute("role")).toBeNull();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    const status = requireElement(
      container.querySelector('[role="status"]'),
      "status message",
    );
    expect(status.tagName.toLowerCase()).toBe("span");
    expect(status).toHaveTextContent("Couldn't load this. Try again.");
    expect(status.querySelector("button")).toBeNull();
  });

  it('container carries data-error-state="true"', () => {
    const { container } = renderWithProviders(<DataErrorState />);
    const root = requireElement(
      container.querySelector("[data-error-state]"),
      "data error state root",
    );
    expect(root).toHaveAttribute("data-error-state", "true");
  });

  it("does NOT use `text-destructive` className", () => {
    const { container } = renderWithProviders(
      <DataErrorState onRetry={() => {}} />,
    );
    expect(container.querySelector(".text-destructive")).toBeNull();
  });

  it("compact vs non-compact expose distinct data-compact hooks", () => {
    const { container: compactContainer } = renderWithProviders(
      <DataErrorState compact />,
    );
    const compactRoot = requireElement(
      compactContainer.querySelector("[data-error-state]"),
      "compact data error state root",
    );
    expect(compactRoot).toHaveAttribute("data-compact", "true");

    const { container: fullContainer } = renderWithProviders(
      <DataErrorState />,
    );
    const fullRoot = requireElement(
      fullContainer.querySelector("[data-error-state]"),
      "full data error state root",
    );
    expect(fullRoot).toHaveAttribute("data-compact", "false");
  });
});
