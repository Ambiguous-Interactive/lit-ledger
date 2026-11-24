import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  downloadMediaFile,
  fetchMediaObjectUrl,
  filenameFromContentDisposition,
} from "@/lib/authed-media";
import { setAuthToken } from "@/lib/auth-token";
import { server } from "@/test/msw-server";

afterEach(() => {
  setAuthToken(null);
  vi.restoreAllMocks();
});

describe("filenameFromContentDisposition", () => {
  const cases: ReadonlyArray<{
    name: string;
    header: string | null;
    want: string | null;
  }> = [
    { name: "absent header", header: null, want: null },
    { name: "no filename parameter", header: "attachment", want: null },
    {
      name: "quoted filename",
      header: 'attachment; filename="Frankenstein.epub"',
      want: "Frankenstein.epub",
    },
    {
      name: "bare filename",
      header: "attachment; filename=Frankenstein.epub",
      want: "Frankenstein.epub",
    },
    {
      name: "escaped quote inside a quoted filename",
      header: 'attachment; filename="Say \\"hi\\".epub"',
      want: 'Say "hi".epub',
    },
    {
      name: "RFC 5987 extended form wins over the plain form",
      header:
        "attachment; filename=\"fallback.epub\"; filename*=UTF-8''Fran%C3%A7ais.epub",
      want: "Français.epub",
    },
    {
      name: "undecodable percent-escape falls back to the raw value",
      header: "attachment; filename*=UTF-8''bad%zz.epub",
      want: "bad%zz.epub",
    },
    {
      name: "path separators are stripped",
      header: 'attachment; filename="../../etc/passwd"',
      want: "passwd",
    },
    {
      name: "windows path separators are stripped",
      header: 'attachment; filename="..\\\\..\\\\secret.epub"',
      want: "secret.epub",
    },
    {
      name: "a filename that is only a traversal segment is rejected",
      header: 'attachment; filename=".."',
      want: null,
    },
    {
      name: "an empty filename is rejected",
      header: 'attachment; filename=""',
      want: null,
    },
    {
      name: "case-insensitive parameter name",
      header: 'attachment; FileName="Book.pdf"',
      want: "Book.pdf",
    },
  ];

  it.each(cases)("$name", ({ header, want }) => {
    expect(filenameFromContentDisposition(header)).toBe(want);
  });
});

describe("fetchMediaObjectUrl", () => {
  let requests: { url: string; auth: string | null }[];

  beforeEach(() => {
    requests = [];
    server.use(
      http.get("/api/books/:id/cover", ({ request }) => {
        requests.push({
          url: new URL(request.url).pathname,
          auth: request.headers.get("Authorization"),
        });
        return HttpResponse.arrayBuffer(new Uint8Array([1, 2, 3]).buffer, {
          headers: { "Content-Type": "image/jpeg" },
        });
      }),
    );
  });

  it("sends the bearer token and returns an object URL", async () => {
    setAuthToken("media-token");
    const url = await fetchMediaObjectUrl("/api/books/9/cover");
    expect(url).toMatch(/^blob:/);
    expect(requests).toEqual([
      { url: "/api/books/9/cover", auth: "Bearer media-token" },
    ]);
  });

  it("rejects a path that is not a same-origin API path", async () => {
    // Guards against a caller passing an absolute URL, which would send the
    // bearer token to another origin.
    await expect(
      fetchMediaObjectUrl("https://evil.example/books/9/cover"),
    ).rejects.toThrow(/not a same-origin API media path/);
    expect(requests).toHaveLength(0);
  });

  it("propagates a failed response instead of returning a broken blob", async () => {
    server.use(
      http.get("/api/books/:id/cover", () =>
        HttpResponse.json(
          { error: { code: 404, message: "no cover" } },
          { status: 404 },
        ),
      ),
    );
    await expect(fetchMediaObjectUrl("/api/books/9/cover")).rejects.toThrow(
      /no cover/,
    );
  });
});

describe("downloadMediaFile", () => {
  beforeEach(() => {
    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.arrayBuffer(new TextEncoder().encode("bytes").buffer, {
          headers: {
            "Content-Type": "application/octet-stream",
            "Content-Disposition": 'attachment; filename="Frankenstein.epub"',
          },
        }),
      ),
    );
  });

  it("saves the response under the server-supplied filename", async () => {
    const clicks: HTMLAnchorElement[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      clicks.push(this);
    });

    await downloadMediaFile(
      "/api/books/9/formats/epub/download",
      "fallback.epub",
    );

    expect(clicks).toHaveLength(1);
    expect(clicks[0].download).toBe("Frankenstein.epub");
    expect(clicks[0].href).toMatch(/^blob:/);
    // The anchor is transient — it must not linger in the document.
    expect(document.querySelector("a[download]")).toBeNull();
  });

  it("falls back to the caller's filename when the response names none", async () => {
    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.arrayBuffer(new TextEncoder().encode("bytes").buffer),
      ),
    );
    const clicks: HTMLAnchorElement[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      clicks.push(this);
    });

    await downloadMediaFile(
      "/api/books/9/formats/epub/download",
      "fallback.epub",
    );

    expect(clicks[0].download).toBe("fallback.epub");
  });

  it("throws on a failed download rather than saving an error body", async () => {
    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.json(
          { error: { code: 404, message: "format not found" } },
          { status: 404 },
        ),
      ),
    );
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});

    await expect(
      downloadMediaFile("/api/books/9/formats/epub/download", "fallback.epub"),
    ).rejects.toThrow(/format not found/);
    expect(click).not.toHaveBeenCalled();
  });

  it("does not hand off a file if cancellation occurs while reading the body", async () => {
    const controller = new AbortController();
    const response = new Response();
    vi.spyOn(response, "blob").mockImplementation(() => {
      controller.abort();
      return Promise.resolve(new Blob(["past response"]));
    });
    vi.spyOn(globalThis, "fetch").mockResolvedValue(response);
    const createObjectURL = vi.spyOn(URL, "createObjectURL");
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});

    await expect(
      downloadMediaFile(
        "/api/books/9/formats/epub/download",
        "fallback.epub",
        controller.signal,
      ),
    ).rejects.toMatchObject({ name: "AbortError" });
    expect(createObjectURL).not.toHaveBeenCalled();
    expect(click).not.toHaveBeenCalled();
  });
});
