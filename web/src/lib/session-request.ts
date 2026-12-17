import {
  getAuthSession,
  getPendingAuthRefresh,
  withSessionRefreshLock,
} from "./auth-token";
import { setHeader, headersToPlainObject } from "./headers";
import {
  readStoredSession,
  sameSessionLogin,
  type StoredSession,
} from "./session-storage";

const HEADER_TIMEOUT_MS = 15_000;

/** Resolve a request's login to its live bearer, including undelivered storage events. */
export function currentSessionToken(expected: StoredSession): string | null {
  const local = getAuthSession();
  if (!local || !sameSessionLogin(expected, local)) return null;

  const shared = readStoredSession();
  if (!shared) return expected.loginId === undefined ? local.token : null;
  return !shared.renewing && sameSessionLogin(expected, shared)
    ? shared.token
    : null;
}

/** Admit a protected request after renewal and keep the lock through response headers. */
export async function fetchSessionRequest(
  session: StoredSession,
  input: RequestInfo | URL,
  init: RequestInit,
  { transport = fetch, boundHeaders = false } = {},
): Promise<{ token: string; response: Response }> {
  const signal = init.signal ?? undefined;
  if (!globalThis.navigator?.locks) {
    // On plain HTTP only a refresh in this tab is visible.
    const pending = getPendingAuthRefresh();
    if (pending) await pending;
  }
  return withSessionRefreshLock(
    "shared",
    async () => {
      signal?.throwIfAborted();
      const token = currentSessionToken(session);
      if (!token)
        throw new Error("The session changed before the request was sent");

      const headers = headersToPlainObject(init.headers);
      setHeader(headers, "Authorization", `Bearer ${token}`);
      if (!boundHeaders) {
        return {
          token,
          response: await transport(input, { ...init, headers }),
        };
      }

      // Release the lock if JSON or SSE headers stall. Once they arrive a
      // response body or event stream can keep using the original abort signal.
      const timeout = new AbortController();
      const timer = setTimeout(
        () =>
          timeout.abort(new Error("Timed out waiting for response headers")),
        HEADER_TIMEOUT_MS,
      );
      try {
        const response = await transport(input, {
          ...init,
          headers,
          signal: signal
            ? AbortSignal.any([signal, timeout.signal])
            : timeout.signal,
        });
        return { token, response };
      } finally {
        clearTimeout(timer);
      }
    },
    signal,
  );
}
