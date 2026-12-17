// @vitest-environment jsdom
import { focusManager } from "@tanstack/react-query";
import type { JSX as ReactJSX, ReactNode } from "react";
import type { BookPayload } from "@lit-ledger/domain";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MobileAuthProvider, useMobileAuth } from "../auth/AuthProvider";
import { MobileQueryProvider } from "../data/MobileQueryProvider";
import { ThemeProvider } from "../theme/ThemeProvider";
import CatalogScreen from "./CatalogScreen";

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
  }: {
    children?: ReactNode;
    onPress?: () => void;
    testID?: string;
    accessibilityLabel?: string;
    accessibilityRole?: string;
  }): ReactJSX.Element => (
    <button
      type="button"
      role={accessibilityRole}
      aria-label={accessibilityLabel}
      data-testid={testID}
      onClick={onPress}
    >
      {children}
    </button>
  );
  const TextInput = ({
    value,
    onChangeText,
    testID,
    placeholder,
    onSubmitEditing,
  }: {
    value: string;
    onChangeText: (text: string) => void;
    testID?: string;
    placeholder?: string;
    onSubmitEditing?: () => void;
  }): ReactJSX.Element => (
    <input
      data-testid={testID}
      placeholder={placeholder}
      value={value}
      onChange={(event) => onChangeText(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === "Enter") {
          onSubmitEditing?.();
        }
      }}
    />
  );
  return {
    AppState: { addEventListener: () => ({ remove: () => {} }) },
    ActivityIndicator: (): ReactJSX.Element => (
      <div role="status">activity indicator</div>
    ),
    Pressable,
    ScrollView: ({ children }: { children?: ReactNode }): ReactJSX.Element => (
      <div>{children}</div>
    ),
    StyleSheet: { create: (styles: unknown) => styles },
    Text,
    TextInput,
    View,
    useColorScheme: () => "light",
  };
});

const baseUrl = "https://library.example.com";
const sessionKey = "lit-ledger.mobile.session.v1";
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

interface Reply {
  status: number;
  body: unknown;
}

let replies: Map<string, Reply[]>;
let requests: string[];
let root: Root;
let container: HTMLElement;

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

function listReply(data: BookPayload[], total: number, offset = 0): Reply {
  return {
    status: 200,
    body: { data, meta: { total, limit: 20, offset } },
  };
}

function book(id: number, title: string): BookPayload {
  return {
    id,
    title,
    source: "manual",
    mediaType: "digital",
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
    hasCover: false,
    coverGeneration: 0,
  };
}

function library(
  id: number,
  name: string,
): {
  id: number;
  name: string;
  createdAt: string;
  updatedAt: string;
} {
  return {
    id,
    name,
    createdAt: "2026-12-01T00:00:00Z",
    updatedAt: "2026-12-01T00:00:00Z",
  };
}

function forbidden(): Reply {
  return {
    status: 403,
    body: { error: { code: 403, message: "forbidden" } },
  };
}

async function renderCatalog(): Promise<void> {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  await React.act(async () => {
    root.render(
      <ThemeProvider>
        <MobileAuthProvider>
          <MobileQueryProvider>
            <CatalogRoute />
          </MobileQueryProvider>
        </MobileAuthProvider>
      </ThemeProvider>,
    );
  });
}

// Mirrors app/catalog.tsx: the screen mounts only once the session is
// authenticated, which is also when the query provider holds API options.
function CatalogRoute(): React.JSX.Element | null {
  const { status } = useMobileAuth();
  return status === "authenticated" ? <CatalogScreen /> : null;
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

async function typeSearchText(text: string): Promise<void> {
  const input = document.querySelector(
    '[data-testid="catalog-search"]',
  ) as HTMLInputElement | null;
  if (!input) {
    throw new Error("no search input");
  }
  await React.act(async () => {
    const setValue =
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")
        ?.set ??
      ((current: string) => {
        input.value = current;
      });
    setValue.call(input, text);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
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
  requests = [];
  router.push.mockReset();
  router.back.mockReset();
  // The provider validates the stored session with /api/auth/me on mount.
  reply("/api/auth/me", { status: 200, body: { data: principal } });
  vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
    const url = new URL(String(input));
    const libraryId = url.searchParams.get("libraryId");
    const requestKey =
      libraryId === null
        ? url.pathname
        : `${url.pathname}?libraryId=${libraryId}`;
    requests.push(`${url.pathname}${url.search}`);
    const queue = replies.get(requestKey) ?? [];
    const next = queue.length > 1 ? queue.shift() : queue[0];
    if (!next) {
      throw new TypeError(`unexpected request ${requestKey}`);
    }
    return new Response(JSON.stringify(next.body), { status: next.status });
  });
});

afterEach(async () => {
  await React.act(async () => root.unmount());
  container.remove();
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
});

describe("catalog screen", () => {
  it("renders the library switcher and the paginated book list", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: {
        data: [library(5, "Family Shelf")],
        meta: { total: 1, limit: 20, offset: 0 },
      },
    });
    reply(
      "/api/books",
      listReply([book(1, "Dune"), book(2, "Hyperion")], 3),
      listReply([book(3, "Ilium")], 3, 2),
    );
    reply("/api/books?libraryId=5", listReply([book(1, "Dune")], 1));

    await renderCatalog();

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
      expect(visibleText()).toContain("Hyperion");
    });
    expect(visibleText()).toContain("All libraries");
    expect(visibleText()).toContain("Family Shelf");
    expect(visibleText()).toContain("Load more books");
    expect(
      requests.some((request) =>
        /\/api\/books\?limit=20&offset=0$/.test(request),
      ),
    ).toBe(true);

    await press("catalog-load-more");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Ilium");
    });
    const pageRequests = requests.filter((request) =>
      request.startsWith("/api/books?"),
    );
    expect(pageRequests.some((request) => request.includes("offset=2"))).toBe(
      true,
    );
    // Two pages cover the whole catalog, so the affordance disappears.
    expect(visibleText()).not.toContain("Load more books");
  });

  it("opens a book's detail route from its catalog row", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: {
        data: [library(5, "Family Shelf")],
        meta: { total: 1, limit: 20, offset: 0 },
      },
    });
    reply("/api/books", listReply([book(1, "Dune")], 1));

    await renderCatalog();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
    });

    await press("book-1");
    expect(router.push).toHaveBeenCalledWith({
      pathname: "/book/[id]",
      params: { id: "1" },
    });
  });

  it("scopes the list and the search to the selected library", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: {
        data: [library(5, "Family Shelf")],
        meta: { total: 1, limit: 20, offset: 0 },
      },
    });
    reply("/api/books", listReply([book(1, "Dune")], 1));
    reply("/api/books?libraryId=5", listReply([book(9, "Shelf Dune")], 1));
    reply("/api/search?libraryId=5", listReply([book(9, "Shelf Dune")], 1));

    await renderCatalog();
    await vi.waitFor(() => expect(visibleText()).toContain("Dune"));

    await press("library-chip-5");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Shelf Dune");
      expect(
        requests.some((request) =>
          request.startsWith("/api/books?libraryId=5"),
        ),
      ).toBe(true);
    });

    await typeSearchText("Dune");
    await press("catalog-search-submit");

    await vi.waitFor(() => {
      expect(
        requests.some(
          (request) =>
            request.startsWith("/api/search?q=Dune") &&
            request.includes("libraryId=5"),
        ),
      ).toBe(true);
      expect(visibleText()).toContain("Shelf Dune");
    });

    await press("catalog-search-clear");

    await vi.waitFor(() => {
      expect(visibleText()).not.toContain("No books match");
    });
  });

  it("shows an empty state when the library has no books", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: { data: [], meta: { total: 0, limit: 20, offset: 0 } },
    });
    reply("/api/books", listReply([], 0));

    await renderCatalog();

    await vi.waitFor(() => {
      expect(visibleText()).toContain("No books yet");
    });
  });

  it("shows a no-match state when the search finds nothing", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: { data: [], meta: { total: 0, limit: 20, offset: 0 } },
    });
    reply("/api/books", listReply([], 0));
    reply("/api/search", listReply([], 0));

    await renderCatalog();
    await vi.waitFor(() => expect(visibleText()).toContain("No books yet"));

    await typeSearchText("Ilium");
    await press("catalog-search-submit");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("No books match your search.");
      expect(
        requests.some((request) => request.startsWith("/api/search?q=Ilium")),
      ).toBe(true);
    });
  });

  it("shows an error state and recovers on retry", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: { data: [], meta: { total: 0, limit: 20, offset: 0 } },
    });
    reply(
      "/api/books",
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      listReply([book(1, "Dune")], 1),
    );

    await renderCatalog();

    // A 5xx answer retries twice before surfacing as an error state.
    await vi.waitFor(
      () => {
        expect(visibleText()).toContain("Couldn't load your books.");
      },
      { timeout: 20_000 },
    );
    expect(visibleText()).not.toContain("Dune");

    await press("catalog-retry");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
    });
  });

  it("signs out from the catalog and returns to the entry screen", async () => {
    storeSession("token-a");
    reply("/api/libraries", {
      status: 200,
      body: { data: [], meta: { total: 0, limit: 20, offset: 0 } },
    });
    reply("/api/books", listReply([], 0));
    reply("/api/auth/logout", {
      status: 200,
      body: { data: { status: "signed-out" } },
    });

    await renderCatalog();
    await vi.waitFor(() => expect(visibleText()).toContain("Your catalog"));

    await press("catalog-sign-out");

    await vi.waitFor(() => {
      expect(
        requests.some((request) => request.startsWith("/api/auth/logout")),
      ).toBe(true);
      expect(secureStore.has(sessionKey)).toBe(false);
    });
    // The route renders nothing once the session is gone.
    await vi.waitFor(() => {
      expect(visibleText()).not.toContain("Your catalog");
    });
  });

  it("shows a library load failure with retry and recovers", async () => {
    storeSession("token-a");
    reply(
      "/api/libraries",
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      { status: 500, body: { error: { code: 500, message: "boom" } } },
      {
        status: 200,
        body: {
          data: [library(5, "Family Shelf")],
          meta: { total: 1, limit: 20, offset: 0 },
        },
      },
    );
    reply("/api/books", listReply([book(1, "Dune")], 1));

    await renderCatalog();

    // A 5xx answer retries twice before the switcher surfaces the failure.
    await vi.waitFor(
      () => {
        expect(visibleText()).toContain("Couldn't load your libraries.");
      },
      { timeout: 20_000 },
    );
    expect(visibleText()).not.toContain("Family Shelf");

    await press("libraries-retry");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Family Shelf");
      expect(visibleText()).not.toContain("Couldn't load your libraries.");
    });
  });

  it("falls back to every library when a scoped request answers 403", async () => {
    storeSession("token-a");
    reply(
      "/api/libraries",
      {
        status: 200,
        body: {
          data: [library(5, "Family Shelf")],
          meta: { total: 1, limit: 20, offset: 0 },
        },
      },
      {
        status: 200,
        body: { data: [], meta: { total: 0, limit: 20, offset: 0 } },
      },
    );
    // The unscoped union still holds the book until the refetch runs after
    // the 403, when the membership is gone and the shelf is empty.
    reply("/api/books", listReply([book(1, "Dune")], 1), listReply([], 0));
    reply("/api/books?libraryId=5", forbidden());

    await renderCatalog();
    await vi.waitFor(() => expect(visibleText()).toContain("Dune"));

    await press("library-chip-5");

    await vi.waitFor(() => {
      expect(visibleText()).toContain(
        "You no longer have access to that library",
      );
    });
    await vi.waitFor(() => {
      expect(visibleText()).toContain("No books yet");
      expect(visibleText()).not.toContain("Dune");
      expect(visibleText()).not.toContain("Family Shelf");
    });
    expect(
      requests.some((request) => request.startsWith("/api/books?libraryId=5")),
    ).toBe(true);
  });
});
