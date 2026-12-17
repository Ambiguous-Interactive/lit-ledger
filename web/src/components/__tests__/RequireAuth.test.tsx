import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { render } from "@testing-library/react";
import type { ReactNode } from "react";

import { screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import { RequireAuth } from "@/components/RequireAuth";
import { AuthProvider } from "@/lib/auth-context";
import { __resetAuthTokenForTests } from "@/lib/auth-token";
import { writeStoredSession } from "@/lib/session-storage";

function LoginStateProbe() {
  const location = useLocation();
  const state = location.state as {
    from?: { pathname?: string; search?: string; hash?: string };
  } | null;
  const from = state?.from;
  return (
    <div data-testid="login-page">
      {from?.pathname}
      {from?.search}
      {from?.hash}
    </div>
  );
}

function mount(children: ReactNode, initialEntry = "/protected") {
  const queryClient = new QueryClient();
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <AuthProvider>
          <Routes>
            <Route path="/protected" element={children} />
            <Route path="/login" element={<LoginStateProbe />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("RequireAuth", () => {
  beforeEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  it("renders a spinner while the session is loading", async () => {
    writeStoredSession({ token: "tok" });
    server.use(
      http.get("/api/auth/me", async () => {
        await delay(50);
        return HttpResponse.json({ data: testPrincipal });
      }),
    );

    mount(
      <RequireAuth>
        <div data-testid="protected-content" />
      </RequireAuth>,
    );

    const loader = screen.getByTestId("auth-gate-loading");
    expect(loader).toBeInTheDocument();
    expect(loader).toHaveAttribute("aria-busy", "true");
    expect(loader).toHaveAttribute("role", "status");
    expect(screen.queryByTestId("protected-content")).toBeNull();

    // It eventually resolves to authenticated content.
    await waitFor(() => {
      expect(screen.getByTestId("protected-content")).toBeInTheDocument();
    });
  });

  it("redirects to /login when unauthenticated", async () => {
    // No stored token → unauthenticated.
    mount(
      <RequireAuth>
        <div data-testid="protected-content" />
      </RequireAuth>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("login-page")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("protected-content")).toBeNull();
  });

  it("preserves query and hash in login redirect state", async () => {
    mount(
      <RequireAuth>
        <div data-testid="protected-content" />
      </RequireAuth>,
      "/protected?q=dune#row-7",
    );

    await waitFor(() => {
      expect(screen.getByTestId("login-page")).toHaveTextContent(
        "/protected?q=dune#row-7",
      );
    });
  });

  it("renders children when authenticated", async () => {
    writeStoredSession({ token: "tok", expiresAt: "2099-01-01T00:00:00Z" });

    mount(
      <RequireAuth>
        <div data-testid="protected-content" />
      </RequireAuth>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("protected-content")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("login-page")).toBeNull();
  });
});
