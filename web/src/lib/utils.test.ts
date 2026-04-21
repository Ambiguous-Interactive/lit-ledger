import { describe, it, expect } from "vitest";
import { normalizeLibraryPath } from "./utils";

describe("normalizeLibraryPath", () => {
  it("returns the input unchanged when already canonical", () => {
    expect(normalizeLibraryPath("/home/user/Calibre Library")).toBe(
      "/home/user/Calibre Library",
    );
  });

  it("trims surrounding whitespace", () => {
    expect(normalizeLibraryPath("   /home/user/Calibre   ")).toBe(
      "/home/user/Calibre",
    );
  });

  it("strips a single trailing forward slash", () => {
    expect(normalizeLibraryPath("/home/user/Calibre/")).toBe(
      "/home/user/Calibre",
    );
  });

  it("strips repeated trailing slashes", () => {
    expect(normalizeLibraryPath("/home/user/Calibre///")).toBe(
      "/home/user/Calibre",
    );
  });

  it("strips trailing backslash for Windows-style paths", () => {
    expect(normalizeLibraryPath("C:\\Libraries\\Calibre\\")).toBe(
      "C:\\Libraries\\Calibre",
    );
  });

  it("normalizes whitespace and trailing slash together", () => {
    expect(normalizeLibraryPath("  /home/user/Calibre/  ")).toBe(
      "/home/user/Calibre",
    );
  });

  it("preserves a bare root separator", () => {
    expect(normalizeLibraryPath("/")).toBe("/");
    expect(normalizeLibraryPath("  /  ")).toBe("/");
    expect(normalizeLibraryPath("\\")).toBe("\\");
  });

  it("treats trailing-slash and whitespace variants as equal", () => {
    const stored = "/home/user/Calibre";
    const typedA = "/home/user/Calibre/";
    const typedB = "  /home/user/Calibre  ";
    const typedC = "/home/user/Calibre///";
    expect(normalizeLibraryPath(typedA)).toBe(normalizeLibraryPath(stored));
    expect(normalizeLibraryPath(typedB)).toBe(normalizeLibraryPath(stored));
    expect(normalizeLibraryPath(typedC)).toBe(normalizeLibraryPath(stored));
  });

  it("does NOT collapse intermediate separators (narrow scope)", () => {
    // Deliberate non-goal: this helper is not a full canonicalizer.
    expect(normalizeLibraryPath("/home//user/Calibre")).toBe(
      "/home//user/Calibre",
    );
  });
});
