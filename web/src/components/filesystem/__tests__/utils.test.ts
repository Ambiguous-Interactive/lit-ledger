import { describe, it, expect } from "vitest";

import {
  formatRelativeModTime,
  formatSize,
  matchesExtension,
  sortEntries,
  splitCrumbs,
  validateFolderName,
  validatePurpose,
} from "@/components/filesystem/utils";
import type { FSEntry } from "@/lib/fs-api";

function entry(partial: Partial<FSEntry> & { name: string }): FSEntry {
  return {
    path: `/root/${partial.name}`,
    isDir: false,
    isSymlink: false,
    size: 0,
    modTime: "2024-01-01T00:00:00Z",
    readable: true,
    writable: true,
    ...partial,
  };
}

describe("formatSize", () => {
  it("formats bytes", () => {
    expect(formatSize(42)).toBe("42 B");
  });
  it("formats kb", () => {
    expect(formatSize(2048)).toBe("2.0 KB");
  });
  it("formats mb", () => {
    expect(formatSize(5 * 1024 * 1024)).toBe("5.0 MB");
  });
  it("formats gb", () => {
    expect(formatSize(3 * 1024 * 1024 * 1024)).toBe("3.00 GB");
  });
});

describe("formatRelativeModTime", () => {
  it("returns empty for falsy input", () => {
    expect(formatRelativeModTime(undefined)).toBe("");
    expect(formatRelativeModTime("")).toBe("");
  });
  it("returns empty for invalid dates", () => {
    expect(formatRelativeModTime("not-a-date")).toBe("");
  });
  it("returns 'just now' for recent timestamps", () => {
    const iso = new Date(Date.now() - 10 * 1000).toISOString();
    expect(formatRelativeModTime(iso)).toBe("just now");
  });
  it("returns minutes ago", () => {
    const iso = new Date(Date.now() - 5 * 60 * 1000).toISOString();
    expect(formatRelativeModTime(iso)).toBe("5m ago");
  });
  it("returns days ago", () => {
    const iso = new Date(Date.now() - 3 * 24 * 60 * 60 * 1000).toISOString();
    expect(formatRelativeModTime(iso)).toBe("3d ago");
  });
});

describe("sortEntries", () => {
  it("puts directories first, alphabetically", () => {
    const sorted = sortEntries([
      entry({ name: "zebra.txt" }),
      entry({ name: "Apple", isDir: true }),
      entry({ name: "banana.txt" }),
    ]);
    expect(sorted.map((e) => e.name)).toEqual([
      "Apple",
      "banana.txt",
      "zebra.txt",
    ]);
  });
});

describe("splitCrumbs", () => {
  it("returns empty for empty path", () => {
    expect(splitCrumbs("")).toEqual([]);
  });
  it("returns root for '/'", () => {
    expect(splitCrumbs("/")).toEqual([{ label: "/", path: "/" }]);
  });
  it("splits posix paths", () => {
    expect(splitCrumbs("/a/b/c")).toEqual([
      { label: "a", path: "/a" },
      { label: "b", path: "/a/b" },
      { label: "c", path: "/a/b/c" },
    ]);
  });
  it("uses rootLabel for the first crumb", () => {
    const c = splitCrumbs("/a/b", "Home");
    expect(c[0].label).toBe("Home");
    expect(c[0].path).toBe("/a");
  });
  it("splits windows paths", () => {
    const c = splitCrumbs("C:\\Users\\alice");
    expect(c.map((x) => x.label)).toEqual(["C:\\", "Users", "alice"]);
  });
});

describe("matchesExtension", () => {
  it("returns true with no filter", () => {
    expect(matchesExtension("a.txt")).toBe(true);
    expect(matchesExtension("a.txt", [])).toBe(true);
  });
  it("case-insensitive with or without leading dot", () => {
    expect(matchesExtension("Foo.EPUB", [".epub"])).toBe(true);
    expect(matchesExtension("Foo.EPUB", ["epub"])).toBe(true);
    expect(matchesExtension("Foo.pdf", [".epub"])).toBe(false);
  });
});

describe("validatePurpose", () => {
  it("returns ok when hint is any or undefined", () => {
    expect(validatePurpose(entry({ name: "x" }), "any").ok).toBe(true);
    expect(validatePurpose(entry({ name: "x" }), undefined).ok).toBe(true);
  });
  it("rejects missing entry", () => {
    expect(validatePurpose(null, "any").ok).toBe(false);
  });
  it("calibre_library requires hint", () => {
    expect(
      validatePurpose(
        entry({ name: "x", isDir: true, hints: ["calibre_library"] }),
        "calibre_library",
      ).ok,
    ).toBe(true);
    expect(
      validatePurpose(entry({ name: "x", isDir: true }), "calibre_library").ok,
    ).toBe(false);
  });
  it("writable_dir checks writable flag", () => {
    expect(
      validatePurpose(
        entry({ name: "x", isDir: true, writable: false }),
        "writable_dir",
      ).ok,
    ).toBe(false);
    expect(
      validatePurpose(
        entry({ name: "x", isDir: true, writable: true }),
        "writable_dir",
      ).ok,
    ).toBe(true);
  });
  it("rejects files for directory purposes", () => {
    expect(validatePurpose(entry({ name: "x" }), "calibre_library").ok).toBe(
      false,
    );
    expect(validatePurpose(entry({ name: "x" }), "writable_dir").ok).toBe(
      false,
    );
    expect(validatePurpose(entry({ name: "x" }), "readable_dir").ok).toBe(
      false,
    );
  });
  it("readable_dir requires a readable directory", () => {
    expect(
      validatePurpose(
        entry({ name: "x", isDir: true, readable: false }),
        "readable_dir",
      ).ok,
    ).toBe(false);
    expect(
      validatePurpose(
        entry({ name: "x", isDir: true, readable: true }),
        "readable_dir",
      ).ok,
    ).toBe(true);
    // readable_dir does not require writable.
    expect(
      validatePurpose(
        entry({
          name: "x",
          isDir: true,
          readable: true,
          writable: false,
        }),
        "readable_dir",
      ).ok,
    ).toBe(true);
  });
});

describe("validateFolderName", () => {
  it("rejects empty", () => {
    expect(validateFolderName("")).not.toBeNull();
    expect(validateFolderName("   ")).not.toBeNull();
  });
  it("rejects . and ..", () => {
    expect(validateFolderName(".")).not.toBeNull();
    expect(validateFolderName("..")).not.toBeNull();
  });
  it("rejects slashes", () => {
    expect(validateFolderName("a/b")).not.toBeNull();
    expect(validateFolderName("a\\b")).not.toBeNull();
  });
  it("rejects control characters", () => {
    expect(validateFolderName("a\u0001b")).not.toBeNull();
  });
  it("rejects very long names", () => {
    expect(validateFolderName("a".repeat(300))).not.toBeNull();
  });
  it("accepts good names", () => {
    expect(validateFolderName("my folder")).toBeNull();
    expect(validateFolderName("hello.world")).toBeNull();
  });
});
