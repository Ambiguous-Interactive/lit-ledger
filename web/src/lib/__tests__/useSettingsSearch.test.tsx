import { describe, it, expect } from "vitest";
import { renderHook } from "@testing-library/react";

import { useSettingsSearch } from "@/lib/useSettingsSearch";
import type { Setting } from "@/lib/settings-registry";

// Minimal in-test fixture — the real registry is auto-generated and may
// change between phases, so the unit test pins to a hand-rolled set so
// behaviour assertions stay stable.
const fixture: ReadonlyArray<Setting> = Object.freeze([
  Object.freeze({
    key: "calibre_enabled",
    kind: "bool",
    group: "Calibre",
    label: "Calibre integration",
    description: "Enable importing and syncing books from a Calibre library.",
    default: "true",
    required: false,
    wizardStep: "calibre",
    options: Object.freeze([]),
    surfaced: true,
    resetable: true,
    sensitivity: "public",
  }) as Setting,
  Object.freeze({
    key: "dep.ollama.url",
    kind: "url",
    group: "LLM",
    label: "Ollama URL",
    description: "URL of the Ollama HTTP server.",
    default: "http://localhost:11434",
    required: false,
    wizardStep: "llm",
    options: Object.freeze([]),
    surfaced: true,
    resetable: true,
    sensitivity: "public",
  }) as Setting,
  Object.freeze({
    key: "google_books_api_key",
    kind: "string",
    group: "External APIs",
    label: "Google Books API key",
    description: "API key used by the Google Books metadata enrichment provider.",
    default: "",
    required: false,
    wizardStep: "external_apis",
    options: Object.freeze([]),
    surfaced: true,
    resetable: true,
    sensitivity: "redactInList",
  }) as Setting,
  Object.freeze({
    key: "vapid_private_key",
    kind: "string",
    group: "Notifications",
    label: "VAPID private key",
    description: "Auto-generated private VAPID key.",
    default: null,
    required: false,
    wizardStep: "",
    options: Object.freeze([]),
    surfaced: false,
    resetable: false,
    sensitivity: "secret",
  }) as Setting,
]);

describe("useSettingsSearch", () => {
  it("returns all non-secret settings when query is empty", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("", fixture, {}),
    );
    // 4 fixture entries minus the secret one = 3.
    expect(result.current).toHaveLength(3);
    const keys = result.current.map((r) => r.setting.key).sort();
    expect(keys).toEqual([
      "calibre_enabled",
      "dep.ollama.url",
      "google_books_api_key",
    ]);
  });

  it("filters by label fuzzily", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("ollama", fixture, {}),
    );
    expect(result.current.length).toBeGreaterThan(0);
    expect(result.current[0].setting.key).toBe("dep.ollama.url");
  });

  it("filters by group", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("external apis", fixture, {}),
    );
    expect(result.current.map((r) => r.setting.key)).toContain(
      "google_books_api_key",
    );
  });

  it("filters by current value when value is set", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("11434", fixture, {
        "dep.ollama.url": "http://localhost:11434",
      }),
    );
    expect(result.current.length).toBeGreaterThan(0);
    expect(result.current[0].setting.key).toBe("dep.ollama.url");
  });

  it("computes isModified by comparing current value to default", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("", fixture, {
        calibre_enabled: "false", // differs from default "true"
        "dep.ollama.url": "http://localhost:11434", // matches default
      }),
    );
    const calibre = result.current.find(
      (r) => r.setting.key === "calibre_enabled",
    );
    const ollama = result.current.find(
      (r) => r.setting.key === "dep.ollama.url",
    );
    expect(calibre?.isModified).toBe(true);
    expect(calibre?.currentValue).toBe("false");
    expect(ollama?.isModified).toBe(false);
    expect(ollama?.currentValue).toBe("http://localhost:11434");
  });

  it("treats missing keys as null (not the empty string)", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("", fixture, {}),
    );
    const ollama = result.current.find(
      (r) => r.setting.key === "dep.ollama.url",
    );
    expect(ollama?.currentValue).toBeNull();
    // null !== "http://localhost:11434" (the default), so isModified is true.
    expect(ollama?.isModified).toBe(true);
  });

  it("never includes secret settings in results", () => {
    const { result } = renderHook(() =>
      useSettingsSearch("vapid", fixture, {}),
    );
    expect(
      result.current.some((r) => r.setting.key === "vapid_private_key"),
    ).toBe(false);
  });
});
