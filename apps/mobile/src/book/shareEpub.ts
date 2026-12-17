import * as Sharing from "expo-sharing";
import { File, FileMode, Paths } from "expo-file-system";

import type { EpubFileSink } from "./downloadEpub";

/** The MIME type readers advertise for EPUB files. */
const EPUB_MIME_TYPE = "application/epub+zip";

/**
 * Opens the cache file a download streams into. Chunks land on disk as they
 * arrive, so a large EPUB never sits whole in memory. A leftover file from a
 * previous download is replaced. `discard` removes a partial file after a
 * failed transfer.
 */
export async function openEpubSink(fileName: string): Promise<EpubFileSink> {
  const file = new File(Paths.cache, fileName);
  if (file.exists) {
    file.delete();
  }
  // iOS open(ReadWriter) requires an existing file (Android's creates
  // one), so the replacement file is created before the handle opens.
  file.create();
  const handle = file.open(FileMode.ReadWrite);
  return {
    write: (chunk) => handle.writeBytes(chunk),
    finish: async () => {
      handle.close();
      return file.uri;
    },
    discard: () => {
      try {
        handle.close();
      } catch {
        // The handle may already be closed by a failed write; the partial
        // file still has to go.
      }
      if (file.exists) {
        file.delete();
      }
    },
  };
}

/** Hands a saved EPUB to the system share or open sheet. */
export async function openEpubWithReader(uri: string): Promise<void> {
  await Sharing.shareAsync(uri, {
    mimeType: EPUB_MIME_TYPE,
  });
}
