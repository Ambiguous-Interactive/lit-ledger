import { afterEach, beforeEach, describe, expect, it } from "vitest";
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
import InviteRedeemPage from "@/pages/auth/InviteRedeemPage";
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

function mountInvite(initialEntry: InitialEntry = "/invite") {
  const queryClient = new QueryClient();
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <AuthProvider>
          <Routes>
            <Route path="/invite" element={<InviteRedeemPage />} />
            <Route path="/" element={<div data-testid="home" />} />
            <Route path="/books" element={<LocationProbe />} />
            <Route path="/login" element={<div data-testid="login-page" />} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("InviteRedeemPage", () => {
  beforeEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  it("renders inside the design-system auth shell", async () => {
    const { container } = mountInvite();

    expect(
      await screen.findByRole("heading", { name: "Redeem invitation" }),
    ).toHaveClass("ll-serif");
    expect(screen.getByTestId("auth-shell")).toHaveClass(
      "bg-background",
      "text-foreground",
    );
    expect(
      container.querySelector('[data-auth-panel="true"]'),
    ).toBeInTheDocument();
  });

  it("prefills the token from the query string and redeems on submit", async () => {
    let seenToken: string | null = null;
    server.use(
      http.post("/api/auth/invitations/redeem", async ({ request }) => {
        const body = (await request.json()) as { invitationToken: string };
        seenToken = body.invitationToken;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "invite-session" }),
        );
      }),
    );

    const user = userEvent.setup();
    mountInvite("/invite?token=prefilled-code");

    // The page seeds the token from the query string synchronously in
    // useState(params.get("token")), so it is present on the first render that
    // findByLabelText resolves. Assert the prefill before submitting so the
    // POST provably carries it.
    const tokenInput = await screen.findByLabelText(/invitation code/i);
    expect(tokenInput).toHaveValue("prefilled-code");

    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /redeem invitation/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    expect(seenToken).toBe("prefilled-code");
    expect(localStorage.getItem("lit-ledger.session")).toContain(
      "invite-session",
    );
  });

  it("returns redeemed invite users to the full attempted URL", async () => {
    server.use(
      http.post("/api/auth/invitations/redeem", () =>
        HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "invite-session" }),
        ),
      ),
    );

    const user = userEvent.setup();
    mountInvite({
      pathname: "/invite",
      state: {
        from: { pathname: "/books", search: "?q=dune", hash: "#row-7" },
      },
    });

    await typeInto(
      user,
      await screen.findByLabelText(/invitation code/i),
      "some-code",
    );
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /redeem invitation/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("destination")).toHaveTextContent(
        "/books?q=dune#row-7",
      );
    });
  });

  it.each([
    [410, /expired or been revoked/i],
    [409, /already been redeemed/i],
    [401, /don't recognize that invitation/i],
    [400, /different email address/i],
  ])("maps a %i response to a friendly error", async (statusCode, pattern) => {
    server.use(
      http.post("/api/auth/invitations/redeem", () =>
        HttpResponse.json(
          { error: { code: statusCode, message: "nope" } },
          { status: statusCode },
        ),
      ),
    );

    const user = userEvent.setup();
    mountInvite();

    await typeInto(
      user,
      await screen.findByLabelText(/invitation code/i),
      "some-code",
    );
    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /redeem invitation/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("invite-error")).toHaveTextContent(pattern);
    });
    expect(screen.getByTestId("invite-error")).toHaveClass("bg-destructive/10");
    expect(screen.queryByTestId("home")).toBeNull();
  });
});
