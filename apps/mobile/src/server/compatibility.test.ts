import { describe, expect, it } from "vitest";

import { requireCompatibleServer } from "./compatibility";

const baseUrl = "https://library.example.com";

function serverInfo(overrides: Record<string, unknown> = {}) {
  return {
    data: {
      name: "lit-ledger",
      version: "v1.4.0",
      apiVersion: 1,
      minClientApiVersion: 1,
      features: ["koreaderSync", "opds"],
      auth: { oidc: true, nativeRedirect: true, invitations: true },
      ...overrides,
    },
  };
}

function respondWith(status: number, body: unknown) {
  const requests: string[] = [];
  const fetch: typeof globalThis.fetch = async (input) => {
    requests.push(String(input));
    const text = typeof body === "string" ? body : JSON.stringify(body);
    return new Response(text, { status });
  };
  return { fetch, requests };
}

describe("requireCompatibleServer", () => {
  it("returns the server info for a compatible server", async () => {
    const { fetch, requests } = respondWith(
      200,
      serverInfo({ features: ["koreaderSync", "someFutureFeature"] }),
    );

    const info = await requireCompatibleServer(baseUrl, { fetch });

    expect(requests).toEqual([`${baseUrl}/api/server-info`]);
    expect(info).toEqual({
      name: "lit-ledger",
      version: "v1.4.0",
      apiVersion: 1,
      minClientApiVersion: 1,
      features: ["koreaderSync", "someFutureFeature"],
      auth: { oidc: true, nativeRedirect: true, invitations: true },
    });
  });

  it("accepts a newer server that still serves this app's API version", async () => {
    const { fetch } = respondWith(
      200,
      serverInfo({ apiVersion: 3, minClientApiVersion: 1, extra: "ignored" }),
    );

    await expect(
      requireCompatibleServer(baseUrl, { fetch }),
    ).resolves.toMatchObject({ apiVersion: 3, minClientApiVersion: 1 });
  });

  it.each([
    {
      name: "too old: the server's API predates what the app supports",
      body: serverInfo({ apiVersion: 1, minClientApiVersion: 1 }),
      supported: { client: 3, oldestServer: 2 },
      reason: "serverTooOld",
      message: /older Lit Ledger release.*operator/i,
    },
    {
      name: "too new: the server no longer serves this app's API version",
      body: serverInfo({ apiVersion: 3, minClientApiVersion: 2 }),
      supported: { client: 1, oldestServer: 1 },
      reason: "serverTooNew",
      message: /newer version of the app/i,
    },
    {
      name: "too new even when the rest of the document changed shape",
      body: serverInfo({ apiVersion: 4, minClientApiVersion: 4, auth: null }),
      supported: { client: 1, oldestServer: 1 },
      reason: "serverTooNew",
      message: /newer version of the app/i,
    },
  ])("rejects a server that is $name", async (scenario) => {
    const { fetch } = respondWith(200, scenario.body);

    const result = requireCompatibleServer(baseUrl, {
      fetch,
      supported: scenario.supported,
    });

    await expect(result).rejects.toMatchObject({
      name: "IncompatibleServerError",
      reason: scenario.reason,
    });
    await expect(result).rejects.toThrow(scenario.message);
  });

  it.each([
    {
      name: "another product name",
      status: 200,
      body: serverInfo({ name: "plex" }),
    },
    {
      name: "an HTML page",
      status: 200,
      body: "<!doctype html><title>Hi</title>",
    },
    { name: "an HTML 404 page", status: 404, body: "<html>Not found</html>" },
    { name: "a JSON 404", status: 404, body: { error: { message: "nope" } } },
    {
      name: "a missing data envelope",
      status: 200,
      body: { name: "lit-ledger" },
    },
    {
      name: "a non-integer apiVersion",
      status: 200,
      body: serverInfo({ apiVersion: "1" }),
    },
    {
      name: "a zero apiVersion",
      status: 200,
      body: serverInfo({ apiVersion: 0 }),
    },
    {
      name: "missing auth flags",
      status: 200,
      body: serverInfo({ auth: { oidc: true } }),
    },
    {
      name: "non-string features",
      status: 200,
      body: serverInfo({ features: [1] }),
    },
    { name: "an empty body", status: 200, body: "" },
  ])("reports $name as not a Lit Ledger server", async ({ status, body }) => {
    const { fetch } = respondWith(status, body);

    const result = requireCompatibleServer(baseUrl, { fetch });

    await expect(result).rejects.toMatchObject({
      name: "IncompatibleServerError",
      reason: "notLitLedger",
    });
    await expect(result).rejects.toThrow(/not answer as a Lit Ledger server/i);
  });

  it.each([
    {
      name: "a network failure",
      fetch: (async () => {
        throw new TypeError("Network request failed");
      }) as typeof globalThis.fetch,
      message: /could not reach this server/i,
    },
    {
      name: "rate limiting",
      fetch: respondWith(429, { error: { message: "slow down" } }).fetch,
      message: /too many requests/i,
    },
    {
      name: "a proxy error page",
      fetch: respondWith(502, "<html>Bad gateway</html>").fetch,
      message: /server error \(HTTP 502\)/i,
    },
    {
      name: "a JSON server error",
      fetch: respondWith(500, { error: { message: "boom" } }).fetch,
      message: /server error \(HTTP 500\)/i,
    },
  ])(
    "keeps $name retryable instead of calling it incompatible",
    async (scenario) => {
      const result = requireCompatibleServer(baseUrl, {
        fetch: scenario.fetch,
      });

      await expect(result).rejects.toThrow(scenario.message);
      await expect(result).rejects.not.toMatchObject({
        name: "IncompatibleServerError",
      });
    },
  );
});
