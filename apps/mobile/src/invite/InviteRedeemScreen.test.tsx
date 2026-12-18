// @vitest-environment jsdom
import type { JSX as ReactJSX, ReactNode } from "react";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MobileAuthProvider } from "../auth/AuthProvider";
import { ThemeProvider } from "../theme/ThemeProvider";
import InviteRedeemScreen from "./InviteRedeemScreen";

const secureStore = vi.hoisted(() => {
  const store = new Map<string, string>();
  return {
    getItemAsync: async (key: string) => store.get(key) ?? null,
    setItemAsync: async (key: string, value: string) => {
      if (failNextSessionWrite) {
        failNextSessionWrite = false;
        throw new Error("secure storage is unavailable");
      }
      store.set(key, value);
    },
    deleteItemAsync: async (key: string) => {
      store.delete(key);
    },
    put: (key: string, value: string) => {
      store.set(key, value);
    },
    clear: () => store.clear(),
    peek: (key: string) => store.get(key),
  };
});
let failNextSessionWrite = false;
const router = vi.hoisted(() => ({
  back: vi.fn(),
  canGoBack: vi.fn((): boolean => false),
  navigate: vi.fn(),
  replace: vi.fn(),
}));

vi.mock("expo-router", () => ({
  useRouter: () => router,
}));

vi.mock("expo-secure-store", () => secureStore);

// The screen renders real React Native primitives. In jsdom they become
// plain DOM elements, so interaction tests exercise the screen's state
// logic the same way Metro renders it natively.
vi.mock("react-native", async () => {
  const ReactActual = await vi.importActual<typeof import("react")>("react");
  const Text = ({
    children,
    accessibilityRole,
  }: {
    children?: ReactNode;
    accessibilityRole?: string;
  }): ReactJSX.Element => <span role={accessibilityRole}>{children}</span>;
  const View = ({
    children,
    testID,
  }: {
    children?: ReactNode;
    testID?: string;
  }): ReactJSX.Element => <div data-testid={testID}>{children}</div>;
  const Pressable = ({
    children,
    onPress,
    testID,
    accessibilityLabel,
    accessibilityRole,
    disabled,
  }: {
    children?: ReactNode;
    onPress?: () => void;
    testID?: string;
    accessibilityLabel?: string;
    accessibilityRole?: string;
    disabled?: boolean;
  }): ReactJSX.Element => (
    <button
      type="button"
      role={accessibilityRole}
      aria-label={accessibilityLabel}
      data-testid={testID}
      onClick={onPress}
      disabled={disabled === true}
    >
      {children}
    </button>
  );
  return {
    AppState: { addEventListener: () => ({ remove: () => {} }) },
    ActivityIndicator: (): ReactJSX.Element => (
      <div role="status">activity indicator</div>
    ),
    KeyboardAvoidingView: ({
      children,
    }: {
      children?: ReactNode;
    }): ReactJSX.Element => <div>{children}</div>,
    Platform: { OS: "ios", select: (options: { ios: unknown }) => options.ios },
    Pressable,
    ScrollView: ({ children }: { children?: ReactNode }): ReactJSX.Element => (
      <div>{children}</div>
    ),
    StyleSheet: { create: (styles: unknown) => styles },
    Text,
    TextInput: ({
      value,
      onChangeText,
      testID,
      editable,
    }: {
      value?: string;
      onChangeText?: (text: string) => void;
      testID?: string;
      editable?: boolean;
    }): ReactJSX.Element => (
      <input
        data-testid={testID}
        value={value}
        readOnly={editable === false}
        onInput={(event) => onChangeText?.(event.currentTarget.value)}
      />
    ),
    View,
    useColorScheme: () => "light",
  };
});

const baseUrl = "https://library.example.com";
const sessionKey = "lit-ledger.mobile.session.v1";
const hour = 60 * 60 * 1000;

const redeemed = {
  user: {
    id: 9,
    displayName: "Invitee",
    email: "invitee@example.test",
    status: "active",
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
  },
  session: {
    id: 90,
    userId: 9,
    expiresAt: new Date(Date.now() + hour).toISOString(),
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
  },
  instanceAdmin: false,
  libraryRoles: { "5": "reader" },
  sessionToken: "redeemed-session-token",
};

interface Reply {
  status: number;
  body: unknown;
}

let replies: Map<string, Reply[]>;
let requests: string[];
let redeemBodies: Record<string, unknown>[];
let root: Root;
let container: HTMLElement;

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

function serverInfo(): Reply {
  return {
    status: 200,
    body: {
      data: {
        name: "lit-ledger",
        version: "v1.4.0",
        apiVersion: 1,
        minClientApiVersion: 1,
        features: ["koreaderSync", "opds"],
        auth: { oidc: true, nativeRedirect: true, invitations: true },
      },
    },
  };
}

async function renderInvite(
  {
    invitationToken,
    initialServerUrl,
  }: {
    invitationToken: string | null;
    initialServerUrl: string | null;
  },
  { waitForSettled = true }: { waitForSettled?: boolean } = {},
): Promise<void> {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  await React.act(async () => {
    root.render(
      <ThemeProvider>
        <MobileAuthProvider>
          <InviteRedeemScreen
            invitationToken={invitationToken}
            initialServerUrl={initialServerUrl}
          />
        </MobileAuthProvider>
      </ThemeProvider>,
    );
  });
  if (waitForSettled) {
    await waitFor(() => screenSettled());
  }
}

function screenSettled(): boolean {
  return (
    document.querySelector('[data-testid="invite-server-url"]') !== null ||
    document.querySelector('[data-testid="invite-missing-token"]') !== null
  );
}

/** Advances act-flushed time until the condition holds, or fails the test. */
async function waitFor(meets: () => boolean): Promise<void> {
  for (let attempt = 0; attempt < 100; attempt += 1) {
    if (meets()) {
      return;
    }
    await React.act(async () => {
      await new Promise<void>((resolve) => {
        setTimeout(resolve, 10);
      });
    });
  }
  throw new Error("condition was not met in time");
}

async function press(testID: string): Promise<void> {
  const element = document.querySelector(
    `[data-testid="${testID}"]`,
  ) as HTMLButtonElement | null;
  if (!element) {
    throw new Error(`no pressable with testID ${testID}`);
  }
  await React.act(async () => {
    element.click();
  });
}

async function type(testID: string, value: string): Promise<void> {
  const element = document.querySelector(
    `[data-testid="${testID}"]`,
  ) as HTMLInputElement | null;
  if (!element) {
    throw new Error(`no input with testID ${testID}`);
  }
  await React.act(async () => {
    element.value = value;
    element.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

function visibleText(): string {
  return document.body.textContent ?? "";
}

function expectStoredSession(token: string): void {
  const stored = JSON.parse(secureStore.peek(sessionKey) ?? "null") as {
    baseUrl?: string;
    token?: string;
  } | null;
  expect(stored?.baseUrl).toBe(baseUrl);
  expect(stored?.token).toBe(token);
}

function storeSession(token: string): void {
  secureStore.put(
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
  failNextSessionWrite = false;
  replies = new Map();
  requests = [];
  redeemBodies = [];
  router.back.mockReset();
  router.canGoBack.mockReset().mockReturnValue(false);
  router.navigate.mockReset();
  router.replace.mockReset();
  reply("/api/server-info", serverInfo());
  reply("/api/auth/invitations/redeem", {
    status: 201,
    body: { data: redeemed },
  });
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input));
      const path = url.pathname;
      requests.push(path);
      if (path === "/api/auth/invitations/redeem") {
        redeemBodies.push(JSON.parse(String(init?.body ?? "{}")));
      }
      const queue = replies.get(path) ?? [];
      const next = queue.length > 1 ? queue.shift() : queue[0];
      if (!next) {
        throw new TypeError(`unexpected request ${path}`);
      }
      return new Response(JSON.stringify(next.body), { status: next.status });
    },
  );
});

afterEach(async () => {
  await React.act(async () => root.unmount());
  document.body.removeChild(container);
  vi.unstubAllGlobals();
});

describe("InviteRedeemScreen", () => {
  it("redeems against the server the link carries and signs the invitee in", async () => {
    await renderInvite({
      invitationToken: "tok-123",
      initialServerUrl: baseUrl,
    });

    expect(
      (
        document.querySelector(
          '[data-testid="invite-server-url"]',
        ) as HTMLInputElement
      ).value,
    ).toBe(baseUrl);
    await press("invite-redeem");

    expect(requests).toEqual([
      "/api/server-info",
      "/api/auth/invitations/redeem",
    ]);
    expect(redeemBodies[0]?.invitationToken).toBe("tok-123");
    expectStoredSession("redeemed-session-token");
    expect(router.replace).toHaveBeenCalledWith("/");
    expect(visibleText()).not.toContain("couldn't redeem");
  });

  it("lets the invitee enter the server when the link omits it", async () => {
    await renderInvite({ invitationToken: "tok-123", initialServerUrl: null });

    await type("invite-server-url", baseUrl);
    await press("invite-redeem");

    expect(requests).toEqual([
      "/api/server-info",
      "/api/auth/invitations/redeem",
    ]);
    expect(redeemBodies[0]?.invitationToken).toBe("tok-123");
    expectStoredSession("redeemed-session-token");
    expect(router.replace).toHaveBeenCalledWith("/");
  });

  it("says so when the invitation has expired or been revoked", async () => {
    reply("/api/auth/invitations/redeem", {
      status: 410,
      body: {
        error: { code: 410, message: "invitation expired or revoked" },
      },
    });
    await renderInvite({
      invitationToken: "tok-old",
      initialServerUrl: baseUrl,
    });

    await press("invite-redeem");

    expect(visibleText()).toContain(
      "This invitation has expired or been revoked. Ask for a new one.",
    );
    expect(router.replace).not.toHaveBeenCalled();
    expect(secureStore.peek(sessionKey)).toBeUndefined();
  });

  it("says so when the invitation was already redeemed", async () => {
    reply("/api/auth/invitations/redeem", {
      status: 409,
      body: {
        error: { code: 409, message: "invitation already redeemed" },
      },
    });
    await renderInvite({
      invitationToken: "tok-used",
      initialServerUrl: baseUrl,
    });

    await press("invite-redeem");

    expect(visibleText()).toContain(
      "This invitation has already been redeemed.",
    );
    expect(router.replace).not.toHaveBeenCalled();
    expect(secureStore.peek(sessionKey)).toBeUndefined();
  });

  it("says so when the invitation requires single sign-on", async () => {
    reply("/api/auth/invitations/redeem", {
      status: 403,
      body: {
        error: { code: 403, message: "invitation requires single sign-on" },
      },
    });
    await renderInvite({
      invitationToken: "tok-sso",
      initialServerUrl: baseUrl,
    });

    await press("invite-redeem");

    expect(visibleText()).toContain("This invitation requires single sign-on.");
    expect(router.replace).not.toHaveBeenCalled();
  });

  it("shows an unknown-server failure and offers the button again", async () => {
    reply("/api/auth/invitations/redeem", {
      status: 503,
      body: { error: { code: 503, message: "unavailable" } },
    });
    await renderInvite({
      invitationToken: "tok-123",
      initialServerUrl: baseUrl,
    });

    await press("invite-redeem");

    expect(visibleText()).toContain(
      "We couldn't redeem that invitation. Please try again.",
    );
    expect(router.replace).not.toHaveBeenCalled();

    reply("/api/auth/invitations/redeem", {
      status: 201,
      body: { data: redeemed },
    });
    await press("invite-redeem");
    expect(router.replace).toHaveBeenCalledWith("/");
  });

  it("asks for a new link when the deep link is missing its code", async () => {
    await renderInvite({ invitationToken: null, initialServerUrl: baseUrl });

    expect(visibleText()).toContain(
      "This invite link is missing its code. Ask for a new link.",
    );
    expect(document.querySelector('[data-testid="invite-redeem"]')).toBeNull();
    expect(requests).toEqual([]);
  });

  it("keeps the redeemed session for this run when secure storage fails", async () => {
    failNextSessionWrite = true;
    await renderInvite({
      invitationToken: "tok-123",
      initialServerUrl: baseUrl,
    });

    await press("invite-redeem");

    // The one-use code is spent, so a retry would answer 409. The session
    // still applies in memory and the screen moves on without an error.
    expect(requests).toEqual([
      "/api/server-info",
      "/api/auth/invitations/redeem",
    ]);
    expect(router.replace).toHaveBeenCalledWith("/");
    expect(visibleText()).not.toContain("couldn't redeem");
    expect(secureStore.peek(sessionKey)).toBeUndefined();
  });

  it("waits for a saved session to finish validating before offering redemption", async () => {
    storeSession("saved-token");
    let releaseMe: (() => void) | null = null;
    const meReply = new Promise<Response>((resolve) => {
      releaseMe = () => {
        resolve(
          new Response(JSON.stringify({ data: redeemed }), { status: 200 }),
        );
      };
    });
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      requests.push(path);
      if (path === "/api/auth/me") {
        return meReply;
      }
      throw new TypeError(`unexpected request ${path}`);
    });

    await renderInvite(
      { invitationToken: "tok-123", initialServerUrl: baseUrl },
      { waitForSettled: false },
    );

    // The saved session is still validating; redemption must not start and
    // cannot overwrite the session it will restore.
    expect(
      document.querySelector('[data-testid="invite-loading"]'),
    ).not.toBeNull();
    expect(document.querySelector('[data-testid="invite-redeem"]')).toBeNull();

    await React.act(async () => {
      releaseMe?.();
    });
    await waitFor(
      () => document.querySelector('[data-testid="invite-redeem"]') !== null,
    );
    expect(document.querySelector('[data-testid="invite-loading"]')).toBeNull();
  });
});
