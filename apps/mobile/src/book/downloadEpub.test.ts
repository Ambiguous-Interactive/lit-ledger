import { describe, expect, it, vi } from "vitest";

import { createSessionApiOptions } from "../data/sessionApi";
import { downloadAndShareEpub, type EpubFileSink } from "./downloadEpub";

// The tests stand in for Expo's streaming fetch, which sessionApi and the
// download fall back to, so no test reaches the network.
const expoFetch = vi.hoisted(() => vi.fn<typeof globalThis.fetch>());

vi.mock("expo/fetch", () => ({ fetch: expoFetch }));

const baseUrl = "https://library.example.com";

function chunkedResponse(chunks: Uint8Array[]): Response {
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(chunk);
      }
      controller.close();
    },
  });
  return new Response(stream, {
    status: 200,
    headers: {
      "Content-Length": String(
        chunks.reduce((n, chunk) => n + chunk.length, 0),
      ),
    },
  });
}

function recordingSink(): { sink: EpubFileSink; writes: Uint8Array[] } {
  const writes: Uint8Array[] = [];
  return {
    writes,
    sink: {
      write: async (chunk) => {
        writes.push(chunk);
      },
      finish: async () => "file:///cache/dune.epub",
      discard: () => {},
    },
  };
}

describe("downloadAndShareEpub", () => {
  it("streams the download through Expo's fetch with the session's token", async () => {
    const first = new Uint8Array([1, 2]);
    const second = new Uint8Array([3, 4, 5]);
    expoFetch.mockResolvedValueOnce(chunkedResponse([first, second]));
    const { sink, writes } = recordingSink();
    const opened: string[] = [];
    const expired: string[] = [];
    const progress: { receivedBytes: number; totalBytes: number | null }[] = [];

    await downloadAndShareEpub({
      assetId: "asset-1",
      fileName: "Dune.epub",
      // The screen's options: the session wrapper with no injected fetch,
      // exactly what createSessionApiOptions hands MobileQueryProvider.
      options: createSessionApiOptions({
        baseUrl,
        token: "token-a",
        onUnauthorized: (token) => expired.push(token),
      }),
      saveEpub: async () => sink,
      openEpub: async (uri) => {
        opened.push(uri);
      },
      onProgress: (reported) => progress.push(reported),
    });

    // The transport is Expo's streaming fetch, still carrying the
    // session's bearer token.
    expect(expoFetch).toHaveBeenCalledTimes(1);
    expect(String(expoFetch.mock.calls[0][0])).toBe(
      `${baseUrl}/api/book-epub-asset-download?assetId=asset-1`,
    );
    expect(
      new Headers(expoFetch.mock.calls[0][1]?.headers).get("Authorization"),
    ).toBe("Bearer token-a");

    // Each chunk reached the sink as it arrived, progress tracked the
    // stream, and the finished file was handed to the reader.
    expect(writes).toEqual([first, second]);
    expect(progress).toEqual([
      { receivedBytes: 2, totalBytes: 5 },
      { receivedBytes: 5, totalBytes: 5 },
    ]);
    expect(opened).toEqual(["file:///cache/dune.epub"]);
    expect(expired).toEqual([]);
  });

  it("expires the session on a 401 and never opens a file", async () => {
    expoFetch.mockResolvedValueOnce(new Response("gone", { status: 401 }));
    const saveEpub = vi.fn();
    const expired: string[] = [];

    const result = downloadAndShareEpub({
      assetId: "asset-1",
      fileName: "Dune.epub",
      options: createSessionApiOptions({
        baseUrl,
        token: "token-a",
        onUnauthorized: (token) => expired.push(token),
      }),
      saveEpub,
      openEpub: async () => {},
    });

    await expect(result).rejects.toMatchObject({
      name: "EpubDownloadError",
      kind: "failed",
      message: "download answered 401",
    });
    expect(expired).toEqual(["token-a"]);
    expect(saveEpub).not.toHaveBeenCalled();
  });

  it("falls back to Expo's fetch when the options carry no transport", async () => {
    const first = new Uint8Array([9, 8, 7]);
    expoFetch.mockResolvedValueOnce(chunkedResponse([first]));
    const { sink, writes } = recordingSink();
    const opened: string[] = [];

    await downloadAndShareEpub({
      assetId: "asset-2",
      fileName: "Dune.epub",
      options: { baseUrl },
      saveEpub: async () => sink,
      openEpub: async (uri) => {
        opened.push(uri);
      },
    });

    expect(expoFetch).toHaveBeenCalledTimes(1);
    expect(writes).toEqual([first]);
    expect(opened).toEqual(["file:///cache/dune.epub"]);
  });
});
