import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import { server } from "@/test/msw-server";
import { getBooks } from "@/lib/api";

describe("getBooks", () => {
  it("serializes multi-select source filter as repeated ?source= params", async () => {
    const received: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        received.push(url.searchParams.toString());
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    await getBooks({ sources: ["calibre", "librarything"] });

    expect(received).toHaveLength(1);
    // Repeated-param form: each source is its own entry, not comma-joined.
    expect(received[0]).toBe("source=calibre&source=librarything");
  });

  it("omits the source param when no sources are passed", async () => {
    const received: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        received.push(url.searchParams.toString());
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    await getBooks({ limit: 10 });

    expect(received).toHaveLength(1);
    expect(received[0]).not.toContain("source=");
  });

  it("combines sources with other query params", async () => {
    const received: string[] = [];
    server.use(
      http.get("/api/books", ({ request }) => {
        const url = new URL(request.url);
        received.push(url.searchParams.toString());
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    await getBooks({ limit: 5, sources: ["manual", "calibre"] });

    expect(received).toHaveLength(1);
    const params = new URLSearchParams(received[0]);
    expect(params.get("limit")).toBe("5");
    expect(params.getAll("source")).toEqual(["manual", "calibre"]);
  });
});
