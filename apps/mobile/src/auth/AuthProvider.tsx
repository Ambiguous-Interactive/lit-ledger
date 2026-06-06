import { ApiError } from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  OidcCallbackPayload,
  RefreshSessionPayload,
} from "@lit-ledger/domain";
import * as React from "react";

import {
  completeOidcCallback,
  getAuthMe,
  getAuthStatus,
  logout as logoutRequest,
  normalizeServerBaseUrl,
  refreshSession,
  startNativeOidcLogin,
} from "./api";
import {
  clearPendingOidcServer,
  clearStoredSession,
  readPendingOidcServer,
  readStoredSession,
  writePendingOidcServer,
  writeStoredSession,
  type StoredMobileSession,
} from "./storage";

export type MobileAuthStatus = "loading" | "authenticated" | "unauthenticated";

export interface MobileAuthContextValue {
  status: MobileAuthStatus;
  principal: AuthPrincipalPayload | null;
  serverBaseUrl: string | null;
  token: string | null;
  error: string | null;
  beginOidcSignIn: (serverUrl: string) => Promise<NativeOidcAuthorization>;
  completeOidcSignIn: (code: string, state: string) => Promise<void>;
  cancelOidcSignIn: (state: string) => Promise<void>;
  logout: () => Promise<void>;
  clearError: () => void;
}

const MobileAuthContext = React.createContext<MobileAuthContextValue | null>(
  null,
);

const SKEW_MS = 60_000;
const MIN_REFRESH_DELAY_MS = 5_000;
const MAX_REFRESH_DELAY_MS = 2_147_483_647;
const NATIVE_OIDC_REDIRECT_URI = "litledger:///auth/callback";

export interface NativeOidcAuthorization {
  authorizationUrl: string;
  redirectUri: string;
  state: string;
}

export function MobileAuthProvider({
  children,
}: {
  children: React.ReactNode;
}): React.JSX.Element {
  const [status, setStatus] = React.useState<MobileAuthStatus>("loading");
  const [principal, setPrincipal] = React.useState<AuthPrincipalPayload | null>(
    null,
  );
  const [serverBaseUrl, setServerBaseUrl] = React.useState<string | null>(null);
  const [token, setToken] = React.useState<string | null>(null);
  const [error, setError] = React.useState<string | null>(null);

  const storedRef = React.useRef<StoredMobileSession | null>(null);
  const mountedRef = React.useRef(true);
  const refreshTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(
    null,
  );
  const runRefreshRef = React.useRef<() => void>(() => {});

  const clearRefreshTimer = React.useCallback(() => {
    if (refreshTimerRef.current !== null) {
      clearTimeout(refreshTimerRef.current);
      refreshTimerRef.current = null;
    }
  }, []);

  const resetLocalSession = React.useCallback(
    async ({ clearStorage }: { clearStorage: boolean }) => {
      clearRefreshTimer();
      storedRef.current = null;
      if (clearStorage) {
        await clearStoredSession();
      }
      if (!mountedRef.current) {
        return;
      }
      setPrincipal(null);
      setToken(null);
      setStatus("unauthenticated");
    },
    [clearRefreshTimer],
  );

  const scheduleRefresh = React.useCallback(
    (session: StoredMobileSession) => {
      clearRefreshTimer();
      const expiresAt = parseTime(session.expiresAt);
      const absoluteExpiresAt = parseTime(session.absoluteExpiresAt);
      const now = Date.now();

      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        void resetLocalSession({ clearStorage: true });
        return;
      }

      let delay =
        expiresAt === null
          ? MIN_REFRESH_DELAY_MS
          : Math.max(expiresAt - SKEW_MS - now, MIN_REFRESH_DELAY_MS);

      if (absoluteExpiresAt !== null) {
        const beforeAbsolute = Math.max(absoluteExpiresAt - now - 1_000, 0);
        if (beforeAbsolute < MIN_REFRESH_DELAY_MS) {
          void resetLocalSession({ clearStorage: true });
          return;
        }
        delay = Math.min(delay, beforeAbsolute);
      }

      refreshTimerRef.current = setTimeout(
        () => {
          runRefreshRef.current();
        },
        Math.min(delay, MAX_REFRESH_DELAY_MS),
      );
    },
    [clearRefreshTimer, resetLocalSession],
  );

  const applySession = React.useCallback(
    async (
      baseUrl: string,
      payload: OidcCallbackPayload | RefreshSessionPayload,
    ) => {
      const session = toStoredSession(baseUrl, payload);
      await writeStoredSession(session);
      storedRef.current = session;
      if (!mountedRef.current) {
        return;
      }
      setServerBaseUrl(baseUrl);
      setPrincipal({
        user: payload.user,
        session: payload.session,
        instanceAdmin: payload.instanceAdmin,
        libraryRoles: payload.libraryRoles ?? {},
      });
      setToken(payload.sessionToken);
      setStatus("authenticated");
      setError(null);
      scheduleRefresh(session);
    },
    [scheduleRefresh],
  );

  const runRefresh = React.useCallback(async () => {
    const session = storedRef.current;
    if (!session) {
      return;
    }
    try {
      const payload = await refreshSession(session.baseUrl, session.token);
      const current = storedRef.current;
      if (current?.token !== session.token) {
        return;
      }
      await applySession(session.baseUrl, payload);
    } catch (caught) {
      if (isDefinitiveAuthFailure(caught)) {
        await resetLocalSession({ clearStorage: true });
        return;
      }
      if (mountedRef.current) {
        setError(
          "Session refresh failed. Check your connection and try again.",
        );
        scheduleRefresh(session);
      }
    }
  }, [applySession, resetLocalSession, scheduleRefresh]);

  React.useEffect(() => {
    runRefreshRef.current = () => {
      void runRefresh();
    };
  }, [runRefresh]);

  React.useEffect(() => {
    mountedRef.current = true;
    void (async () => {
      const session = await readStoredSession();
      if (!mountedRef.current) {
        return;
      }
      if (!session) {
        setStatus("unauthenticated");
        return;
      }
      let normalizedSession: StoredMobileSession;
      try {
        normalizedSession = {
          ...session,
          baseUrl: normalizeServerBaseUrl(session.baseUrl),
        };
      } catch {
        await resetLocalSession({ clearStorage: true });
        return;
      }
      if (normalizedSession.baseUrl !== session.baseUrl) {
        await writeStoredSession(normalizedSession);
        if (!mountedRef.current) {
          return;
        }
      }
      setServerBaseUrl(normalizedSession.baseUrl);
      try {
        const currentPrincipal = await getAuthMe(
          normalizedSession.baseUrl,
          normalizedSession.token,
        );
        if (!mountedRef.current) {
          return;
        }
        storedRef.current = normalizedSession;
        setPrincipal(currentPrincipal);
        setToken(normalizedSession.token);
        setStatus("authenticated");
        scheduleRefresh(normalizedSession);
      } catch (caught) {
        if (isDefinitiveAuthFailure(caught)) {
          await resetLocalSession({ clearStorage: true });
          return;
        }
        storedRef.current = normalizedSession;
        setToken(normalizedSession.token);
        setStatus("unauthenticated");
        setError("Could not reach the server to validate your saved session.");
      }
    })();

    return () => {
      mountedRef.current = false;
      clearRefreshTimer();
    };
  }, [clearRefreshTimer, resetLocalSession, scheduleRefresh]);

  const beginOidcSignIn = React.useCallback(
    async (serverUrl: string): Promise<NativeOidcAuthorization> => {
      const baseUrl = normalizeServerBaseUrl(serverUrl);
      const authStatus = await getAuthStatus(baseUrl);
      if (authStatus.bootstrapRequired) {
        throw new Error(
          "Finish first-admin setup in the web app before signing in on mobile.",
        );
      }
      if (!authStatus.oidcEnabled) {
        throw new Error("OIDC sign-in is not enabled on this server.");
      }

      const nativeStart = await startNativeOidcLogin(
        baseUrl,
        NATIVE_OIDC_REDIRECT_URI,
      );
      if (!nativeStart.nativeHandoffVerifier) {
        throw new Error("The server did not return a native handoff verifier.");
      }
      const oidcState = oidcStateFromAuthorizationUrl(
        nativeStart.authorizationUrl,
      );
      if (!oidcState) {
        throw new Error(
          "The server returned an invalid OIDC authorization URL.",
        );
      }
      await writePendingOidcServer(oidcState, {
        baseUrl,
        nativeHandoffVerifier: nativeStart.nativeHandoffVerifier,
      });
      if (mountedRef.current) {
        setServerBaseUrl(baseUrl);
        setError(null);
      }
      return {
        authorizationUrl: nativeStart.authorizationUrl,
        redirectUri: NATIVE_OIDC_REDIRECT_URI,
        state: oidcState,
      };
    },
    [],
  );

  const completeOidcSignIn = React.useCallback(
    async (code: string, state: string): Promise<void> => {
      const handoff = await readPendingOidcServer(state);
      if (!handoff) {
        throw new Error("This sign-in attempt is no longer available.");
      }
      const baseUrl = handoff.baseUrl;
      try {
        const payload = await completeOidcCallback(
          baseUrl,
          code,
          state,
          handoff.nativeHandoffVerifier,
        );
        await clearPendingOidcServer(state);
        await applySession(baseUrl, payload);
      } catch (caught) {
        if (isUnrecoverableOidcCallbackFailure(caught)) {
          await clearPendingOidcServer(state);
        }
        throw caught;
      }
    },
    [applySession],
  );

  const cancelOidcSignIn = React.useCallback(async (state: string) => {
    await clearPendingOidcServer(state);
  }, []);

  const logout = React.useCallback(async (): Promise<void> => {
    const session = storedRef.current;
    try {
      if (session) {
        await logoutRequest(session.baseUrl, session.token);
      }
    } catch {
      // Local teardown is authoritative for the mobile client. The server token
      // may already be expired/revoked, so logout is best-effort.
    } finally {
      await resetLocalSession({ clearStorage: true });
    }
  }, [resetLocalSession]);

  const value = React.useMemo<MobileAuthContextValue>(
    () => ({
      status,
      principal,
      serverBaseUrl,
      token,
      error,
      beginOidcSignIn,
      completeOidcSignIn,
      cancelOidcSignIn,
      logout,
      clearError: () => setError(null),
    }),
    [
      beginOidcSignIn,
      cancelOidcSignIn,
      completeOidcSignIn,
      error,
      logout,
      principal,
      serverBaseUrl,
      status,
      token,
    ],
  );

  return (
    <MobileAuthContext.Provider value={value}>
      {children}
    </MobileAuthContext.Provider>
  );
}

export function useMobileAuth(): MobileAuthContextValue {
  const context = React.useContext(MobileAuthContext);
  if (!context) {
    throw new Error("useMobileAuth must be used inside MobileAuthProvider");
  }
  return context;
}

function toStoredSession(
  baseUrl: string,
  payload: OidcCallbackPayload | RefreshSessionPayload,
): StoredMobileSession {
  return {
    baseUrl,
    token: payload.sessionToken,
    expiresAt: payload.session.expiresAt,
    ...(payload.session.absoluteExpiresAt
      ? { absoluteExpiresAt: payload.session.absoluteExpiresAt }
      : {}),
  };
}

function parseTime(value: string | undefined): number | null {
  if (!value) {
    return null;
  }
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? null : parsed;
}

function isDefinitiveAuthFailure(error: unknown): boolean {
  return (
    error instanceof ApiError && (error.status === 401 || error.status === 403)
  );
}

function isUnrecoverableOidcCallbackFailure(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.status >= 400 &&
    error.status < 500 &&
    error.status !== 408 &&
    error.status !== 429
  );
}

function oidcStateFromAuthorizationUrl(
  authorizationUrl: string,
): string | null {
  try {
    return new URL(authorizationUrl).searchParams.get("state");
  } catch {
    return null;
  }
}
