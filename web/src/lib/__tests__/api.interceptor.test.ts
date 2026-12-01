import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import { server } from "@/test/msw-server";
import { fetchApi, getBooks } from "@/lib/api";
import {
  __resetAuthTokenForTests,
  registerAuthHandlers,
  setAuthToken,
} from "@/lib/auth-token";
import { writeStoredSession } from "@/lib/session-storage";

function emptyBooks() {
  return HttpResponse.json({
    data: [],
    meta: { total: 0, limit: 20, offset: 0 },
  });
}

describe("fetchApi 401 interceptor", () => {
  beforeEach(() => {
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    __resetAuthTokenForTests();
  });

  it("injects Authorization from the current token", async () => {
    const seenAuth: (string | null)[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return emptyBooks();
      }),
    );
    setAuthToken("tok-1");

    await getBooks();

    expect(seenAuth).toEqual(["Bearer tok-1"]);
  });

  it("does not inject Authorization when no token is set", async () => {
    const seenAuth: (string | null)[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return emptyBooks();
      }),
    );

    await getBooks();

    expect(seenAuth).toEqual([null]);
  });

  it("does not send a queued read with the bearer retired by another tab", async () => {
    let releaseRefresh!: () => void;
    const refreshing = new Promise<void>((resolve) => {
      releaseRefresh = resolve;
    });
    const requestLock = vi.fn(
      async (
        _name: string,
        _options: LockOptions,
        read: () => Promise<Response>,
      ) => {
        await refreshing;
        return read();
      },
    );
    vi.stubGlobal("navigator", { locks: { request: requestLock } });
    const seenAuth: (string | null)[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return emptyBooks();
      }),
    );

    try {
      setAuthToken("retired-token");
      const queued = getBooks();
      expect(requestLock).toHaveBeenCalledWith(
        "lit-ledger.session-refresh",
        expect.objectContaining({ mode: "shared" }),
        expect.any(Function),
      );
      // Storage can contain the successor before this tab receives its event.
      writeStoredSession({ token: "adopted-token" });
      releaseRefresh();
      await expect(queued).rejects.toThrow(/session changed/i);
      expect(seenAuth).toEqual([]);

      setAuthToken("adopted-token");
      await getBooks();
      expect(seenAuth).toEqual(["Bearer adopted-token"]);
    } finally {
      releaseRefresh();
      vi.unstubAllGlobals();
    }
  });

  it("on a 401, refreshes once and retries with the new token", async () => {
    const seenAuth: (string | null)[] = [];
    let call = 0;
    server.use(
      http.get("/api/books", ({ request }) => {
        call += 1;
        seenAuth.push(request.headers.get("Authorization"));
        // First attempt (stale token) → 401; retry (rotated token) → 200.
        if (call === 1) {
          return HttpResponse.json(
            { error: { code: 401, message: "expired" } },
            { status: 401 },
          );
        }
        return emptyBooks();
      }),
    );
    setAuthToken("stale-token");
    registerAuthHandlers({
      refresh: () => {
        setAuthToken("rotated-token");
        return Promise.resolve("rotated-token");
      },
    });

    await expect(getBooks()).resolves.toEqual({
      data: [],
      meta: { total: 0, limit: 20, offset: 0 },
    });

    expect(call).toBe(2);
    expect(seenAuth).toEqual(["Bearer stale-token", "Bearer rotated-token"]);
  });

  it("retries a 401 with an already-adopted current token before refreshing", async () => {
    const seenAuth: (string | null)[] = [];
    let call = 0;
    let refreshCalls = 0;
    server.use(
      http.get("/api/books", ({ request }) => {
        call += 1;
        seenAuth.push(request.headers.get("Authorization"));
        if (call === 1) {
          setAuthToken("adopted-token");
          return HttpResponse.json(
            { error: { code: 401, message: "expired" } },
            { status: 401 },
          );
        }
        return emptyBooks();
      }),
    );
    setAuthToken("stale-token");
    registerAuthHandlers({
      refresh: () => {
        refreshCalls += 1;
        return Promise.resolve("should-not-refresh");
      },
    });

    await expect(getBooks()).resolves.toEqual({
      data: [],
      meta: { total: 0, limit: 20, offset: 0 },
    });

    expect(call).toBe(2);
    expect(refreshCalls).toBe(0);
    expect(seenAuth).toEqual(["Bearer stale-token", "Bearer adopted-token"]);
  });

  it("on a 401 where refresh fails, throws the original error and does not loop", async () => {
    let call = 0;
    server.use(
      http.get("/api/books", () => {
        call += 1;
        return HttpResponse.json(
          { error: { code: 401, message: "expired" } },
          { status: 401 },
        );
      }),
    );
    setAuthToken("dead-token");
    let refreshCalls = 0;
    registerAuthHandlers({
      refresh: () => {
        refreshCalls += 1;
        // Refresh failed → token torn down (simulate by clearing it).
        setAuthToken(null);
        return Promise.resolve(null);
      },
    });

    await expect(getBooks()).rejects.toThrow(/401/);

    // Exactly one network attempt (no retry) and one refresh attempt.
    expect(call).toBe(1);
    expect(refreshCalls).toBe(1);
  });

  it("does not attempt refresh when no token is set even on a 401", async () => {
    let refreshCalls = 0;
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json(
          { error: { code: 401, message: "nope" } },
          { status: 401 },
        ),
      ),
    );
    registerAuthHandlers({
      refresh: () => {
        refreshCalls += 1;
        return Promise.resolve("never");
      },
    });

    await expect(getBooks()).rejects.toThrow(/401/);
    expect(refreshCalls).toBe(0);
  });

  it("respects caller Authorization supplied as Headers", async () => {
    const seenAuth: (string | null)[] = [];
    let refreshCalls = 0;
    server.use(
      http.get("/api/books", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return HttpResponse.json(
          { error: { code: 401, message: "caller auth rejected" } },
          { status: 401 },
        );
      }),
    );
    setAuthToken("session-token");
    registerAuthHandlers({
      refresh: () => {
        refreshCalls += 1;
        return Promise.resolve("rotated-token");
      },
    });

    await expect(
      fetchApi("/books", {
        headers: new Headers({ Authorization: "Bearer caller-token" }),
      }),
    ).rejects.toThrow(/401/);

    expect(seenAuth).toEqual(["Bearer caller-token"]);
    expect(refreshCalls).toBe(0);
  });

  it("preserves tuple headers across a refresh retry", async () => {
    const seenTrace: (string | null)[] = [];
    const seenAuth: (string | null)[] = [];
    let call = 0;
    server.use(
      http.get("/api/books", ({ request }) => {
        call += 1;
        seenTrace.push(request.headers.get("X-Trace-Id"));
        seenAuth.push(request.headers.get("Authorization"));
        if (call === 1) {
          return HttpResponse.json(
            { error: { code: 401, message: "expired" } },
            { status: 401 },
          );
        }
        return emptyBooks();
      }),
    );
    setAuthToken("stale-token");
    registerAuthHandlers({
      refresh: () => {
        setAuthToken("rotated-token");
        return Promise.resolve("rotated-token");
      },
    });

    await fetchApi("/books", { headers: [["X-Trace-Id", "trace-1"]] });

    expect(seenTrace).toEqual(["trace-1", "trace-1"]);
    expect(seenAuth).toEqual(["Bearer stale-token", "Bearer rotated-token"]);
  });
});
