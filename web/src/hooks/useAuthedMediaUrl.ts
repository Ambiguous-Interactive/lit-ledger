import { useEffect, useState } from "react";

import { fetchMediaObjectUrl } from "@/lib/authed-media";

type AuthedMediaStatus = "idle" | "loading" | "loaded" | "error";

interface AuthedMediaUrl {
  url: string | null;
  status: AuthedMediaStatus;
}

interface ResolvedMedia {
  /** The path this result belongs to, so a stale result is never shown. */
  path: string;
  url: string | null;
  status: "loaded" | "error";
}

/**
 * Resolves an authenticated `/api/...` media path to a `blob:` URL usable as
 * an `<img src>`.
 *
 * Authenticated API routes cannot be reached by a browser-issued image
 * request (no `Authorization` header), so the bytes are fetched through the
 * normal bearer path and handed to the element as a blob. The object URL is
 * revoked on unmount and whenever `path` changes, so a list that re-renders
 * with new books does not leak the previous covers.
 *
 * Returns `null` while loading and `null` on failure — callers render their
 * placeholder in both cases, and `status` disambiguates when that matters.
 * The result is derived during render from the path it belongs to, so a path
 * change reports `loading` immediately rather than briefly showing the
 * previous book's cover.
 *
 * The fetch is eager rather than viewport-gated: page sizes are bounded, the
 * response carries `Cache-Control: private, max-age=3600`, and an
 * IntersectionObserver layer would be more machinery than the cost warrants.
 */
export function useAuthedMediaUrl(path: string | null): AuthedMediaUrl {
  const [resolved, setResolved] = useState<ResolvedMedia | null>(null);

  useEffect(() => {
    if (!path) return;

    let cancelled = false;
    let objectUrl: string | null = null;

    fetchMediaObjectUrl(path)
      .then((url) => {
        if (cancelled) {
          // Unmounted (or the path changed) while in flight — the blob would
          // otherwise be retained with no one left to revoke it.
          URL.revokeObjectURL(url);
          return;
        }
        objectUrl = url;
        setResolved({ path, url, status: "loaded" });
      })
      .catch(() => {
        if (cancelled) return;
        setResolved({ path, url: null, status: "error" });
      });

    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [path]);

  if (!path) return { url: null, status: "idle" };
  if (resolved?.path === path) {
    return { url: resolved.url, status: resolved.status };
  }
  return { url: null, status: "loading" };
}
