import { downloadBookEPUBAsset } from "@lit-ledger/api-client";
import type { ApiClientOptions } from "@lit-ledger/api-client";
import { fetch as expoFetch } from "expo/fetch";

export interface EpubDownloadProgress {
  receivedBytes: number;
  totalBytes: number | null;
}

/**
 * Why a download could not hand a file to the reader. `unavailable` covers
 * the server's canonical 404 for an asset outside the caller's scope or a
 * copy that is no longer clean; `failed` covers everything else.
 */
export type EpubDownloadFailure = "unavailable" | "failed";

export class EpubDownloadError extends Error {
  readonly kind: EpubDownloadFailure;

  constructor(kind: EpubDownloadFailure, message: string) {
    super(message);
    this.name = "EpubDownloadError";
    this.kind = kind;
  }
}

/**
 * Where the download's bytes go. The download streams chunk by chunk, so a
 * large EPUB never sits whole in memory: every chunk is written to the sink
 * as it arrives, and `finish` returns the shareable file URI. `discard`
 * removes a partial file after a failed transfer.
 */
export interface EpubFileSink {
  write: (chunk: Uint8Array) => Promise<void>;
  finish: () => Promise<string>;
  discard: () => void;
}

export interface DownloadAndShareEpubInput {
  /** The published asset the bearer session downloads. */
  assetId: string;
  /** The local file name the share sheet offers the reader. */
  fileName: string;
  options: ApiClientOptions;
  /** Opens the sink the download streams into (platform code). */
  saveEpub: (fileName: string) => Promise<EpubFileSink>;
  /** Hands a saved file URI to the system share or open sheet. */
  openEpub: (uri: string) => Promise<void>;
  onProgress?: (progress: EpubDownloadProgress) => void;
}

/**
 * Downloads a clean published EPUB with the session's bearer token and hands
 * it to the system share or open sheet. The generated client returns the
 * native fetch Response for the binary endpoint, so the download streams in
 * chunks straight into the cache sink and reports progress while the body
 * arrives. A failed transfer discards its partial file.
 */
export async function downloadAndShareEpub({
  assetId,
  fileName,
  options,
  saveEpub,
  openEpub,
  onProgress,
}: DownloadAndShareEpubInput): Promise<void> {
  let response: Response;
  try {
    // The session options carry the session wrapper (bearer token, 401
    // expiry) around Expo's streaming fetch, so a large EPUB streams into
    // the sink chunk by chunk instead of sitting whole in React Native's
    // buffering fetch. An options object without a transport at all still
    // gets Expo's streaming fetch here.
    response = await downloadBookEPUBAsset(
      { assetId },
      { ...options, fetch: options.fetch ?? expoFetch },
    );
  } catch (caught) {
    // requestResponse resolves for every answered status; a rejection here
    // is the transport itself (offline, refused, interrupted).
    const reason = caught instanceof Error ? caught.message : String(caught);
    throw new EpubDownloadError("failed", `download request failed: ${reason}`);
  }
  if (!response.ok) {
    throw new EpubDownloadError(
      response.status === 404 ? "unavailable" : "failed",
      `download answered ${response.status}`,
    );
  }

  const sink = await saveEpub(fileName);
  try {
    await streamResponseIntoSink(response, sink, onProgress);
  } catch (caught) {
    sink.discard();
    if (caught instanceof EpubDownloadError) {
      throw caught;
    }
    const reason = caught instanceof Error ? caught.message : String(caught);
    throw new EpubDownloadError("failed", `download stream failed: ${reason}`);
  }
  const uri = await sink.finish();
  await openEpub(uri);
}

async function streamResponseIntoSink(
  response: Response,
  sink: EpubFileSink,
  onProgress?: (progress: EpubDownloadProgress) => void,
): Promise<void> {
  const declaredTotal = Number(response.headers.get("Content-Length") ?? "");
  const totalBytes =
    Number.isFinite(declaredTotal) && declaredTotal > 0 ? declaredTotal : null;
  const reader = response.body?.getReader?.();
  if (!reader) {
    // No streaming body on this platform: one write of the whole buffer.
    const buffer = await response.arrayBuffer();
    const chunk = new Uint8Array(buffer);
    await sink.write(chunk);
    onProgress?.({
      receivedBytes: chunk.byteLength,
      totalBytes: chunk.byteLength,
    });
    return;
  }
  let receivedBytes = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) {
      return;
    }
    if (value && value.byteLength > 0) {
      await sink.write(value);
      receivedBytes += value.byteLength;
      onProgress?.({ receivedBytes, totalBytes });
    }
  }
}
