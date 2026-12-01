import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";

import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import { AuthProvider, useAuth } from "@/lib/auth-context";
import {
  __resetAuthTokenForTests,
  getAuthToken,
  refreshAuthTokenOnce,
} from "@/lib/auth-token";
import {
  readStoredSession,
  SESSION_STORAGE_KEY,
  writeStoredSession,
} from "@/lib/session-storage";

function item<T>(data: T) {
  return { data };
}

function makeWrapper(queryClient: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={queryClient}>
        <AuthProvider>{children}</AuthProvider>
      </QueryClientProvider>
    );
  };
}

describe("auth-context", () => {
  beforeEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
    vi.useRealTimers();
  });

  it("boots to unauthenticated when no token is stored", async () => {
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    expect(result.current.principal).toBeNull();
    expect(result.current.token).toBeNull();
    expect(getAuthToken()).toBeNull();
  });

  it("boots with a stored token, fetches the principal, and authenticates", async () => {
    writeStoredSession({
      token: "stored-token",
      expiresAt: "2099-01-01T00:00:00Z",
      absoluteExpiresAt: "2099-06-01T00:00:00Z",
    });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });
    expect(result.current.principal?.user.displayName).toBe(
      testPrincipal.user.displayName,
    );
    expect(result.current.isInstanceAdmin).toBe(true);
    expect(result.current.token).toBe("stored-token");
    expect(getAuthToken()).toBe("stored-token");
  });

  it("clears the stored session when the boot getAuthMe returns 401", async () => {
    writeStoredSession({ token: "dead-token" });
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json(
          { error: { code: 401, message: "unauthorized" } },
          { status: 401 },
        ),
      ),
    );
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    expect(readStoredSession()).toBeNull();
    expect(getAuthToken()).toBeNull();
  });

  it("does NOT clear shared storage when boot getAuthMe fails transiently (5xx)", async () => {
    // A transient server error on a token that may still be valid must not
    // wipe the SHARED localStorage out from under other tabs.
    writeStoredSession({ token: "maybe-valid-token" });
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    // Storage is preserved so a later reload (or the tab owning the token) can
    // recover; only the in-tab token is dropped so no protected call uses it.
    expect(readStoredSession()?.token).toBe("maybe-valid-token");
    expect(getAuthToken()).toBeNull();
  });

  it("does NOT clear shared storage when boot getAuthMe fails with a network error", async () => {
    writeStoredSession({ token: "maybe-valid-token" });
    server.use(http.get("/api/auth/me", () => HttpResponse.error()));
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    expect(readStoredSession()?.token).toBe("maybe-valid-token");
    expect(getAuthToken()).toBeNull();
  });

  it("applySession authenticates and persists the granted token", async () => {
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });

    await act(async () => {
      await result.current.applySession({
        ...testPrincipal,
        sessionToken: "granted-token",
      });
    });

    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });
    expect(result.current.token).toBe("granted-token");
    expect(getAuthToken()).toBe("granted-token");
    expect(readStoredSession()?.token).toBe("granted-token");
  });

  it("clears the previous login's cached data when replacing its session", async () => {
    writeStoredSession({ token: "first-login" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => expect(result.current.status).toBe("authenticated"));
    const firstScope = result.current.authorizationScope;
    queryClient.setQueryData(["private-catalog"], ["previous account's book"]);

    await act(async () => {
      await result.current.applySession({
        ...testPrincipal,
        session: {
          ...testPrincipal.session,
          id: testPrincipal.session.id + 1,
          userId: testPrincipal.user.id + 1,
        },
        user: { ...testPrincipal.user, id: testPrincipal.user.id + 1 },
        sessionToken: "replacement-login",
      });
    });

    expect(firstScope?.signal.aborted).toBe(true);
    expect(result.current.principal?.user.id).toBe(testPrincipal.user.id + 1);
    expect(queryClient.getQueryData(["private-catalog"])).toBeUndefined();
  });

  it.each([false, true])(
    "isolates renewal cache according to whether grants changed (%s)",
    async (changed) => {
      writeStoredSession({ token: "initial-token" });
      server.use(
        http.post("/api/auth/session/refresh", () =>
          HttpResponse.json({
            data: {
              ...testPrincipal,
              instanceAdmin: changed
                ? !testPrincipal.instanceAdmin
                : testPrincipal.instanceAdmin,
              sessionToken: "successor-token",
            },
          }),
        ),
      );
      const queryClient = new QueryClient();
      const { result } = renderHook(() => useAuth(), {
        wrapper: makeWrapper(queryClient),
      });

      await waitFor(() => expect(result.current.status).toBe("authenticated"));
      const firstScope = result.current.authorizationScope;
      queryClient.setQueryData(["private-catalog"], "retained permissions");

      await act(async () => {
        await expect(refreshAuthTokenOnce()).resolves.toBe("successor-token");
      });

      expect(firstScope?.signal.aborted).toBe(changed);
      expect(queryClient.getQueryData(["private-catalog"])).toBe(
        changed ? undefined : "retained permissions",
      );
    },
  );

  it("logout tears down the session, clears storage, and clears the query cache", async () => {
    writeStoredSession({ token: "live-token" });
    const queryClient = new QueryClient();
    const clearSpy = vi.spyOn(queryClient, "clear");
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    await act(async () => {
      await result.current.logout();
    });

    expect(result.current.status).toBe("unauthenticated");
    expect(result.current.principal).toBeNull();
    expect(readStoredSession()).toBeNull();
    expect(getAuthToken()).toBeNull();
    expect(clearSpy).toHaveBeenCalledTimes(1);
  });

  it("proactively refreshes and swaps the stored token via a scheduled timer", async () => {
    // Token expires soon so the scheduled timer fires within the fake clock.
    const soon = new Date(Date.now() + 70_000).toISOString();
    writeStoredSession({ token: "old-token", expiresAt: soon });

    server.use(
      http.post("/api/auth/session/refresh", () =>
        HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "rotated-token" }),
        ),
      ),
    );

    vi.useFakeTimers({ shouldAdvanceTime: true });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await vi.waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });
    expect(result.current.token).toBe("old-token");

    // expiresAt - 60s skew, clamped to >= 5s → ~10s from now. Advance past it.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });

    await vi.waitFor(() => {
      expect(result.current.token).toBe("rotated-token");
    });
    expect(getAuthToken()).toBe("rotated-token");
    expect(readStoredSession()?.token).toBe("rotated-token");
  });

  it("adopts a session cleared in another tab via a storage event", async () => {
    writeStoredSession({ token: "tab-token" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    // Simulate another tab clearing the session, then firing the cross-tab
    // storage event (jsdom does not auto-dispatch these).
    act(() => {
      localStorage.removeItem(SESSION_STORAGE_KEY);
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "tab-token" }),
          newValue: null,
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    expect(getAuthToken()).toBeNull();
  });

  it("does NOT clear shared storage when cross-tab adoption fails transiently", async () => {
    // This tab boots authenticated on its own token, then another tab rotates
    // the token (writes the shared key + fires a storage event). Validating the
    // adopted token transiently fails (5xx) — we must NOT clear the shared key
    // the other tab just wrote, or that tab's own storage listener would log it
    // out too.
    writeStoredSession({ token: "tab-token" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    // The freshly-rotated token validation fails transiently.
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json(
          { error: { code: 503, message: "unavailable" } },
          { status: 503 },
        ),
      ),
    );

    const rotated = { token: "rotated-by-other-tab" };
    act(() => {
      // Simulate the other tab's write to the shared key.
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(rotated));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "tab-token" }),
          newValue: JSON.stringify(rotated),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    // The shared key the other tab wrote survives — this tab tore down locally
    // only, leaving the rotated session intact for its owner.
    expect(readStoredSession()?.token).toBe("rotated-by-other-tab");
  });

  it("clears shared storage when cross-tab adoption fails with a 401", async () => {
    writeStoredSession({ token: "tab-token" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json(
          { error: { code: 401, message: "unauthorized" } },
          { status: 401 },
        ),
      ),
    );

    const rotated = { token: "rotated-but-rejected" };
    act(() => {
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(rotated));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "tab-token" }),
          newValue: JSON.stringify(rotated),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    // A definitive 401 on the adopted token clears the shared key.
    expect(readStoredSession()).toBeNull();
  });

  it("discards a stale adoption result when a newer token is adopted first", async () => {
    // Two rapid rotations: the first adoption's getAuthMe resolves LAST (out of
    // order). The guard must drop that stale principal so the later token wins.
    writeStoredSession({ token: "tab-token" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    // Deferred resolvers so we control completion order.
    let resolveFirst: (() => void) | null = null;
    server.use(
      http.get("/api/auth/me", async ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        const principalFor = (name: string) =>
          HttpResponse.json(
            item({
              ...testPrincipal,
              user: { ...testPrincipal.user, displayName: name },
            }),
          );
        if (auth.includes("token-A")) {
          await new Promise<void>((resolve) => {
            resolveFirst = resolve;
          });
          return principalFor("User A");
        }
        return principalFor("User B");
      }),
    );

    // First rotation → token-A (its getAuthMe will hang).
    act(() => {
      const a = { token: "token-A" };
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(a));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "tab-token" }),
          newValue: JSON.stringify(a),
        }),
      );
    });

    // Second rotation → token-B (resolves immediately and wins).
    act(() => {
      const b = { token: "token-B" };
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(b));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "token-A" }),
          newValue: JSON.stringify(b),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.principal?.user.displayName).toBe("User B");
    });

    // Now let the stale token-A request resolve LAST — it must be discarded.
    await act(async () => {
      resolveFirst?.();
      await Promise.resolve();
    });

    // The newer token-B principal still wins; the stale token-A is dropped.
    expect(result.current.token).toBe("token-B");
    expect(result.current.principal?.user.displayName).toBe("User B");
  });

  it("does NOT clobber a newer adopted token when a stale cross-tab validation REJECTS", async () => {
    // Reject-path mirror of the stale-adoption success test: two rapid
    // rotations where the FIRST adoption (token-T2) validates slowest and
    // REJECTS — even with a definitive 401. That late rejection must not flip
    // the (already adopted, validated) token-T3 session to unauthenticated or
    // wipe the shared storage T3 wrote.
    writeStoredSession({ token: "tab-token" });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });
    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    // Deferred rejection for token-T2 so it completes LAST, after token-T3
    // has already won. token-T2 rejects with a definitive 401 to prove that
    // even the storage-wiping branch is guarded by the staleness check.
    let rejectStale: (() => void) | null = null;
    server.use(
      http.get("/api/auth/me", async ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        if (auth.includes("token-T2")) {
          await new Promise<void>((resolve) => {
            rejectStale = resolve;
          });
          return HttpResponse.json(
            { error: { code: 401, message: "unauthorized" } },
            { status: 401 },
          );
        }
        // token-T3 (and any other) resolves immediately with a distinct
        // principal so we can assert it won.
        return HttpResponse.json(
          item({
            ...testPrincipal,
            user: { ...testPrincipal.user, displayName: "User T3" },
          }),
        );
      }),
    );

    // First rotation → token-T2 (its getAuthMe hangs, then rejects 401).
    act(() => {
      const t2 = { token: "token-T2" };
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(t2));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "tab-token" }),
          newValue: JSON.stringify(t2),
        }),
      );
    });

    // Second rotation → token-T3 (resolves immediately and wins).
    act(() => {
      const t3 = { token: "token-T3" };
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(t3));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "token-T2" }),
          newValue: JSON.stringify(t3),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.principal?.user.displayName).toBe("User T3");
    });
    expect(result.current.status).toBe("authenticated");
    expect(result.current.token).toBe("token-T3");

    // Now let the stale token-T2 request reject LAST — its 401 must be
    // discarded by the staleness guard, NOT torn down.
    await act(async () => {
      rejectStale?.();
      await Promise.resolve();
      await Promise.resolve();
    });

    // The newer token-T3 session is intact: still authenticated, still T3, and
    // the shared storage T3 wrote was NOT wiped by the stale 401.
    expect(result.current.status).toBe("authenticated");
    expect(result.current.token).toBe("token-T3");
    expect(result.current.principal?.user.displayName).toBe("User T3");
    expect(readStoredSession()?.token).toBe("token-T3");
  });

  it("does NOT clobber a newer adopted token when a stale boot validation SUCCEEDS", async () => {
    // Boot validates stored token T1 with a SLOW getAuthMe. Before it resolves,
    // a cross-tab storage event adopts a NEWER token T2 whose getAuthMe resolves
    // fast with a distinct principal. When the stale T1 success finally lands it
    // must NOT setPrincipal / scheduleRefresh for T1 and clobber T2. Without the
    // boot-success staleness guard, T1's principal (and reschedule against the
    // stale token) would win — this test pins T2.
    writeStoredSession({ token: "boot-token-T1" });

    // Deferred resolver for T1 so we control when the stale boot success lands.
    let resolveT1: (() => void) | null = null;
    server.use(
      http.get("/api/auth/me", async ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        const principalFor = (name: string) =>
          HttpResponse.json(
            item({
              ...testPrincipal,
              user: { ...testPrincipal.user, displayName: name },
            }),
          );
        if (auth.includes("boot-token-T1")) {
          await new Promise<void>((resolve) => {
            resolveT1 = resolve;
          });
          return principalFor("User T1");
        }
        // T2 (the adopted token) resolves immediately and must win.
        return principalFor("User T2");
      }),
    );

    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    // Boot has read T1 and is awaiting the (hanging) getAuthMe; status is still
    // loading because T1's validation has not resolved.
    await waitFor(() => {
      expect(result.current.token).toBe("boot-token-T1");
    });
    expect(result.current.status).toBe("loading");

    // Another tab rotates the token to T2 (writes the shared key + fires the
    // cross-tab storage event). Its getAuthMe resolves immediately and wins.
    const t2 = { token: "boot-token-T2" };
    act(() => {
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(t2));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "boot-token-T1" }),
          newValue: JSON.stringify(t2),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.principal?.user.displayName).toBe("User T2");
    });
    expect(result.current.token).toBe("boot-token-T2");

    // Now let the stale T1 boot validation resolve LAST — its success must be
    // discarded by the staleness guard, NOT applied over T2.
    await act(async () => {
      resolveT1?.();
      await Promise.resolve();
      await Promise.resolve();
    });

    // The newer T2 session is intact: still authenticated, still T2, and the
    // stale T1 success did NOT clobber the principal or the token.
    expect(result.current.status).toBe("authenticated");
    expect(result.current.token).toBe("boot-token-T2");
    expect(result.current.principal?.user.displayName).toBe("User T2");
    expect(getAuthToken()).toBe("boot-token-T2");
  });

  it("does NOT tear down a newer adopted session when a stale refresh REJECTS", async () => {
    // An authenticated session on T1 schedules a refresh. That refresh's
    // refreshSession(T1) is SLOW and ultimately REJECTS (401). Before it
    // rejects, a cross-tab storage event adopts a NEWER token T2 (valid,
    // getAuthMe resolves). When the stale T1 refresh rejection lands it must
    // NOT teardownSession({ clearStorage: true }) — that would wipe the shared
    // key T2 wrote and flip this tab to unauthenticated despite a live newer
    // session. Without the refresh-catch staleness guard the unconditional
    // teardown would log out and clear storage — this test pins T2.
    const soon = new Date(Date.now() + 70_000).toISOString();
    writeStoredSession({ token: "refresh-token-T1", expiresAt: soon });

    // Deferred rejection for the T1 refresh so it completes LAST, after T2 has
    // been adopted. getAuthMe resolves for any token (boot T1 + adopted T2).
    let rejectT1Refresh: (() => void) | null = null;
    server.use(
      http.post("/api/auth/session/refresh", async ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        if (auth.includes("refresh-token-T1")) {
          await new Promise<void>((resolve) => {
            rejectT1Refresh = resolve;
          });
          return HttpResponse.json(
            { error: { code: 401, message: "rotated" } },
            { status: 401 },
          );
        }
        // No other token should ever refresh in this test.
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "unexpected-rotated" }),
        );
      }),
      http.get("/api/auth/me", ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        const name = auth.includes("refresh-token-T2") ? "User T2" : "User T1";
        return HttpResponse.json(
          item({
            ...testPrincipal,
            user: { ...testPrincipal.user, displayName: name },
          }),
        );
      }),
    );

    vi.useFakeTimers({ shouldAdvanceTime: true });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await vi.waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });
    expect(result.current.token).toBe("refresh-token-T1");

    // Fire the scheduled refresh for T1 (expiresAt - 60s skew, clamped to >= 5s
    // → ~10s). Its refreshSession hangs at the deferred rejection.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });

    // While the T1 refresh is still in flight, another tab rotates to T2.
    const t2 = { token: "refresh-token-T2" };
    await act(async () => {
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(t2));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "refresh-token-T1" }),
          newValue: JSON.stringify(t2),
        }),
      );
    });

    await vi.waitFor(() => {
      expect(result.current.principal?.user.displayName).toBe("User T2");
    });
    expect(result.current.token).toBe("refresh-token-T2");

    // Now let the stale T1 refresh REJECT (401) LAST. The staleness guard must
    // see that storedRef no longer points at T1 and decline to tear down or
    // wipe the shared key T2 wrote.
    await act(async () => {
      rejectT1Refresh?.();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    // The newer T2 session is intact: still authenticated, still T2, and the
    // shared storage T2 wrote was NOT wiped by the stale T1 refresh failure.
    expect(result.current.status).toBe("authenticated");
    expect(result.current.token).toBe("refresh-token-T2");
    expect(result.current.principal?.user.displayName).toBe("User T2");
    expect(readStoredSession()?.token).toBe("refresh-token-T2");
  });

  it("returns a newer adopted token when a stale refresh succeeds late", async () => {
    writeStoredSession({ token: "refresh-success-T1" });

    let resolveT1Refresh: (() => void) | null = null;
    server.use(
      http.post("/api/auth/session/refresh", async ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        if (auth.includes("refresh-success-T1")) {
          await new Promise<void>((resolve) => {
            resolveT1Refresh = resolve;
          });
          return HttpResponse.json(
            item({ ...testPrincipal, sessionToken: "stale-rotated-token" }),
          );
        }
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "unexpected-token" }),
        );
      }),
      http.get("/api/auth/me", ({ request }) => {
        const auth = request.headers.get("Authorization") ?? "";
        const name = auth.includes("refresh-success-T2")
          ? "User T2"
          : "User T1";
        return HttpResponse.json(
          item({
            ...testPrincipal,
            user: { ...testPrincipal.user, displayName: name },
          }),
        );
      }),
    );

    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    const refreshPromise = refreshAuthTokenOnce();
    await waitFor(() => {
      expect(resolveT1Refresh).not.toBeNull();
    });

    const t2 = {
      token: "refresh-success-T2",
      loginId: testPrincipal.session.id,
    };
    act(() => {
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(t2));
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "refresh-success-T1" }),
          newValue: JSON.stringify(t2),
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.principal?.user.displayName).toBe("User T2");
    });

    await act(async () => {
      resolveT1Refresh?.();
    });

    await expect(refreshPromise).resolves.toBe("refresh-success-T2");
    expect(result.current.status).toBe("authenticated");
    expect(result.current.token).toBe("refresh-success-T2");
    expect(readStoredSession()?.token).toBe("refresh-success-T2");
    expect(getAuthToken()).toBe("refresh-success-T2");
  });

  it("does not return a stale refresh token after cross-tab logout", async () => {
    writeStoredSession({ token: "refresh-logout-T1" });

    let resolveT1Refresh: (() => void) | null = null;
    server.use(
      http.post("/api/auth/session/refresh", async () => {
        await new Promise<void>((resolve) => {
          resolveT1Refresh = resolve;
        });
        return HttpResponse.json(
          item({ ...testPrincipal, sessionToken: "stale-rotated-token" }),
        );
      }),
    );

    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await waitFor(() => {
      expect(result.current.status).toBe("authenticated");
    });

    const refreshPromise = refreshAuthTokenOnce();
    await waitFor(() => {
      expect(resolveT1Refresh).not.toBeNull();
    });

    act(() => {
      localStorage.removeItem(SESSION_STORAGE_KEY);
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          oldValue: JSON.stringify({ token: "refresh-logout-T1" }),
          newValue: null,
        }),
      );
    });

    await waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });

    await act(async () => {
      resolveT1Refresh?.();
    });

    await expect(refreshPromise).resolves.toBeNull();
    expect(readStoredSession()).toBeNull();
    expect(getAuthToken()).toBeNull();
  });

  it("retries renewal after storage recovers without a focus event", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    writeStoredSession({ token: "steady", loginId: testPrincipal.session.id });
    const renew = vi.fn(() =>
      HttpResponse.json(item({ ...testPrincipal, sessionToken: "renewed" })),
    );
    server.use(http.post("/api/auth/session/refresh", renew));
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(new QueryClient()),
    });
    await vi.waitFor(() => expect(result.current.status).toBe("authenticated"));

    const blocked = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_000);
      });
      expect(blocked).toHaveBeenCalledTimes(1);
      expect(renew).not.toHaveBeenCalled();
      expect(readStoredSession()).toMatchObject({ token: "steady" });
      expect(getAuthToken()).toBe("steady");
    } finally {
      blocked.mockRestore();
    }

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000);
    });
    await vi.waitFor(() => expect(result.current.token).toBe("renewed"));
    expect(renew).toHaveBeenCalledTimes(1);
  });

  it("stops retrying at sliding expiry while storage is still unwritable", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const startedAt = Date.now();
    const stored = {
      token: "expiring",
      loginId: testPrincipal.session.id,
      expiresAt: new Date(startedAt + 12_000).toISOString(),
      absoluteExpiresAt: new Date(startedAt + 120_000).toISOString(),
    };
    writeStoredSession(stored);
    const renew = vi.fn(() => HttpResponse.error());
    server.use(http.post("/api/auth/session/refresh", renew));
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(new QueryClient()),
    });
    await vi.waitFor(() => expect(result.current.status).toBe("authenticated"));

    const blocked = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(12_000);
      });
      expect(result.current.status).toBe("unauthenticated");
      expect(getAuthToken()).toBeNull();
      expect(blocked).toHaveBeenCalledTimes(2);
      expect(renew).not.toHaveBeenCalled();
      expect(readStoredSession()).toEqual(stored);

      await act(async () => {
        await vi.advanceTimersByTimeAsync(30_000);
      });
      expect(blocked).toHaveBeenCalledTimes(2);
      expect(renew).not.toHaveBeenCalled();
      expect(readStoredSession()).toEqual(stored);
    } finally {
      blocked.mockRestore();
    }
  });

  it("keeps a replacement login when the previous one expires before its storage event", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    const startedAt = Date.now();
    const previous = {
      token: "previous-login",
      loginId: 1,
      expiresAt: new Date(startedAt + 120_000).toISOString(),
      absoluteExpiresAt: new Date(startedAt + 120_000).toISOString(),
    };
    const replacement = {
      token: "replacement-login",
      loginId: 2,
      expiresAt: new Date(startedAt + 300_000).toISOString(),
      absoluteExpiresAt: new Date(startedAt + 600_000).toISOString(),
    };
    writeStoredSession(previous);
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(new QueryClient()),
    });
    await waitFor(() => expect(result.current.status).toBe("authenticated"));
    const scope = result.current.authorizationScope;

    await act(async () => {
      // Browser storage can already contain the new login when focus fires.
      // Its storage event has not been delivered to this tab.
      localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(replacement));
      vi.setSystemTime(startedAt + 120_001);
      window.dispatchEvent(new Event("focus"));
    });

    expect(result.current.status).toBe("authenticated");
    expect(scope?.signal.aborted).toBe(false);
    expect(readStoredSession()).toEqual(replacement);

    await act(async () => {
      window.dispatchEvent(
        new StorageEvent("storage", {
          key: SESSION_STORAGE_KEY,
          newValue: JSON.stringify(replacement),
        }),
      );
    });
    await waitFor(() => expect(result.current.token).toBe(replacement.token));
    expect(result.current.status).toBe("authenticated");
    expect(scope?.signal.aborted).toBe(true);
  });

  it("skips a renewal admitted after the credential's sliding expiry", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const startedAt = Date.now();
    const stored = {
      token: "expires-while-queued",
      loginId: testPrincipal.session.id,
      expiresAt: new Date(startedAt + 30_000).toISOString(),
      absoluteExpiresAt: new Date(startedAt + 120_000).toISOString(),
    };
    writeStoredSession(stored);
    const renew = vi.fn(() => HttpResponse.error());
    server.use(http.post("/api/auth/session/refresh", renew));
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(new QueryClient()),
    });
    await vi.waitFor(() => expect(result.current.status).toBe("authenticated"));

    let grantLock = () => {};
    const waitForStorage = new Promise<void>((resolve) => {
      grantLock = resolve;
    });
    let onQueue = () => {};
    const queued = new Promise<void>((resolve) => {
      onQueue = resolve;
    });
    vi.stubGlobal("navigator", {
      locks: {
        request: async (
          name: string,
          options: LockOptions | (() => unknown),
          run?: () => unknown,
        ) => {
          if (
            name === "lit-ledger.session-storage" &&
            typeof options === "function"
          ) {
            onQueue();
            await waitForStorage;
            return options();
          }
          return run?.();
        },
      },
    });
    const writes = vi.spyOn(Storage.prototype, "setItem");
    try {
      await act(async () => {
        vi.setSystemTime(startedAt + 29_999);
        const renewal = refreshAuthTokenOnce();
        await queued;
        vi.setSystemTime(startedAt + 30_001);
        grantLock();
        await expect(renewal).resolves.toBeNull();
      });
      expect(result.current.status).toBe("unauthenticated");
      expect(getAuthToken()).toBeNull();
      expect(writes).not.toHaveBeenCalled();
      expect(renew).not.toHaveBeenCalled();
      expect(readStoredSession()).toEqual(stored);
    } finally {
      grantLock();
      writes.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it.each([
    { code: 503, message: "session renewal did not start" },
    { code: 429, message: "too many requests" },
  ])(
    "preserves shared storage after a known $code renewal rejection",
    async ({ code, message }) => {
      writeStoredSession({ token: "refresh-transient-token" });
      let refreshCalls = 0;
      server.use(
        http.post("/api/auth/session/refresh", () => {
          refreshCalls += 1;
          if (refreshCalls === 1) {
            return HttpResponse.json(
              { error: { code, message } },
              { status: code },
            );
          }
          return HttpResponse.json(
            item({ ...testPrincipal, sessionToken: "recovered-token" }),
          );
        }),
      );

      const queryClient = new QueryClient();
      const { result } = renderHook(() => useAuth(), {
        wrapper: makeWrapper(queryClient),
      });

      await waitFor(() => {
        expect(result.current.status).toBe("authenticated");
      });

      await expect(refreshAuthTokenOnce()).resolves.toBeNull();

      await waitFor(() => {
        expect(result.current.status).toBe("unauthenticated");
      });
      expect(readStoredSession()).toMatchObject({
        token: "refresh-transient-token",
      });
      expect(readStoredSession()?.renewing).toBeUndefined();
      expect(getAuthToken()).toBeNull();

      await act(async () => {
        window.dispatchEvent(new Event("focus"));
      });

      await waitFor(() => {
        expect(result.current.status).toBe("authenticated");
      });
      expect(result.current.token).toBe("recovered-token");
      expect(readStoredSession()?.token).toBe("recovered-token");
      expect(getAuthToken()).toBe("recovered-token");
    },
  );

  it.each([
    ["lost", () => HttpResponse.error()],
    ["unreadable", () => HttpResponse.json({}, { status: 201 })],
    [
      "structured 500",
      () =>
        HttpResponse.json(
          { error: { code: 500, message: "internal error" } },
          { status: 500 },
        ),
    ],
    [
      "generic 503",
      () =>
        HttpResponse.json(
          { error: { code: 503, message: "unavailable" } },
          { status: 503 },
        ),
    ],
    [
      "unexpected 429",
      () =>
        HttpResponse.json(
          { error: { code: 429, message: "proxy rate limit" } },
          { status: 429 },
        ),
    ],
    [
      "invalid credential in the",
      () =>
        HttpResponse.json(item({ ...testPrincipal, sessionToken: 123 }), {
          status: 201,
        }),
    ],
  ] as const)(
    "does not present the predecessor after a %s renewal response",
    async (_, renewalResponse) => {
      writeStoredSession({ token: "possibly-retired" });
      const boot = vi.fn(() => HttpResponse.json(item(testPrincipal)));
      const renew = vi.fn(() => {
        expect(readStoredSession()).toMatchObject({
          token: "possibly-retired",
          renewing: true,
        });
        return renewalResponse();
      });
      server.use(
        http.get("/api/auth/me", boot),
        http.post("/api/auth/session/refresh", renew),
      );
      const queryClient = new QueryClient();
      const first = renderHook(() => useAuth(), {
        wrapper: makeWrapper(queryClient),
      });

      await waitFor(() =>
        expect(first.result.current.status).toBe("authenticated"),
      );
      await act(async () => {
        await expect(refreshAuthTokenOnce()).resolves.toBeNull();
      });
      expect(first.result.current.status).toBe("unauthenticated");
      expect(getAuthToken()).toBeNull();
      expect(readStoredSession()?.renewing).toBe(true);
      await act(async () => {
        window.dispatchEvent(new Event("focus"));
      });
      expect(renew).toHaveBeenCalledTimes(1);

      first.unmount();
      const next = renderHook(() => useAuth(), {
        wrapper: makeWrapper(new QueryClient()),
      });
      await waitFor(() =>
        expect(next.result.current.status).toBe("unauthenticated"),
      );
      expect(boot).toHaveBeenCalledTimes(1);
    },
  );

  it("tears down a near-absolute-cap session instead of scheduling a 0ms refresh", async () => {
    // The absolute cap is only ~500ms away: beforeAbsolute (cap - now - 1000ms)
    // is negative and below MIN_DELAY_MS, so there's no useful refresh window.
    // The provider must tear down (clear storage + unauthenticated) rather than
    // schedule an immediate, doomed refresh.
    const now = Date.now();
    writeStoredSession({
      token: "near-cap-token",
      // expiresAt far enough that the skew math alone wouldn't force teardown.
      expiresAt: new Date(now + 3_600_000).toISOString(),
      absoluteExpiresAt: new Date(now + 500).toISOString(),
    });

    // Fail any refresh attempt loudly: if the guard regressed and scheduled a
    // doomed ~0ms refresh, fake timers below would let it fire and hit this.
    let refreshAttempts = 0;
    server.use(
      http.post("/api/auth/session/refresh", () => {
        refreshAttempts += 1;
        return HttpResponse.json(
          { error: { code: 401, message: "no window" } },
          { status: 401 },
        );
      }),
    );

    vi.useFakeTimers({ shouldAdvanceTime: true });
    const queryClient = new QueryClient();
    const { result } = renderHook(() => useAuth(), {
      wrapper: makeWrapper(queryClient),
    });

    await vi.waitFor(() => {
      expect(result.current.status).toBe("unauthenticated");
    });
    // Storage is cleared (session truly dead) — the dead-session teardown ran
    // synchronously instead of arming a refresh timer.
    expect(readStoredSession()).toBeNull();
    expect(getAuthToken()).toBeNull();

    // Advance well past any ~0ms timer that a regression would have scheduled;
    // no refresh must ever fire.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });
    expect(refreshAttempts).toBe(0);
  });

  it("throws when useAuth is used outside of an AuthProvider", () => {
    // Suppress the expected React error log for the thrown render.
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    function Consumer() {
      useAuth();
      return null;
    }
    expect(() => render(<Consumer />)).toThrow(
      /useAuth must be used within an <AuthProvider>/,
    );
    errorSpy.mockRestore();
  });
});
