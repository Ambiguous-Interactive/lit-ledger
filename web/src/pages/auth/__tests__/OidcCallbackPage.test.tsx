import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";
import { StrictMode, useEffect } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  MemoryRouter,
  Route,
  Routes,
  useLocation,
  useNavigate,
} from "react-router-dom";
import { fireEvent, render } from "@testing-library/react";

import { screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import OidcCallbackPage from "@/pages/auth/OidcCallbackPage";
import { AuthProvider } from "@/lib/auth-context";
import { __resetAuthTokenForTests } from "@/lib/auth-token";

function item<T>(data: T) {
  return { data };
}

function LocationProbe() {
  const location = useLocation();
  return (
    <div data-testid="destination">
      {location.pathname}
      {location.search}
      {location.hash}
    </div>
  );
}

function mountCallback(url: string, strict = false) {
  const queryClient = new QueryClient();
  const tree = (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[url]}>
        <AuthProvider>
          <Routes>
            <Route path="/auth/callback" element={<OidcCallbackPage />} />
            <Route path="/" element={<div data-testid="home" />} />
            <Route path="/books" element={<LocationProbe />} />
            <Route path="/login" element={<div data-testid="login-page" />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  return render(strict ? <StrictMode>{tree}</StrictMode> : tree);
}

function ParamHydratingCallback({ finalUrl }: { finalUrl: string }) {
  const navigate = useNavigate();
  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void navigate(finalUrl, { replace: true });
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [finalUrl, navigate]);
  return <OidcCallbackPage />;
}

function mountCallbackWithParamHydration(initialUrl: string, finalUrl: string) {
  const queryClient = new QueryClient();
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialUrl]}>
        <AuthProvider>
          <Routes>
            <Route
              path="/auth/callback"
              element={<ParamHydratingCallback finalUrl={finalUrl} />}
            />
            <Route path="/" element={<div data-testid="home" />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("OidcCallbackPage", () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    __resetAuthTokenForTests();
  });

  it("renders the loading state inside the design-system auth shell", async () => {
    let releaseCallback: (() => void) | undefined;
    const pendingCallback = new Promise<void>((resolve) => {
      releaseCallback = resolve;
    });
    server.use(
      http.post("/api/auth/oidc/callback", async () => {
        await pendingCallback;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "oidc-session" }),
        );
      }),
    );

    const { container } = mountCallback("/auth/callback?code=abc&state=xyz");

    expect(
      await screen.findByRole("heading", { name: "Signing you in" }),
    ).toHaveClass("ll-serif");
    expect(screen.getByTestId("auth-shell")).toHaveClass(
      "bg-background",
      "text-foreground",
    );
    expect(
      container.querySelector('[data-auth-panel="true"]'),
    ).toBeInTheDocument();

    releaseCallback?.();
    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
  });

  it("exchanges the code+state once and navigates to the destination", async () => {
    let exchangeCount = 0;
    server.use(
      http.post("/api/auth/oidc/callback", () => {
        exchangeCount += 1;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "oidc-session" }),
        );
      }),
    );

    mountCallback("/auth/callback?code=abc&state=xyz");

    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    expect(exchangeCount).toBe(1);
    expect(localStorage.getItem("lit-ledger.session")).toContain(
      "oidc-session",
    );
  });

  it.each([false, true])(
    "returns to the persisted full attempted URL after OIDC callback (strict=%s)",
    async (strict) => {
      sessionStorage.setItem(
        "lit-ledger.oidcReturnDestination.oidc-state",
        "/books?q=dune#row-7",
      );
      server.use(
        http.post("/api/auth/oidc/callback", () =>
          HttpResponse.json(
            item({ ...testPrincipal, sessionToken: "oidc-session" }),
          ),
        ),
      );

      mountCallback("/auth/callback?code=abc&state=oidc-state", strict);

      await waitFor(() => {
        expect(screen.getByTestId("destination")).toHaveTextContent(
          "/books?q=dune#row-7",
        );
      });
      expect(
        sessionStorage.getItem("lit-ledger.oidcReturnDestination.oidc-state"),
      ).toBeNull();
    },
  );

  it("shows an error when code or state is missing", async () => {
    mountCallback("/auth/callback?code=abc");

    await waitFor(() => {
      expect(screen.getByTestId("oidc-callback-error")).toBeInTheDocument();
    });
    expect(screen.getByTestId("oidc-callback-error")).toHaveTextContent(
      /missing required information/i,
    );
    expect(screen.getByTestId("oidc-callback-error")).toHaveClass(
      "bg-destructive/10",
    );
    expect(
      screen.getByRole("link", { name: /back to sign in/i }),
    ).toBeInTheDocument();
  });

  it("retries a temporarily unavailable callback and restores the requested page", async () => {
    const destinationKey = "lit-ledger.oidcReturnDestination.oidc-state";
    sessionStorage.setItem(destinationKey, "/books?q=dune#row-7");
    let attempts = 0;
    server.use(
      http.post("/api/auth/oidc/callback", async ({ request }) => {
        expect(await request.json()).toEqual({
          code: "abc",
          state: "oidc-state",
        });
        attempts += 1;
        if (attempts <= 2) {
          const status = attempts === 1 ? 503 : 429;
          return HttpResponse.json(
            { error: { code: status, message: "retry" } },
            { status },
          );
        }
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "oidc-session" }),
        );
      }),
    );

    mountCallback("/auth/callback?code=abc&state=oidc-state", true);
    for (const message of [
      /temporarily unavailable/i,
      /too many sign-in attempts/i,
    ]) {
      expect(await screen.findByText(message)).toBeInTheDocument();
      expect(sessionStorage.getItem(destinationKey)).toBe(
        "/books?q=dune#row-7",
      );
      fireEvent.click(screen.getByRole("button", { name: "Retry sign-in" }));
    }
    expect(await screen.findByTestId("destination")).toHaveTextContent(
      "/books?q=dune#row-7",
    );
    expect(attempts).toBe(3);
    expect(sessionStorage.getItem(destinationKey)).toBeNull();
  });

  it("exchanges when initially missing params hydrate on the same mount", async () => {
    let exchangeCount = 0;
    server.use(
      http.post("/api/auth/oidc/callback", () => {
        exchangeCount += 1;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "oidc-session" }),
        );
      }),
    );

    mountCallbackWithParamHydration(
      "/auth/callback?code=abc",
      "/auth/callback?code=abc&state=xyz",
    );

    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    expect(exchangeCount).toBe(1);
    expect(localStorage.getItem("lit-ledger.session")).toContain(
      "oidc-session",
    );
  });

  it("maps a 401 exchange failure to a readable error", async () => {
    server.use(
      http.post("/api/auth/oidc/callback", () =>
        HttpResponse.json(
          { error: { code: 401, message: "state replayed" } },
          { status: 401 },
        ),
      ),
    );

    mountCallback("/auth/callback?code=abc&state=xyz");

    await waitFor(() => {
      expect(screen.getByTestId("oidc-callback-error")).toHaveTextContent(
        /sign-in could not be verified/i,
      );
    });
  });

  it("does not warn on a setState after unmount when a failing exchange resolves late", async () => {
    // The exchange fails (401) but only AFTER the component has unmounted. The
    // mount guard must suppress the would-be setError so React does not warn.
    server.use(
      http.post("/api/auth/oidc/callback", async () => {
        await delay(50);
        return HttpResponse.json(
          { error: { code: 401, message: "state replayed" } },
          { status: 401 },
        );
      }),
    );

    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});

    const { unmount } = mountCallback("/auth/callback?code=abc&state=xyz");

    // Unmount before the (delayed) exchange rejects.
    unmount();

    // Wait long enough for the in-flight exchange to settle post-unmount.
    await new Promise((resolve) => setTimeout(resolve, 80));

    // No "state update on an unmounted component" warning should have fired.
    const warned = errorSpy.mock.calls.some((args) =>
      args.some(
        (arg) =>
          typeof arg === "string" && /unmounted|not wrapped in act/i.test(arg),
      ),
    );
    expect(warned).toBe(false);
    errorSpy.mockRestore();
  });

  it("exchanges exactly once under StrictMode double-mount", async () => {
    let exchangeCount = 0;
    server.use(
      http.post("/api/auth/oidc/callback", () => {
        exchangeCount += 1;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "oidc-strict" }),
        );
      }),
    );

    mountCallback("/auth/callback?code=abc&state=xyz", true);

    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    // The one-use state must be exchanged exactly once even though StrictMode
    // double-invokes effects in development.
    expect(exchangeCount).toBe(1);
  });
});
