import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  clearStoredSession,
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
