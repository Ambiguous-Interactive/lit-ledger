import { getAuthToken, withSessionRefreshLock } from "./auth-token";
import { readStoredSession } from "./session-storage";

const HEADER_TIMEOUT_MS = 15_000;

/** Send a session read under the same-origin lock until response headers arrive. */
export async function fetchSessionRead(
  input: RequestInfo | URL,
  init?: RequestInit,
  { stream = false } = {},
): Promise<Response> {
  if (!stream && !globalThis.navigator?.locks) return fetch(input, init);

  const signal = init?.signal ?? undefined;
  const authorization = new Headers(init?.headers).get("Authorization");
  return withSessionRefreshLock(
    "shared",
    async () => {
      signal?.throwIfAborted();
      const current = getAuthToken();
      const shared = readStoredSession();
      if (
        !current ||
        authorization !== `Bearer ${current}` ||
        (shared && shared.token !== current)
      ) {
        throw new Error("The session changed before the request was sent");
      }

      // A stalled read must release the shared lock so renewal can proceed.
      // Clear the timer on headers, since streams can remain open indefinitely.
      const timeout = new AbortController();
      const timer = setTimeout(
        () =>
          timeout.abort(new Error("Timed out waiting for response headers")),
        HEADER_TIMEOUT_MS,
      );
      try {
        return await fetch(input, {
          ...init,
          signal: signal
            ? AbortSignal.any([signal, timeout.signal])
            : timeout.signal,
        });
      } finally {
        clearTimeout(timer);
      }
    },
    signal,
  );
}
