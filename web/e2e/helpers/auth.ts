import type { Page, Route } from "@playwright/test";
import type { AuthPrincipalPayload } from "@lit-ledger/domain";

const SESSION_STORAGE_KEY = "lit-ledger.session";
const TEST_SESSION_TOKEN = "e2e-session-token";

const TEST_PRINCIPAL = {
  user: {
    id: 1,
    displayName: "E2E User",
    email: "e2e@example.test",
    status: "active",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  session: {
    id: 10,
    userId: 1,
    expiresAt: "2099-01-01T00:00:00Z",
    absoluteExpiresAt: "2099-06-01T00:00:00Z",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  instanceAdmin: true,
  libraryRoles: {
    "1": "library_admin",
  },
} as const;

export async function seedAuthenticatedSession(
  page: Page,
  access?: Pick<AuthPrincipalPayload, "instanceAdmin" | "libraryRoles">,
): Promise<void> {
  const principal = { ...TEST_PRINCIPAL, ...access };
  await page.addInitScript(
    ({ key, token }) => {
      window.localStorage.setItem(
        key,
        JSON.stringify({
          token,
          expiresAt: "2099-01-01T00:00:00Z",
          absoluteExpiresAt: "2099-06-01T00:00:00Z",
        }),
      );
    },
    { key: SESSION_STORAGE_KEY, token: TEST_SESSION_TOKEN },
  );

  await page.addInitScript(() => {
    class StubEventSource extends EventTarget {
      static readonly CONNECTING = 0;
      static readonly OPEN = 1;
      static readonly CLOSED = 2;

      readonly url: string;
      readonly withCredentials: boolean;
      readyState = StubEventSource.OPEN;
      onerror: ((this: EventSource, ev: Event) => unknown) | null = null;
      onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null =
        null;
      onopen: ((this: EventSource, ev: Event) => unknown) | null = null;

      constructor(url: string | URL, init?: EventSourceInit) {
        super();
        this.url = String(url);
        this.withCredentials = init?.withCredentials ?? false;
        queueMicrotask(() => {
          if (this.readyState === StubEventSource.OPEN) {
            this.onopen?.call(
              this as unknown as EventSource,
              new Event("open"),
            );
          }
        });
      }

      close(): void {
        this.readyState = StubEventSource.CLOSED;
      }
    }

    Object.defineProperty(window, "EventSource", {
      configurable: true,
      writable: true,
      value: StubEventSource,
    });
  });

  await page.route("**/api/auth/me", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: principal }),
    });
  });

  await page.route("**/api/auth/session/refresh", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: { ...principal, sessionToken: TEST_SESSION_TOKEN },
      }),
    });
  });

  await page.route("**/api/auth/logout", async (route: Route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: { status: "ok" } }),
    });
  });
}
