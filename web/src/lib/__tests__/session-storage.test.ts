import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  clearStoredSession,
  markStoredSessionRenewing,
  readSessionAfterStorageEvent,
  readStoredSession,
  SESSION_STORAGE_KEY,
  writeStoredSession,
  type StoredSession,
} from "@/lib/session-storage";

describe("session-storage", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  afterEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it("round-trips read/write/clear via localStorage", () => {
    const session: StoredSession = {
      token: "tok-123",
      expiresAt: "2026-01-02T00:00:00Z",
      absoluteExpiresAt: "2026-06-01T00:00:00Z",
    };
    writeStoredSession(session);

    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBe(
      JSON.stringify(session),
    );
    expect(readStoredSession()).toEqual(session);

    clearStoredSession();
    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBeNull();
    expect(readStoredSession()).toBeNull();
  });

  it("persists a token-only session and reads it back", () => {
    writeStoredSession({ token: "bare" });
    expect(readStoredSession()).toEqual({ token: "bare" });
  });

  it("returns null when nothing is stored", () => {
    expect(readStoredSession()).toBeNull();
  });

  it("treats corrupt JSON as no session", () => {
    localStorage.setItem(SESSION_STORAGE_KEY, "{not-valid-json");
    expect(readStoredSession()).toBeNull();
  });

  it("treats a structurally-invalid value as no session", () => {
    // Valid JSON, but missing the required string `token`.
    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify({ foo: "bar" }));
    expect(readStoredSession()).toBeNull();

    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify({ token: 42 }));
    expect(readStoredSession()).toBeNull();

    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify({ token: "" }));
    expect(readStoredSession()).toBeNull();
  });

  it("drops non-string optional fields rather than failing", () => {
    localStorage.setItem(
      SESSION_STORAGE_KEY,
      JSON.stringify({ token: "tok", expiresAt: 123, absoluteExpiresAt: null }),
    );
    expect(readStoredSession()).toEqual({ token: "tok" });
  });

  it("keeps the in-memory replacement when the old stored token is still readable", () => {
    writeStoredSession({ token: "previous" });
    const setItem = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });

    writeStoredSession({ token: "new-in-memory" });
    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toContain("previous");
    expect(readStoredSession()).toEqual({ token: "new-in-memory" });

    setItem.mockRestore();
    localStorage.setItem(
      SESSION_STORAGE_KEY,
      JSON.stringify({ token: "from-another-tab" }),
    );
    expect(readSessionAfterStorageEvent()).toEqual({
      token: "from-another-tab",
    });
    expect(readStoredSession()).toEqual({ token: "from-another-tab" });
  });

  it("does not renew a readable shared bearer if its marker cannot be stored", () => {
    const session = { token: "previous", loginId: 7 };
    writeStoredSession(session);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("Storage is full", "QuotaExceededError");
    });

    expect(markStoredSessionRenewing(session)).toBe(false);
    expect(readStoredSession()).toEqual(session);
    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBe(
      JSON.stringify(session),
    );
  });

  it("keeps a previously shared bearer active if storage access disappears", () => {
    const session = { token: "previous", loginId: 7 };
    writeStoredSession(session);
    const getter = vi
      .spyOn(window, "localStorage", "get")
      .mockImplementation(() => {
        throw new DOMException("Storage is unavailable", "SecurityError");
      });

    try {
      expect(markStoredSessionRenewing(session)).toBe(false);
      expect(readStoredSession()).toEqual(session);
    } finally {
      getter.mockRestore();
    }
    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBe(
      JSON.stringify(session),
    );
  });

  it("remembers a shared legacy bearer when metadata cannot be saved and storage disappears", () => {
    const legacy = { token: "legacy" };
    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(legacy));
    expect(readStoredSession()).toEqual(legacy);
    const setter = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });
    const validated = { ...legacy, loginId: 7 };
    writeStoredSession(validated);
    setter.mockRestore();

    const getter = vi
      .spyOn(window, "localStorage", "get")
      .mockImplementation(() => {
        throw new DOMException("Storage is unavailable", "SecurityError");
      });
    try {
      expect(readStoredSession()).toEqual(validated);
      expect(markStoredSessionRenewing(validated)).toBe(false);
    } finally {
      getter.mockRestore();
    }
    expect(localStorage.getItem(SESSION_STORAGE_KEY)).toBe(
      JSON.stringify(legacy),
    );
  });

  it("renews an entirely private bearer while shared storage is unavailable", () => {
    const session = { token: "private", loginId: 8 };
    const getter = vi
      .spyOn(window, "localStorage", "get")
      .mockImplementation(() => {
        throw new DOMException("Storage is unavailable", "SecurityError");
      });
    try {
      writeStoredSession(session);
      expect(markStoredSessionRenewing(session)).toBe(true);
      expect(readStoredSession()).toEqual({ ...session, renewing: true });
    } finally {
      getter.mockRestore();
      clearStoredSession();
    }
  });

  it.each([false, true])(
    "keeps the successor in memory when publishing fails (removal fails: %s)",
    (removeFails) => {
      const previous = { token: "previous", loginId: 7 };
      const successor = { token: "successor", loginId: 7 };
      writeStoredSession(previous);
      expect(markStoredSessionRenewing(previous)).toBe(true);
      vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });
      if (removeFails) {
        vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
          throw new DOMException("Storage is read-only", "SecurityError");
        });
      }

      writeStoredSession(successor, previous.token);

      expect(readStoredSession()).toEqual(successor);
      const shared = localStorage.getItem(SESSION_STORAGE_KEY);
      if (removeFails) {
        expect(shared && JSON.parse(shared)).toEqual({
          ...previous,
          renewing: true,
        });
      } else {
        expect(shared).toBeNull();
      }
      const getter = vi
        .spyOn(window, "localStorage", "get")
        .mockImplementation(() => {
          throw new DOMException("Storage is unavailable", "SecurityError");
        });
      try {
        expect(markStoredSessionRenewing(successor)).toBe(true);
        expect(readStoredSession()).toEqual({ ...successor, renewing: true });
      } finally {
        getter.mockRestore();
      }
      vi.restoreAllMocks();
      clearStoredSession();
    },
  );

  it("keeps a newer shared login even before its storage event arrives", () => {
    const previous = { token: "previous", loginId: 7 };
    const successor = { token: "successor", loginId: 7 };
    writeStoredSession(previous);
    expect(markStoredSessionRenewing(previous)).toBe(true);
    const setItem = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("Storage is full", "QuotaExceededError");
      });
    expect(writeStoredSession(successor, previous.token)).toBe(true);
    setItem.mockRestore();

    const otherLogin = { token: "replacement", loginId: 8 };
    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(otherLogin));
    expect(markStoredSessionRenewing(successor)).toBe(false);
    expect(
      writeStoredSession({ token: "late", loginId: 7 }, successor.token),
    ).toBe(false);
    clearStoredSession(successor.token);
    expect(readSessionAfterStorageEvent()).toEqual(otherLogin);
  });

  it("falls back to an in-memory store when localStorage.setItem throws", () => {
    const setSpy = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new DOMException("QuotaExceededError");
      });
    const getSpy = vi
      .spyOn(Storage.prototype, "getItem")
      .mockImplementation(() => {
        throw new DOMException("private mode");
      });

    writeStoredSession({ token: "mem-tok" });
    // setItem threw, but the in-memory fallback holds the value, and getItem
    // throwing is also covered by the fallback.
    expect(readStoredSession()).toEqual({ token: "mem-tok" });

    clearStoredSession();
    expect(readStoredSession()).toBeNull();

    setSpy.mockRestore();
    getSpy.mockRestore();
  });
});
