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
  readPendingOidcServer,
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
});
