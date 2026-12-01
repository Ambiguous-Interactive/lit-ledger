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
  getPendingAuthRefresh,
  refreshAuthTokenOnce,
  registerAuthHandlers,
  setAuthToken,
  withSessionRefreshLock,
} from "@/lib/auth-token";
import {
  clearStoredSession,
  markStoredSessionRenewing,
  readSessionAfterStorageEvent,
  readStoredSession,
  SESSION_STORAGE_KEY,
  sameSessionLogin,
  withSessionStorageLock,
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
  applySession: (payload: SessionGrantPayload) => Promise<void>;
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
const AUTH_REQUEST_TIMEOUT_MS = 15_000;
// `setTimeout` overflows past the 32-bit signed-int millisecond max (~24.8
// days): Node clamps it to 1ms and fires immediately, which would hammer the
// refresh endpoint. Cap scheduling at this bound; the visibilitychange/focus
// listener re-evaluates on long-lived tabs, so a far-future expiry is still
// handled correctly without ever exceeding the timer limit.
const MAX_DELAY_MS = 2_147_483_647;

function fetchAuthWithTimeout(signal?: AbortSignal): typeof fetch {
  const timeout = AbortSignal.timeout(AUTH_REQUEST_TIMEOUT_MS);
  const boundedSignal = signal ? AbortSignal.any([signal, timeout]) : timeout;
  return (input, init) => fetch(input, { ...init, signal: boundedSignal });
}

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

function isDefinitiveAuthFailure(error: unknown): boolean {
  return (
    error instanceof ApiError && (error.status === 401 || error.status === 403)
  );
}

// Only explicit rejections before rotation make the predecessor safe to reuse.
function isKnownRenewalRejection(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  const body = error.body;
  if (
    typeof body !== "object" ||
    body === null ||
    !("error" in body) ||
    typeof body.error !== "object" ||
    body.error === null ||
    !("code" in body.error) ||
    body.error.code !== error.status ||
    !("message" in body.error)
  ) {
    return false;
  }

  return (
    (error.status === 429 && body.error.message === "too many requests") ||
    (error.status === 503 &&
      body.error.message === "session renewal did not start")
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
        if (previous) {
          previous.controller.abort();
          queryClient.clear();
        }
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
    [queryClient],
  );

  const clearRefreshTimer = useCallback(() => {
    if (refreshTimerRef.current !== null) {
      clearTimeout(refreshTimerRef.current);
      refreshTimerRef.current = null;
    }
  }, []);

  const suspendSession = useCallback(() => {
    clearRefreshTimer();
    setValidatedPrincipal(null);
    setAuthToken(null);
    if (!mountedRef.current) return;
    setToken(null);
    setStatus("unauthenticated");
  }, [clearRefreshTimer, setValidatedPrincipal]);

  const teardownSession = useCallback(() => {
    storedRef.current = null;
    suspendSession();
  }, [suspendSession]);

  const expireSession = useCallback(
    (expected: StoredSession, clearShared = true) =>
      withSessionStorageLock(() => {
        if (storedRef.current?.token !== expected.token) return;
        const shared = readStoredSession();
        if (shared && shared.token !== expected.token) return;
        if (clearShared && shared) clearStoredSession(expected.token);
        teardownSession();
      }),
    [teardownSession],
  );

  // Forward-declared so `scheduleRefresh` and `applySession` can reference each
  // other without a TDZ. `runRefresh` fires the single-flight refresh.
  const runRefreshRef = useRef<() => void>(() => {});

  const scheduleRefresh = useCallback(
    (stored: StoredSession, retry = false) => {
      clearRefreshTimer();
      const now = Date.now();
      const expiresAt = parseTime(stored.expiresAt);
      const absoluteExpiresAt = parseTime(stored.absoluteExpiresAt);

      // If we've already blown past the absolute cap, the session is dead —
      // tear it down instead of scheduling a doomed refresh.
      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        void expireSession(stored);
        return;
      }

      let delay: number;
      if (retry || expiresAt === null) {
        // A retry or unknown expiry uses the earliest safe refresh time.
        delay = MIN_DELAY_MS;
      } else {
        delay = Math.max(expiresAt - SKEW_MS - now, MIN_DELAY_MS);
      }

      if (
        retry &&
        expiresAt !== null &&
        (absoluteExpiresAt === null || expiresAt < absoluteExpiresAt) &&
        expiresAt - now <= delay
      ) {
        // A tab's clock may expire its bearer earlier than another tab's.
        refreshTimerRef.current = setTimeout(
          () => {
            void expireSession(stored, false);
          },
          Math.max(0, expiresAt - now),
        );
        return;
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
          void expireSession(stored);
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
    [clearRefreshTimer, expireSession],
  );

  const acceptSession = useCallback(
    (
      stored: StoredSession,
      principal: AuthPrincipalPayload,
      preserveScope: boolean,
    ) => {
      storedRef.current = stored;
      setValidatedPrincipal(principal, preserveScope);
      setAuthToken(stored.token, stored.loginId);
      if (!mountedRef.current) return;
      setToken(stored.token);
      setStatus("authenticated");
      scheduleRefresh(stored);
    },
    [scheduleRefresh, setValidatedPrincipal],
  );

  const adoptSessionGrant = useCallback(
    (payload: SessionGrantPayload, renewedLogin?: StoredSession) => {
      const stored = {
        ...toStoredSession(payload),
        loginId: renewedLogin?.loginId ?? payload.session.id,
      };
      if (!writeStoredSession(stored, renewedLogin?.token)) return false;
      acceptSession(
        stored,
        {
          user: payload.user,
          session: payload.session,
          instanceAdmin: payload.instanceAdmin,
          libraryRoles: payload.libraryRoles ?? {},
        },
        renewedLogin !== undefined,
      );
      return true;
    },
    [acceptSession],
  );
  const applySession = useCallback(
    (payload: SessionGrantPayload) =>
      withSessionStorageLock(() => {
        adoptSessionGrant(payload);
      }),
    [adoptSessionGrant],
  );

  const refreshHandler = useCallback(async (): Promise<string | null> => {
    const stored = storedRef.current;
    if (!stored) return null;
    // Another tab may have renewed, signed out or switched accounts while
    // this tab waited to refresh.
    const isStillCurrent = (shared = readStoredSession()) =>
      mountedRef.current &&
      storedRef.current?.token === stored.token &&
      shared?.token === stored.token;
    const adoptedToken = () => {
      const current = storedRef.current;
      return current &&
        current.token !== stored.token &&
        sameSessionLogin(stored, current)
        ? current.token
        : null;
    };
    const marked = await withSessionStorageLock(() => {
      const shared = readStoredSession();
      if (!isStillCurrent(shared) || shared?.renewing) return false;

      // Admission can be delayed by another request or a suspended tab.
      const now = Date.now();
      const absoluteExpiresAt = parseTime(stored.absoluteExpiresAt);
      const expiresAt = parseTime(stored.expiresAt);
      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        clearStoredSession(stored.token);
        teardownSession();
        return false;
      }
      if (expiresAt !== null && expiresAt <= now) {
        teardownSession();
        return false;
      }
      if (markStoredSessionRenewing(stored)) return true;

      scheduleRefresh(stored, true);
      return false;
    });
    if (!marked) return null;

    try {
      const result = await refreshSession(stored.token, {
        fetch: fetchAuthWithTimeout(),
      });
      if (
        typeof result?.sessionToken !== "string" ||
        result.sessionToken === "" ||
        !Number.isSafeInteger(result.session?.id) ||
        !Number.isSafeInteger(result.user?.id)
      ) {
        throw new Error("Unreadable session renewal response");
      }
      return await withSessionStorageLock(() => {
        // Publish only if the original marked record still belongs to us.
        if (!isStillCurrent() || !adoptSessionGrant(result, stored)) {
          return adoptedToken();
        }
        return result.sessionToken;
      });
    } catch (error) {
      return withSessionStorageLock(() => {
        if (!isStillCurrent()) return adoptedToken();
        if (isDefinitiveAuthFailure(error)) {
          clearStoredSession(stored.token);
          teardownSession();
        } else if (isKnownRenewalRejection(error)) {
          // The bearer remains valid. Focus can retry a transient rejection.
          if (writeStoredSession(stored, stored.token)) suspendSession();
        } else {
          // A committed successor might have been lost with the response.
          // Leave the marker for other tabs and prompt for a new login.
          teardownSession();
        }
        return null;
      });
    }
  }, [adoptSessionGrant, scheduleRefresh, suspendSession, teardownSession]);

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
    const requested = storedRef.current;
    if (!requested) return;
    if (!globalThis.navigator?.locks) await getPendingAuthRefresh();
    await withSessionRefreshLock("shared", async () => {
      const current = storedRef.current;
      if (!current || !sameSessionLogin(requested, current)) return;
      const shared = readStoredSession();
      if (shared && !shared.renewing && sameSessionLogin(requested, shared)) {
        try {
          await logoutRequest(shared.token, {
            fetch: fetchAuthWithTimeout(),
          });
        } catch {
          // Sign out locally even if the server is unreachable.
        }
      }

      await withSessionStorageLock(() => {
        const localAfterLogout = storedRef.current;
        if (!localAfterLogout || !sameSessionLogin(requested, localAfterLogout))
          return;

        const sharedAfterLogout = readStoredSession();
        if (
          sharedAfterLogout &&
          sameSessionLogin(requested, sharedAfterLogout)
        ) {
          clearStoredSession(sharedAfterLogout.token);
        }
        teardownSession();
      });
    });
  }, [teardownSession]);

  // Boot and storage events both validate the latest token under the lock.
  useEffect(() => {
    mountedRef.current = true;
    const controller = new AbortController();
    let validatingToken: string | null = null;

    const synchronize = (storageChanged = false) => {
      void withSessionRefreshLock(
        "shared",
        async () => {
          if (controller.signal.aborted) return;
          const stored = storageChanged
            ? readSessionAfterStorageEvent()
            : readStoredSession();
          const previous = storedRef.current;
          if (!stored || stored.renewing) {
            // A secure tab holds the shared admission lock here. A marker at
            // this point means the renewal ended without a usable successor.
            // On HTTP an existing tab can wait for the successor's event.
            if (
              !stored ||
              navigator.locks ||
              !previous ||
              !sameSessionLogin(previous, stored)
            ) {
              teardownSession();
            }
            return;
          }
          if (
            previous?.token === stored.token &&
            (identityRef.current || validatingToken === stored.token)
          )
            return;

          const preserveScope =
            previous !== null && sameSessionLogin(previous, stored);
          storedRef.current = stored;
          if (!preserveScope) {
            clearRefreshTimer();
            setValidatedPrincipal(null);
            setAuthToken(null);
            setStatus("loading");
          }
          setToken(stored.token);
          validatingToken = stored.token;
          const isStillCurrent = () => {
            const shared = readStoredSession();
            return (
              !controller.signal.aborted &&
              storedRef.current?.token === stored.token &&
              shared?.token === stored.token &&
              !shared.renewing
            );
          };
          try {
            const me = await getAuthMe(stored.token, {
              fetch: fetchAuthWithTimeout(controller.signal),
            });
            await withSessionStorageLock(() => {
              if (!isStillCurrent()) return;

              const validated =
                stored.loginId === undefined
                  ? { ...stored, loginId: me.session.id }
                  : stored;
              if (validated !== stored) writeStoredSession(validated);
              acceptSession(validated, me, preserveScope);
            });
          } catch (error) {
            await withSessionStorageLock(() => {
              if (!isStillCurrent()) return;
              if (isDefinitiveAuthFailure(error))
                clearStoredSession(stored.token);
              teardownSession();
            });
          } finally {
            if (validatingToken === stored.token) validatingToken = null;
          }
        },
        controller.signal,
      ).catch(() => {
        if (!controller.signal.aborted) teardownSession();
      });
    };

    const onStorage = (event: StorageEvent) => {
      if (event.key !== null && event.key !== SESSION_STORAGE_KEY) return;
      synchronize(true);
    };
    window.addEventListener("storage", onStorage);
    synchronize();
    return () => {
      controller.abort();
      mountedRef.current = false;
      identityRef.current?.controller.abort();
      identityRef.current = null;
      clearRefreshTimer();
      window.removeEventListener("storage", onStorage);
    };
  }, [
    acceptSession,
    clearRefreshTimer,
    setValidatedPrincipal,
    teardownSession,
  ]);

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
        void expireSession(stored);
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
  }, [expireSession]);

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
