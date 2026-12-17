// @vitest-environment jsdom
import { focusManager } from "@tanstack/react-query";
import type { JSX as ReactJSX, ReactNode } from "react";
import type { BookDetailPayload } from "@lit-ledger/domain";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MobileAuthProvider, useMobileAuth } from "../auth/AuthProvider";
import { MobileQueryProvider } from "../data/MobileQueryProvider";
import { ThemeProvider } from "../theme/ThemeProvider";
import BookDetailScreen from "./BookDetailScreen";

const secureStore = vi.hoisted(() => new Map<string, string>());
const router = vi.hoisted(() => ({
  back: vi.fn(),
  canGoBack: vi.fn((): boolean => true),
  navigate: vi.fn(),
}));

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

// The expo-backed save/share helpers are platform code; the interaction
// tests replace them so a download is observable without a device.
const shareEpub = vi.hoisted(() => ({
  openEpubSink: vi.fn<
    (fileName: string) => Promise<{
      write: (chunk: Uint8Array) => Promise<void>;
      finish: () => Promise<string>;
      discard: () => void;
    }>
  >(),
  openEpubWithReader: vi.fn<(uri: string) => Promise<void>>(),
}));

vi.mock("./shareEpub", () => shareEpub);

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
    Pressable,
    ScrollView: ({ children }: { children?: ReactNode }): ReactJSX.Element => (
      <div>{children}</div>
    ),
    StyleSheet: { create: (styles: unknown) => styles },
    Text,
    TextInput: (): ReactJSX.Element => <input readOnly />,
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
/** The chunks the fake sink captured before finish(). */
let sinkChunks: Uint8Array[];

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

function detail(book: Partial<BookDetailPayload>): Reply {
  return {
    status: 200,
    body: {
      data: {
        id: 1,
        libraryId: 5,
        title: "Dune",
        source: "manual",
        mediaType: "digital",
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
        hasCover: false,
        coverGeneration: 0,
        ...book,
      },
    },
  };
}

function assets(files: { id: string; sizeBytes: number }[]): Reply {
  return {
    status: 200,
    body: {
      data: files.map((file) => ({
        id: file.id,
        libraryId: 5,
        editionId: 11,
        format: "epub",
        sizeBytes: file.sizeBytes,
        publishedAt: "2026-12-10T00:00:00Z",
      })),
      meta: { total: files.length, limit: 20, offset: 0 },
    },
  };
}

function epubResponse(bytes: Uint8Array): Response {
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      // Two chunks so the streamed progress is observable.
      controller.enqueue(bytes.slice(0, Math.ceil(bytes.length / 2)));
      controller.enqueue(bytes.slice(Math.ceil(bytes.length / 2)));
      controller.close();
    },
  });
  return new Response(stream, {
    status: 200,
    headers: {
      "Content-Type": "application/epub+zip",
      "Content-Length": String(bytes.length),
    },
  });
}

async function renderDetail(bookId = 1): Promise<void> {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
  await React.act(async () => {
    root.render(
      <ThemeProvider>
        <MobileAuthProvider>
          <MobileQueryProvider>
            <DetailRoute bookId={bookId} />
          </MobileQueryProvider>
        </MobileAuthProvider>
      </ThemeProvider>,
    );
  });
}

// Mirrors app/book/[id].tsx: the screen mounts only once the session is
// authenticated, which is also when the query provider holds API options.
function DetailRoute({ bookId }: { bookId: number }): React.JSX.Element | null {
  const { status } = useMobileAuth();
  return status === "authenticated" ? (
    <BookDetailScreen bookId={bookId} />
  ) : null;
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

const epubBytes = new TextEncoder().encode("PK\u0003\u0004fake-epub-bytes");

beforeEach(() => {
  (
    globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
  ).IS_REACT_ACT_ENVIRONMENT = true;
  secureStore.clear();
  replies = new Map();
  requests = [];
  sinkChunks = [];
  router.back.mockReset();
  router.canGoBack.mockReset().mockReturnValue(true);
  router.navigate.mockReset();
  shareEpub.openEpubSink.mockReset();
  shareEpub.openEpubSink.mockImplementation(async (fileName: string) => {
    const chunks: Uint8Array[] = [];
    return {
      write: async (chunk: Uint8Array) => {
        chunks.push(chunk);
      },
      finish: async () => {
        sinkChunks.length = 0;
        sinkChunks.push(...chunks);
        return `file:///cache/${fileName}`;
      },
      discard: () => {},
    };
  });
  shareEpub.openEpubWithReader.mockReset();
  shareEpub.openEpubWithReader.mockResolvedValue(undefined);
  // The provider validates the stored session with /api/auth/me on mount.
  reply("/api/auth/me", { status: 200, body: { data: principal } });
  vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
    const url = new URL(String(input));
    requests.push(`${url.pathname}${url.search}`);
    const queue = replies.get(url.pathname) ?? [];
    const next = queue.length > 1 ? queue.shift() : queue[0];
    if (!next) {
      throw new TypeError(`unexpected request ${url.pathname}`);
    }
    if (next.status === 200 && ArrayBuffer.isView(next.body)) {
      return epubResponse(next.body as Uint8Array);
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

describe("book detail screen", () => {
  it("renders the book's metadata and its clean published files", async () => {
    storeSession("token-a");
    reply(
      "/api/books/1",
      detail({
        subtitle: "The Fresh Dune",
        description: "A desert epic.",
        publisher: { id: 3, name: "Chilton" },
        series: { id: 9, name: "Dune Saga", position: 1 },
        pageCount: 412,
        language: "en",
        publicationDate: "1965-08-01",
      }),
    );
    reply(
      "/api/book-epub-assets",
      assets([{ id: "asset-1", sizeBytes: 734_003_200 }]),
    );

    await renderDetail();

    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
    });
    expect(visibleText()).toContain("The Fresh Dune");
    expect(visibleText()).toContain("A desert epic.");
    expect(visibleText()).toContain("Chilton");
    expect(visibleText()).toContain("Dune Saga");
    expect(visibleText()).toContain("412");
    // The published EPUB asset row carries its format and readable size.
    expect(visibleText()).toContain("EPUB");
    expect(visibleText()).toContain("700.0 MB");
    expect(requests).toContain("/api/books/1");
    expect(requests).toContain("/api/book-epub-assets?bookId=1");
  });

  it("reports download progress and hands the file to the share sheet", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply(
      "/api/book-epub-assets",
      assets([{ id: "asset-1", sizeBytes: epubBytes.length }]),
    );
    reply("/api/book-epub-asset-download", {
      status: 200,
      body: epubBytes,
    });
    await renderDetail();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("EPUB");
    });

    const progress: string[] = [];
    shareEpub.openEpubSink.mockImplementation(async (fileName: string) => {
      progress.push("open");
      const chunks: Uint8Array[] = [];
      return {
        write: async (chunk: Uint8Array) => {
          progress.push("write");
          chunks.push(chunk);
        },
        finish: async () => {
          progress.push("finish");
          sinkChunks.length = 0;
          sinkChunks.push(...chunks);
          return `file:///cache/${fileName}`;
        },
        discard: () => {},
      };
    });
    shareEpub.openEpubWithReader.mockImplementation(async () => {
      progress.push("share");
    });

    await press("book-file-open-asset-1");

    // The download streamed both chunks into the cache sink before the file
    // was finished and handed to the system share sheet.
    await vi.waitFor(() => {
      expect(progress).toEqual(["open", "write", "write", "finish", "share"]);
    });
    expect(shareEpub.openEpubSink).toHaveBeenCalledTimes(1);
    // The cache name carries the asset id and a per-download token, so
    // concurrent downloads of identically named books cannot collide.
    const requestedName = shareEpub.openEpubSink.mock.calls[0][0];
    expect(requestedName).toMatch(/^Dune-asset-1-[a-z0-9]{6}\.epub$/);
    expect(sinkChunks).toHaveLength(2);
    expect(sinkChunks[0].byteLength).toBe(Math.ceil(epubBytes.length / 2));
    expect(sinkChunks[1].byteLength).toBe(Math.floor(epubBytes.length / 2));
    expect(shareEpub.openEpubWithReader).toHaveBeenCalledWith(
      `file:///cache/${requestedName}`,
    );
  });

  it.each([
    ["an ASCII title that alone exceeds a component name", "B".repeat(300)],
    ["a CJK title whose UTF-8 bytes exceed a component name", "书".repeat(150)],
  ])(
    "caps the cache file name at one component for %s",
    async (_name, title) => {
      storeSession("token-a");
      reply("/api/books/1", detail({ title }));
      reply(
        "/api/book-epub-assets",
        assets([{ id: "asset-1", sizeBytes: 10 }]),
      );
      reply("/api/book-epub-asset-download", {
        status: 200,
        body: new Uint8Array([1, 2, 3]),
      });
      await renderDetail();
      await vi.waitFor(() => {
        expect(visibleText()).toContain("EPUB");
      });

      await press("book-file-open-asset-1");
      await vi.waitFor(() => {
        expect(shareEpub.openEpubSink).toHaveBeenCalledTimes(1);
      });

      const requestedName = shareEpub.openEpubSink.mock.calls[0][0];
      expect(new TextEncoder().encode(requestedName).length).toBeLessThan(255);
      // The truncated name still identifies the book, its asset and the
      // download token.
      expect(requestedName).toMatch(/-asset-1-[a-z0-9]{6}\.epub$/);
    },
  );

  it("shows a retryable failure when the download request fails", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([{ id: "asset-1", sizeBytes: 10 }]));
    await renderDetail();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("EPUB");
    });

    vi.stubGlobal(
      "fetch",
      async () => new Response("network dropped", { status: 500 }),
    );

    await press("book-file-open-asset-1");
    expect(visibleText()).toContain("download failed");
    expect(shareEpub.openEpubWithReader).not.toHaveBeenCalled();

    // Retry the same file with a healthy server: the error clears and the
    // share sheet receives the bytes.
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = new URL(String(input));
      if (url.pathname === "/api/book-epub-asset-download") {
        return epubResponse(epubBytes);
      }
      throw new TypeError(`unexpected request ${url.pathname}`);
    });
    await press("book-file-retry-asset-1");
    expect(shareEpub.openEpubWithReader).toHaveBeenCalledTimes(1);
  });

  it("says an asset outside the caller's scope is unavailable", async () => {
    // The server answers 404 for a published asset outside the caller's
    // scope; the screen must not offer the file as if it were clean.
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([{ id: "asset-1", sizeBytes: 10 }]));
    await renderDetail();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("EPUB");
    });

    vi.stubGlobal(
      "fetch",
      async () =>
        new Response(
          JSON.stringify({
            error: { code: 404, message: "not found" },
          }),
          { status: 404 },
        ),
    );

    await press("book-file-open-asset-1");
    expect(visibleText()).toContain("isn't available");
    expect(shareEpub.openEpubSink).not.toHaveBeenCalled();
    expect(shareEpub.openEpubWithReader).not.toHaveBeenCalled();
  });

  it("says a book outside the caller's scope is unavailable", async () => {
    storeSession("token-a");
    reply("/api/books/1", {
      status: 404,
      body: { error: { code: 404, message: "not found" } },
    });
    await renderDetail();

    await vi.waitFor(() => {
      expect(visibleText()).toContain("isn't available");
    });
    expect(visibleText()).not.toContain("EPUB");
  });

  it("returns to the catalog", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([]));
    await renderDetail();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
    });

    await press("book-detail-back");
    expect(router.back).toHaveBeenCalledTimes(1);
  });

  it("falls back to the catalog when a cold deep link left no history", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([]));
    router.canGoBack.mockReturnValue(false);
    await renderDetail();
    await vi.waitFor(() => {
      expect(visibleText()).toContain("Dune");
    });

    await press("book-detail-back");
    expect(router.back).not.toHaveBeenCalled();
    expect(router.navigate).toHaveBeenCalledWith("/catalog");
  });
});
