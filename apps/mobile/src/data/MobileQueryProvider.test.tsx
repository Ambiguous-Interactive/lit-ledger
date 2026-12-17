// @vitest-environment jsdom
import type { AuthPrincipalPayload } from "@lit-ledger/domain";
import { focusManager, type UseQueryResult } from "@tanstack/react-query";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  MobileAuthProvider,
  useMobileAuth,
  type MobileAuthContextValue,
} from "../auth/AuthProvider";
import { MobileQueryProvider } from "./MobileQueryProvider";
import { useCurrentPrincipal } from "./principal";

const secureStore = vi.hoisted(() => new Map<string, string>());
const storage = vi.hoisted(() => ({
  holdWrites: null as Promise<void> | null,
  failDeletes: false,
}));

vi.mock("expo-secure-store", () => ({
  getItemAsync: async (key: string) => secureStore.get(key) ?? null,
  setItemAsync: async (key: string, value: string) => {
    await storage.holdWrites;
    secureStore.set(key, value);
  },
  deleteItemAsync: async (key: string) => {
    if (storage.failDeletes) {
      throw new Error("keychain unavailable");
    }
    secureStore.delete(key);
  },
}));

vi.mock("react-native", () => ({
  AppState: { addEventListener: () => ({ remove: () => {} }) },
}));

const baseUrl = "https://library.example.com";
const sessionKey = "lit-ledger.mobile.session.v1";
const hour = 60 * 60 * 1000;

const principal: AuthPrincipalPayload = {
  user: {
    id: 7,
    displayName: "Reader",
    status: "active",
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
  },
  session: {
    id: 70,
    userId: 7,
    expiresAt: new Date(Date.now() + hour).toISOString(),
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
  },
  instanceAdmin: false,
  libraryRoles: {},
};

type Reply = { status: number; body: unknown };
type RefetchPrincipal = UseQueryResult<AuthPrincipalPayload>["refetch"];

let replies: Map<string, Reply[]>;
let requests: string[];
let auth: MobileAuthContextValue;
let principalQuery: UseQueryResult<AuthPrincipalPayload> | null;
let root: Root;

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

function serverInfo(overrides: Record<string, unknown> = {}): Reply {
  return {
    status: 200,
    body: {
      data: {
        name: "lit-ledger",
        version: "v1.4.0",
        apiVersion: 1,
        minClientApiVersion: 1,
        features: [],
        auth: { oidc: true, nativeRedirect: true, invitations: true },
        ...overrides,
      },
    },
  };
}

function Probe(): React.JSX.Element | null {
  auth = useMobileAuth();
  return auth.status === "authenticated" ? <PrincipalProbe /> : null;
}

function PrincipalProbe(): null {
  principalQuery = useCurrentPrincipal();
  return null;
}

async function renderApp(): Promise<void> {
  root = createRoot(document.createElement("div"));
  await React.act(async () => {
    root.render(
      <MobileAuthProvider>
        <MobileQueryProvider>
          <Probe />
        </MobileQueryProvider>
      </MobileAuthProvider>,
    );
  });
  await vi.waitFor(() => expect(auth.status).not.toBe("loading"));
}

function storeSession(token: string): void {
  secureStore.set(
    sessionKey,
    JSON.stringify({
      baseUrl,
      token,
      expiresAt: new Date(Date.now() + hour).toISOString(),
      absoluteExpiresAt: new Date(Date.now() + 24 * hour).toISOString(),
    }),
  );
}

beforeEach(() => {
  (
    globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
  ).IS_REACT_ACT_ENVIRONMENT = true;
  secureStore.clear();
  storage.holdWrites = null;
  storage.failDeletes = false;
  replies = new Map();
  requests = [];
  principalQuery = null;
  vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
    const url = new URL(String(input));
    requests.push(url.pathname);
    const queue = replies.get(url.pathname) ?? [];
    const next = queue.length > 1 ? queue.shift() : queue[0];
    if (!next) {
      throw new TypeError(`unexpected request ${url.pathname}`);
    }
    return new Response(JSON.stringify(next.body), { status: next.status });
  });
});

afterEach(async () => {
  await React.act(async () => root.unmount());
  focusManager.setFocused(undefined);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("signed-in data queries", () => {
  it("end the session and return to sign-in when the server answers 401", async () => {
    storeSession("token-a");
    reply(
      "/api/auth/me",
      { status: 200, body: { data: principal } },
      { status: 401, body: { error: { message: "authentication required" } } },
    );
    await renderApp();
    expect(auth.status).toBe("authenticated");
    expect(principalQuery?.data?.user.displayName).toBe("Reader");

    await React.act(async () => {
      await principalQuery?.refetch();
    });

    await vi.waitFor(() => expect(auth.status).toBe("unauthenticated"));
    expect(auth.error).toBe("Your session has ended. Sign in again.");
    expect(auth.token).toBeNull();
    expect(secureStore.has(sessionKey)).toBe(false);
  });

  it("re-check the session when the app returns to the foreground, even while fresh", async () => {
    storeSession("token-a");
    reply(
      "/api/auth/me",
      { status: 200, body: { data: principal } },
      { status: 401, body: { error: { message: "session revoked" } } },
    );
    await renderApp();
    expect(requests).toEqual(["/api/auth/me"]);

    await React.act(async () => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });

    await vi.waitFor(() => expect(auth.status).toBe("unauthenticated"));
    expect(requests).toEqual(["/api/auth/me", "/api/auth/me"]);
    expect(secureStore.has(sessionKey)).toBe(false);
  });

  it("keep the session when the server answers 403", async () => {
    storeSession("token-a");
    reply(
      "/api/auth/me",
      { status: 200, body: { data: principal } },
      { status: 403, body: { error: { message: "forbidden" } } },
    );
    await renderApp();

    let refetched: Awaited<ReturnType<RefetchPrincipal>> | undefined;
    await React.act(async () => {
      refetched = await principalQuery?.refetch();
    });

    expect(refetched?.status).toBe("error");
    expect(refetched?.error).toMatchObject({ status: 403 });
    expect(refetched?.failureCount).toBe(1);
    expect(auth.status).toBe("authenticated");
    expect(secureStore.has(sessionKey)).toBe(true);
  });

  it("still return to sign-in when secure storage cannot be cleared", async () => {
    storeSession("token-a");
    reply(
      "/api/auth/me",
      { status: 200, body: { data: principal } },
      { status: 401, body: { error: { message: "authentication required" } } },
    );
    await renderApp();
    storage.failDeletes = true;

    await React.act(async () => {
      await principalQuery?.refetch();
    });

    await vi.waitFor(() => expect(auth.status).toBe("unauthenticated"));
    expect(auth.token).toBeNull();
    await vi.waitFor(() =>
      expect(auth.error).toBe("Your session has ended. Sign in again."),
    );
  });

  it("stay signed out when a refresh finishes saving after the session ended", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    storeSession("token-a");
    reply("/api/auth/me", { status: 200, body: { data: principal } });
    reply("/api/auth/session/refresh", {
      status: 200,
      body: { data: { ...principal, sessionToken: "token-b" } },
    });
    await renderApp();
    let releaseWrite = () => {};
    storage.holdWrites = new Promise((resolve) => {
      releaseWrite = resolve;
    });

    await React.act(async () => {
      await vi.advanceTimersByTimeAsync(hour);
    });
    await vi.waitFor(() =>
      expect(requests).toContain("/api/auth/session/refresh"),
    );
    await React.act(async () => {
      auth.expireSession("token-a");
    });
    await React.act(async () => {
      releaseWrite();
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(auth.status).toBe("unauthenticated");
    expect(auth.token).toBeNull();
    expect(secureStore.has(sessionKey)).toBe(false);
    await React.act(async () => {
      await vi.advanceTimersByTimeAsync(2 * hour);
    });
    expect(
      requests.filter((path) => path === "/api/auth/session/refresh"),
    ).toHaveLength(1);
    expect(auth.status).toBe("unauthenticated");
  });

  it("keep a new sign-in saved when an older refresh write finishes after it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    storeSession("token-a");
    secureStore.set(
      "lit-ledger.mobile.oidc.server.abc",
      JSON.stringify({ baseUrl, nativeHandoffVerifier: "verifier" }),
    );
    reply("/api/auth/me", { status: 200, body: { data: principal } });
    reply("/api/auth/session/refresh", {
      status: 200,
      body: { data: { ...principal, sessionToken: "token-b" } },
    });
    reply("/api/auth/oidc/callback", {
      status: 200,
      body: { data: { ...principal, sessionToken: "token-c" } },
    });
    await renderApp();
    let releaseWrites = () => {};
    storage.holdWrites = new Promise((resolve) => {
      releaseWrites = resolve;
    });

    await React.act(async () => {
      await vi.advanceTimersByTimeAsync(hour);
    });
    await vi.waitFor(() =>
      expect(requests).toContain("/api/auth/session/refresh"),
    );
    let signIn: Promise<void> = Promise.resolve();
    await React.act(async () => {
      auth.expireSession("token-a");
      signIn = auth.completeOidcSignIn("code", "abc");
    });
    await vi.waitFor(() =>
      expect(requests).toContain("/api/auth/oidc/callback"),
    );
    await React.act(async () => {
      releaseWrites();
      await signIn;
    });

    expect(auth.status).toBe("authenticated");
    expect(auth.token).toBe("token-c");
    expect(JSON.parse(secureStore.get(sessionKey) ?? "{}")).toMatchObject({
      token: "token-c",
    });
  });

  it("ignore a 401 for a token the session no longer uses", async () => {
    storeSession("token-b");
    reply("/api/auth/me", { status: 200, body: { data: principal } });
    await renderApp();

    await React.act(async () => {
      auth.expireSession("token-a");
    });

    expect(auth.status).toBe("authenticated");
    expect(auth.token).toBe("token-b");
    expect(secureStore.has(sessionKey)).toBe(true);
  });
});

describe("sign-in compatibility check", () => {
  const ready: Reply = {
    status: 200,
    body: { data: { bootstrapRequired: false, oidcEnabled: true } },
  };
  const checkedOnly = ["/api/server-info"];
  const checkedAndStatus = ["/api/server-info", "/api/auth/status"];

  it.each([
    {
      name: "needs a newer app",
      info: serverInfo({ apiVersion: 2, minClientApiVersion: 2 }),
      message: /newer version of the app/i,
      requested: checkedOnly,
    },
    {
      name: "is not Lit Ledger",
      info: { status: 404, body: "<html>Not found</html>" },
      message: /did not answer as a Lit Ledger server/i,
      requested: checkedOnly,
    },
    {
      name: "still needs first-admin setup",
      info: serverInfo({
        auth: { oidc: false, nativeRedirect: false, invitations: true },
      }),
      status: {
        status: 200,
        body: { data: { bootstrapRequired: true, oidcEnabled: false } },
      },
      message: /finish first-admin setup/i,
      requested: checkedAndStatus,
    },
    {
      name: "has no OIDC sign-in",
      info: serverInfo({
        auth: { oidc: false, nativeRedirect: false, invitations: true },
      }),
      message: /OIDC sign-in is not enabled/i,
      requested: checkedAndStatus,
    },
    {
      name: "does not allow the app's redirect",
      info: serverInfo({
        auth: { oidc: true, nativeRedirect: false, invitations: true },
      }),
      message: /does not allow sign-in from the mobile app/i,
      requested: checkedAndStatus,
    },
  ])(
    "stops before OIDC when the server $name",
    async ({ info, status, message, requested }) => {
      reply("/api/server-info", info);
      reply("/api/auth/status", status ?? ready);
      await renderApp();

      await expect(auth.beginOidcSignIn(`${baseUrl}/`)).rejects.toThrow(
        message,
      );

      expect(requests).toEqual(requested);
      expect([...secureStore.keys()]).toEqual([]);
    },
  );

  it("starts OIDC on a compatible server", async () => {
    reply("/api/server-info", serverInfo());
    reply("/api/auth/status", ready);
    reply("/api/auth/oidc/start", {
      status: 200,
      body: {
        data: {
          authorizationUrl: "https://idp.example.com/authorize?state=abc",
          nativeHandoffVerifier: "verifier",
        },
      },
    });
    await renderApp();

    let authorization: Awaited<ReturnType<typeof auth.beginOidcSignIn>>;
    await React.act(async () => {
      authorization = await auth.beginOidcSignIn(`${baseUrl}/`);
    });

    expect(requests).toEqual([
      "/api/server-info",
      "/api/auth/status",
      "/api/auth/oidc/start",
    ]);
    expect(authorization!).toEqual({
      authorizationUrl: "https://idp.example.com/authorize?state=abc",
      redirectUri: "litledger:///auth/callback",
      state: "abc",
    });
  });
});

describe("completing OIDC sign-in", () => {
  const ready: Reply = {
    status: 200,
    body: { data: { bootstrapRequired: false, oidcEnabled: true } },
  };
  const signedIn: Reply = {
    status: 201,
    body: { data: { ...principal, sessionToken: "token-new" } },
  };

  function started(state: string): Reply {
    return {
      status: 200,
      body: {
        data: {
          authorizationUrl: `https://idp.example.com/authorize?state=${state}`,
          nativeHandoffVerifier: `verifier-${state}`,
        },
      },
    };
  }

  function pendingKey(state: string): string {
    return `lit-ledger.mobile.oidc.server.${state}`;
  }

  async function beginSignIn(): Promise<string> {
    let state = "";
    await React.act(async () => {
      ({ state } = await auth.beginOidcSignIn(baseUrl));
    });
    return state;
  }

  beforeEach(() => {
    reply("/api/server-info", serverInfo());
    reply("/api/auth/status", ready);
    reply("/api/auth/me", { status: 200, body: { data: principal } });
  });

  it("sends one callback when the auth session and the callback route both complete it", async () => {
    // Android hands the redirect to openAuthSessionAsync and to the
    // /auth/callback route, and both complete the same sign-in.
    reply("/api/auth/oidc/start", started("abc"));
    reply("/api/auth/oidc/callback", signedIn);
    await renderApp();
    const state = await beginSignIn();

    await React.act(async () => {
      await Promise.all([
        auth.completeOidcSignIn("code", state),
        auth.completeOidcSignIn("code", state),
      ]);
    });

    expect(
      requests.filter((path) => path === "/api/auth/oidc/callback"),
    ).toHaveLength(1);
    expect(auth.status).toBe("authenticated");
    expect(secureStore.has(pendingKey(state))).toBe(false);
  });

  it("clears an abandoned sign-in's handoff when the next one starts", async () => {
    // A dismissed auth session keeps its handoff, because on Android the
    // redirect can arrive after the app reports that it became active.
    reply("/api/auth/oidc/start", started("abc"), started("def"));
    await renderApp();

    const abandoned = await beginSignIn();
    expect(secureStore.has(pendingKey(abandoned))).toBe(true);
    const next = await beginSignIn();

    expect(secureStore.has(pendingKey(abandoned))).toBe(false);
    expect(secureStore.has(pendingKey(next))).toBe(true);
  });
});
