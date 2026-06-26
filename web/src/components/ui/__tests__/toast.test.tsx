import type { ReactNode } from "react";
import { describe, it, expect, vi } from "vitest";

import { requireElement } from "@/test/dom-assertions";
import { renderWithProviders, screen, userEvent, act } from "@/test/test-utils";
import { ToastProvider, useToast, type ToastOptions } from "../toast";

function Harness({ options }: { options?: Partial<ToastOptions> }) {
  const { toast } = useToast();
  return (
    <button
      type="button"
      onClick={() =>
        toast({ title: "Saved", description: "All good", ...options })
      }
    >
      fire
    </button>
  );
}

function renderWithToast(ui: ReactNode) {
  return renderWithProviders(<ToastProvider>{ui}</ToastProvider>, {
    authenticated: false,
  });
}

describe("Toast", () => {
  it("mounts persistent polite and assertive live regions before any toast fires", () => {
    renderWithToast(<Harness options={{ duration: null }} />);
    // Both live regions exist up front so assistive tech reliably announces a
    // toast inserted into an already-present region.
    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toBeInTheDocument();
  });

  it("renders a toast with title and description on demand", async () => {
    renderWithToast(<Harness options={{ duration: null }} />);
    await userEvent.click(screen.getByRole("button", { name: "fire" }));
    expect(screen.getByText("Saved")).toBeInTheDocument();
    expect(screen.getByText("All good")).toBeInTheDocument();
  });

  it("renders zero-valued ReactNode title and description content", async () => {
    renderWithToast(
      <Harness options={{ duration: null, title: 0, description: 0 }} />,
    );
    await userEvent.click(screen.getByRole("button", { name: "fire" }));

    expect(screen.getAllByText("0")).toHaveLength(2);
  });

  it("does not render empty wrappers for non-rendering title or description slots", async () => {
    renderWithToast(
      <Harness
        options={{
          duration: null,
          title: false,
          description: <>{[]}</>,
        }}
      />,
    );
    await userEvent.click(screen.getByRole("button", { name: "fire" }));

    expect(document.body.querySelector('[data-toast-title="true"]')).toBeNull();
    expect(
      document.body.querySelector('[data-toast-description="true"]'),
    ).toBeNull();
  });

  it("does not constrain rich title or description nodes to paragraphs", async () => {
    renderWithToast(
      <Harness
        options={{
          duration: null,
          title: (
            <div data-testid="toast-title-block">
              <p>Nested title</p>
            </div>
          ),
          description: (
            <ul data-testid="toast-description-list">
              <li>Nested description</li>
            </ul>
          ),
        }}
      />,
    );
    await userEvent.click(screen.getByRole("button", { name: "fire" }));

    expect(
      requireElement(
        screen.getByTestId("toast-title-block").parentElement,
        "toast title wrapper",
      ).tagName,
    ).toBe("DIV");
    expect(
      requireElement(
        screen.getByTestId("toast-description-list").parentElement,
        "toast description wrapper",
      ).tagName,
    ).toBe("DIV");
  });

  it("uses role=status for non-error tones", async () => {
    renderWithToast(<Harness options={{ tone: "success", duration: null }} />);
    await userEvent.click(screen.getByRole("button", { name: "fire" }));
    expect(screen.getByRole("status")).toHaveTextContent("Saved");
  });

  it("uses role=alert for the error tone", async () => {
    renderWithToast(<Harness options={{ tone: "error", duration: null }} />);
    await userEvent.click(screen.getByRole("button", { name: "fire" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Saved");
  });

  it("dismisses a toast via its close button", async () => {
    renderWithToast(<Harness options={{ duration: null }} />);
    await userEvent.click(screen.getByRole("button", { name: "fire" }));
    expect(screen.getByText("Saved")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /dismiss/i }));
    expect(screen.queryByText("Saved")).toBeNull();
  });

  it("auto-dismisses after the duration elapses", () => {
    vi.useFakeTimers();
    try {
      renderWithToast(<Harness options={{ duration: 3000 }} />);
      act(() => {
        screen.getByRole("button", { name: "fire" }).click();
      });
      expect(screen.getByText("Saved")).toBeInTheDocument();
      act(() => {
        vi.advanceTimersByTime(3000);
      });
      expect(screen.queryByText("Saved")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("falls back to the provider duration when options.duration is undefined", () => {
    vi.useFakeTimers();
    try {
      // provider default is 5000ms; an explicit `undefined` must NOT make it sticky.
      renderWithToast(<Harness options={{ duration: undefined }} />);
      act(() => {
        screen.getByRole("button", { name: "fire" }).click();
      });
      expect(screen.getByText("Saved")).toBeInTheDocument();
      act(() => {
        vi.advanceTimersByTime(5000);
      });
      expect(screen.queryByText("Saved")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not auto-dismiss when duration is null", () => {
    vi.useFakeTimers();
    try {
      renderWithToast(<Harness options={{ duration: null }} />);
      act(() => {
        screen.getByRole("button", { name: "fire" }).click();
      });
      act(() => {
        vi.advanceTimersByTime(60000);
      });
      expect(screen.getByText("Saved")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("throws when useToast is used outside a provider", () => {
    function Outside() {
      useToast();
      return null;
    }
    // Silence the expected React error log for the thrown render.
    const spy = vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      expect(() =>
        renderWithProviders(<Outside />, { authenticated: false }),
      ).toThrow(/ToastProvider/);
    } finally {
      spy.mockRestore();
    }
  });
});
