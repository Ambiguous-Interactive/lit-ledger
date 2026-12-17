import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { server } from "@/test/msw-server";
import {
  enqueueEnrichmentJob,
  getBooks,
  getVAPIDPublicKey,
  previewEnrichmentJob,
  resetConfigKey,
} from "@/lib/api";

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

describe("getVAPIDPublicKey", () => {
  it("reads data.publicKey from the push VAPID endpoint", async () => {
    server.use(
      http.get("/api/push/vapid-key", () =>
        HttpResponse.json({ data: { publicKey: "test-public-key" } }),
      ),
    );

    await expect(getVAPIDPublicKey()).resolves.toEqual({
      publicKey: "test-public-key",
    });
  });
});

describe("enrichment job request helpers", () => {
  it("serializes libraryId as a top-level preview/enqueue field", async () => {
    const seen: Array<{ path: string; body: unknown }> = [];
    server.use(
      http.post("/api/enrichment/jobs/preview", async ({ request }) => {
        seen.push({
          path: new URL(request.url).pathname,
          body: await request.json(),
        });
        return HttpResponse.json({ data: { count: 4 } });
      }),
      http.post("/api/enrichment/jobs", async ({ request }) => {
        seen.push({
          path: new URL(request.url).pathname,
          body: await request.json(),
        });
        return HttpResponse.json({ data: { jobId: 17 } });
      }),
    );

    await previewEnrichmentJob({ titleContains: "ring" }, { libraryId: 22 });
    await enqueueEnrichmentJob(
      { titleContains: "ring" },
      { libraryId: 22, confidenceFloor: 0.91 },
    );

    expect(seen).toEqual([
      {
        path: "/api/enrichment/jobs/preview",
        body: { libraryId: 22, filter: { titleContains: "ring" } },
      },
      {
        path: "/api/enrichment/jobs",
        body: {
          libraryId: 22,
          filter: { titleContains: "ring" },
          confidenceFloor: 0.91,
        },
      },
    ]);
  });
});

// -----------------------------------------------------------------------------
// resetConfigKey wire-format contract (S2). The backend's `ResetKey`
// handler in `internal/api/config_reset.go` reads `includeSecrets`
// ONLY from the query string. The frontend MUST mirror that or the
// per-field credential reset silently 400s. Pair this test with the
// matching Go test `TestConfigResetKey_WireFormatIsQueryParamOnly`.
// -----------------------------------------------------------------------------

describe("resetConfigKey", () => {
  it("appends ?includeSecrets=true when the opt-in is true", async () => {
    const seen: { url: string; method: string; bodyText: string }[] = [];
    server.use(
      http.post("/api/config/:key/reset", async ({ request, params }) => {
        const body = await request.text();
        seen.push({
          url: new URL(request.url).search,
          method: request.method,
          bodyText: body,
        });
        return HttpResponse.json({
          data: { key: String(params.key), value: "default" },
        });
      }),
    );

    await resetConfigKey("foo", true);

    expect(seen).toHaveLength(1);
    expect(seen[0].method).toBe("POST");
    expect(seen[0].url).toBe("?includeSecrets=true");
    // Empty body — wire format is query-param only.
    expect(seen[0].bodyText).toBe("");
  });

  it("omits the includeSecrets query param when not opting in", async () => {
    const seen: { url: string; bodyText: string }[] = [];
    server.use(
      http.post("/api/config/:key/reset", async ({ request, params }) => {
        const body = await request.text();
        seen.push({
          url: new URL(request.url).search,
          bodyText: body,
        });
        return HttpResponse.json({
          data: { key: String(params.key), value: "default" },
        });
      }),
    );

    await resetConfigKey("foo");

    expect(seen).toHaveLength(1);
    expect(seen[0].url).toBe("");
    expect(seen[0].bodyText).toBe("");
  });

  it("omits the includeSecrets query param when opting out (false)", async () => {
    const seen: string[] = [];
    server.use(
      http.post("/api/config/:key/reset", ({ request, params }) => {
        seen.push(new URL(request.url).search);
        return HttpResponse.json({
          data: { key: String(params.key), value: "default" },
        });
      }),
    );

    await resetConfigKey("foo", false);

    expect(seen).toHaveLength(1);
    // false → no opt-in → no query param (parity with `undefined`).
    expect(seen[0]).toBe("");
  });

  it("URL-encodes keys with special characters", async () => {
    const seen: string[] = [];
    server.use(
      http.post("/api/config/:key/reset", ({ request }) => {
        seen.push(new URL(request.url).pathname);
        return HttpResponse.json({
          data: { key: "x", value: "default" },
        });
      }),
    );

    await resetConfigKey("dep.calibre.binary_path", true);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toBe("/api/config/dep.calibre.binary_path/reset");
  });
});
