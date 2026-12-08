import type { FSEntry } from "@/lib/fs-api";

/**
 * Format a byte size as a short human-readable string.
 */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024)
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

/**
 * Format an ISO timestamp as a short relative ("2d ago") label. Entries whose
 * modTime is empty or missing return an empty string.
 */
export function formatRelativeModTime(iso: string | undefined): string {
  if (!iso) return "";
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return "";
  const diffMs = Date.now() - ms;
  if (diffMs < 0) return "just now";
  const sec = Math.floor(diffMs / 1000);
  if (sec < 60) return "just now";
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m ago`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h ago`;
  const day = Math.floor(hr / 24);
  if (day < 30) return `${day}d ago`;
  const month = Math.floor(day / 30);
  if (month < 12) return `${month}mo ago`;
  const year = Math.floor(day / 365);
  return `${year}y ago`;
}

/**
 * Defensive client-side sort: directories first (alphabetical), then files
 * (alphabetical). Case-insensitive, locale-aware.
 */
export function sortEntries(entries: readonly FSEntry[]): FSEntry[] {
  return [...entries].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    return a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
  });
}

/**
 * Split an absolute path into breadcrumb segments with accumulated paths.
 * The first segment's `path` is the root prefix ("/" on unix, "C:\\" on
 * windows-style), and subsequent segments are each next-level path.
 */
export interface Crumb {
  label: string;
  path: string;
}

export function splitCrumbs(path: string, rootLabel?: string): Crumb[] {
  if (!path) return [];
  // Windows-style absolute path e.g. "C:\Users\foo"
  if (/^[A-Za-z]:[\\/]/.test(path)) {
    const drive = path.slice(0, 3); // e.g. "C:\"
    const rest = path
      .slice(3)
      .split(/[\\/]+/)
      .filter(Boolean);
    const crumbs: Crumb[] = [{ label: rootLabel ?? drive, path: drive }];
    let acc = drive;
    for (const seg of rest) {
      acc =
        acc.endsWith("\\") || acc.endsWith("/")
          ? `${acc}${seg}`
          : `${acc}\\${seg}`;
      crumbs.push({ label: seg, path: acc });
    }
    return crumbs;
  }
  // POSIX-style: always starts with "/"
  if (path === "/") {
    return [{ label: rootLabel ?? "/", path: "/" }];
  }
  const parts = path.split("/").filter(Boolean);
  if (parts.length === 0) return [{ label: rootLabel ?? "/", path: "/" }];
  const crumbs: Crumb[] = [
    { label: rootLabel ?? parts[0], path: `/${parts[0]}` },
  ];
  let acc = `/${parts[0]}`;
  for (let i = 1; i < parts.length; i++) {
    acc = `${acc}/${parts[i]}`;
    crumbs.push({ label: parts[i], path: acc });
  }
  return crumbs;
}

/**
 * Does this filename end with one of the provided extensions
 * (case-insensitive; extensions may start with "." or not).
 */
export function matchesExtension(
  name: string,
  extensions?: readonly string[],
): boolean {
  if (!extensions || extensions.length === 0) return true;
  const lower = name.toLowerCase();
  return extensions.some((ext) => {
    const e = ext.startsWith(".") ? ext.toLowerCase() : `.${ext.toLowerCase()}`;
    return lower.endsWith(e);
  });
}

export type PurposeHint =
  | "calibre_library"
  | "writable_dir"
  | "readable_dir"
  | "any";

/**
 * Validate an FSEntry against a purpose hint. Returns a tuple of
 * (ok, reason) where reason describes why a non-ok value failed.
 */
export function validatePurpose(
  entry: FSEntry | undefined | null,
  hint: PurposeHint | undefined,
): { ok: boolean; reason?: string } {
  if (!entry) return { ok: false, reason: "Path not found" };
  if (!hint || hint === "any") return { ok: true };
  if (hint === "calibre_library") {
    if (!entry.isDir) return { ok: false, reason: "Not a directory" };
    if (entry.hints?.includes("calibre_library")) return { ok: true };
    return { ok: false, reason: "Not a Calibre library (no metadata.db)" };
  }
  if (hint === "writable_dir") {
    if (!entry.isDir) return { ok: false, reason: "Not a directory" };
    if (!entry.writable)
      return { ok: false, reason: "Directory is not writable" };
    return { ok: true };
  }
  if (hint === "readable_dir") {
    if (!entry.isDir) return { ok: false, reason: "Not a directory" };
    if (!entry.readable)
      return { ok: false, reason: "Directory is not readable" };
    return { ok: true };
  }
  return { ok: true };
}

/**
 * Convert an unknown hint slug like `"foo_bar"` into a user-facing
 * `"Foo Bar"` — every underscore becomes a space and each word is title-cased.
 * Used by HintBadge for any hint that lacks a dedicated design treatment.
 */
export function humanizeHint(hint: string): string {
  return hint
    .split("_")
    .map((word) =>
      word.length === 0
        ? ""
        : word.charAt(0).toUpperCase() + word.slice(1).toLowerCase(),
    )
    .join(" ");
}

/**
 * Validate a user-entered directory name prior to POST /api/fs/mkdir.
 * Mirrors the backend's conservative whitelist so we can surface errors
 * inline without a round-trip.
 */
export function validateFolderName(name: string): string | null {
  const trimmed = name.trim();
  if (!trimmed) return "Name is required";
  if (trimmed.length > 255) return "Name is too long";
  if (trimmed === "." || trimmed === "..") return "Invalid name";
  if (/[\\/]/.test(trimmed)) return "Name cannot contain / or \\";
  // oxlint-disable-next-line no-control-regex
  if (/[\x00-\x1f]/.test(trimmed)) return "Name contains control characters";
  return null;
}
