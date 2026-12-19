import { beforeEach, describe, expect, it, vi } from "vitest";

const secureStore = vi.hoisted(() => {
  const values = new Map<string, string>();
  return {
    values,
    getItemAsync: vi.fn(async (key: string) => values.get(key) ?? null),
    setItemAsync: vi.fn(async (key: string, value: string) => {
      values.set(key, value);
    }),
    deleteItemAsync: vi.fn(async (key: string) => {
      values.delete(key);
    }),
  };
});

vi.mock("expo-secure-store", () => ({
  getItemAsync: secureStore.getItemAsync,
  setItemAsync: secureStore.setItemAsync,
  deleteItemAsync: secureStore.deleteItemAsync,
}));

import {
  clearPendingOidcServer,
  clearStoredSession,
  forgetRememberedServer,
  readPendingOidcServer,
  readRememberedServers,
  readStoredSession,
  writePendingOidcServer,
  writeStoredSession,
} from "./storage";

describe("mobile auth storage", () => {
  beforeEach(() => {
    secureStore.values.clear();
    secureStore.getItemAsync.mockClear();
    secureStore.setItemAsync.mockClear();
    secureStore.deleteItemAsync.mockClear();
  });

  it("round-trips a bearer session in a single SecureStore record", async () => {
    await writeStoredSession({
      baseUrl: "https://library.example.com",
      token: "session-token",
      expiresAt: "2026-05-29T12:00:00Z",
      absoluteExpiresAt: "2026-06-29T12:00:00Z",
    });

    await expect(readStoredSession()).resolves.toEqual({
      baseUrl: "https://library.example.com",
      token: "session-token",
      expiresAt: "2026-05-29T12:00:00Z",
      absoluteExpiresAt: "2026-06-29T12:00:00Z",
    });

    await clearStoredSession();
    await expect(readStoredSession()).resolves.toBeNull();
  });

  it("round-trips and clears the native OIDC handoff verifier by state", async () => {
    await writePendingOidcServer("raw state/value", {
      baseUrl: "https://library.example.com",
      nativeHandoffVerifier: "native-verifier",
    });

    await expect(readPendingOidcServer("raw state/value")).resolves.toEqual({
      baseUrl: "https://library.example.com",
      nativeHandoffVerifier: "native-verifier",
    });

    await clearPendingOidcServer("raw state/value");
    await expect(readPendingOidcServer("raw state/value")).resolves.toBeNull();
  });

  it("preserves legacy pending OIDC server entries without a verifier", async () => {
    secureStore.values.set(
      "lit-ledger.mobile.oidc.server.legacy-state",
      "https://legacy.example.com",
    );

    await expect(readPendingOidcServer("legacy-state")).resolves.toEqual({
      baseUrl: "https://legacy.example.com",
      nativeHandoffVerifier: "",
    });
  });

  it("remembers every saved session's server, most recent first, capped at three", async () => {
    await writeStoredSession({
      baseUrl: "https://first.example.com",
      token: "token-1",
    });
    await writeStoredSession({
      baseUrl: "https://second.example.com",
      token: "token-2",
    });
    // Re-signing in to a remembered server moves it back to the front.
    await writeStoredSession({
      baseUrl: "https://first.example.com",
      token: "token-3",
    });
    await writeStoredSession({
      baseUrl: "https://third.example.com",
      token: "token-4",
    });
    await writeStoredSession({
      baseUrl: "https://fourth.example.com",
      token: "token-5",
    });

    await expect(readRememberedServers()).resolves.toEqual([
      "https://fourth.example.com",
      "https://third.example.com",
      "https://first.example.com",
    ]);
  });

  it("ignores malformed remembered-server records", async () => {
    secureStore.values.set("lit-ledger.mobile.servers.v1", "not json");
    await expect(readRememberedServers()).resolves.toEqual([]);
    secureStore.values.set(
      "lit-ledger.mobile.servers.v1",
      JSON.stringify([7, "", "  ", "https://kept.example.com"]),
    );
    await expect(readRememberedServers()).resolves.toEqual([
      "https://kept.example.com",
    ]);
  });

  it("keeps remembered servers when the session clears, so sign out can switch", async () => {
    await writeStoredSession({
      baseUrl: "https://library.example.com",
      token: "token-1",
    });

    await clearStoredSession();

    await expect(readRememberedServers()).resolves.toEqual([
      "https://library.example.com",
    ]);
  });

  it("keeps the session write authoritative when the servers write fails", async () => {
    // Call order mirrors the implementation: the session record lands
    // first, then the remembered-list write, which fails here.
    secureStore.setItemAsync.mockImplementationOnce(
      async (key: string, value: string) => {
        secureStore.values.set(key, value);
      },
    );
    secureStore.setItemAsync.mockImplementationOnce(async () => {
      throw new Error("secure store refused the servers write");
    });

    await writeStoredSession({
      baseUrl: "https://library.example.com",
      token: "token-1",
    });

    // The session persisted; the failed convenience write must not reject
    // the save or be reported as a saved server.
    await expect(readStoredSession()).resolves.toEqual({
      baseUrl: "https://library.example.com",
      token: "token-1",
    });
    await expect(readRememberedServers()).resolves.toEqual([]);
  });

  it("drops exactly the removed saved server", async () => {
    await writeStoredSession({
      baseUrl: "https://library.example.com",
      token: "token-1",
    });
    await writeStoredSession({
      baseUrl: "https://other.example.com",
      token: "token-2",
    });

    await forgetRememberedServer("https://library.example.com");

    await expect(readRememberedServers()).resolves.toEqual([
      "https://other.example.com",
    ]);
    // Removing an unknown server is a no-op, not a wipe.
    await forgetRememberedServer("https://gone.example.com");
    await expect(readRememberedServers()).resolves.toEqual([
      "https://other.example.com",
    ]);
  });
});
