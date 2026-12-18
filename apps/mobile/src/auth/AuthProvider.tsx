import { ApiError } from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  OidcCallbackPayload,
  RefreshSessionPayload,
} from "@lit-ledger/domain";
import * as React from "react";

import { requireCompatibleServer } from "../server/compatibility";
import { createKeyedOnce } from "./keyedOnce";
import {
  completeOidcCallback,
  getAuthMe,
  getAuthStatus,
  logout as logoutRequest,
  normalizeServerBaseUrl,
  redeemInvitationForSession,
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
  /** Redeems an invitation code against `serverUrl` and applies its session. */
  redeemInviteSignIn: (
    serverUrl: string,
    invitationToken: string,
  ) => Promise<void>;
  logout: () => Promise<void>;
  /** Ends the session after the server rejected `token` with a 401. */
  expireSession: (token: string) => void;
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
  // Bumped by every reset, so work that started before a reset can tell
  // that the reset happened and must not install its session.
  const sessionGenerationRef = React.useRef(0);
  // Session writes and clears run one at a time, in call order. A reset's
  // clear therefore lands after any write that started before it, and never
  // after a later sign-in's write.
  const sessionStorageQueueRef = React.useRef<Promise<void>>(Promise.resolve());

  const queueSessionStorage = React.useCallback(
    (operation: () => Promise<void>): Promise<void> => {
      const queued = sessionStorageQueueRef.current
        .catch(() => {})
        .then(operation);
      sessionStorageQueueRef.current = queued;
      return queued;
    },
    [],
  );

  const clearRefreshTimer = React.useCallback(() => {
    if (refreshTimerRef.current !== null) {
      clearTimeout(refreshTimerRef.current);
      refreshTimerRef.current = null;
    }
  }, []);

  // Signs out in memory first, so a storage failure cannot keep the app
  // signed in. Rejects only if clearing secure storage fails.
  const resetLocalSession = React.useCallback(
    async ({ clearStorage }: { clearStorage: boolean }) => {
      sessionGenerationRef.current += 1;
      clearRefreshTimer();
      storedRef.current = null;
      if (mountedRef.current) {
        setPrincipal(null);
        setToken(null);
        setStatus("unauthenticated");
      }
      if (clearStorage) {
        await queueSessionStorage(clearStoredSession);
      }
    },
    [clearRefreshTimer, queueSessionStorage],
  );

  // For callers with no one to report to. A token left in secure storage is
  // validated again at the next launch, where a 401 clears it.
  const endSession = React.useCallback(() => {
    resetLocalSession({ clearStorage: true }).catch(() => {});
  }, [resetLocalSession]);

  const scheduleRefresh = React.useCallback(
    (session: StoredMobileSession) => {
      clearRefreshTimer();
      const expiresAt = parseTime(session.expiresAt);
      const absoluteExpiresAt = parseTime(session.absoluteExpiresAt);
      const now = Date.now();

      if (absoluteExpiresAt !== null && absoluteExpiresAt <= now) {
        endSession();
        return;
      }

      let delay =
        expiresAt === null
          ? MIN_REFRESH_DELAY_MS
          : Math.max(expiresAt - SKEW_MS - now, MIN_REFRESH_DELAY_MS);

      if (absoluteExpiresAt !== null) {
        const beforeAbsolute = Math.max(absoluteExpiresAt - now - 1_000, 0);
        if (beforeAbsolute < MIN_REFRESH_DELAY_MS) {
          endSession();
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
    [clearRefreshTimer, endSession],
  );

  const installSession = React.useCallback(
    (
      baseUrl: string,
      payload: OidcCallbackPayload | RefreshSessionPayload,
    ): void => {
      const session = toStoredSession(baseUrl, payload);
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

  const applySession = React.useCallback(
    async (
      baseUrl: string,
      payload: OidcCallbackPayload | RefreshSessionPayload,
    ) => {
      const generation = sessionGenerationRef.current;
      const session = toStoredSession(baseUrl, payload);
      await queueSessionStorage(() => writeStoredSession(session));
      if (sessionGenerationRef.current !== generation) {
        // A reset ran while the session was being saved. Its clear was
        // queued after this write, so the reset stays final.
        return;
      }
      installSession(baseUrl, payload);
    },
    [installSession, queueSessionStorage],
  );

  const runRefresh = React.useCallback(async () => {
    const session = storedRef.current;
    if (!session) {
      return;
    }
    const generation = sessionGenerationRef.current;
    try {
      const payload = await refreshSession(session.baseUrl, session.token);
      const current = storedRef.current;
      if (current?.token !== session.token) {
        return;
      }
      await applySession(session.baseUrl, payload);
    } catch (caught) {
      if (sessionGenerationRef.current !== generation) {
        return;
      }
      if (isDefinitiveAuthFailure(caught)) {
        endSession();
        return;
      }
      if (mountedRef.current) {
        setError(
          "Session refresh failed. Check your connection and try again.",
        );
        scheduleRefresh(session);
      }
    }
  }, [applySession, endSession, scheduleRefresh]);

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
        endSession();
        return;
      }
      if (normalizedSession.baseUrl !== session.baseUrl) {
        await queueSessionStorage(() => writeStoredSession(normalizedSession));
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
        if (storedRef.current !== null) {
          // A newer session — an invite redemption or an OIDC callback —
          // was applied while the saved session was being validated. It
          // wins; installing the validated one here would overwrite it.
          return;
        }
        storedRef.current = normalizedSession;
        setPrincipal(currentPrincipal);
        setToken(normalizedSession.token);
        setStatus("authenticated");
        scheduleRefresh(normalizedSession);
      } catch (caught) {
        if (isDefinitiveAuthFailure(caught)) {
          endSession();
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
  }, [clearRefreshTimer, endSession, queueSessionStorage, scheduleRefresh]);

  // A dismissed auth session keeps its handoff: on Android the redirect can
  // arrive after the app reports that it became active. The next sign-in
  // clears the handoff it leaves behind.
  const pendingOidcStateRef = React.useRef<string | null>(null);

  const beginOidcSignIn = React.useCallback(
    async (serverUrl: string): Promise<NativeOidcAuthorization> => {
      const baseUrl = normalizeServerBaseUrl(serverUrl);
      const serverInfo = await requireCompatibleServer(baseUrl);
      const authStatus = await getAuthStatus(baseUrl);
      if (authStatus.bootstrapRequired) {
        throw new Error(
          "Finish first-admin setup in the web app before signing in on mobile.",
        );
      }
      if (!serverInfo.auth.oidc) {
        throw new Error("OIDC sign-in is not enabled on this server.");
      }
      if (!serverInfo.auth.nativeRedirect) {
        throw new Error(
          "This server does not allow sign-in from the mobile app yet. Ask the server's operator to allow the app's sign-in redirect.",
        );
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
      const abandonedState = pendingOidcStateRef.current;
      pendingOidcStateRef.current = oidcState;
      if (abandonedState !== null && abandonedState !== oidcState) {
        await clearPendingOidcServer(abandonedState).catch(() => {});
      }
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

  // On Android the redirect reaches both the auth session in the sign-in
  // screen and the /auth/callback route. Both complete the same sign-in
  // through here, so the server sees one callback and both callers succeed.
  const [completeOidcSignInOnce] = React.useState(() =>
    createKeyedOnce<void>(),
  );

  const completeOidcSignIn = React.useCallback(
    (code: string, state: string): Promise<void> =>
      completeOidcSignInOnce(state, async () => {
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
      }),
    [applySession, completeOidcSignInOnce],
  );

  // The invite deep link's redemption (M4a): one press spends the one-use
  // code, the server creates the account, and the returned session applies
  // through the same path as the OIDC callback's. If writing the session to
  // secure storage fails, the invitation is already spent — pressing Join
  // again would only answer 409 — so the retained payload still installs
  // the session for this run instead of being lost.
  const redeemInviteSignIn = React.useCallback(
    async (serverUrl: string, invitationToken: string): Promise<void> => {
      const baseUrl = normalizeServerBaseUrl(serverUrl);
      await requireCompatibleServer(baseUrl);
      const payload = await redeemInvitationForSession(
        baseUrl,
        invitationToken,
      );
      try {
        await applySession(baseUrl, payload);
      } catch {
        installSession(baseUrl, payload);
      }
    },
    [applySession, installSession],
  );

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

  const expireSession = React.useCallback(
    (rejectedToken: string) => {
      // A request that started before a refresh can fail with the old token.
      // Only a 401 for the current token ends the session.
      if (storedRef.current?.token !== rejectedToken) {
        return;
      }
      endSession();
      if (mountedRef.current) {
        setError("Your session has ended. Sign in again.");
      }
    },
    [endSession],
  );

  const value = React.useMemo<MobileAuthContextValue>(
    () => ({
      status,
      principal,
      serverBaseUrl,
      token,
      error,
      beginOidcSignIn,
      completeOidcSignIn,
      redeemInviteSignIn,
      logout,
      expireSession,
      clearError: () => setError(null),
    }),
    [
      beginOidcSignIn,
      completeOidcSignIn,
      error,
      expireSession,
      logout,
      principal,
      redeemInviteSignIn,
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
