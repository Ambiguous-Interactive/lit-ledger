import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import { server } from "@/test/msw-server";
import { ensureDep, fetchApi, fetchApiResponse, getBooks } from "@/lib/api";
import {
  __resetAuthTokenForTests,
  refreshAuthTokenOnce,
  registerAuthHandlers,
  setAuthToken,
} from "@/lib/auth-token";
import { exportLogs } from "@/lib/observability-api";
import { writeStoredSession } from "@/lib/session-storage";

function emptyBooks() {
  return HttpResponse.json({
    data: [],
    meta: { total: 0, limit: 20, offset: 0 },
  });
}

function setSession(token: string, loginId = 1) {
  writeStoredSession({ token, loginId });
  setAuthToken(token, loginId);
}

function holdResponse() {
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { release, waiting };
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

  it.each([
    { name: "JSON read", method: "GET", loginId: 1, fetch: getBooks },
    {
      name: "binary download",
      method: "GET",
      loginId: 1,
      fetch: () => fetchApiResponse("/books"),
    },
    {
      name: "write after a rotation",
      method: "POST",
      loginId: 1,
      fetch: () => fetchApi("/books", { method: "POST" }),
    },
    {
      name: "write after a login replacement",
      method: "POST",
      loginId: 2,
      fetch: () => fetchApi("/books", { method: "POST" }),
    },
  ])(
    "binds a queued $name to its original login",
    async ({ method, loginId, fetch: sendRequest }) => {
      const refresh = holdResponse();
      const requestLock = vi.fn(
        async (
          _name: string,
          _options: LockOptions,
          read: () => Promise<Response>,
        ) => {
          await refresh.waiting;
          return read();
        },
      );
      vi.stubGlobal("navigator", { locks: { request: requestLock } });
      const seenAuth: (string | null)[] = [];
      server.use(
        http.all("/api/books", ({ request }) => {
          expect(request.method).toBe(method);
          seenAuth.push(request.headers.get("Authorization"));
          return emptyBooks();
        }),
      );

      try {
        setSession("retired-token");
        const queued = sendRequest();
        expect(requestLock).toHaveBeenCalledWith(
          "lit-ledger.session-refresh",
          expect.objectContaining({ mode: "shared" }),
          expect.any(Function),
        );
        // Storage can change before this tab receives its event.
        writeStoredSession({ token: "adopted-token", loginId });
        refresh.release();
        if (loginId === 1) {
          await queued;
          expect(seenAuth).toEqual(["Bearer adopted-token"]);
        } else {
          await expect(queued).rejects.toThrow(/session changed/i);
          expect(seenAuth).toEqual([]);
        }
      } finally {
        refresh.release();
        vi.unstubAllGlobals();
      }
    },
  );

  it("waits for same-tab renewal when Web Locks are unavailable", async () => {
    vi.stubGlobal("navigator", {});
    const held = holdResponse();
    const observed = vi.fn(({ request }: { request: Request }) =>
      request.headers.get("Authorization"),
    );
    server.use(
      http.post("/api/books", (input) => {
        observed(input);
        return emptyBooks();
      }),
    );
    setSession("before-renewal");
    registerAuthHandlers({
      refresh: async () => {
        await held.waiting;
        setSession("after-renewal");
        return "after-renewal";
      },
    });

    try {
      const renewal = refreshAuthTokenOnce();
      const pendingWrite = fetchApi("/books", { method: "POST" });
      expect(observed).not.toHaveBeenCalled();
      held.release();
      await renewal;
      await pendingWrite;
      expect(observed.mock.results.map(({ value }) => value)).toEqual([
        "Bearer after-renewal",
      ]);
    } finally {
      held.release();
      vi.unstubAllGlobals();
    }
  });

  it("keeps authentication on operator writes and exports", async () => {
    const seenAuth: (string | null)[] = [];
    server.use(
      http.post("/api/deps/otel/ensure", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return HttpResponse.json({ data: { phase: "running" } });
      }),
      http.get("/api/otel/logs/export", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        return HttpResponse.text("log export");
      }),
    );
    setSession("operator-session");
    await expect(ensureDep("otel")).resolves.toEqual({ phase: "running" });
    const log = await exportLogs({ format: "txt" });
    expect(log.size).toBe("log export".length);
    expect(seenAuth).toEqual([
      "Bearer operator-session",
      "Bearer operator-session",
    ]);
  });

  it("will not retry a rejected write with another login", async () => {
    const seenAuth: (string | null)[] = [];
    const refresh = vi.fn().mockResolvedValue(null);
    setSession("old-login");
    registerAuthHandlers({ refresh });
    server.use(
      http.post("/api/books", ({ request }) => {
        seenAuth.push(request.headers.get("Authorization"));
        setSession("new-login", 2);
        return new HttpResponse(null, { status: 401 });
      }),
    );

    await expect(fetchApi("/books", { method: "POST" })).rejects.toThrow(/401/);
    expect(seenAuth).toEqual(["Bearer old-login"]);
    expect(refresh).not.toHaveBeenCalled();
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
    setSession("stale-token");
    registerAuthHandlers({
      refresh: () => {
        setSession("rotated-token");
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
          setSession("adopted-token");
          return HttpResponse.json(
            { error: { code: 401, message: "expired" } },
            { status: 401 },
          );
        }
        return emptyBooks();
      }),
    );
    setSession("stale-token");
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

  it.each(["timeout", "abort"] as const)(
    "stops waiting for renewal on a 401 after %s without canceling the renewal",
    async (interruption) => {
      vi.useFakeTimers();
      const started = holdResponse();
      const renewal = holdResponse();
      const controller = new AbortController();
      const abortReason = new Error("Canceled by the caller");
      setSession("waiting-for-renewal");
      const request = vi.fn(() => new HttpResponse(null, { status: 401 }));
      server.use(http.get("/api/books", request));
      const refresh = vi.fn(async () => {
        started.release();
        await renewal.waiting;
        setSession("renewed-after-request");
        return "renewed-after-request";
      });
      registerAuthHandlers({ refresh });

      try {
        const result = fetchApi("/books", { signal: controller.signal }).catch(
          (error: unknown) => error,
        );
        await started.waiting;
        if (interruption === "timeout") {
          await vi.advanceTimersByTimeAsync(20_000);
          expect(await result).toMatchObject({
            message: expect.stringMatching(/401/),
          });
        } else {
          controller.abort(abortReason);
          expect(await result).toBe(abortReason);
        }
        expect(request).toHaveBeenCalledTimes(1);
        expect(refresh).toHaveBeenCalledTimes(1);

        const sharedRefresh = refreshAuthTokenOnce();
        renewal.release();
        await expect(sharedRefresh).resolves.toBe("renewed-after-request");
        expect(request).toHaveBeenCalledTimes(1);
      } finally {
        renewal.release();
        vi.useRealTimers();
      }
    },
  );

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
    setSession("stale-token");
    registerAuthHandlers({
      refresh: () => {
        setSession("rotated-token");
        return Promise.resolve("rotated-token");
      },
    });

    await fetchApi("/books", { headers: [["X-Trace-Id", "trace-1"]] });

    expect(seenTrace).toEqual(["trace-1", "trace-1"]);
    expect(seenAuth).toEqual(["Bearer stale-token", "Bearer rotated-token"]);
  });
});
