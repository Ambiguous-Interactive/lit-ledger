// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// The expo modules load native code, so the tests replace them with fakes
// that record what the sink writes and what gets shared.
const files = vi.hoisted(() => {
  const created: {
    directory: unknown;
    fileName: string;
    uri: string;
    writtenChunks: number[][];
    deleted: number;
    opened: boolean;
  }[] = [];
  // Files persist across File instances, like a real cache directory.
  const stored = new Set<string>();
  return { created, stored };
});

vi.mock("expo-file-system", () => {
  class FakeHandle {
    private file: (typeof files.created)[number];
    private offset = 0;
    closed = false;

    constructor(file: (typeof files.created)[number]) {
      this.file = file;
      file.opened = true;
    }

    async writeBytes(bytes: Uint8Array): Promise<void> {
      if (this.closed) {
        throw new Error("the file handle is closed");
      }
      // Mirrors the real handle: each write advances the offset, so chunks
      // accumulate in order.
      this.file.writtenChunks.push(Array.from(bytes));
      this.offset += bytes.byteLength;
      files.stored.add(this.file.uri);
    }

    close(): void {
      this.closed = true;
      void this.offset;
    }
  }

  class FakeFile {
    directory: unknown;
    fileName: string;
    writtenChunks: number[][];
    deleted: number;
    opened: boolean;
    uri: string;
    private handle: FakeHandle | null = null;

    constructor(...uris: unknown[]) {
      const [directory, fileName] = uris as [unknown, string];
      this.directory = directory;
      this.fileName = fileName;
      this.writtenChunks = [];
      this.deleted = 0;
      this.opened = false;
      this.uri = `file:///cache/${fileName}`;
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

    open(): FakeHandle {
      if (!this.exists) {
        // The iOS handle refuses to open a file that does not exist; the
        // fake keeps that contract so the sink must create first.
        throw new Error("cannot open a file that does not exist");
      }
      this.handle = new FakeHandle(this);
      return this.handle;
    }
  }
  return {
    File: FakeFile,
    FileMode: { ReadWrite: "rw", ReadOnly: "r" },
    Paths: { cache: { uri: "file:///cache" } },
  };
});

const shareAsync = vi.hoisted(() => vi.fn());

vi.mock("expo-sharing", () => ({
  shareAsync: shareAsync,
}));

import { openEpubSink, openEpubWithReader } from "./shareEpub";

beforeEach(() => {
  files.created.length = 0;
  files.stored.clear();
  shareAsync.mockReset();
  shareAsync.mockResolvedValue(undefined);
});

describe("shareEpub", () => {
  it("streams downloaded chunks into the cache file in order", async () => {
    const sink = await openEpubSink("Dune.epub");
    await sink.write(new Uint8Array([1, 2, 3]));
    await sink.write(new Uint8Array([4, 5]));

    const uri = await sink.finish();

    expect(uri).toBe("file:///cache/Dune.epub");
    expect(files.created).toHaveLength(1);
    const file = files.created[0];
    expect(file.fileName).toBe("Dune.epub");
    // The chunks arrived in order and land concatenated on disk.
    expect(file.writtenChunks.flat()).toEqual([1, 2, 3, 4, 5]);
    expect(files.stored.has(file.uri)).toBe(true);
  });

  it("discards a partial file after a failed transfer", async () => {
    const sink = await openEpubSink("Dune.epub");
    await sink.write(new Uint8Array([1, 2, 3]));
    const file = files.created[0];
    expect(files.stored.has(file.uri)).toBe(true);

    sink.discard();

    expect(file.deleted).toBe(1);
    expect(files.stored.has(file.uri)).toBe(false);
  });

  it("replaces a leftover file from a previous download", async () => {
    const firstSink = await openEpubSink("Dune.epub");
    await firstSink.write(new Uint8Array([1]));
    await firstSink.finish();

    const secondSink = await openEpubSink("Dune.epub");
    await secondSink.write(new Uint8Array([2, 3]));
    await secondSink.finish();

    // The leftover file for the same name was deleted before opening: the
    // second sink references the same cache path and removes it first.
    expect(files.created).toHaveLength(2);
    expect(files.created[1].deleted).toBe(1);
    expect(files.created[1].writtenChunks.flat()).toEqual([2, 3]);
  });

  it("hands the saved file to the share sheet as an EPUB", async () => {
    await openEpubWithReader("file:///cache/Dune.epub");

    // The EPUB MIME type is what limits the sheet's targets to reader
    // apps; the end-to-end Maestro flow asserts the sheet carries the
    // downloaded file.
    expect(shareAsync).toHaveBeenCalledWith("file:///cache/Dune.epub", {
      mimeType: "application/epub+zip",
    });
  });
});
