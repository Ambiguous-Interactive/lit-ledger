/**
 * Authenticated media access.
 *
 * Every `/api/**` route except the small public auth set requires an
 * `Authorization: Bearer <token>` header (see the backend's
 * `routeRequiresBearerSession`). Browser-initiated requests — `<img src>`,
 * `<a href>` navigations, `window.open` — are issued by the browser with no
 * opportunity to attach that header, so pointing any of them at an
 * authenticated route yields a 401 rather than the asset. That is a silent
 * failure for covers (the placeholder renders instead) and a visible one for
 * downloads (the link "just doesn't work").
 *
 * The fix is to fetch the bytes through the normal authenticated fetch path
 * and hand the browser a `blob:` URL, which needs no credentials. Everything
 * that renders or downloads an authenticated asset must route through here;
 * `no-browser-initiated-api-requests.test.ts` fails the build on any `src` /
 * `href` literal that points at `/api/` instead.
 */
import { fetchApiResponse } from "./api";

/**
 * Converts a same-origin `/api/...` path into the endpoint form
 * {@link fetchApiResponse} expects (which is relative to `/api`).
 *
 * Media call sites keep their full `/api/...` paths so the cover cache-bust
 * contract and the route-shape assertions keep reading the real URL.
 */
function apiEndpointFromPath(path: string): string {
  if (!path.startsWith("/api/")) {
    throw new Error(`not a same-origin API media path: ${path}`);
  }
  return path.slice("/api".length);
}

/**
 * Fetches an authenticated asset and returns an object URL for it.
 *
 * The caller owns the returned URL and MUST `URL.revokeObjectURL` it when the
 * consuming element unmounts or switches sources, otherwise the blob is
 * retained for the lifetime of the document.
 */
export async function fetchMediaObjectUrl(path: string): Promise<string> {
  const response = await fetchApiResponse(apiEndpointFromPath(path));
  return URL.createObjectURL(await response.blob());
}

/**
 * Fetches an authenticated asset and saves it via a synthetic anchor click.
 *
 * `fallbackFilename` is used only when the response carries no usable
 * `Content-Disposition` filename.
 */
export async function downloadMediaFile(
  path: string,
  fallbackFilename: string,
  signal?: AbortSignal,
): Promise<void> {
  const response = await fetchApiResponse(apiEndpointFromPath(path), {
    signal,
  });
  const filename =
    filenameFromContentDisposition(
      response.headers.get("Content-Disposition"),
    ) ?? fallbackFilename;
  const blob = await response.blob();
  signal?.throwIfAborted();
  const objectUrl = URL.createObjectURL(blob);
  try {
    const anchor = document.createElement("a");
    anchor.href = objectUrl;
    anchor.download = filename;
    anchor.rel = "noopener";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    // Revoking synchronously can cancel the save in browsers that read the
    // blob asynchronously after the click, so release on the next tick.
    setTimeout(() => URL.revokeObjectURL(objectUrl), 0);
  }
}

/**
 * Extracts the filename from a `Content-Disposition` header.
 *
 * Handles the RFC 5987 `filename*=UTF-8''<pct-encoded>` form first (it wins
 * over the plain form when both are present, per RFC 6266) and the plain
 * `filename="..."` / `filename=...` forms. Returns null when the header is
 * absent or carries no usable filename. Any path separators are stripped: the
 * value names a file, and a server-supplied `../` must never reach the
 * anchor's `download` attribute.
 */
export function filenameFromContentDisposition(
  header: string | null,
): string | null {
  if (!header) return null;

  const extended = /filename\*\s*=\s*([^;]+)/i.exec(header);
  if (extended) {
    const value = extended[1].trim();
    // charset'language'value — only the third field is the filename.
    const parts = value.split("'");
    const encoded = parts.length >= 3 ? parts.slice(2).join("'") : value;
    const decoded = safeDecodeURIComponent(encoded);
    const sanitized = sanitizeFilename(decoded);
    if (sanitized) return sanitized;
  }

  // The quoted and bare forms are exclusive: if the header quotes the value,
  // its content is the filename even when that content sanitizes to nothing.
  // Falling through to the bare pattern there would re-match the same
  // parameter and capture the quote characters as part of the name.
  const quoted = /filename\s*=\s*"((?:[^"\\]|\\.)*)"/i.exec(header);
  if (quoted) {
    return sanitizeFilename(quoted[1].replace(/\\(.)/g, "$1"));
  }

  const bare = /filename\s*=\s*([^;]+)/i.exec(header);
  if (bare) {
    return sanitizeFilename(bare[1].trim());
  }

  return null;
}

function safeDecodeURIComponent(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

function sanitizeFilename(value: string): string | null {
  const base = value.split(/[/\\]/).pop() ?? "";
  const trimmed = base.trim();
  if (trimmed === "" || trimmed === "." || trimmed === "..") return null;
  return trimmed;
}
