import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";

import { server } from "@/test/msw-server";
import {
  browsePath,
  getRoots,
  mkdirPath,
  statPath,
  useFSBrowse,
  useFSRoots,
  useFSStat,
} from "@/lib/fs-api";

// Build a QueryClient whose defaults match the app's real one (retry: 1).
// Individual hooks should still opt OUT of retries for filesystem calls — this
// client is the "hostile" environment that exposes any missing `retry: false`.
function makeAppLikeQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: 1,
        gcTime: 0,
        staleTime: 0,
        refetchOnMount: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
      },
    },
  });
}

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children);
  };
}

describe("fs-api", () => {
  it("getRoots unwraps the data envelope", async () => {
    server.use(
      http.get("/api/fs/roots", () =>
        HttpResponse.json({
          data: [{ path: "/a", label: "Alpha" }],
        }),
      ),
    );
    const roots = await getRoots();
    expect(roots).toEqual([{ path: "/a", label: "Alpha" }]);
  });

  it("browsePath passes path and showHidden=true when requested", async () => {
    let captured: { path?: string; showHidden?: string } = {};
    server.use(
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        captured = {
          path: url.searchParams.get("path") ?? undefined,
          showHidden: url.searchParams.get("showHidden") ?? undefined,
        };
        return HttpResponse.json({
          data: { path: captured.path ?? "", parent: "", entries: [] },
        });
      }),
    );

    await browsePath("/books", true);
    expect(captured.path).toBe("/books");
    expect(captured.showHidden).toBe("true");
  });

  it("browsePath omits showHidden when false", async () => {
    const captured: { showHidden?: string | null } = {};
    server.use(
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        captured.showHidden = url.searchParams.get("showHidden");
        return HttpResponse.json({
          data: { path: "/x", parent: "", entries: [] },
        });
      }),
    );
    await browsePath("/x");
    expect(captured.showHidden).toBeNull();
  });

  it("statPath returns the FSEntry from the data envelope", async () => {
    server.use(
      http.get("/api/fs/stat", ({ request }) => {
        const url = new URL(request.url);
        expect(url.searchParams.get("path")).toBe("/tmp");
        return HttpResponse.json({
          data: {
            name: "tmp",
            path: "/tmp",
            isDir: true,
            isSymlink: false,
            size: 0,
            modTime: "2024-01-01T00:00:00Z",
            readable: true,
            writable: true,
          },
        });
      }),
    );
    const stat = await statPath("/tmp");
    expect(stat.isDir).toBe(true);
    expect(stat.path).toBe("/tmp");
  });

  it("mkdirPath posts the expected body", async () => {
    let body: { path?: string; name?: string } = {};
    server.use(
      http.post("/api/fs/mkdir", async ({ request }) => {
        body = (await request.json()) as { path: string; name: string };
        return HttpResponse.json({
          data: {
            name: body.name,
            path: `${body.path}/${body.name}`,
            isDir: true,
            isSymlink: false,
            size: 0,
            modTime: "2024-01-01T00:00:00Z",
            readable: true,
            writable: true,
          },
        });
      }),
    );
    const entry = await mkdirPath("/data", "new");
    expect(body).toEqual({ path: "/data", name: "new" });
    expect(entry.name).toBe("new");
  });

  it("surfaces 400 structured errors as thrown Errors", async () => {
    server.use(
      http.get("/api/fs/browse", () =>
        HttpResponse.json(
          { error: { code: 400, message: "bad path" } },
          { status: 400 },
        ),
      ),
    );
    await expect(browsePath("/x")).rejects.toThrow(/bad path/);
  });

  it("surfaces 403 as thrown Error", async () => {
    server.use(
      http.get("/api/fs/stat", () =>
        HttpResponse.json(
          { error: { code: 403, message: "forbidden" } },
          { status: 403 },
        ),
      ),
    );
    await expect(statPath("/etc/shadow")).rejects.toThrow(/forbidden/);
  });

  it("surfaces 507 as thrown Error with status prefix", async () => {
    server.use(
      http.post("/api/fs/mkdir", () =>
        HttpResponse.json(
          { error: { code: 507, message: "disk full" } },
          { status: 507 },
        ),
      ),
    );
    await expect(mkdirPath("/x", "y")).rejects.toThrow(/507/);
  });

  // -------------------------------------------------------------------------
  // M1: retry-on-4xx regression guards
  // -------------------------------------------------------------------------
  //
  // The app's default QueryClient configures `retry: 1`. Invalid/forbidden
  // paths surface as structured 4xx errors; retrying them just doubles server
  // load. Each hook below must opt OUT of retries regardless of the ambient
  // client defaults. These tests install a QueryClient with `retry: 1`
  // (matching App.tsx) and assert the hook still makes exactly ONE request.

  it("useFSRoots does not retry on 403 even when QueryClient allows retries", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/fs/roots", () => {
        attempts += 1;
        return HttpResponse.json(
          { error: { code: 403, message: "forbidden" } },
          { status: 403 },
        );
      }),
    );
    const client = makeAppLikeQueryClient();
    const { result } = renderHook(() => useFSRoots(), {
      wrapper: wrapper(client),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(attempts).toBe(1);
    client.clear();
  });

  it("useFSBrowse does not retry on 400 even when QueryClient allows retries", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/fs/browse", () => {
        attempts += 1;
        return HttpResponse.json(
          { error: { code: 400, message: "bad path" } },
          { status: 400 },
        );
      }),
    );
    const client = makeAppLikeQueryClient();
    const { result } = renderHook(() => useFSBrowse("/invalid"), {
      wrapper: wrapper(client),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(attempts).toBe(1);
    client.clear();
  });

  it("useFSBrowse does not retry on 404 either", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/fs/browse", () => {
        attempts += 1;
        return HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        );
      }),
    );
    const client = makeAppLikeQueryClient();
    const { result } = renderHook(() => useFSBrowse("/missing"), {
      wrapper: wrapper(client),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(attempts).toBe(1);
    client.clear();
  });

  it("useFSStat does not retry on 403 (regression guard)", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/fs/stat", () => {
        attempts += 1;
        return HttpResponse.json(
          { error: { code: 403, message: "forbidden" } },
          { status: 403 },
        );
      }),
    );
    const client = makeAppLikeQueryClient();
    const { result } = renderHook(() => useFSStat("/etc/shadow"), {
      wrapper: wrapper(client),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(attempts).toBe(1);
    client.clear();
  });
});
