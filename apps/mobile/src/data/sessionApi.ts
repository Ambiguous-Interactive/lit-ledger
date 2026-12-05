import type { ApiClientOptions } from "@lit-ledger/api-client";

import { withBearerHeaders } from "../auth/api";

/**
 * Builds generated-client options for the signed-in session. Every request
 * carries the session's bearer token, and a 401 reports that token through
 * `onUnauthorized` so the auth layer can end the session. The caller still
 * receives the ApiError.
 */
export function createSessionApiOptions({
  baseUrl,
  token,
  onUnauthorized,
  fetch: baseFetch,
}: {
  baseUrl: string;
  token: string;
  onUnauthorized: (token: string) => void;
  fetch?: typeof globalThis.fetch;
}): ApiClientOptions {
  const sessionFetch: typeof globalThis.fetch = async (input, init) => {
    const response = await (baseFetch ?? globalThis.fetch)(input, init);
    if (response.status === 401) {
      onUnauthorized(token);
    }
    return response;
  };
  return withBearerHeaders(token, { baseUrl, fetch: sessionFetch });
}
