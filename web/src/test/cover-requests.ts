import { http, HttpResponse } from "msw/http";
import { waitFor } from "@testing-library/react";

import { server } from "./msw-server";

/**
 * Cover-request capture for component tests.
 *
 * The cover endpoint requires a bearer session, so `BookCover` fetches the
 * bytes and renders a `blob:` URL rather than pointing an `<img src>` at the
 * API (a browser-issued image request cannot carry the Authorization header).
 * The "hardened endpoint" and cache-bust contracts therefore live on the
 * REQUEST url, not on `img.src`; this records them.
 *
 * Call once per test (or in `beforeEach`) before rendering.
 */
export interface CapturedCoverRequests {
  /** Path + query of each cover request, in order. */
  urls: string[];
  /** Authorization header of each cover request, in order. */
  authHeaders: (string | null)[];
  /** Resolves once at least `count` requests have been recorded. */
  waitForCount(count: number): Promise<void>;
  /** Resolves to the nth (0-based) request url once it arrives. */
  nth(index: number): Promise<string>;
}

export function captureCoverRequests(): CapturedCoverRequests {
  const urls: string[] = [];
  const authHeaders: (string | null)[] = [];

  server.use(
    http.get("/api/books/:id/cover", ({ request }) => {
      const url = new URL(request.url);
      urls.push(`${url.pathname}${url.search}`);
      authHeaders.push(request.headers.get("Authorization"));
      return HttpResponse.arrayBuffer(
        new Uint8Array([0xff, 0xd8, 0xff, 0xe0]).buffer,
        { headers: { "Content-Type": "image/jpeg" } },
      );
    }),
  );

  const waitForCount = async (count: number) => {
    await waitFor(() => expect(urls.length).toBeGreaterThanOrEqual(count));
  };

  return {
    urls,
    authHeaders,
    waitForCount,
    async nth(index: number) {
      await waitForCount(index + 1);
      return urls[index];
    },
  };
}
