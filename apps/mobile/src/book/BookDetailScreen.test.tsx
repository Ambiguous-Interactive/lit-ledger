// @vitest-environment jsdom
import { focusManager } from "@tanstack/react-query";
import type { JSX as ReactJSX, ReactNode } from "react";
import {
  READING_STATUSES,
  type BookDetailPayload,
  type ReadingStatusValue,
} from "@lit-ledger/domain";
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
    accessibilityState,
    disabled,
  }: {
    children?: ReactNode;
    onPress?: () => void;
    testID?: string;
    accessibilityLabel?: string;
    accessibilityRole?: string;
    accessibilityState?: { disabled?: boolean; selected?: boolean };
    disabled?: boolean;
  }): ReactJSX.Element => (
    <button
      type="button"
      role={accessibilityRole}
      aria-label={accessibilityLabel}
      aria-pressed={accessibilityState?.selected === true ? true : undefined}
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
    TextInput: ({
      value,
      onChangeText,
      editable,
      testID,
      accessibilityLabel,
    }: {
      value?: string;
      onChangeText?: (text: string) => void;
      editable?: boolean;
      testID?: string;
      accessibilityLabel?: string;
    }): ReactJSX.Element => (
      <input
        aria-label={accessibilityLabel}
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

/** One captured reading-status API call, method plus parsed JSON body. */
interface StatusRequest {
  method: string;
  body: unknown;
}

/** One captured reading-progress API call, method plus parsed JSON body. */
interface ProgressRequest {
  method: string;
  body: unknown;
}

/** One captured content-report API call, method plus parsed JSON body. */
interface ReportRequest {
  method: string;
  body: unknown;
}

let replies: Map<string, Reply[]>;
let methodReplies: Map<string, Reply[]>;
let requests: string[];
let statusRequests: StatusRequest[];
let progressRequests: ProgressRequest[];
let reportRequests: ReportRequest[];
let root: Root;
let container: HTMLElement;
/** The chunks the fake sink captured before finish(). */
let sinkChunks: Uint8Array[];

function reply(path: string, ...answers: Reply[]): void {
  replies.set(path, answers);
}

/** Queues answers for one method at a path, taking precedence over reply(). */
function replyMethod(method: string, path: string, ...answers: Reply[]): void {
  methodReplies.set(`${method} ${path}`, answers);
}

function recordStatusRequest(
  path: string,
  init: RequestInit | undefined,
): void {
  if (!path.endsWith("/reading-status")) {
    return;
  }
  statusRequests.push({
    method: init?.method ?? "GET",
    body:
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as unknown)
        : undefined,
  });
}

function recordProgressRequest(
  path: string,
  init: RequestInit | undefined,
): void {
  if (!path.endsWith("/progress")) {
    return;
  }
  progressRequests.push({
    method: init?.method ?? "GET",
    body:
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as unknown)
        : undefined,
  });
}

function recordReportRequest(
  path: string,
  init: RequestInit | undefined,
): void {
  if (!path.endsWith("/report")) {
    return;
  }
  reportRequests.push({
    method: init?.method ?? "GET",
    body:
      typeof init?.body === "string"
        ? (JSON.parse(init.body) as unknown)
        : undefined,
  });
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

function statusReply(status: ReadingStatusValue): Reply {
  return {
    status: 200,
    body: {
      data: {
        id: 42,
        bookId: 1,
        status,
        updatedAt: "2026-12-15T12:00:00Z",
      },
    },
  };
}

function noStatusReply(): Reply {
  return {
    status: 404,
    body: { error: { code: 404, message: "no reading status recorded" } },
  };
}

function progressReply(percentage: number, device = "sidecar tablet"): Reply {
  return {
    status: 200,
    body: {
      data: {
        id: 43,
        bookId: 1,
        percentage,
        device,
        deviceId: "device-9",
        updatedAt: "2026-12-15T12:00:00Z",
      },
    },
  };
}

function noProgressReply(): Reply {
  return {
    status: 404,
    body: { error: { code: 404, message: "no reading progress recorded" } },
  };
}

function statusButton(status: ReadingStatusValue): HTMLButtonElement | null {
  return document.querySelector<HTMLButtonElement>(
    `[data-testid="book-status-${status}"]`,
  );
}

/** The one status whose choice is marked selected, or null for none. */
function selectedStatus(): ReadingStatusValue | null {
  for (const value of READING_STATUSES) {
    if (statusButton(value)?.getAttribute("aria-pressed") === "true") {
      return value;
    }
  }
  return null;
}

async function renderBookWithStatus(
  initial: Reply,
  { timeout = 1_000 }: { timeout?: number } = {},
): Promise<void> {
  storeSession("token-a");
  reply("/api/books/1", detail({}));
  reply("/api/book-epub-assets", assets([]));
  reply("/api/books/1/reading-status", initial);
  await renderDetail();
  await vi.waitFor(
    () => {
      expect(
        document.querySelector('[data-testid="book-status-control"]'),
      ).not.toBeNull();
      expect(
        document.querySelector('[data-testid="book-status-loading"]'),
      ).toBeNull();
    },
    { timeout },
  );
}

/**
 * Renders the detail screen and waits for the progress read to settle. The
 * settled control is either a row or nothing at all — no recorded progress
 * renders no control — so settledness is the loading note's absence.
 */
async function renderBookWithProgress(
  initial: Reply,
  { timeout = 1_000 }: { timeout?: number } = {},
): Promise<void> {
  storeSession("token-a");
  reply("/api/books/1", detail({}));
  reply("/api/book-epub-assets", assets([]));
  reply("/api/books/1/progress", initial);
  await renderDetail();
  await vi.waitFor(
    () => {
      // The settled control is either a row or nothing at all — no
      // recorded progress renders no control — so settledness is the read
      // having fired and the loading note being gone.
      expect(progressRequests.length).toBeGreaterThan(0);
      expect(
        document.querySelector('[data-testid="book-progress-loading"]'),
      ).toBeNull();
    },
    { timeout },
  );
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

/** Types into a mocked TextInput by dispatching a DOM input event. */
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

function reportReply(reason: string): Reply {
  return {
    status: 201,
    body: {
      data: {
        id: 91,
        libraryId: 5,
        bookId: 1,
        reportedUserId: null,
        reporterUserId: 7,
        reason,
        status: "open",
        dismissedByUserId: null,
        dismissalNote: null,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
      },
    },
  };
}

/** Renders a settled detail screen with no status, progress or files. */
async function renderBookForReport(): Promise<void> {
  storeSession("token-a");
  reply("/api/books/1", detail({}));
  reply("/api/book-epub-assets", assets([]));
  await renderDetail();
  await vi.waitFor(() => {
    expect(visibleText()).toContain("Dune");
  });
}

/** Opens the report prompt and types a reason without sending it. */
async function openReportPrompt(reason: string): Promise<void> {
  await press("book-report-open");
  await type("book-report-reason", reason);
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
  methodReplies = new Map();
  requests = [];
  statusRequests = [];
  progressRequests = [];
  reportRequests = [];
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
  // Books default to no reading status recorded; the detail screen's status
  // query reads this until a test queues a different answer.
  reply("/api/books/1/reading-status", noStatusReply());
  // Books default to no reading progress recorded; the detail screen's
  // progress query reads this until a test queues a different answer.
  reply("/api/books/1/progress", noProgressReply());
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input));
      requests.push(`${url.pathname}${url.search}`);
      recordStatusRequest(url.pathname, init);
      recordProgressRequest(url.pathname, init);
      recordReportRequest(url.pathname, init);
      const methodKey = `${init?.method ?? "GET"} ${url.pathname}`;
      const queue =
        methodReplies.get(methodKey) ?? replies.get(url.pathname) ?? [];
      const next = queue.length > 1 ? queue.shift() : queue[0];
      if (!next) {
        throw new TypeError(`unexpected request ${url.pathname}`);
      }
      if (next.status === 200 && ArrayBuffer.isView(next.body)) {
        return epubResponse(next.body as Uint8Array);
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

describe("book detail reading status", () => {
  it("renders four choices with none selected and no clear when nothing is recorded", async () => {
    await renderBookWithStatus(noStatusReply());

    for (const value of READING_STATUSES) {
      expect(statusButton(value)?.getAttribute("aria-pressed")).toBeNull();
    }
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).toBeNull();
    expect(statusRequests).toEqual([{ method: "GET", body: undefined }]);
  });

  it("sets a status from nothing", async () => {
    await renderBookWithStatus(noStatusReply());

    reply("/api/books/1/reading-status", statusReply("reading"));
    await press("book-status-reading");

    await vi.waitFor(() => {
      expect(selectedStatus()).toBe("reading");
    });
    expect(statusRequests).toContainEqual({
      method: "PUT",
      body: { status: "reading" },
    });
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).not.toBeNull();
  });

  it("moves from one status to another", async () => {
    await renderBookWithStatus(statusReply("want_to_read"));
    expect(selectedStatus()).toBe("want_to_read");

    reply("/api/books/1/reading-status", statusReply("reading"));
    await press("book-status-reading");

    await vi.waitFor(() => {
      expect(selectedStatus()).toBe("reading");
    });
    expect(statusRequests).toContainEqual({
      method: "PUT",
      body: { status: "reading" },
    });
    expect(statusRequests).not.toContainEqual({
      method: "DELETE",
      body: undefined,
    });
  });

  it("clears the recorded status", async () => {
    await renderBookWithStatus(statusReply("reading"));
    expect(selectedStatus()).toBe("reading");
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).not.toBeNull();

    // The DELETE succeeds with no body while the follow-up GET from the
    // invalidation reports no status recorded any more.
    replyMethod("DELETE", "/api/books/1/reading-status", {
      status: 200,
      body: {},
    });
    reply("/api/books/1/reading-status", noStatusReply());
    await press("book-status-clear");

    await vi.waitFor(() => {
      expect(selectedStatus()).toBeNull();
    });
    expect(statusRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).toBeNull();
  });

  it("keeps the recorded status on the screen when saving fails", async () => {
    await renderBookWithStatus(statusReply("reading"));
    expect(selectedStatus()).toBe("reading");

    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (
          url.pathname.endsWith("/reading-status") &&
          init?.method === "PUT"
        ) {
          recordStatusRequest(url.pathname, init);
          return new Response(
            JSON.stringify({ error: { code: 500, message: "save failed" } }),
            { status: 500 },
          );
        }
        return baseFetch(input, init);
      },
    );

    await press("book-status-reading");

    // The failed write keeps the previous status, never navigates, and the
    // row returns to an editable state with the failure surfaced.
    await vi.waitFor(() => {
      expect(statusButton("reading")?.disabled).toBe(false);
      expect(
        document.querySelector('[data-testid="book-status-save-error"]'),
      ).not.toBeNull();
    });
    expect(visibleText()).toContain("Couldn't save reading status.");
    expect(selectedStatus()).toBe("reading");
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).not.toBeNull();
    expect(router.back).not.toHaveBeenCalled();
    expect(router.navigate).not.toHaveBeenCalled();
    expect(statusRequests).toContainEqual({
      method: "PUT",
      body: { status: "reading" },
    });
  });

  it("blocks double presses while a change is in flight", async () => {
    await renderBookWithStatus(statusReply("reading"));

    let releasePut: (() => void) | null = null;
    const pendingPut = new Promise<Response>((resolve) => {
      releasePut = () => {
        resolve(
          new Response(JSON.stringify(statusReply("reading").body), {
            status: 200,
          }),
        );
      };
    });
    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (
          url.pathname.endsWith("/reading-status") &&
          init?.method === "PUT"
        ) {
          recordStatusRequest(url.pathname, init);
          return pendingPut;
        }
        return baseFetch(input, init);
      },
    );

    await press("book-status-reading");

    // The write is in flight, so every choice and the clear affordance
    // disable until it settles — a double press cannot interleave writes.
    await vi.waitFor(() => {
      expect(statusButton("reading")?.disabled).toBe(true);
    });
    for (const value of READING_STATUSES) {
      expect(statusButton(value)?.disabled).toBe(true);
    }
    expect(
      (
        document.querySelector(
          '[data-testid="book-status-clear"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(true);
    expect(selectedStatus()).toBe("reading");

    await React.act(async () => {
      releasePut?.();
    });
    await vi.waitFor(() => {
      expect(statusButton("reading")?.disabled).toBe(false);
    });
    expect(statusRequests).toContainEqual({
      method: "PUT",
      body: { status: "reading" },
    });
  });

  it("shows the just-saved status when the refetch after saving fails", async () => {
    await renderBookWithStatus(noStatusReply());

    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (
          url.pathname.endsWith("/reading-status") &&
          init?.method === "PUT"
        ) {
          recordStatusRequest(url.pathname, init);
          return new Response(JSON.stringify(statusReply("reading").body), {
            status: 200,
          });
        }
        if (url.pathname.endsWith("/reading-status")) {
          // Every revalidation read after the write keeps failing.
          return new Response(
            JSON.stringify({ error: { code: 500, message: "read failed" } }),
            { status: 500 },
          );
        }
        return baseFetch(input, init);
      },
    );

    await press("book-status-reading");

    // The upserted payload is installed into the cache on success, so the
    // selection and the clear affordance survive the failed refetch.
    await vi.waitFor(() => {
      expect(selectedStatus()).toBe("reading");
    });
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).not.toBeNull();
    expect(
      document.querySelector('[data-testid="book-status-save-error"]'),
    ).toBeNull();
    expect(statusRequests).toContainEqual({
      method: "PUT",
      body: { status: "reading" },
    });
  });

  it("clears the recorded status even when the refetch after clearing fails", async () => {
    await renderBookWithStatus(statusReply("reading"));

    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (
          url.pathname.endsWith("/reading-status") &&
          init?.method === "DELETE"
        ) {
          recordStatusRequest(url.pathname, init);
          return new Response(undefined, { status: 200 });
        }
        if (url.pathname.endsWith("/reading-status")) {
          return new Response(
            JSON.stringify({ error: { code: 500, message: "read failed" } }),
            { status: 500 },
          );
        }
        return baseFetch(input, init);
      },
    );

    await press("book-status-clear");

    // The cache installs null on success, so the control is back to the
    // empty state even though the revalidation read failed.
    await vi.waitFor(() => {
      expect(selectedStatus()).toBeNull();
    });
    expect(
      document.querySelector('[data-testid="book-status-clear"]'),
    ).toBeNull();
    expect(
      document.querySelector('[data-testid="book-status-save-error"]'),
    ).toBeNull();
    expect(statusRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
  });

  it("offers a retry when the status read fails", async () => {
    await renderBookWithStatus(
      {
        status: 500,
        body: { error: { code: 500, message: "status read failed" } },
      },
      { timeout: 10_000 },
    );

    expect(visibleText()).toContain("Couldn't load reading status.");
    expect(
      document.querySelector('[data-testid="book-status-retry"]'),
    ).not.toBeNull();
    expect(statusButton("reading")).toBeNull();

    reply("/api/books/1/reading-status", statusReply("reading"));
    await press("book-status-retry");

    await vi.waitFor(() => {
      expect(selectedStatus()).toBe("reading");
    });
  });

  it("shows a loading note while the status read is in flight", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([]));
    let releaseGet: (() => void) | null = null;
    const pendingGet = new Promise<Response>((resolve) => {
      releaseGet = () => {
        resolve(
          new Response(JSON.stringify(statusReply("reading").body), {
            status: 200,
          }),
        );
      };
    });
    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (url.pathname.endsWith("/reading-status")) {
          recordStatusRequest(url.pathname, init);
          return pendingGet;
        }
        return baseFetch(input, init);
      },
    );

    await renderDetail();
    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-status-control"]'),
      ).not.toBeNull();
    });
    expect(
      document.querySelector('[data-testid="book-status-loading"]'),
    ).not.toBeNull();
    expect(visibleText()).toContain("Loading status…");
    expect(statusButton("reading")).toBeNull();

    await React.act(async () => {
      releaseGet?.();
    });
    await vi.waitFor(() => {
      expect(selectedStatus()).toBe("reading");
    });
    expect(
      document.querySelector('[data-testid="book-status-loading"]'),
    ).toBeNull();
  });
});

describe("book detail reading progress", () => {
  it("renders no progress row when nothing is recorded", async () => {
    await renderBookWithProgress(noProgressReply());

    expect(
      document.querySelector('[data-testid="book-progress-row"]'),
    ).toBeNull();
    expect(
      document.querySelector('[data-testid="book-progress-clear"]'),
    ).toBeNull();
    expect(progressRequests).toEqual([{ method: "GET", body: undefined }]);
  });

  it("renders the recorded percentage, its device and the clear affordance", async () => {
    await renderBookWithProgress(progressReply(0.421, "sidecar tablet"));

    expect(visibleText()).toContain("42%");
    expect(visibleText()).toContain("sidecar tablet");
    expect(
      document.querySelector('[data-testid="book-progress-row"]'),
    ).not.toBeNull();
    expect(
      document.querySelector('[data-testid="book-progress-clear"]'),
    ).not.toBeNull();
    expect(progressRequests).toEqual([{ method: "GET", body: undefined }]);
  });

  it("clears the recorded progress", async () => {
    await renderBookWithProgress(progressReply(0.421, "sidecar tablet"));

    // The DELETE succeeds with no body while the follow-up GET from the
    // invalidation reports no progress recorded any more.
    replyMethod("DELETE", "/api/books/1/progress", {
      status: 200,
      body: {},
    });
    reply("/api/books/1/progress", noProgressReply());
    await press("book-progress-clear");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-progress-row"]'),
      ).toBeNull();
    });
    expect(progressRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
    expect(
      document.querySelector('[data-testid="book-progress-clear"]'),
    ).toBeNull();
  });

  it("treats a 404 clear as already cleared", async () => {
    await renderBookWithProgress(progressReply(0.421, "sidecar tablet"));

    // Another client cleared the position first: the DELETE answers 404,
    // and the follow-up GET from the invalidation agrees the position is
    // gone. That is a completed clear, not a failure.
    replyMethod("DELETE", "/api/books/1/progress", {
      status: 404,
      body: { error: { code: 404, message: "resource not found" } },
    });
    reply("/api/books/1/progress", noProgressReply());
    await press("book-progress-clear");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-progress-row"]'),
      ).toBeNull();
    });
    expect(visibleText()).not.toContain("Couldn't clear reading progress.");
    expect(progressRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
  });

  it("keeps the recorded progress on the screen when clearing fails", async () => {
    await renderBookWithProgress(progressReply(0.421, "sidecar tablet"));

    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (url.pathname.endsWith("/progress") && init?.method === "DELETE") {
          recordProgressRequest(url.pathname, init);
          return new Response(
            JSON.stringify({ error: { code: 500, message: "clear failed" } }),
            { status: 500 },
          );
        }
        return baseFetch(input, init);
      },
    );

    await press("book-progress-clear");

    // The failed write keeps the recorded position, never navigates, and
    // the row stays with the failure surfaced for another try.
    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-progress-clear-error"]'),
      ).not.toBeNull();
    });
    expect(visibleText()).toContain("Couldn't clear reading progress.");
    expect(
      document.querySelector('[data-testid="book-progress-row"]'),
    ).not.toBeNull();
    expect(
      document.querySelector('[data-testid="book-progress-clear"]'),
    ).not.toBeNull();
    expect(router.back).not.toHaveBeenCalled();
    expect(router.navigate).not.toHaveBeenCalled();
    expect(progressRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
  });

  it("blocks the clear affordance while the clear is in flight", async () => {
    await renderBookWithProgress(progressReply(0.421, "sidecar tablet"));

    let releaseDelete: (() => void) | null = null;
    const pendingDelete = new Promise<Response>((resolve) => {
      releaseDelete = () => {
        resolve(new Response(undefined, { status: 200 }));
      };
    });
    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (url.pathname.endsWith("/progress") && init?.method === "DELETE") {
          recordProgressRequest(url.pathname, init);
          return pendingDelete;
        }
        return baseFetch(input, init);
      },
    );

    await press("book-progress-clear");

    // The clear is in flight, so the affordance disables until it settles
    // — a double press cannot interleave two writes.
    await vi.waitFor(() => {
      expect(
        (
          document.querySelector(
            '[data-testid="book-progress-clear"]',
          ) as HTMLButtonElement
        ).disabled,
      ).toBe(true);
    });

    await React.act(async () => {
      releaseDelete?.();
    });
    await vi.waitFor(() => {
      expect(
        (
          document.querySelector(
            '[data-testid="book-progress-clear"]',
          ) as HTMLButtonElement
        ).disabled,
      ).toBe(false);
    });
    expect(progressRequests).toContainEqual({
      method: "DELETE",
      body: undefined,
    });
  });

  it("offers a retry when the progress read fails", async () => {
    await renderBookWithProgress(
      {
        status: 500,
        body: { error: { code: 500, message: "progress read failed" } },
      },
      { timeout: 10_000 },
    );

    expect(visibleText()).toContain("Couldn't load reading progress.");
    expect(
      document.querySelector('[data-testid="book-progress-retry"]'),
    ).not.toBeNull();
    expect(
      document.querySelector('[data-testid="book-progress-row"]'),
    ).toBeNull();

    reply("/api/books/1/progress", progressReply(0.1, "web reader"));
    await press("book-progress-retry");

    await vi.waitFor(() => {
      expect(visibleText()).toContain("10%");
    });
    expect(visibleText()).toContain("web reader");
  });

  it("shows a loading note while the progress read is in flight", async () => {
    storeSession("token-a");
    reply("/api/books/1", detail({}));
    reply("/api/book-epub-assets", assets([]));
    let releaseGet: (() => void) | null = null;
    const pendingGet = new Promise<Response>((resolve) => {
      releaseGet = () => {
        resolve(
          new Response(JSON.stringify(progressReply(0.1, "web reader").body), {
            status: 200,
          }),
        );
      };
    });
    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (url.pathname.endsWith("/progress")) {
          recordProgressRequest(url.pathname, init);
          return pendingGet;
        }
        return baseFetch(input, init);
      },
    );

    await renderDetail();
    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-progress-control"]'),
      ).not.toBeNull();
    });
    expect(
      document.querySelector('[data-testid="book-progress-loading"]'),
    ).not.toBeNull();
    expect(visibleText()).toContain("Loading progress…");
    expect(
      document.querySelector('[data-testid="book-progress-row"]'),
    ).toBeNull();

    await React.act(async () => {
      releaseGet?.();
    });
    await vi.waitFor(() => {
      expect(visibleText()).toContain("10%");
    });
    expect(
      document.querySelector('[data-testid="book-progress-loading"]'),
    ).toBeNull();
  });
});

describe("book detail report control", () => {
  it("opens the prompt and only sends on an explicit second press", async () => {
    await renderBookForReport();

    await press("book-report-open");
    expect(
      document.querySelector('[data-testid="book-report-reason"]'),
    ).not.toBeNull();
    await type("book-report-reason", "Wrong cover edition");

    // Typing the reason alone never touches the API; the send press does.
    expect(requests.filter((path) => path.endsWith("/report"))).toEqual([]);

    replyMethod(
      "POST",
      "/api/books/1/report",
      reportReply("Wrong cover edition"),
    );
    await press("book-report-send");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-sent"]'),
      ).not.toBeNull();
    });
    expect(reportRequests).toEqual([
      { method: "POST", body: { reason: "Wrong cover edition" } },
    ]);
    // The prompt collapsed into the sent note.
    expect(
      document.querySelector('[data-testid="book-report-send"]'),
    ).toBeNull();
    expect(
      document.querySelector('[data-testid="book-report-reason"]'),
    ).toBeNull();
    expect(visibleText()).toContain("Report sent to your library admins.");
  });

  it("blocks the send press until a reason is written", async () => {
    await renderBookForReport();

    await press("book-report-open");
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-send"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(true);

    await type("book-report-reason", "   ");
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-send"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(true);

    await type("book-report-reason", "Spam listing");
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-send"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(false);
    expect(reportRequests).toEqual([]);
  });

  it("cancels back to the closed control without sending", async () => {
    await renderBookForReport();

    await openReportPrompt("Not needed — cancelled");
    await press("book-report-cancel");

    expect(
      document.querySelector('[data-testid="book-report-send"]'),
    ).toBeNull();
    expect(
      document.querySelector('[data-testid="book-report-sent"]'),
    ).toBeNull();
    expect(reportRequests).toEqual([]);
    expect(visibleText()).toContain("Report to library admin");
  });

  it("maps a 403 refusal to friendly copy and keeps the prompt for a retry", async () => {
    await renderBookForReport();

    replyMethod("POST", "/api/books/1/report", {
      status: 403,
      body: { error: { code: 403, message: "forbidden" } },
    });
    await openReportPrompt("Membership lapsed?");
    await press("book-report-send");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-error"]'),
      ).not.toBeNull();
    });
    expect(visibleText()).toContain(
      "Only members of this book's library can report it.",
    );
    expect(
      document.querySelector('[data-testid="book-report-sent"]'),
    ).toBeNull();
    // The prompt stays open with the send affordance ready for a retry.
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-send"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(false);

    replyMethod(
      "POST",
      "/api/books/1/report",
      reportReply("Membership lapsed?"),
    );
    await press("book-report-send");
    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-sent"]'),
      ).not.toBeNull();
    });
    expect(reportRequests).toEqual([
      { method: "POST", body: { reason: "Membership lapsed?" } },
      { method: "POST", body: { reason: "Membership lapsed?" } },
    ]);
  });

  it("maps a 400 refusal to the reason guidance", async () => {
    await renderBookForReport();

    replyMethod("POST", "/api/books/1/report", {
      status: 400,
      body: { error: { code: 400, message: "invalid reason" } },
    });
    await openReportPrompt("Too long: " + "x".repeat(2100));
    await press("book-report-send");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-error"]'),
      ).not.toBeNull();
    });
    expect(visibleText()).toContain(
      "Add a short reason (1–2000 characters) and send again.",
    );
    expect(
      document.querySelector('[data-testid="book-report-sent"]'),
    ).toBeNull();
  });

  it("clears a failed submission's error when the reason is edited", async () => {
    await renderBookForReport();

    replyMethod("POST", "/api/books/1/report", {
      status: 403,
      body: { error: { code: 403, message: "forbidden" } },
    });
    await openReportPrompt("Membership lapsed?");
    await press("book-report-send");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-error"]'),
      ).not.toBeNull();
    });
    expect(visibleText()).toContain(
      "Only members of this book's library can report it.",
    );

    // Editing the reason starts a fresh attempt: the stale failure goes.
    await type("book-report-reason", "Renewed my membership");
    expect(
      document.querySelector('[data-testid="book-report-error"]'),
    ).toBeNull();
    expect(visibleText()).not.toContain(
      "Only members of this book's library can report it.",
    );
    // The prompt stays open for a corrected send.
    expect(
      document.querySelector('[data-testid="book-report-send"]'),
    ).not.toBeNull();
  });

  it("clears a failed submission's error when the panel is reopened", async () => {
    await renderBookForReport();

    replyMethod("POST", "/api/books/1/report", {
      status: 403,
      body: { error: { code: 403, message: "forbidden" } },
    });
    await openReportPrompt("Membership lapsed?");
    await press("book-report-send");

    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-error"]'),
      ).not.toBeNull();
    });

    // Cancel closes the panel; reopening starts fresh with no stale
    // failure carried over from the abandoned attempt.
    await press("book-report-cancel");
    await press("book-report-open");
    expect(
      document.querySelector('[data-testid="book-report-error"]'),
    ).toBeNull();
    expect(visibleText()).not.toContain(
      "Only members of this book's library can report it.",
    );
    expect(
      document.querySelector('[data-testid="book-report-reason"]'),
    ).not.toBeNull();
  });

  it("blocks every affordance while the send is in flight", async () => {
    await renderBookForReport();

    let releasePost: (() => void) | null = null;
    const pendingPost = new Promise<Response>((resolve) => {
      releasePost = () => {
        resolve(
          new Response(JSON.stringify(reportReply("Slow send").body), {
            status: 201,
          }),
        );
      };
    });
    const baseFetch = globalThis.fetch;
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input));
        if (url.pathname.endsWith("/report")) {
          recordReportRequest(url.pathname, init);
          return pendingPost;
        }
        return baseFetch(input, init);
      },
    );

    await openReportPrompt("Slow send");
    await press("book-report-send");

    // The write is in flight: send and cancel disable and the input is
    // read-only, so a double press cannot file two reports.
    await vi.waitFor(() => {
      expect(
        (
          document.querySelector(
            '[data-testid="book-report-send"]',
          ) as HTMLButtonElement
        ).disabled,
      ).toBe(true);
    });
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-cancel"]',
        ) as HTMLButtonElement
      ).disabled,
    ).toBe(true);
    expect(
      (
        document.querySelector(
          '[data-testid="book-report-reason"]',
        ) as HTMLInputElement
      ).readOnly,
    ).toBe(true);
    expect(visibleText()).toContain("Sending…");

    await React.act(async () => {
      releasePost?.();
    });
    await vi.waitFor(() => {
      expect(
        document.querySelector('[data-testid="book-report-sent"]'),
      ).not.toBeNull();
    });
    expect(reportRequests).toEqual([
      { method: "POST", body: { reason: "Slow send" } },
    ]);
  });
});
