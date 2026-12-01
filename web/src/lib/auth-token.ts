/**
 * Non-React integration seam between the session layer and the fetch layer.
 *
 * This module holds the current bearer token as a singleton plus the
 * single-flight refresh machinery. The legacy `fetchApi` wrapper reads the
 * token from here (to inject `Authorization`) and calls `refreshAuthTokenOnce`
 * on a 401. The React `AuthProvider` is the source of truth for the token: it
 * registers a `refresh` implementation and pushes token changes in via
 * `setAuthToken`.
 *
 * Kept deliberately minimal and dependency-free (no React import) so it can be
 * unit-tested in isolation and imported by both the fetch layer and the
 * provider without a cycle.
 */

export interface AuthHandlers {
  /**
   * Performs a session refresh. Implemented by the AuthProvider. MUST return
   * the new token on success (after swapping the stored token) or null on
   * failure (after tearing down the session). The single-flight dedup lives
   * here in `refreshAuthTokenOnce`; this handler is what it invokes.
   */
  refresh: () => Promise<string | null>;
}

type TokenListener = (token: string | null) => void;

let currentToken: string | null = null;
let handlers: AuthHandlers | null = null;
let inFlightRefresh: Promise<string | null> | null = null;
const listeners = new Set<TokenListener>();

/** Returns the current bearer token, or null when unauthenticated. */
export function getAuthToken(): string | null {
  return currentToken;
}

/** Returns any ongoing refresh without starting a new one. */
export function getPendingAuthRefresh(): Promise<string | null> | null {
  return inFlightRefresh;
}

const SESSION_REFRESH_LOCK = "lit-ledger.session-refresh";

/** Serialize token rotation against event-stream handshakes in other tabs. */
export async function withSessionRefreshLock<T>(
  mode: LockMode,
  run: () => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  const locks = globalThis.navigator?.locks;
  if (!locks) return run();
  return locks.request(SESSION_REFRESH_LOCK, { mode, signal }, run);
}

/** Sets the current bearer token and notifies subscribers. */
export function setAuthToken(token: string | null): void {
  // Reference/value dedup to skip redundant notifications — NOT a secret
  // comparison, so the timing-attack heuristic is a false positive here.
  // eslint-disable-next-line security/detect-possible-timing-attacks -- in-memory dedup, not credential validation
  if (currentToken === token) {
    return;
  }
  currentToken = token;
  for (const listener of listeners) {
    listener(token);
  }
}

/**
 * Registers the AuthProvider's refresh implementation. Returns an unregister
 * function so the provider can detach on unmount and avoid leaking a stale
 * closure across hot reloads / remounts.
 */
export function registerAuthHandlers(next: AuthHandlers): () => void {
  handlers = next;
  return () => {
    if (handlers === next) {
      handlers = null;
    }
  };
}

/**
 * Single-flight refresh. If a refresh is already in flight, returns the same
 * promise so concurrent 401s coalesce into one network call (avoids a thundering
 * herd that would each rotate the token and trip server-side reuse detection).
 * Otherwise invokes the registered `refresh`, caching the promise until it
 * settles. Resolves to the new token or null. Returns null when no handler is
 * registered.
 */
export function refreshAuthTokenOnce(): Promise<string | null> {
  if (inFlightRefresh) {
    return inFlightRefresh;
  }
  const handler = handlers;
  if (!handler) {
    return Promise.resolve(null);
  }
  const requestedToken = currentToken;
  const flight = (async () => {
    try {
      return await withSessionRefreshLock("exclusive", async () => {
        // Another tab may have renewed or replaced the login during the wait.
        if (currentToken !== requestedToken) return null;
        return handler.refresh();
      });
    } finally {
      inFlightRefresh = null;
    }
  })();
  inFlightRefresh = flight;
  return flight;
}

/** Subscribes to token changes; returns an unsubscribe function. */
export function subscribe(listener: TokenListener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * Test-only reset of the module singleton. Not used in production code; the
 * provider lifecycle manages registration/teardown there.
 */
export function __resetAuthTokenForTests(): void {
  currentToken = null;
  handlers = null;
  inFlightRefresh = null;
  listeners.clear();
}
