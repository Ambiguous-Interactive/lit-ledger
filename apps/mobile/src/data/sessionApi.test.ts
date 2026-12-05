import { ApiError, getAuthMe } from "@lit-ledger/api-client";
import { describe, expect, it } from "vitest";

import { createSessionApiOptions } from "./sessionApi";

const baseUrl = "https://library.example.com";

function recordingFetch(status: number, body: unknown) {
  const requests: { url: string; authorization: string | null }[] = [];
  const fetch: typeof globalThis.fetch = async (input, init) => {
    requests.push({
      url: String(input),
      authorization: new Headers(init?.headers).get("Authorization"),
    });
    return new Response(JSON.stringify(body), { status });
  };
  return { fetch, requests };
}

describe("createSessionApiOptions", () => {
  it("sends the session's bearer token to the session's server", async () => {
    const { fetch, requests } = recordingFetch(200, { data: { ok: true } });
    const expired: string[] = [];

    await getAuthMe(
      createSessionApiOptions({
        baseUrl,
        token: "token-a",
        onUnauthorized: (token) => expired.push(token),
        fetch,
      }),
    );

    expect(requests).toEqual([
      { url: `${baseUrl}/api/auth/me`, authorization: "Bearer token-a" },
    ]);
    expect(expired).toEqual([]);
  });

  it("reports the rejected token on a 401 and still surfaces the ApiError", async () => {
    const { fetch } = recordingFetch(401, {
      error: { message: "authentication required" },
    });
    const expired: string[] = [];

    const result = getAuthMe(
      createSessionApiOptions({
        baseUrl,
        token: "token-a",
        onUnauthorized: (token) => expired.push(token),
        fetch,
      }),
    );

    await expect(result).rejects.toBeInstanceOf(ApiError);
    await expect(result).rejects.toMatchObject({ status: 401 });
    expect(expired).toEqual(["token-a"]);
  });

  it.each([403, 404, 429, 500])(
    "keeps the session on HTTP %i",
    async (status) => {
      const { fetch } = recordingFetch(status, { error: { message: "x" } });
      const expired: string[] = [];

      await expect(
        getAuthMe(
          createSessionApiOptions({
            baseUrl,
            token: "token-a",
            onUnauthorized: (token) => expired.push(token),
            fetch,
          }),
        ),
      ).rejects.toMatchObject({ status });
      expect(expired).toEqual([]);
    },
  );
});
