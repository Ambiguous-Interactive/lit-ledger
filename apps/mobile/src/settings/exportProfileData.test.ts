import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  exportAndShareProfileData,
  type ProfileExportSink,
} from "./exportProfileData";

const PROFILE_EXPORT_FILE_NAME = "lit-ledger-export.json";

const exportPayload = {
  exportedAt: "2026-12-19T00:00:00Z",
  profile: { displayName: "Reader", email: "reader@example.test" },
  ratings: [],
  reviews: [],
  readingStatus: [],
  uploadSessions: [],
};

interface RecordedSink {
  contents: string;
  finished: boolean;
  discarded: number;
}

function recordingSink(): { recorded: RecordedSink; sink: ProfileExportSink } {
  const recorded: RecordedSink = {
    contents: "",
    finished: false,
    discarded: 0,
  };
  const sink: ProfileExportSink = {
    write: (contents) => {
      recorded.contents = contents;
    },
    finish: async () => {
      recorded.finished = true;
      return `file:///cache/${PROFILE_EXPORT_FILE_NAME}`;
    },
    discard: () => {
      recorded.discarded += 1;
    },
  };
  return { recorded, sink };
}

describe("exportAndShareProfileData", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        expect(new URL(String(input)).pathname).toBe("/api/profile/export");
        return new Response(JSON.stringify({ data: exportPayload }), {
          status: 200,
        });
      }),
    );
  });

  it("writes the export payload into the sink and hands the file to the sheet", async () => {
    const { recorded, sink } = recordingSink();
    const opened: string[] = [];
    const savedFileNames: string[] = [];

    await exportAndShareProfileData({
      options: {
        baseUrl: "https://library.example.com",
        headers: { Authorization: "Bearer token-a" },
      },
      saveExport: async (fileName) => {
        savedFileNames.push(fileName);
        return sink;
      },
      openExport: async (uri) => {
        opened.push(uri);
      },
    });

    expect(JSON.parse(recorded.contents)).toEqual(exportPayload);
    expect(recorded.finished).toBe(true);
    // The share-sheet name comes from the save call, not a separate constant.
    expect(savedFileNames).toEqual(["lit-ledger-export.json"]);
    expect(opened).toEqual(["file:///cache/lit-ledger-export.json"]);
    expect(recorded.discarded).toBe(0);
  });

  it("never opens the sink when the export request fails", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response('{"error":{}}', { status: 500 })),
    );
    const { recorded, sink } = recordingSink();
    const opened: string[] = [];

    await expect(
      exportAndShareProfileData({
        options: { baseUrl: "https://library.example.com" },
        saveExport: async () => sink,
        openExport: async (uri) => {
          opened.push(uri);
        },
      }),
    ).rejects.toThrow();

    expect(recorded.contents).toBe("");
    expect(recorded.finished).toBe(false);
    expect(opened).toEqual([]);
  });

  it("discards the partial file when the share sheet fails", async () => {
    const { recorded, sink } = recordingSink();

    await expect(
      exportAndShareProfileData({
        options: { baseUrl: "https://library.example.com" },
        saveExport: async () => sink,
        openExport: async () => {
          throw new Error("share sheet refused");
        },
      }),
    ).rejects.toThrow("share sheet refused");

    expect(recorded.discarded).toBe(1);
  });
});
