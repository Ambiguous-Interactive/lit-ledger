import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  MemoryRouter,
  Route,
  Routes,
  useLocation,
  type InitialEntry,
} from "react-router-dom";
import { render } from "@testing-library/react";

import {
  clickWhenEnabled,
  screen,
  typeInto,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import LoginPage from "@/pages/auth/LoginPage";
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

function mountLogin(initialEntry: InitialEntry = "/login") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <AuthProvider>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/" element={<div data-testid="home" />} />
            <Route path="/books" element={<LocationProbe />} />
            <Route path="/invite" element={<div data-testid="invite-page" />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("LoginPage", () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    __resetAuthTokenForTests();
    vi.restoreAllMocks();
  });

  it("shows the bootstrap form when bootstrap is required and submits it", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: true, oidcEnabled: false }),
        ),
      ),
      http.post("/api/auth/bootstrap", async ({ request }) => {
        const body = (await request.json()) as { displayName: string };
        return HttpResponse.json(
          item({
            ...testPrincipal,
            user: { ...testPrincipal.user, displayName: body.displayName },
            sessionToken: "bootstrap-session",
          }),
        );
      }),
    );

    const user = userEvent.setup();
    mountLogin();

    // Wait for the typed name to register before submitting: the bootstrap
    // handler reads `displayName` from controlled state, so a slow-runner race
    // where the keystrokes haven't flushed would post an empty name.
    const nameInput = await screen.findByLabelText(/display name/i);
    await typeInto(user, nameInput, "First Admin");
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /create admin account/i }),
    );

    // applySession → navigate to "/".
    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    expect(localStorage.getItem("lit-ledger.session")).toContain(
      "bootstrap-session",
    );
  });

  it("renders the sign-in state inside the design-system auth shell", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: true }),
        ),
      ),
    );

    const { container } = mountLogin();

    await screen.findByRole("button", { name: /^sign in$/i });
    const shell = screen.getByTestId("auth-shell");
    expect(shell).toHaveClass("bg-background", "text-foreground");
    expect(
      container.querySelector('[data-auth-panel="true"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Lit Ledger")).toHaveClass("ll-eyebrow");
    expect(screen.getByRole("heading", { name: "Sign in" })).toHaveClass(
      "ll-serif",
    );
  });

  it("renders auth-status load failures as a design-system error state", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          { error: { code: 503, message: "down" } },
          { status: 503 },
        ),
      ),
    );

    mountLogin();

    expect(
      await screen.findByRole("heading", { name: "Sign-in unavailable" }),
    ).toHaveClass("ll-serif");
    expect(screen.getByTestId("login-status-error")).toHaveTextContent(
      /couldn't reach the server/i,
    );
    expect(screen.getByTestId("login-status-error")).toHaveClass(
      "bg-destructive/10",
    );
  });

  it("renders malformed auth-status success responses as the same error state", async () => {
    server.use(
      http.get("/api/auth/status", () => HttpResponse.json({ data: null })),
    );

    mountLogin();

    expect(
      await screen.findByRole("heading", { name: "Sign-in unavailable" }),
    ).toHaveClass("ll-serif");
    expect(screen.getByTestId("login-status-error")).toHaveClass(
      "bg-destructive/10",
    );
  });

  it("returns bootstrap users to the full attempted URL", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: true, oidcEnabled: false }),
        ),
      ),
      http.post("/api/auth/bootstrap", () =>
        HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "bootstrap-session" }),
        ),
      ),
    );

    const user = userEvent.setup();
    mountLogin({
      pathname: "/login",
      state: {
        from: { pathname: "/books", search: "?q=dune", hash: "#row-7" },
      },
    });

    await typeInto(user, await screen.findByLabelText(/display name/i), "Ada");
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /create admin account/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("destination")).toHaveTextContent(
        "/books?q=dune#row-7",
      );
    });
  });

  it("maps a 409 bootstrap conflict to a friendly message", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: true, oidcEnabled: false }),
        ),
      ),
      http.post("/api/auth/bootstrap", () =>
        HttpResponse.json(
          { error: { code: 409, message: "already bootstrapped" } },
          { status: 409 },
        ),
      ),
    );

    const user = userEvent.setup();
    mountLogin();

    await typeInto(
      user,
      await screen.findByLabelText(/display name/i),
      "Late Admin",
    );
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /create admin account/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("auth-error")).toHaveTextContent(
        /already set up/i,
      );
    });
    expect(screen.getByTestId("auth-error")).toHaveClass("bg-destructive/10");
  });

  it("shows OIDC sign-in and assigns the authorization URL on click", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: true }),
        ),
      ),
      http.get("/api/auth/oidc/start", () =>
        HttpResponse.json(
          item({ authorizationUrl: "https://idp.example.test/authorize?x=1" }),
        ),
      ),
    );

    const assignSpy = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...window.location, assign: assignSpy },
    });

    const user = userEvent.setup();
    mountLogin();

    const signIn = await screen.findByRole("button", { name: /^sign in$/i });
    await clickWhenEnabled(user, signIn);

    await waitFor(() => {
      expect(assignSpy).toHaveBeenCalledWith(
        "https://idp.example.test/authorize?x=1",
      );
    });
  });

  it("persists the full attempted URL before OIDC redirects away", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: true }),
        ),
      ),
      http.get("/api/auth/oidc/start", () =>
        HttpResponse.json(
          item({
            authorizationUrl:
              "https://idp.example.test/authorize?state=oidc-state",
          }),
        ),
      ),
    );

    const assignSpy = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...window.location, assign: assignSpy },
    });

    const user = userEvent.setup();
    mountLogin({
      pathname: "/login",
      state: {
        from: { pathname: "/books", search: "?q=dune", hash: "#row-7" },
      },
    });

    await clickWhenEnabled(
      user,
      await screen.findByRole("button", { name: /^sign in$/i }),
    );

    await waitFor(() => {
      expect(assignSpy).toHaveBeenCalledWith(
        "https://idp.example.test/authorize?state=oidc-state",
      );
    });
    expect(
      sessionStorage.getItem("lit-ledger.oidcReturnDestination.oidc-state"),
    ).toBe("/books?q=dune#row-7");
  });

  it("guides the user to an invite when neither bootstrap nor OIDC is available", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: false }),
        ),
      ),
    );

    mountLogin();

    expect(
      await screen.findByText(/ask an administrator for an invitation/i),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /redeem it/i })).toHaveAttribute(
      "href",
      "/invite",
    );
  });
});
