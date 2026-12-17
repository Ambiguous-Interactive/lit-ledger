import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  __resetAuthTokenForTests,
  getAuthToken,
  refreshAuthTokenOnce,
  registerAuthHandlers,
  setAuthToken,
  subscribe,
  withSessionRefreshLock,
} from "@/lib/auth-token";

describe("auth-token", () => {
  beforeEach(() => {
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    __resetAuthTokenForTests();
  });

  it("get/set token round-trips and notifies subscribers", () => {
    expect(getAuthToken()).toBeNull();
    const seen: (string | null)[] = [];
    const unsubscribe = subscribe((t) => seen.push(t));

    setAuthToken("abc");
    expect(getAuthToken()).toBe("abc");
    // Setting the same value is a no-op (no duplicate notification).
    setAuthToken("abc");
    setAuthToken(null);
    expect(getAuthToken()).toBeNull();

    unsubscribe();
    setAuthToken("after-unsub");
    expect(seen).toEqual(["abc", null]);
  });

  it("returns null when no refresh handler is registered", async () => {
    await expect(refreshAuthTokenOnce()).resolves.toBeNull();
  });

  it("returns the new token on a successful refresh", async () => {
    registerAuthHandlers({ refresh: () => Promise.resolve("fresh-token") });
    await expect(refreshAuthTokenOnce()).resolves.toBe("fresh-token");
  });

  it("returns null on a failed refresh", async () => {
    registerAuthHandlers({ refresh: () => Promise.resolve(null) });
    await expect(refreshAuthTokenOnce()).resolves.toBeNull();
  });

  it("single-flights concurrent refreshes: handler runs once, both get the same result", async () => {
    let resolveRefresh: (value: string | null) => void = () => {};
    const refresh = vi.fn(
      () =>
        new Promise<string | null>((resolve) => {
          resolveRefresh = resolve;
        }),
    );
    registerAuthHandlers({ refresh });

    const first = refreshAuthTokenOnce();
    const second = refreshAuthTokenOnce();

    // Both callers got the SAME in-flight promise.
    expect(first).toBe(second);
    expect(refresh).toHaveBeenCalledTimes(1);

    resolveRefresh("shared-token");
    await expect(first).resolves.toBe("shared-token");
    await expect(second).resolves.toBe("shared-token");

    // After settling, a new call starts a fresh flight.
    resolveRefresh = () => {};
    const third = refreshAuthTokenOnce();
    expect(refresh).toHaveBeenCalledTimes(2);
    resolveRefresh("token-2");
    await expect(third).resolves.toBe("token-2");
  });

  it("does not run a queued refresh after another tab has adopted a new bearer", async () => {
    let grantLock!: () => void;
    const available = new Promise<void>((resolve) => {
      grantLock = resolve;
    });
    const request = vi.fn(
      async (
        _name: string,
        _options: LockOptions,
        run: () => Promise<unknown>,
      ) => {
        await available;
        return run();
      },
    );
    vi.stubGlobal("navigator", { locks: { request } });
    try {
      setAuthToken("old-token");
      const refresh = vi.fn().mockResolvedValue("unexpected-rotation");
      registerAuthHandlers({ refresh });
      const flight = refreshAuthTokenOnce();
      expect(request).toHaveBeenCalledWith(
        "lit-ledger.session-refresh",
        expect.objectContaining({ mode: "exclusive" }),
        expect.any(Function),
      );

      setAuthToken("adopted-token");
      grantLock();
      await expect(flight).resolves.toBeNull();
      expect(refresh).not.toHaveBeenCalled();
    } finally {
      grantLock();
      vi.unstubAllGlobals();
    }
  });

  it("lets another shared request run when a slow transfer delays renewal", async () => {
    vi.useFakeTimers();
    let finishTransfer!: () => void;
    const transfer = new Promise<void>((resolve) => {
      finishTransfer = resolve;
    });
    let sharedHolder = false;
    let renewalWaiting = false;
    const request = async <T>(
      _name: string,
      options: LockOptions,
      callback: () => Promise<T>,
    ): Promise<T> => {
      if (options.mode === "exclusive" && sharedHolder) {
        renewalWaiting = true;
        try {
          return await new Promise<T>((_, reject) => {
            options.signal?.addEventListener(
              "abort",
              () => reject(options.signal?.reason),
              { once: true },
            );
          });
        } finally {
          renewalWaiting = false;
        }
      }
      if (options.mode === "shared" && renewalWaiting) {
        throw new Error("Renewal is still blocking the queue");
      }
      return callback();
    };
    vi.stubGlobal("navigator", { locks: { request } });

    try {
      const refresh = vi.fn().mockResolvedValue("renewed");
      registerAuthHandlers({ refresh });
      const response = withSessionRefreshLock("shared", async () => {
        sharedHolder = true;
        await transfer;
        sharedHolder = false;
      });
      const renewal = refreshAuthTokenOnce();
      expect(renewalWaiting).toBe(true);
      await vi.advanceTimersByTimeAsync(1_000);

      await expect(
        withSessionRefreshLock("shared", async () => "another response"),
      ).resolves.toBe("another response");
      expect(refresh).not.toHaveBeenCalled();
      finishTransfer();
      await response;
      await vi.advanceTimersByTimeAsync(1_000);
      await expect(renewal).resolves.toBe("renewed");
      expect(refresh).toHaveBeenCalledOnce();
    } finally {
      finishTransfer();
      vi.unstubAllGlobals();
      vi.useRealTimers();
    }
  });

  it("clears the in-flight promise even when the handler rejects", async () => {
    const refresh = vi
      .fn<() => Promise<string | null>>()
      .mockRejectedValueOnce(new Error("boom"))
      .mockResolvedValueOnce("recovered");
    registerAuthHandlers({ refresh });

    await expect(refreshAuthTokenOnce()).rejects.toThrow("boom");
    // The flight was cleared in `finally`, so a subsequent call re-invokes.
    await expect(refreshAuthTokenOnce()).resolves.toBe("recovered");
    expect(refresh).toHaveBeenCalledTimes(2);
  });

  it("unregister detaches the handler so refresh returns null again", async () => {
    const unregister = registerAuthHandlers({
      refresh: () => Promise.resolve("x"),
    });
    await expect(refreshAuthTokenOnce()).resolves.toBe("x");
    unregister();
    await expect(refreshAuthTokenOnce()).resolves.toBeNull();
  });
});
