import * as Sharing from "expo-sharing";
import { File, Paths } from "expo-file-system";

import type { ProfileExportSink } from "./exportProfileData";

const EXPORT_MIME_TYPE = "application/json";

/**
 * Opens the cache file the profile export is written into. A leftover file
 * from a previous export is replaced, so a failed export never leaves a
 * stale document behind for the next share.
 */
export async function openProfileExportSink(
  fileName: string,
): Promise<ProfileExportSink> {
  const file = new File(Paths.cache, fileName);
  if (file.exists) {
    file.delete();
  }
  file.create();
  return {
    write: (contents) => file.write(contents),
    finish: async () => file.uri,
    discard: () => {
      if (file.exists) {
        file.delete();
      }
    },
  };
}

/** Hands the saved export to the system share or open sheet. */
export async function openProfileExportWithSheet(uri: string): Promise<void> {
  await Sharing.shareAsync(uri, {
    mimeType: EXPORT_MIME_TYPE,
  });
}
