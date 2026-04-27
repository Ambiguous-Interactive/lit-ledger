import { describe, it, expect, vi } from "vitest";

import {
  renderWithProviders,
  screen,
  fireEvent,
  userEvent,
} from "@/test/test-utils";
import DataErrorState from "@/components/DataErrorState";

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
    const root = container.querySelector("[data-error-state]");
    expect(root).not.toBeNull();
    expect(root?.getAttribute("role")).toBeNull();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    const status = container.querySelector('[role="status"]');
    expect(status).not.toBeNull();
    expect(status?.tagName.toLowerCase()).toBe("span");
    expect(status?.textContent).toBe("Couldn't load this. Try again.");
    expect(status?.querySelector("button")).toBeNull();
  });

  it('container carries data-error-state="true"', () => {
    const { container } = renderWithProviders(<DataErrorState />);
    const root = container.querySelector("[data-error-state]");
    expect(root?.getAttribute("data-error-state")).toBe("true");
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
    const compactRoot = compactContainer.querySelector("[data-error-state]");
    expect(compactRoot?.getAttribute("data-compact")).toBe("true");

    const { container: fullContainer } = renderWithProviders(
      <DataErrorState />,
    );
    const fullRoot = fullContainer.querySelector("[data-error-state]");
    expect(fullRoot?.getAttribute("data-compact")).toBe("false");
  });
});
