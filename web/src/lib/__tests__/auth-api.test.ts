import { setAuthToken } from "@/lib/auth-token";
import type { ApiError } from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  AuthStatusPayload,
  BootstrapAdminPayload,
  RedeemInvitationPayload,
  RefreshSessionPayload,
  StatusPayload,
} from "@lit-ledger/domain";
import { describe, expect, it, vi } from "vitest";

import {
  bootstrapFirstAdmin,
  createInvitation,
  getAuthStatus,
  getAuthMe,
  logout,
  redeemInvitation,
  refreshSession,
  withBearerHeaders,
} from "@/lib/auth-api";

interface SeenRequest {
  url: string;
  method: string | undefined;
  headers: Headers;
  bodyText: string;
}

function jsonFetch(
  body: unknown,
  seen: SeenRequest[],
  status = 200,
): typeof fetch {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    seen.push({
      url:
        typeof input === "string" || input instanceof URL
          ? input.toString()
          : input.url,
      method: init?.method,
      headers: new Headers(init?.headers),
      bodyText: typeof init?.body === "string" ? init.body : "",
    });
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }) as unknown as typeof fetch;
}

const principal: AuthPrincipalPayload = {
  user: {
    id: 1,
    displayName: "Ada",
    email: "ada@example.test",
    status: "active",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  session: {
    id: 10,
    userId: 1,
    expiresAt: "2026-01-02T00:00:00Z",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  instanceAdmin: true,
  libraryRoles: {},
};

const bootstrapPayload: BootstrapAdminPayload = {
  ...principal,
  sessionToken: "bootstrap-session-token",
};

const redeemPayload: RedeemInvitationPayload = {
  ...principal,
  sessionToken: "redeemed-session-token",
};

const refreshPayload: RefreshSessionPayload = {
  ...principal,
  sessionToken: "refreshed-session-token",
};

const authStatusPayload: AuthStatusPayload = {
  bootstrapRequired: false,
  oidcEnabled: true,
};

const invitationRequest = {
  targetEmail: "reader@example.test",
  libraryScope: "library:12",
  role: "reader",
} as const;

const invitationPayload = {
  id: 91,
  ...invitationRequest,
  invitationToken: "invite-token-91",
  expiresAt: "2026-02-01T00:00:00Z",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
};

describe("auth-api", () => {
  it("posts bootstrap payload and unwraps data", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: bootstrapPayload }, seen);

    await expect(
      bootstrapFirstAdmin(
        { displayName: "Ada", email: "ada@example.test" },
        { fetch },
      ),
    ).resolves.toEqual(bootstrapPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/bootstrap",
      method: "POST",
      bodyText: JSON.stringify({
        displayName: "Ada",
        email: "ada@example.test",
      }),
    });
    expect(seen[0].headers.get("Content-Type")).toBe("application/json");
  });

  it("posts invitation redemption payload and unwraps data", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: redeemPayload }, seen);

    await expect(
      redeemInvitation(
        {
          invitationToken: "invite-token",
          displayName: "Grace",
          email: "grace@example.test",
        },
        { fetch },
      ),
    ).resolves.toEqual(redeemPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/invitations/redeem",
      method: "POST",
      bodyText: JSON.stringify({
        invitationToken: "invite-token",
        displayName: "Grace",
        email: "grace@example.test",
      }),
    });
    expect(seen[0].headers.get("Content-Type")).toBe("application/json");
  });

  it("posts invitation creation with bearer authorization and unwraps data", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: invitationPayload }, seen);

    setAuthToken("admin-session-token");
    await expect(
      createInvitation(invitationRequest, { fetch }),
    ).resolves.toEqual(invitationPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/invitations",
      method: "POST",
      bodyText: JSON.stringify(invitationRequest),
    });
    expect(seen[0].headers.get("Authorization")).toBe(
      "Bearer admin-session-token",
    );
    expect(seen[0].headers.get("Content-Type")).toBe("application/json");
  });

  it("creates required single sign-on invitations on the dedicated endpoint", async () => {
    const seen: SeenRequest[] = [];
    const payload = { ...invitationPayload, requireOidc: true };
    const fetch = jsonFetch({ data: payload }, seen, 201);

    setAuthToken("admin-session-token");
    await expect(
      createInvitation({ ...invitationRequest, requireOidc: true }, { fetch }),
    ).resolves.toEqual(payload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/invitations/oidc",
      method: "POST",
      bodyText: JSON.stringify(invitationRequest),
    });
    expect(seen[0].headers.get("Authorization")).toBe(
      "Bearer admin-session-token",
    );
  });

  it.each([
    { status: 201, data: invitationPayload },
    { status: 201, data: { ...invitationPayload, requireOidc: false } },
    { status: 404, data: undefined },
  ])(
    "fails closed when single sign-on creation is unconfirmed ($status)",
    async ({ status, data }) => {
      const seen: SeenRequest[] = [];
      const fetch = jsonFetch({ data }, seen, status);

      setAuthToken("admin-session-token");
      await expect(
        createInvitation(
          { ...invitationRequest, requireOidc: true },
          { fetch },
        ),
      ).rejects.toThrow(
        /server did not confirm.*upgrade all server instances/i,
      );
      expect(seen.map(({ url }) => url)).toEqual([
        "/api/auth/invitations/oidc",
      ]);
    },
  );

  it("adds bearer authorization for getAuthMe without dropping caller headers", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: principal }, seen);

    await expect(
      getAuthMe("session-token", {
        fetch,
        headers: { "X-Trace-Id": "trace-1" },
      }),
    ).resolves.toEqual(principal);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/me",
      method: "GET",
      bodyText: "",
    });
    expect(seen[0].headers.get("Authorization")).toBe("Bearer session-token");
    expect(seen[0].headers.get("X-Trace-Id")).toBe("trace-1");
  });

  it("adds bearer authorization for logout and unwraps the status payload", async () => {
    const seen: SeenRequest[] = [];
    const statusPayload: StatusPayload = { status: "ok" };
    const fetch = jsonFetch({ data: statusPayload }, seen);

    await expect(
      logout("logout-token", {
        fetch,
        headers: [["X-Trace-Id", "trace-2"]],
      }),
    ).resolves.toEqual(statusPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/logout",
      method: "POST",
      bodyText: "",
    });
    expect(seen[0].headers.get("Authorization")).toBe("Bearer logout-token");
    expect(seen[0].headers.get("X-Trace-Id")).toBe("trace-2");
  });

  it("adds bearer authorization for refreshSession and unwraps the rotated payload", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: refreshPayload }, seen);

    await expect(
      refreshSession("refresh-token", {
        fetch,
        headers: { "X-Trace-Id": "trace-6" },
      }),
    ).resolves.toEqual(refreshPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/session/refresh",
      method: "POST",
      bodyText: "",
    });
    expect(seen[0].headers.get("Authorization")).toBe("Bearer refresh-token");
    expect(seen[0].headers.get("X-Trace-Id")).toBe("trace-6");
  });

  it("unwraps a valid auth status payload", async () => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch({ data: authStatusPayload }, seen);

    await expect(getAuthStatus({ fetch })).resolves.toEqual(authStatusPayload);

    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({
      url: "/api/auth/status",
      method: "GET",
      bodyText: "",
    });
  });

  it.each([
    ["missing data", {}],
    ["null data", { data: null }],
    ["missing bootstrapRequired", { data: { oidcEnabled: true } }],
    ["missing oidcEnabled", { data: { bootstrapRequired: false } }],
    [
      "non-boolean fields",
      { data: { bootstrapRequired: "false", oidcEnabled: "true" } },
    ],
  ])("rejects malformed auth status 200 responses: %s", async (_name, body) => {
    const seen: SeenRequest[] = [];
    const fetch = jsonFetch(body, seen);

    await expect(getAuthStatus({ fetch })).rejects.toThrow(
      "Invalid auth status response",
    );
    expect(seen).toHaveLength(1);
  });

  it("overwrites an existing authorization header case-insensitively", () => {
    const options = withBearerHeaders("new-token", {
      headers: { authorization: "Bearer old-token", "X-Trace-Id": "trace-3" },
    });

    const headers = new Headers(options.headers);
    expect(headers.get("Authorization")).toBe("Bearer new-token");
    expect(headers.get("X-Trace-Id")).toBe("trace-3");
  });

  it("overwrites authorization and preserves caller headers from Headers", () => {
    const options = withBearerHeaders("new-token", {
      headers: new Headers({
        authorization: "Bearer old-token",
        "X-Trace-Id": "trace-4",
      }),
    });

    const headers = new Headers(options.headers);
    expect(headers.get("Authorization")).toBe("Bearer new-token");
    expect(headers.get("X-Trace-Id")).toBe("trace-4");
  });

  it("preserves caller headers from cross-realm-like Headers objects", () => {
    const crossRealmHeaders: Pick<Headers, "forEach"> = Object.create(
      null,
    ) as Pick<Headers, "forEach">;
    Object.defineProperty(crossRealmHeaders, "forEach", {
      enumerable: false,
      value: (
        callback: (
          value: string,
          key: string,
          parent: Pick<Headers, "forEach">,
        ) => void,
      ) => {
        callback("Bearer old-token", "authorization", crossRealmHeaders);
        callback("trace-5", "X-Trace-Id", crossRealmHeaders);
      },
    });

    expect(crossRealmHeaders).not.toBeInstanceOf(Headers);
    expect({ ...crossRealmHeaders }).toEqual({});

    const options = withBearerHeaders("new-token", {
      headers: crossRealmHeaders as HeadersInit,
    });

    const headers = new Headers(options.headers);
    expect(headers.get("Authorization")).toBe("Bearer new-token");
    expect(headers.get("X-Trace-Id")).toBe("trace-5");
  });

  it("propagates generated ApiError for non-2xx responses", async () => {
    const seen: SeenRequest[] = [];
    const errorBody = { error: { message: "bootstrap closed" } };
    const fetch = jsonFetch(errorBody, seen, 400);

    await expect(
      bootstrapFirstAdmin({ displayName: "Ada" }, { fetch }),
    ).rejects.toMatchObject({
      name: "ApiError",
      status: 400,
      body: errorBody,
    } satisfies Partial<ApiError>);
  });
});
