// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// The expo modules load native code, so the tests replace them with fakes
// that record what the sink writes and what gets shared.
const files = vi.hoisted(() => {
  const created: {
    fileName: string;
    uri: string;
    contents: string[];
    deleted: number;
  }[] = [];
  // Files persist across File instances, like a real cache directory.
  const stored = new Set<string>();
  return { created, stored };
});

vi.mock("expo-file-system", () => {
  class FakeFile {
    fileName: string;
    uri: string;
    contents: string[];
    deleted: number;

    constructor(...uris: unknown[]) {
      const [, fileName] = uris as [unknown, string];
      this.fileName = fileName;
      this.uri = `file:///cache/${fileName}`;
      this.contents = [];
      this.deleted = 0;
      files.created.push(this);
    }

    get exists(): boolean {
      return files.stored.has(this.uri);
    }

    delete(): void {
      this.deleted += 1;
      files.stored.delete(this.uri);
    }

    create(): void {
      files.stored.add(this.uri);
    }

    write(contents: string): void {
      this.contents.push(contents);
      files.stored.add(this.uri);
    }
  }
  return {
    File: FakeFile,
    Paths: { cache: { uri: "file:///cache" } },
  };
});

const shareAsync = vi.hoisted(() => vi.fn());

vi.mock("expo-sharing", () => ({
  shareAsync: shareAsync,
}));

import {
  openProfileExportSink,
  openProfileExportWithSheet,
} from "./shareProfileExport";

beforeEach(() => {
  files.created.length = 0;
  files.stored.clear();
  shareAsync.mockReset();
  shareAsync.mockResolvedValue(undefined);
});

describe("shareProfileExport", () => {
  it("writes the export into a fresh cache file and shares it as JSON", async () => {
    const sink = await openProfileExportSink("lit-ledger-export.json");
    sink.write('{"exportedAt":"2026-12-19T00:00:00Z"}');

    const uri = await sink.finish();
    await openProfileExportWithSheet(uri);

    expect(uri).toBe("file:///cache/lit-ledger-export.json");
    expect(files.created[0]?.contents).toEqual([
      '{"exportedAt":"2026-12-19T00:00:00Z"}',
    ]);
    expect(shareAsync).toHaveBeenCalledWith(
      "file:///cache/lit-ledger-export.json",
      {
        mimeType: "application/json",
      },
    );
  });

  it("replaces a leftover export file from a previous export", async () => {
    const first = await openProfileExportSink("lit-ledger-export.json");
    first.write("old");
    await first.finish();

    const second = await openProfileExportSink("lit-ledger-export.json");
    second.write("new");
    const uri = await second.finish();

    expect(files.created[1]?.deleted).toBe(1);
    expect(files.created[1]?.contents).toEqual(["new"]);
    expect(uri).toBe("file:///cache/lit-ledger-export.json");
  });
});
