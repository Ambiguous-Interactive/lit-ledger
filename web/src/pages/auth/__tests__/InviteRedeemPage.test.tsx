import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  MemoryRouter,
  Link,
  Route,
  Routes,
  useLocation,
  type InitialEntry,
} from "react-router-dom";
import { act, render } from "@testing-library/react";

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
import * as authApi from "@/lib/auth-api";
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
          <Link to="/invite#token=next-code">Open another invitation</Link>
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

  it("offers provider sign-in on an invitation when OIDC is configured", async () => {
    server.use(
      http.get("/api/auth/status", () =>
        HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: true }),
        ),
      ),
    );

    mountInvite("/invite#token=provider-invite");

    expect(
      await screen.findByRole("button", { name: "Accept with single sign-on" }),
    ).toBeEnabled();
  });

  it("recovers the single sign-on option when the status request is retried", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/auth/status", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json({ error: { code: 503 } }, { status: 503 });
        }
        return HttpResponse.json(
          item({ bootstrapRequired: false, oidcEnabled: true }),
        );
      }),
    );
    const user = userEvent.setup();
    mountInvite("/invite#token=provider-invite");

    await user.click(
      await screen.findByRole("button", { name: "Retry sign-in options" }),
    );
    expect(
      await screen.findByRole("button", { name: "Accept with single sign-on" }),
    ).toBeEnabled();
  });

  it.each([
    ["/invite?token=prefilled-code", "prefilled-code"],
    ["/invite#token=shared%2Bcode", "shared+code"],
    ["/invite?token=old#token=new", "new"],
    ["/invite?token=old#token=", "old"],
  ])("prefills the token from %s and redeems on submit", async (url, token) => {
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
    mountInvite(url);

    const tokenInput = await screen.findByLabelText(/invitation code/i);
    expect(tokenInput).toHaveValue(token);

    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /redeem invitation/i }),
    );

    await waitFor(() => {
      expect(screen.getByTestId("home")).toBeInTheDocument();
    });
    expect(seenToken).toBe(token);
    expect(localStorage.getItem("lit-ledger.session")).toContain(
      "invite-session",
    );
  });

  it("uses the next invitation code when the same landing route stays open", async () => {
    const user = userEvent.setup();
    mountInvite("/invite#token=first-code");

    expect(await screen.findByLabelText(/invitation code/i)).toHaveValue(
      "first-code",
    );
    await user.click(
      screen.getByRole("link", { name: "Open another invitation" }),
    );
    expect(screen.getByLabelText(/invitation code/i)).toHaveValue("next-code");
  });

  it("keeps the next invitation open and retains the earlier redemption session", async () => {
    let releaseResponse!: () => void;
    const pendingResponse = new Promise<void>((resolve) => {
      releaseResponse = resolve;
    });
    server.use(
      http.post("/api/auth/invitations/redeem", async () => {
        await pendingResponse;
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "earlier-invite-session" }),
        );
      }),
    );
    const redeem = vi.spyOn(authApi, "redeemInvitation");
    try {
      const user = userEvent.setup();
      mountInvite("/invite#token=first-code");
      await clickWhenEnabled(
        user,
        await screen.findByRole("button", { name: /redeem invitation/i }),
      );
      expect(redeem).toHaveBeenCalledTimes(1);

      await user.click(
        screen.getByRole("link", { name: "Open another invitation" }),
      );
      expect(screen.getByLabelText(/invitation code/i)).toHaveValue(
        "next-code",
      );
      const nextSubmit = screen.getByRole("button", {
        name: /redeem invitation/i,
      });
      expect(nextSubmit).toBeDisabled();
      await user.click(nextSubmit);
      expect(redeem).toHaveBeenCalledTimes(1);

      await act(async () => {
        releaseResponse();
        await Promise.allSettled([redeem.mock.results[0].value]);
      });
      expect(screen.getByLabelText(/invitation code/i)).toHaveValue(
        "next-code",
      );
      expect(nextSubmit).toBeEnabled();
      expect(localStorage.getItem("lit-ledger.session")).toContain(
        "earlier-invite-session",
      );
    } finally {
      releaseResponse();
      redeem.mockRestore();
    }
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
