import "@testing-library/jest-dom/vitest";
import { afterAll, afterEach, beforeAll, expect, vi } from "vitest";
import { cleanup, configure } from "@testing-library/react";
import { HttpNetworkFrame } from "msw/experimental";
import { server } from "./msw-server";
import { __resetAuthTokenForTests } from "@/lib/auth-token";

// ---------------------------------------------------------------------------
// Async wait budget
// ---------------------------------------------------------------------------
//
// testing-library's `waitFor` defaults to 1000ms, independent of vitest's
// `testTimeout`. That mismatch is a latent flake source: vitest.config.ts
// declares a 15s budget, so the suite reads as generous while every individual
// wait actually gives up after one second. Tests that mount a lazy route and
// wait on an MSW-backed fetch sit close to that line and tip over on the
// slowest runner (windows-latest) whenever dependency timing shifts.
//
// 5s is comfortably inside the 15s test timeout, so a genuinely broken
// assertion still fails within the test's own budget rather than hanging.
configure({ asyncUtilTimeout: 5_000 });

// ---------------------------------------------------------------------------
// MSW lifecycle
// ---------------------------------------------------------------------------

const unhandledRequests: string[] = [];

function describeUnhandledRequest(request: Request): string {
  try {
    const url = new URL(request.url);
    return `${request.method} ${url.pathname}${url.search}`;
  } catch {
    return `${request.method} ${request.url}`;
  }
}

beforeAll(() => {
  server.listen({
    onUnhandledFrame({ frame, defaults }) {
      if (frame instanceof HttpNetworkFrame) {
        unhandledRequests.push(describeUnhandledRequest(frame.data.request));
      }
      // Keep all unhandled network traffic in strict mode.
      defaults.error();
    },
  });
});

afterEach(() => {
  if (typeof document !== "undefined") {
    cleanup();
  }
  server.resetHandlers();
  if (typeof sessionStorage !== "undefined") {
    sessionStorage.clear();
  }
  // Reset the auth session between tests: clear the persisted token and the
  // module-level token singleton so a seeded session from one test never
  // bleeds into the next (the auth-token module holds the current bearer +
  // refresh handler across renders).
  if (typeof localStorage !== "undefined") {
    localStorage.clear();
  }
  __resetAuthTokenForTests();

  const leakedRequests = unhandledRequests.splice(0);
  if (leakedRequests.length > 0) {
    const testName = expect.getState().currentTestName ?? "unknown test";
    throw new Error(
      [
        `Unhandled MSW requests detected in test: ${testName}`,
        ...leakedRequests.map((requestLine) => `- ${requestLine}`),
        "Add handlers in web/src/test/msw-handlers.ts or override with server.use(...) in the failing test.",
      ].join("\n"),
    );
  }
});

afterAll(() => {
  server.close();

  const leakedRequests = unhandledRequests.splice(0);
  if (leakedRequests.length > 0) {
    throw new Error(
      [
        "Unhandled MSW requests detected after test teardown:",
        ...leakedRequests.map((requestLine) => `- ${requestLine}`),
        "A request escaped afterEach cleanup; add a handler or await async work in the originating test.",
      ].join("\n"),
    );
  }
});

// ---------------------------------------------------------------------------
// jsdom polyfills
// ---------------------------------------------------------------------------
//
// jsdom ships with a minimal DOM so browser-only APIs must be stubbed. We use
// `no-op` shims because tests should not rely on observer semantics — assert
// on rendered DOM or React state instead.

const hasDOM = typeof window !== "undefined" && typeof document !== "undefined";

if (hasDOM && !window.matchMedia) {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(), // deprecated, still referenced by some libs
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
}

class NoopObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}

if (hasDOM && !window.IntersectionObserver) {
  (
    window as unknown as { IntersectionObserver: unknown }
  ).IntersectionObserver = NoopObserver;
}

if (hasDOM && !window.ResizeObserver) {
  (window as unknown as { ResizeObserver: unknown }).ResizeObserver =
    NoopObserver;
}

// scrollTo is frequently called by RTL renders + router transitions.
if (hasDOM && !window.scrollTo) {
  window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
}

// jsdom lacks scrollIntoView
if (typeof Element !== "undefined") {
  Element.prototype.scrollIntoView = vi.fn();
}

// Keep component tests on the existing controllable SSE test double.
vi.mock("@/lib/sse-source", () => ({
  openEventSource: (url: URL) => new EventSource(url),
}));

// EventSource — jsdom does not provide it, and NotificationCenter uses it for
// server-sent events. Ship an inert stub so construction never throws and no
// network connection is attempted. MSW does not fully handle SSE responses;
// this class is the real defense, not the matching handler.
class StubEventSource {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSED = 2;
  readyState = 0;
  url: string;
  withCredentials = false;
  onopen: ((this: EventSource, ev: Event) => unknown) | null = null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null = null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null = null;
  constructor(url: string | URL) {
    this.url = url.toString();
  }
  addEventListener() {}
  removeEventListener() {}
  dispatchEvent() {
    return true;
  }
  close() {
    this.readyState = 2;
  }
}
if (hasDOM) {
  vi.stubGlobal("EventSource", StubEventSource);
}

// ---------------------------------------------------------------------------
// Heavy browser API stubs — push notifications, service workers, media
// ---------------------------------------------------------------------------
//
// Pages like PushNotificationSettings touch `navigator.serviceWorker` and
// `Notification`. Tests should never actually perform these calls, so we
// provide inert stubs that resolve to "unsupported" or empty state.

if (
  hasDOM &&
  typeof navigator !== "undefined" &&
  !("serviceWorker" in navigator)
) {
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: {
      register: vi.fn().mockResolvedValue(undefined),
      ready: Promise.resolve({
        pushManager: {
          getSubscription: vi.fn().mockResolvedValue(null),
          subscribe: vi.fn().mockResolvedValue(null),
        },
        unregister: vi.fn().mockResolvedValue(true),
      }),
      getRegistration: vi.fn().mockResolvedValue(undefined),
      getRegistrations: vi.fn().mockResolvedValue([]),
    },
  });
}

if (hasDOM && typeof window !== "undefined" && !("Notification" in window)) {
  class StubNotification {
    // Defined below via defineProperty so tests can override it without
    // digging into class internals; see `setNotificationPermission` helper.
    static requestPermission = vi
      .fn()
      .mockResolvedValue("default" as NotificationPermission);
  }
  Object.defineProperty(StubNotification, "permission", {
    configurable: true,
    writable: true,
    value: "default" as NotificationPermission,
  });
  (window as unknown as { Notification: unknown }).Notification =
    StubNotification;
}

/**
 * Overrides `Notification.permission` for a test. Call inside a test body
 * (not at module top-level) when simulating "granted" / "denied" flows.
 */
export function setNotificationPermission(value: NotificationPermission): void {
  if (typeof window === "undefined") {
    return;
  }
  const N = (window as unknown as { Notification?: { permission?: unknown } })
    .Notification;
  if (N) {
    Object.defineProperty(N, "permission", {
      configurable: true,
      writable: true,
      value,
    });
  }
}

// Stub URL.createObjectURL + revokeObjectURL — pages that export files and
// every authenticated media surface (covers, downloads) use them, and jsdom
// still lacks an implementation. Each call yields a DISTINCT url so tests can
// tell one blob from another (a cover rotating on a cache-bust change) and can
// assert the matching revoke.
if (hasDOM) {
  let objectUrlSeq = 0;
  URL.createObjectURL = vi.fn(() => `blob:stub-${++objectUrlSeq}`);
  URL.revokeObjectURL = vi.fn();
}
