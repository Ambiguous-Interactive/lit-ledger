import { describe, expect, it, vi } from "vitest";

import {
  getLibraries,
  getLibraryMembershipCandidates,
  getLibraryMemberships,
  upsertLibraryMembership,
} from "@/lib/api";

interface SeenRequest {
  url: string;
  method: string;
  bodyText: string;
}

function jsonFetch(body: unknown, seen: SeenRequest[]): typeof fetch {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    seen.push({
      url:
        typeof input === "string" || input instanceof URL
          ? input.toString()
          : input.url,
      method: init?.method ?? "GET",
      bodyText: typeof init?.body === "string" ? init.body : "",
    });
    return new Response(JSON.stringify(body), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  }) as unknown as typeof fetch;
}

describe("membership api wrappers", () => {
  it("lists libraries with pagination query parameters", async () => {
    const seen: SeenRequest[] = [];
    vi.stubGlobal(
      "fetch",
      jsonFetch(
        {
          data: [
            {
              id: 12,
              name: "Central Library",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 25, offset: 50 },
        },
        seen,
      ),
    );

    await expect(getLibraries({ limit: 25, offset: 50 })).resolves.toEqual({
      data: [
        {
          id: 12,
          name: "Central Library",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ],
      meta: { total: 1, limit: 25, offset: 50 },
    });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/libraries?limit=25&offset=50",
      method: "GET",
      bodyText: "",
    });
  });

  it("lists library memberships for a selected library", async () => {
    const seen: SeenRequest[] = [];
    vi.stubGlobal(
      "fetch",
      jsonFetch(
        {
          data: [
            {
              libraryId: 12,
              userId: 44,
              role: "reader",
              userDisplayName: "Ada Reader",
              userEmail: "ada@example.test",
              userStatus: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        },
        seen,
      ),
    );

    await expect(getLibraryMemberships({ libraryId: 12 })).resolves.toEqual({
      data: [
        {
          libraryId: 12,
          userId: 44,
          role: "reader",
          userDisplayName: "Ada Reader",
          userEmail: "ada@example.test",
          userStatus: "active",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ],
      meta: { total: 1, limit: 20, offset: 0 },
    });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/library-memberships?libraryId=12",
      method: "GET",
      bodyText: "",
    });
  });

  it("lists library membership candidates for a selected library search", async () => {
    const seen: SeenRequest[] = [];
    vi.stubGlobal(
      "fetch",
      jsonFetch(
        {
          data: [
            {
              userId: 46,
              userDisplayName: "Existing Reader",
              userEmail: "reader@example.test",
            },
          ],
          meta: { total: 1, limit: 10, offset: 0 },
        },
        seen,
      ),
    );

    await expect(
      getLibraryMembershipCandidates({
        libraryId: 12,
        query: "reader",
        limit: 10,
      }),
    ).resolves.toEqual({
      data: [
        {
          userId: 46,
          userDisplayName: "Existing Reader",
          userEmail: "reader@example.test",
        },
      ],
      meta: { total: 1, limit: 10, offset: 0 },
    });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/library-membership-candidates?libraryId=12&query=reader&limit=10",
      method: "GET",
      bodyText: "",
    });
  });

  it("upserts a library membership role", async () => {
    const seen: SeenRequest[] = [];
    vi.stubGlobal(
      "fetch",
      jsonFetch(
        {
          data: {
            libraryId: 12,
            userId: 44,
            role: "contributor",
            userDisplayName: "Ada Reader",
            userEmail: "ada@example.test",
            userStatus: "active",
            createdAt: "2026-01-01T00:00:00Z",
            updatedAt: "2026-01-02T00:00:00Z",
          },
        },
        seen,
      ),
    );

    await expect(
      upsertLibraryMembership({
        libraryId: 12,
        userId: 44,
        role: "contributor",
      }),
    ).resolves.toEqual({
      data: {
        libraryId: 12,
        userId: 44,
        role: "contributor",
        userDisplayName: "Ada Reader",
        userEmail: "ada@example.test",
        userStatus: "active",
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-02T00:00:00Z",
      },
    });

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/library-memberships",
      method: "PUT",
      bodyText: JSON.stringify({
        libraryId: 12,
        userId: 44,
        role: "contributor",
      }),
    });
  });
});
