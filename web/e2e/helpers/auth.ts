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
    // Keep fixture streams open without making a network request to preview.
    const fetchFromNetwork = window.fetch.bind(window);
    window.fetch = (input, init) => {
      const href = input instanceof Request ? input.url : input;
      const url = new URL(href, window.location.origin);
      if (
        url.origin !== window.location.origin ||
        url.pathname !== "/api/events"
      ) {
        return fetchFromNetwork(input, init);
      }

      const signal = init?.signal;
      if (signal?.aborted) return Promise.reject(signal.reason);
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(new TextEncoder().encode(": keepalive\n\n"));
          signal?.addEventListener(
            "abort",
            () => controller.error(signal.reason),
            { once: true },
          );
        },
      });
      return Promise.resolve(
        new Response(body, {
          headers: { "Content-Type": "text/event-stream" },
        }),
      );
    };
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
