import { useEffect, useRef, useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { ApiError } from "@lit-ledger/api-client";
import { AlertCircle, Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { completeOidcCallback } from "@/lib/auth-api";
import {
  authDestinationFromState,
  authStateForDestination,
  consumeOidcReturnDestination,
} from "@/lib/auth-navigation";
import { useAuth } from "@/lib/auth-context";
import { AuthShell } from "@/pages/auth/LoginPage";

function callbackErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) {
      return "This sign-in link is no longer valid. Please start over.";
    }
  }
  return "We couldn't complete sign-in. Please try again.";
}

interface CallbackErrorState {
  message: string;
  destination: string;
}

export function OidcCallbackPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const { applySession } = useAuth();
  const callbackState = params.get("state");
  const fallbackDestination = authDestinationFromState(location.state);

  // The OIDC state is one-use server-side: a double exchange (e.g. React
  // StrictMode's double effect-invoke) would 401 the second attempt. Guard
  // with a ref so the exchange runs exactly once per mount.
  const exchangedRef = useRef(false);
  // Tracks mount state so a late-resolving exchange never calls setState after
  // unmount. We deliberately do NOT abort the in-flight exchange (the OIDC
  // state is one-use; the committed exchange must still apply) — we only skip
  // the state update if this component is gone.
  const mountedRef = useRef(true);
  const [error, setError] = useState<CallbackErrorState | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    // The ref guard is the real lock. We deliberately do NOT abort the
    // in-flight exchange on cleanup: the OIDC state is one-use server-side, so
    // once we've committed to exchanging it we must apply that single result
    // (under StrictMode the effect cleanup+rerun must not discard the in-flight
    // exchange's outcome, or the user would never be signed in).
    if (exchangedRef.current) {
      return;
    }
    exchangedRef.current = true;

    const code = params.get("code");
    if (!code || !callbackState) {
      // Synchronizing UI state from the URL query (an external system) during
      // the one-shot exchange effect.
      // eslint-disable-next-line react-hooks/set-state-in-effect -- derive error from missing URL params
      setError({
        message: "This sign-in link is missing required information.",
        destination: fallbackDestination,
      });
      return;
    }

    void (async () => {
      const destination =
        consumeOidcReturnDestination(callbackState) ?? fallbackDestination;
      try {
        const payload = await completeOidcCallback({
          code,
          state: callbackState,
        });
        // applySession itself no-ops its own setState when its provider is
        // unmounted; navigate is a no-op post-unmount too. Both are safe.
        applySession(payload);
        void navigate(destination, { replace: true });
      } catch (caught) {
        // The exchange already committed server-side; only surface the error if
        // we're still mounted (a unmounted setState would warn and do nothing).
        if (!mountedRef.current) {
          return;
        }
        setError({ message: callbackErrorMessage(caught), destination });
      }
    })();
    // Exchange-once: deps intentionally omitted so a re-render never re-fires
    // the one-use code/state. The ref guard is the real lock.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (error) {
    return (
      <AuthShell title="Sign-in failed">
        <div className="flex flex-col gap-4">
          <p
            data-testid="oidc-callback-error"
            role="alert"
            aria-live="polite"
            className="flex items-center gap-2 text-sm text-destructive"
          >
            <AlertCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
            {error.message}
          </p>
          <Button asChild variant="outline">
            <Link
              to="/login"
              state={authStateForDestination(error.destination)}
            >
              Back to sign in
            </Link>
          </Button>
        </div>
      </AuthShell>
    );
  }

  return (
    <AuthShell title="Signing you in">
      <div
        role="status"
        aria-busy="true"
        aria-live="polite"
        data-testid="oidc-callback-loading"
        className="flex items-center justify-center py-8"
      >
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
        <span className="sr-only">Completing sign-in</span>
      </div>
    </AuthShell>
  );
}

export default OidcCallbackPage;
