import { describe, expect, it } from "vitest";

import { normalizeServerBaseUrl } from "./api";

describe("normalizeServerBaseUrl", () => {
  it("normalizes https server roots and strips hash fragments", () => {
    expect(
      normalizeServerBaseUrl(" https://library.example.com/app/#ignored "),
    ).toBe("https://library.example.com/app");
  });

  it("allows loopback http URLs for development", () => {
    expect(normalizeServerBaseUrl("http://localhost:8080/")).toBe(
      "http://localhost:8080",
    );
    expect(normalizeServerBaseUrl("http://127.12.0.1:8080/api/")).toBe(
      "http://127.12.0.1:8080/api",
    );
    expect(normalizeServerBaseUrl("http://[::ffff:127.0.0.1]:8080/")).toBe(
      "http://[::ffff:7f00:1]:8080",
    );
  });

  it("rejects unsafe or API-breaking server URL shapes", () => {
    expect(() => normalizeServerBaseUrl("http://library.example.com")).toThrow(
      /must use https/i,
    );
    expect(() =>
      normalizeServerBaseUrl("https://user:pass@library.example.com"),
    ).toThrow(/credentials/i);
    expect(() =>
      normalizeServerBaseUrl("https://library.example.com?tenant=a"),
    ).toThrow(/query string/i);
    expect(() => normalizeServerBaseUrl("litledger:///auth/callback")).toThrow(
      /https:\/\//i,
    );
  });
});
