import { exportProfile } from "@lit-ledger/api-client";
import type { ApiClientOptions } from "@lit-ledger/api-client";

/** The share-sheet file name for the JSON profile export. */
const PROFILE_EXPORT_FILE_NAME = "lit-ledger-export.json";

/**
 * Where the exported JSON goes. The payload is one small document, so the
 * sink takes it in a single write; `discard` removes the partial file when
 * a later step fails, so a failed export never leaves debris in the cache.
 */
export interface ProfileExportSink {
  write: (contents: string) => void;
  finish: () => Promise<string>;
  discard: () => void;
}

export interface ExportAndShareProfileDataInput {
  /** The generated-client options carrying the session's bearer token. */
  options: ApiClientOptions;
  /** Opens the sink the export document is written into (platform code). */
  saveExport: (fileName: string) => Promise<ProfileExportSink>;
  /** Hands a saved file URI to the system share or open sheet. */
  openExport: (uri: string) => Promise<void>;
}

/**
 * Downloads the caller's profile export with the session's bearer token,
 * writes it into the cache file, and hands the file to the system share or
 * open sheet. A failed write or share discards the partial file.
 */
export async function exportAndShareProfileData({
  options,
  saveExport,
  openExport,
}: ExportAndShareProfileDataInput): Promise<void> {
  const response = await exportProfile(options);
  const sink = await saveExport(PROFILE_EXPORT_FILE_NAME);
  try {
    sink.write(JSON.stringify(response.data, null, 2));
    await openExport(await sink.finish());
  } catch (cause) {
    sink.discard();
    throw cause;
  }
}
