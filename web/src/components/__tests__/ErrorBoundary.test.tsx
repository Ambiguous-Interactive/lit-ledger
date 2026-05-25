import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { useState } from "react";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { ErrorBoundary } from "@/components/ErrorBoundary";

function Boom({ message }: { message: string }): never {
  throw new Error(message);
}

function ToggleableBoom() {
  const [throwing, setThrowing] = useState(true);
  if (throwing) throw new Error("first render throw");
  return (
    <button type="button" onClick={() => setThrowing(true)}>
      throw again
    </button>
  );
}

describe("ErrorBoundary", () => {
  // Silence React's noisy stderr during render-throw tests.
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => {});
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders children when no error is thrown", () => {
    renderWithProviders(
      <ErrorBoundary>
        <p>healthy child</p>
      </ErrorBoundary>,
    );
    expect(screen.getByText("healthy child")).toBeInTheDocument();
  });

  it("renders the default DataErrorState when a child throws", () => {
    renderWithProviders(
      <ErrorBoundary>
        <Boom message="kaboom" />
      </ErrorBoundary>,
    );
    expect(screen.getByText("kaboom")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /retry/i })).toBeInTheDocument();
  });

  it("renders a custom fallback when provided", () => {
    renderWithProviders(
      <ErrorBoundary
        fallback={(error, retry) => (
          <div>
            <span>custom fallback: {error.message}</span>
            <button type="button" onClick={retry}>
              custom-retry
            </button>
          </div>
        )}
      >
        <Boom message="splat" />
      </ErrorBoundary>,
    );
    expect(screen.getByText(/custom fallback: splat/)).toBeInTheDocument();
  });

  it("calls the onError prop with the captured error", () => {
    const onError = vi.fn();
    renderWithProviders(
      <ErrorBoundary onError={onError}>
        <Boom message="logged" />
      </ErrorBoundary>,
    );
    expect(onError).toHaveBeenCalledTimes(1);
    expect(onError.mock.calls[0][0]).toBeInstanceOf(Error);
    expect((onError.mock.calls[0][0] as Error).message).toBe("logged");
  });

  it("reset() restores children when the cause is gone", async () => {
    // Module-scoped flag drives the throw — function-component closures
    // re-create per render in React 19 dev mode (double-invoke), so
    // counting attempts inside the component is unreliable. The flag is
    // flipped from the test body after the boundary captures the error.
    let throwOnNextRender = true;
    function MaybeBoom() {
      if (throwOnNextRender) throw new Error("transient");
      return <span>recovered</span>;
    }
    renderWithProviders(
      <ErrorBoundary>
        <MaybeBoom />
      </ErrorBoundary>,
    );
    expect(screen.getByText("transient")).toBeInTheDocument();
    throwOnNextRender = false;
    await userEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => {
      expect(screen.getByText("recovered")).toBeInTheDocument();
    });
  });

  it("re-throws on every render when the child still throws after reset", async () => {
    renderWithProviders(
      <ErrorBoundary>
        <ToggleableBoom />
      </ErrorBoundary>,
    );
    expect(screen.getByText(/first render throw/i)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /retry/i }));
    // Child still throws on the next render — boundary should re-catch.
    await waitFor(() => {
      expect(screen.getByText(/first render throw/i)).toBeInTheDocument();
    });
  });
});
