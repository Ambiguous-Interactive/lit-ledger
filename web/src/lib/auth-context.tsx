import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ApiError } from "@lit-ledger/api-client";
import type { AuthPrincipalPayload } from "@lit-ledger/domain";

import {
  getAuthMe,
  logout as logoutRequest,
  refreshSession,
} from "@/lib/auth-api";
import {
  refreshAuthTokenOnce,
  registerAuthHandlers,
  setAuthToken,
} from "@/lib/auth-token";
import {
  clearStoredSession,
  readSessionAfterStorageEvent,
  readStoredSession,
  SESSION_STORAGE_KEY,
  writeStoredSession,
  type StoredSession,
} from "@/lib/session-storage";

export type AuthStatus = "loading" | "authenticated" | "unauthenticated";

/**
 * Shape shared by every payload that carries a freshly-minted session token:
 * bootstrap / redeem / OIDC callback / refresh all extend
 * `AuthPrincipalPayload` with `sessionToken`. Login pages call `applySession`
 * with one of these.
 */
export interface SessionGrantPayload extends AuthPrincipalPayload {
  sessionToken: string;
}

export interface AuthContextValue {
  status: AuthStatus;
  principal: AuthPrincipalPayload | null;
  /** Lifetime of data and requests belonging to the current validated login. */
  authorizationScope: { id: number; signal: AbortSignal } | null;
  token: string | null;
  isInstanceAdmin: boolean;
  /** Persist + adopt a freshly-granted session and mark authenticated. */
  applySession: (payload: SessionGrantPayload) => void;
  /** Best-effort server logout + full local teardown. */
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

interface ValidatedIdentity {
  principal: AuthPrincipalPayload;
  scope: NonNullable<AuthContextValue["authorizationScope"]>;
  controller: AbortController;
}

let nextAuthorizationScopeId = 0;

function hasSameAuthorization(
  previous: AuthPrincipalPayload,
  current: AuthPrincipalPayload,
): boolean {
  if (
    previous.user.id !== current.user.id ||
    previous.instanceAdmin !== current.instanceAdmin
  ) {
    return false;
  }
  const previousRoles = Object.entries(previous.libraryRoles ?? {});
  const currentRoles = current.libraryRoles ?? {};
  return (
    previousRoles.length === Object.keys(currentRoles).length &&
    previousRoles.every(([libraryId, role]) => currentRoles[libraryId] === role)
  );
}

// Refresh `expiresAt - SKEW_MS` so the swap completes before the old token
// expires. Clamped so we never schedule a negative / sub-second timer.
const SKEW_MS = 60_000;
const MIN_DELAY_MS = 5_000;
const REFRESH_REQUEST_TIMEOUT_MS = 15_000;
// `setTimeout` overflows past the 32-bit signed-int millisecond max (~24.8
// days): Node clamps it to 1ms and fires immediately, which would hammer the
// refresh endpoint. Cap scheduling at this bound; the visibilitychange/focus
// listener re-evaluates on long-lived tabs, so a far-future expiry is still
// handled correctly without ever exceeding the timer limit.
const MAX_DELAY_MS = 2_147_483_647;

function toStoredSession(payload: SessionGrantPayload): StoredSession {
  const stored: StoredSession = { token: payload.sessionToken };
  if (payload.session.expiresAt) {
    stored.expiresAt = payload.session.expiresAt;
  }
  if (payload.session.absoluteExpiresAt) {
    stored.absoluteExpiresAt = payload.session.absoluteExpiresAt;
  }
  return stored;
}

function parseTime(value: string | undefined): number | null {
  if (!value) {
    return null;
  }
  const ms = Date.parse(value);
  return Number.isNaN(ms) ? null : ms;
}

/**
 * True only when the server *actively rejected the credential* — an `ApiError`
 * with a 401/403 status. Everything else (network failure, 5xx, timeout) is
 * treated as transient: the token may still be perfectly valid, so we must NOT
 * clear the SHARED localStorage session out from under other tabs on those.
 */
function isDefinitiveAuthFailure(error: unknown): boolean {
  return (
    error instanceof ApiError && (error.status === 401 || error.status === 403)
  );
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();

  const [status, setStatus] = useState<AuthStatus>("loading");
  const [identity, setIdentity] = useState<ValidatedIdentity | null>(null);
  const [token, setToken] = useState<string | null>(null);

  // Refs let our event listeners / timer callbacks read the latest values
  // without re-subscribing on every render.
  const refreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const storedRef = useRef<StoredSession | null>(null);
  const mountedRef = useRef(true);
  const identityRef = useRef<ValidatedIdentity | null>(null);

  const setValidatedPrincipal = useCallback(
    (principal: AuthPrincipalPayload | null, preserveScope = false) => {
      const previous = identityRef.current;
      let next: ValidatedIdentity | null = null;
      if (
        preserveScope &&
        previous &&
        principal &&
        hasSameAuthorization(previous.principal, principal)
      ) {
        next = { ...previous, principal };
      } else {
        // Invalidate requests before React commits the new identity.
        previous?.controller.abort();
        if (principal) {
          const controller = new AbortController();
          next = {
            principal,
            scope: {
              id: ++nextAuthorizationScopeId,
              signal: controller.signal,
            },
            controller,
          };
        }
      }
      identityRef.current = next;
      if (mountedRef.current) setIdentity(next);
    },
    [],
  );

  const clearRefreshTimer = useCallback(() => {
    if (refreshTimerRef.current !== null) {
      clearTimeout(refreshTimerRef.current);
      refreshTimerRef.current = null;
    }
  }, []);

  // Teardown shared by logout + failed-refresh + dead-session paths. Does NOT
  // call the server (the caller decides whether the token is still alive).
  //
  // `clearStorage` gates whether we delete the SHARED localStorage session.
  // Only pass `true` when the session is *definitively* dead (user logout, a
  // server-rejected 401/403, family revocation, or absolute-cap expiry). For a
  // transient/unknown failure pass `false`: the token may still be valid and
  // another tab may legitimately own it — wiping the shared key would log out
  // every tab (and a tab that just rotated the token would see its own write
  // deleted). A local-only teardown drops just this tab's in-memory state.
  const teardownSession = useCallback(
    ({ clearStorage }: { clearStorage: boolean }) => {
      clearRefreshTimer();
      if (clearStorage) {
        clearStoredSession();
      }
      storedRef.current = null;
      setValidatedPrincipal(null);
      setAuthToken(null);
      if (!mountedRef.current) {
        return;
      }
      setToken(null);
      setStatus("unauthenticated");
    },
    [clearRefreshTimer, setValidatedPrincipal],
  );

  // Forward-declared so `scheduleRefresh` and `applySession` can reference each
  // other without a TDZ. `runRefresh` fires the single-flight refresh.
  const runRefreshRef = useRef<() => void>(() => {});

  const scheduleRefresh = useCallback(
    (stored: StoredSession) => {
      clearRefreshTimer();
      const now = Date.now();
      const expiresAt = parseTime(stored.expiresAt);
      const absoluteExpiresAt = parseTime(stored.absoluteExpiresAt);

      // If we've already blown past the absolute cap, the session is dead —
      // tear it down instead of scheduling a doomed refresh.
      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        teardownSession({ clearStorage: true });
        return;
      }

      let delay: number;
      if (expiresAt === null) {
        // No expiry info — refresh ASAP to learn the real lifetime.
        delay = MIN_DELAY_MS;
      } else {
        delay = Math.max(expiresAt - SKEW_MS - now, MIN_DELAY_MS);
      }

      // Never schedule past the absolute cap; if the skew-adjusted target
      // would land after it, fire just before instead.
      if (absoluteExpiresAt !== null) {
        const beforeAbsolute = Math.max(absoluteExpiresAt - now - 1_000, 0);
        // If the absolute cap is so close that no useful refresh window
        // remains (less than the minimum delay), clamping would schedule a
        // ~0ms timer that fires an immediately-doomed refresh. The session is
        // effectively dead — tear it down, mirroring the `<= now` branch.
        if (beforeAbsolute < MIN_DELAY_MS) {
          teardownSession({ clearStorage: true });
          return;
        }
        delay = Math.min(delay, beforeAbsolute);
      }

      // Clamp to the 32-bit setTimeout limit so a far-future expiry doesn't
      // overflow into an immediate 1ms timer.
      delay = Math.min(delay, MAX_DELAY_MS);

      refreshTimerRef.current = setTimeout(() => {
        runRefreshRef.current();
      }, delay);
    },
    [clearRefreshTimer, teardownSession],
  );

  const adoptSessionGrant = useCallback(
    (payload: SessionGrantPayload, preserveScope: boolean) => {
      const stored = toStoredSession(payload);
      writeStoredSession(stored);
      storedRef.current = stored;
      setValidatedPrincipal(
        {
          user: payload.user,
          session: payload.session,
          instanceAdmin: payload.instanceAdmin,
          libraryRoles: payload.libraryRoles ?? {},
        },
        preserveScope,
      );
      setAuthToken(stored.token);
      if (!mountedRef.current) return;
      setToken(stored.token);
      setStatus("authenticated");
      scheduleRefresh(stored);
    },
    [scheduleRefresh, setValidatedPrincipal],
  );
  const applySession = useCallback(
    (payload: SessionGrantPayload) => adoptSessionGrant(payload, false),
    [adoptSessionGrant],
  );

  // The refresh handler registered with the token module. Returns the new
  // token on success, or null after a local teardown on failure. Crucially it
  // does NOT call the server logout with a dead/rotated token — a replay would
  // trip reuse-detection and is pointless once the family is already revoked.
  const refreshHandler = useCallback(async (): Promise<string | null> => {
    const stored = storedRef.current;
    if (!stored) {
      return null;
    }
    // The refresh lock may have been held by another tab that already
    // rotated this credential. Storage can be ahead of its event in this tab.
    const shared = readStoredSession();
    if (shared && shared.token !== stored.token) return null;
    try {
      const signal = AbortSignal.timeout(REFRESH_REQUEST_TIMEOUT_MS);
      const result = await refreshSession(stored.token, {
        fetch: (input, init) => fetch(input, { ...init, signal }),
      });
      // A cross-tab adoption may have swapped the active session during the
      // await; don't let this (older) refresh result clobber a newer adopted
      // token by rewriting storage + rescheduling. Return the adopted token so
      // the single-flight caller's 401 retry stays aligned with shared storage.
      const current = storedRef.current;
      if (current?.token !== stored.token) {
        return current?.token ?? null;
      }
      adoptSessionGrant(result, true);
      return result.sessionToken;
    } catch (error) {
      // If a cross-tab adoption swapped in a newer token during our await, this
      // (older) refresh failure says nothing about the newer session — don't tear
      // it down or wipe shared storage. Hand the caller the current token so the
      // 401-retry can proceed against the live session.
      const current = storedRef.current;
      if (current && current.token !== stored.token) {
        return current.token;
      }
      // Our token is still current. Only a 401/403 proves the shared session is
      // dead; transient refresh failures should drop this tab's in-memory token
      // without wiping storage or forgetting the stored session, so
      // focus/visibility can retry the refresh without a full reload.
      if (isDefinitiveAuthFailure(error)) {
        teardownSession({ clearStorage: true });
      } else {
        clearRefreshTimer();
        setValidatedPrincipal(null);
        setAuthToken(null);
        if (mountedRef.current) {
          setToken(null);
          setStatus("unauthenticated");
        }
      }
      return null;
    }
  }, [
    adoptSessionGrant,
    clearRefreshTimer,
    setValidatedPrincipal,
    teardownSession,
  ]);

  // Keep the runRefresh ref pointed at the single-flight entry point.
  useEffect(() => {
    runRefreshRef.current = () => {
      void refreshAuthTokenOnce();
    };
  }, []);

  // Register / unregister the refresh handler with the token module.
  useEffect(() => {
    return registerAuthHandlers({ refresh: refreshHandler });
  }, [refreshHandler]);

  const logout = useCallback(async () => {
    const stored = storedRef.current;
    if (stored) {
      try {
        await logoutRequest(stored.token);
      } catch {
        // Best effort — a 401 here just means the session was already gone.
      }
    }
    // User-initiated logout is definitive: clear the shared storage so every
    // tab signs out.
    teardownSession({ clearStorage: true });
    queryClient.clear();
  }, [queryClient, teardownSession]);

  // -------------------------------------------------------------------------
  // Boot: read stored token, validate via getAuthMe, classify.
  // -------------------------------------------------------------------------
  useEffect(() => {
    mountedRef.current = true;
    const stored = readStoredSession();
    if (!stored) {
      // Synchronizing initial auth state from localStorage (an external
      // system) on boot — the canonical "subscribe to external state" effect.
      // eslint-disable-next-line react-hooks/set-state-in-effect -- boot-time sync from localStorage
      setStatus("unauthenticated");
      return;
    }
    storedRef.current = stored;
    setAuthToken(stored.token);
    setToken(stored.token);

    let cancelled = false;
    void (async () => {
      try {
        const me = await getAuthMe(stored.token);
        // Mirror the boot CATCH guard: a cross-tab `storage` event may have
        // adopted a NEWER token while this boot validation was in flight. A
        // stale boot success must not adopt the principal or schedule refresh for
        // the old token and clobber the newer adopted principal.
        if (
          cancelled ||
          !mountedRef.current ||
          storedRef.current?.token !== stored.token
        ) {
          return;
        }
        setValidatedPrincipal(me);
        setStatus("authenticated");
        scheduleRefresh(stored);
      } catch (error) {
        // Bail if cancelled/unmounted, OR if a cross-tab event has since
        // adopted a newer session: a stale boot-validation failure must not
        // tear down (or, on a 401/403, wipe storage for) the token another
        // tab just wrote and we adopted while this validation was in flight.
        if (
          cancelled ||
          !mountedRef.current ||
          storedRef.current?.token !== stored.token
        ) {
          return;
        }
        // Only a server-rejected credential (401/403) is definitive: clear the
        // SHARED stored session. A transient failure (network/5xx) on a token
        // that may still be valid must NOT wipe storage out from under other
        // tabs — drop only this tab's in-memory state and the in-tab token, so
        // no protected call uses a token we couldn't validate. A later reload
        // retries against a possibly-recovered server.
        teardownSession({ clearStorage: isDefinitiveAuthFailure(error) });
      }
    })();

    return () => {
      cancelled = true;
    };
    // Boot effect runs once. scheduleRefresh / teardownSession are stable
    // (useCallback) and including them would not change boot semantics.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // -------------------------------------------------------------------------
  // Proactive recovery: a backgrounded tab's setTimeout can drift, so on
  // return-to-visible (or window focus) refresh if we're inside the skew
  // window. The single-flight dedup prevents this from racing the timer.
  // -------------------------------------------------------------------------
  useEffect(() => {
    const maybeRefresh = () => {
      const stored = storedRef.current;
      if (!stored) {
        return;
      }
      const now = Date.now();
      const absoluteExpiresAt = parseTime(stored.absoluteExpiresAt);
      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        teardownSession({ clearStorage: true });
        return;
      }
      const expiresAt = parseTime(stored.expiresAt);
      // No expiry info, or within the skew window / already past → refresh.
      if (expiresAt === null || expiresAt - SKEW_MS <= now) {
        void refreshAuthTokenOnce();
      }
    };

    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        maybeRefresh();
      }
    };

    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("focus", maybeRefresh);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("focus", maybeRefresh);
    };
  }, [teardownSession]);

  // -------------------------------------------------------------------------
  // Cross-tab sync: another tab clearing or rotating the token must reflect
  // here without a reload. `storage` events fire only in OTHER tabs.
  // -------------------------------------------------------------------------
  useEffect(() => {
    const onStorage = (event: StorageEvent) => {
      if (event.key !== null && event.key !== SESSION_STORAGE_KEY) {
        return;
      }
      const next = readSessionAfterStorageEvent();
      if (!next) {
        // Cleared elsewhere (logout in another tab) → local teardown only.
        clearRefreshTimer();
        storedRef.current = null;
        setValidatedPrincipal(null);
        setAuthToken(null);
        if (mountedRef.current) {
          setToken(null);
          setStatus("unauthenticated");
        }
        return;
      }
      if (next.token === storedRef.current?.token) {
        return;
      }
      // Adopted a new token from another tab → refetch the principal so this
      // tab's state matches the new session.
      storedRef.current = next;
      setValidatedPrincipal(null);
      setAuthToken(next.token);
      if (mountedRef.current) {
        setToken(next.token);
      }
      void (async () => {
        try {
          const me = await getAuthMe(next.token);
          // Two rapid rotations can resolve out of order: only commit if the
          // token we validated is still the current one, otherwise a stale
          // principal would clobber a newer adoption.
          if (!mountedRef.current || storedRef.current?.token !== next.token) {
            return;
          }
          setValidatedPrincipal(me);
          setStatus("authenticated");
          scheduleRefresh(next);
        } catch (error) {
          // Mirror the success path's staleness guard: a slower validation
          // that REJECTS must not tear down a NEWER session adopted in the
          // meantime (and, on a 401/403, wipe the shared key the newer tab
          // just wrote). Bail if a newer token was adopted or we unmounted.
          if (!mountedRef.current || storedRef.current?.token !== next.token) {
            return; // a newer session was adopted meanwhile; don't clobber it
          }
          // Same rule as boot: only a definitive 401/403 clears the SHARED
          // storage. On a transient failure do a local-only teardown so the
          // tab that owns the rotated token keeps the session alive — never
          // wipe the key another tab just wrote.
          teardownSession({ clearStorage: isDefinitiveAuthFailure(error) });
        }
      })();
    };

    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener("storage", onStorage);
    };
  }, [
    clearRefreshTimer,
    scheduleRefresh,
    setValidatedPrincipal,
    teardownSession,
  ]);

  // Cleanup all timers on unmount.
  useEffect(() => {
    return () => {
      mountedRef.current = false;
      identityRef.current?.controller.abort();
      identityRef.current = null;
      clearRefreshTimer();
    };
  }, [clearRefreshTimer]);

  const value = useMemo<AuthContextValue>(
    () => ({
      status,
      principal: identity?.principal ?? null,
      authorizationScope: identity?.scope ?? null,
      token,
      isInstanceAdmin: identity?.principal.instanceAdmin ?? false,
      applySession,
      logout,
    }),
    [status, identity, token, applySession, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

// `useAuth` lives alongside its provider by design (the brief locks this
// file's surface to `AuthProvider` + `useAuth`). The hook export is what trips
// Fast Refresh's "components-only" check; disabling here is consistent with
// the repo's other context/provider modules.
// eslint-disable-next-line react-refresh/only-export-components
export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext);
  if (value === null) {
    throw new Error("useAuth must be used within an <AuthProvider>");
  }
  return value;
}
