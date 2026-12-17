import type { ApiClientOptions } from "@lit-ledger/api-client";
import { QueryClientProvider, focusManager } from "@tanstack/react-query";
import * as React from "react";
import { AppState, type AppStateStatus } from "react-native";

import { useMobileAuth } from "../auth/AuthProvider";
import { createMobileQueryClient } from "./queryClient";
import { createSessionApiOptions } from "./sessionApi";

export interface SessionApi {
  /** Query-key prefix that scopes cached data to one server and user. */
  scope: readonly [baseUrl: string, userId: number];
  /** Generated-client options carrying the session's bearer token. */
  options: ApiClientOptions;
}

const SessionApiContext = React.createContext<SessionApi | null>(null);

/**
 * Provides the query cache and the signed-in session's API options. Each
 * server and user gets a fresh cache, so signing out drops cached data.
 */
export function MobileQueryProvider({
  children,
}: {
  children: React.ReactNode;
}): React.JSX.Element {
  const { status, serverBaseUrl, token, principal, expireSession } =
    useMobileAuth();
  const userId = principal?.user.id ?? null;

  const sessionApi = React.useMemo<SessionApi | null>(() => {
    if (
      status !== "authenticated" ||
      serverBaseUrl === null ||
      token === null ||
      userId === null
    ) {
      return null;
    }
    return {
      scope: [serverBaseUrl, userId],
      options: createSessionApiOptions({
        baseUrl: serverBaseUrl,
        token,
        onUnauthorized: expireSession,
      }),
    };
  }, [expireSession, serverBaseUrl, status, token, userId]);

  const scopeKey = sessionApi ? JSON.stringify(sessionApi.scope) : null;
  const [cache, setCache] = React.useState(() => ({
    scopeKey,
    client: createMobileQueryClient(),
  }));
  if (cache.scopeKey !== scopeKey) {
    setCache({ scopeKey, client: createMobileQueryClient() });
  }
  React.useEffect(() => () => cache.client.clear(), [cache]);

  React.useEffect(() => {
    const subscription = AppState.addEventListener("change", onAppStateChange);
    return () => subscription.remove();
  }, []);

  return (
    <SessionApiContext.Provider value={sessionApi}>
      <QueryClientProvider client={cache.client}>
        {children}
      </QueryClientProvider>
    </SessionApiContext.Provider>
  );
}

/** Returns the signed-in session's API. Render it only while signed in. */
export function useSessionApi(): SessionApi {
  const sessionApi = React.useContext(SessionApiContext);
  if (!sessionApi) {
    throw new Error(
      "useSessionApi must be used inside MobileQueryProvider while signed in",
    );
  }
  return sessionApi;
}

function onAppStateChange(status: AppStateStatus): void {
  focusManager.setFocused(status === "active");
}
