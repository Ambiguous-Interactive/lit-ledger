import type { StoredSession } from "./session-storage";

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

let currentSession: StoredSession | null = null;
let handlers: AuthHandlers | null = null;
let inFlightRefresh: Promise<string | null> | null = null;
const listeners = new Set<TokenListener>();

/** Returns the current bearer token, or null when unauthenticated. */
export function getAuthToken(): string | null {
  return currentSession?.token ?? null;
}

/** Captures the login a protected request belongs to. */
export function getAuthSession(): StoredSession | null {
  return currentSession;
}

/** Returns any ongoing refresh without starting a new one. */
export function getPendingAuthRefresh(): Promise<string | null> | null {
  return inFlightRefresh;
}

const SESSION_REFRESH_LOCK = "lit-ledger.session-refresh";
const REFRESH_LOCK_WAIT_MS = 1_000;

/** Serialize token rotation against protected requests in other tabs. */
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
export function setAuthToken(token: string | null, loginId?: number): void {
  const previous = getAuthToken();
  currentSession = token ? { token, loginId } : null;
  // Reference/value dedup to skip redundant notifications — NOT a secret
  // comparison, so the timing-attack heuristic is a false positive here.
  // eslint-disable-next-line security/detect-possible-timing-attacks -- in-memory dedup, not credential validation
  if (previous === token) {
    return;
  }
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

async function refreshWithLock(handler: AuthHandlers): Promise<string | null> {
  if (!globalThis.navigator?.locks) return handler.refresh();

  const requestedToken = getAuthToken();
  const isCurrent = () =>
    handlers === handler && getAuthToken() === requestedToken;
  while (isCurrent()) {
    // A slow upload or download can hold a shared lock. Yield the exclusive
    // queue position periodically so that other requests can still be admitted.
    const admission = new AbortController();
    const timer = setTimeout(() => admission.abort(), REFRESH_LOCK_WAIT_MS);
    try {
      return await withSessionRefreshLock(
        "exclusive",
        async () => (isCurrent() ? handler.refresh() : null),
        admission.signal,
      );
    } catch (error) {
      if (error !== admission.signal.reason) throw error;
    } finally {
      clearTimeout(timer);
    }
    await new Promise<void>((resolve) =>
      setTimeout(resolve, REFRESH_LOCK_WAIT_MS),
    );
  }
  return null;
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
  const flight = (async () => {
    try {
      return await refreshWithLock(handler);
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
  currentSession = null;
  handlers = null;
  inFlightRefresh = null;
  listeners.clear();
}
