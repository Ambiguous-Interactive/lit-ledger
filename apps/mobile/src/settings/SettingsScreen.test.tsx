// @vitest-environment jsdom
import { focusManager } from "@tanstack/react-query";
import type { JSX as ReactJSX, ReactNode } from "react";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MobileAuthProvider, useMobileAuth } from "../auth/AuthProvider";
import { MobileQueryProvider } from "../data/MobileQueryProvider";
import { ThemeProvider } from "../theme/ThemeProvider";
import SettingsScreen from "./SettingsScreen";
import {
  openProfileExportSink,
  openProfileExportWithSheet,
} from "./shareProfileExport";

const secureStore = vi.hoisted(() => new Map<string, string>());
const router = vi.hoisted(() => ({ push: vi.fn(), back: vi.fn() }));

vi.mock("expo-router", () => ({
  useRouter: () => router,
}));

vi.mock("expo-secure-store", () => ({
  getItemAsync: async (key: string) => secureStore.get(key) ?? null,
  setItemAsync: async (key: string, value: string) => {
    secureStore.set(key, value);
  },
  deleteItemAsync: async (key: string) => {
    secureStore.delete(key);
  },
}));

// The screen renders real React Native primitives. In jsdom they become
// plain DOM elements, so interaction tests exercise the screen's state
// logic the same way Metro renders it natively.
vi.mock("react-native", async () => {
  const ReactActual = await vi.importActual<typeof import("react")>("react");
  const Text = ({
    children,
    accessibilityRole,
    testID,
  }: {
    children?: ReactNode;
    accessibilityRole?: string;
    testID?: string;
  }): ReactJSX.Element => (
    <span role={accessibilityRole} data-testid={testID}>
      {children}
    </span>
  );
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
    Pressable,
    ScrollView: ({
      children,
      testID,
    }: {
      children?: ReactNode;
      testID?: string;
    }): ReactJSX.Element => <div data-testid={testID}>{children}</div>,
    StyleSheet: { create: (styles: unknown) => styles },
    Text,
    View,
    useColorScheme: () => "light",
  };
});

// The platform seam the export flow hands the file through. The tests read
// what the sink captured and where the sheet was opened.
const sinkWrites = vi.hoisted(() => [] as string[]);
const sharedUris = vi.hoisted(() => [] as string[]);

vi.mock("./shareProfileExport", () => ({
  openProfileExportSink: vi.fn(async (fileName: string) => {
    let contents = "";
    return {
      write: (text: string) => {
        contents = text;
      },
      finish: async () => {
        sinkWrites.push(contents);
        return `file:///cache/${fileName}`;
      },
      discard: () => {},
    };
  }),
  openProfileExportWithSheet: vi.fn(async (uri: string) => {
    sharedUris.push(uri);
  }),
}));

const baseUrl = "https://library.example.com";
const sessionKey = "lit-ledger.mobile.session.v1";
const serversKey = "lit-ledger.mobile.servers.v1";
const hour = 60 * 60 * 1000;

const principal = {
  user: {
    id: 7,
    displayName: "Reader",
    email: "reader@example.test",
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
  libraryRoles: { "5": "reader" },
};

const exportReply = {
  status: 200,
  body: {
    data: {
      exportedAt: "2026-12-19T00:00:00Z",
      profile: { displayName: "Reader", email: "reader@example.test" },
      ratings: [],
      reviews: [],
      readingStatus: [],
      uploadSessions: [],
    },
  },
};

interface Reply {
  status: number;
  body: unknown;
}

let replies: Map<string, Reply[]>;
let methodReplies: Map<string, Reply[]>;
let requests: string[];
let root: Root;
let container: HTMLElement;
/** When set, the fetch stub waits for this before answering an export. */
let holdExport: { release: () => void } | null = null;

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

function replyMethod(method: string, path: string, ...answers: Reply[]): void {
  methodReplies.set(`${method} ${path}`, answers);
}

function okReply(): Reply {
  return { status: 200, body: { data: { status: "ok" } } };
}

async function renderSettings(): Promise<void> {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  await React.act(async () => {
    root.render(
      <ThemeProvider>
        <MobileAuthProvider>
          <MobileQueryProvider>
            <SettingsRoute />
          </MobileQueryProvider>
        </MobileAuthProvider>
      </ThemeProvider>,
    );
  });
  await vi.waitFor(() => {
    expect(
      document.querySelector('[data-testid="settings-screen"]'),
    ).not.toBeNull();
  });
}

// Mirrors app/settings.tsx: the screen mounts only once the session is
// authenticated, which is also when the query provider holds API options.
function SettingsRoute(): ReactJSX.Element | null {
  const { status } = useMobileAuth();
  return status === "authenticated" ? <SettingsScreen /> : null;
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

function button(testID: string): HTMLButtonElement | null {
  return document.querySelector<HTMLButtonElement>(`[data-testid="${testID}"]`);
}

function visibleText(): string {
  return document.body.textContent ?? "";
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
  replies = new Map();
  methodReplies = new Map();
  requests = [];
  sinkWrites.length = 0;
  sharedUris.length = 0;
  holdExport = null;
  (openProfileExportSink as ReturnType<typeof vi.fn>).mockClear();
  (openProfileExportWithSheet as ReturnType<typeof vi.fn>).mockClear();
  // The provider validates the stored session with /api/auth/me on mount.
  reply("/api/auth/me", { status: 200, body: { data: principal } });
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input));
      requests.push(`${init?.method ?? "GET"} ${url.pathname}`);
      const methodKey = `${init?.method ?? "GET"} ${url.pathname}`;
      const queue =
        methodReplies.get(methodKey) ?? replies.get(url.pathname) ?? [];
      const next = queue.length > 1 ? queue.shift() : queue[0];
      if (!next) {
        throw new TypeError(`unexpected request ${methodKey}`);
      }
      if (url.pathname === "/api/profile/export" && holdExport) {
        const gate = holdExport;
        await new Promise<void>((resolve) => {
          gate.release = resolve;
        });
      }
      if (next.status === 204) {
        return new Response(null, { status: 204 });
      }
      return new Response(JSON.stringify(next.body), { status: next.status });
    },
  );
});

afterEach(async () => {
  await React.act(async () => root.unmount());
  container.remove();
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
});

describe("settings screen", () => {
  it("renders the profile and the connected server", async () => {
    storeSession("token-a");

    await renderSettings();

    expect(visibleText()).toContain("Reader");
    expect(visibleText()).toContain("reader@example.test");
    expect(visibleText()).toContain(baseUrl);
  });

  it("exports the profile data and hands the file to the share sheet", async () => {
    storeSession("token-a");
    reply("/api/profile/export", exportReply);

    await renderSettings();
    await press("settings-export");

    expect(requests).toContain("GET /api/profile/export");
    expect(sinkWrites).toHaveLength(1);
    expect(JSON.parse(sinkWrites[0])).toEqual(exportReply.body.data);
    expect(sharedUris).toEqual(["file:///cache/lit-ledger-export.json"]);
    expect(
      document.querySelector('[data-testid="settings-export-error"]'),
    ).toBeNull();
  });

  it("holds the export disabled while it runs", async () => {
    storeSession("token-a");
    reply("/api/profile/export", exportReply);

    await renderSettings();
    holdExport = { release: () => {} };
    await press("settings-export");

    expect(button("settings-export")?.disabled).toBe(true);

    const release = holdExport?.release;
    await React.act(async () => {
      release?.();
    });

    expect(button("settings-export")?.disabled).toBe(false);
    expect(sharedUris).toHaveLength(1);
  });

  it("reports an export failure and stays usable", async () => {
    storeSession("token-a");
    reply("/api/profile/export", { status: 500, body: { error: {} } });

    await renderSettings();
    await press("settings-export");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="settings-export-error"]'),
      ).not.toBeNull();
    });
    expect(sharedUris).toEqual([]);
    expect(button("settings-export")?.disabled).toBe(false);
  });

  it("deletes the account after the explicit confirm press and ends the session", async () => {
    storeSession("token-a");
    replyMethod("POST", "/api/profile/delete", { status: 204, body: null });
    replyMethod("POST", "/api/auth/logout", okReply());

    await renderSettings();
    // The confirmation is a deliberate second press, not a stray tap.
    await press("settings-delete");
    expect(requests).not.toContain("POST /api/profile/delete");
    expect(
      document.querySelector('[data-testid="settings-delete-confirm"]'),
    ).not.toBeNull();

    await press("settings-delete-confirm");

    await vi.waitFor(() => {
      expect(requests).toContain("POST /api/profile/delete");
      // The route gate returns the deleted account to the sign-in screen.
      expect(
        document.querySelector('[data-testid="settings-screen"]'),
      ).toBeNull();
    });
    expect(secureStore.has(sessionKey)).toBe(false);
  });

  it("keeps the account when the confirmation is cancelled", async () => {
    storeSession("token-a");
    replyMethod("POST", "/api/profile/delete", { status: 204, body: null });

    await renderSettings();
    await press("settings-delete");
    await press("settings-delete-cancel");

    expect(
      document.querySelector('[data-testid="settings-delete-confirm"]'),
    ).toBeNull();
    expect(requests).not.toContain("POST /api/profile/delete");
    expect(secureStore.has(sessionKey)).toBe(true);
  });

  it("reports the last-admin refusal and keeps the session", async () => {
    storeSession("token-a");
    replyMethod("POST", "/api/profile/delete", {
      status: 409,
      body: { error: { code: 409, message: "last active instance admin" } },
    });

    await renderSettings();
    await press("settings-delete");
    await press("settings-delete-confirm");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="settings-delete-error"]'),
      ).not.toBeNull();
    });
    expect(secureStore.has(sessionKey)).toBe(true);
  });

  it("signs out and keeps the remembered server", async () => {
    storeSession("token-a");
    secureStore.set(serversKey, JSON.stringify([baseUrl]));
    replyMethod("POST", "/api/auth/logout", okReply());

    await renderSettings();
    await press("settings-sign-out");

    await vi.waitFor(() => {
      expect(requests).toContain("POST /api/auth/logout");
      expect(
        document.querySelector('[data-testid="settings-screen"]'),
      ).toBeNull();
    });
    expect(secureStore.has(sessionKey)).toBe(false);
    expect(JSON.parse(secureStore.get(serversKey) ?? "[]")).toEqual([baseUrl]);
  });

  it("removes the saved server from the remembered list", async () => {
    storeSession("token-a");
    secureStore.set(
      serversKey,
      JSON.stringify([baseUrl, "https://other.example.com"]),
    );
    replyMethod("POST", "/api/auth/logout", okReply());

    await renderSettings();
    await press("settings-remove-server");

    await vi.waitFor(() => {
      expect(requests).toContain("POST /api/auth/logout");
      expect(
        document.querySelector('[data-testid="settings-screen"]'),
      ).toBeNull();
    });
    expect(JSON.parse(secureStore.get(serversKey) ?? "[]")).toEqual([
      "https://other.example.com",
    ]);
    expect(secureStore.has(sessionKey)).toBe(false);
  });
});
