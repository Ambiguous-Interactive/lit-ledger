import { useEffect, useRef, useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { ApiError } from "@lit-ledger/api-client";
import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { completeOidcCallback } from "@/lib/auth-api";
import {
  authDestinationFromState,
  authStateForDestination,
  consumeOidcReturnDestination,
  readOidcReturnDestination,
} from "@/lib/auth-navigation";
import { useAuth } from "@/lib/auth-context";
import { AuthShell, ErrorRegion } from "@/pages/auth/LoginPage";

function callbackErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.status) {
      case 401:
        return "Sign-in could not be verified. If you’re accepting an invitation, reopen it and use the account with the invited email address.";
      case 409:
        return "This invitation has already been redeemed. Go to sign in.";
      case 410:
        return "This invitation has expired or been revoked. Ask for a new one.";
      case 429:
        return "Too many sign-in attempts. Wait a moment, then retry.";
      case 503:
        return "Single sign-on is temporarily unavailable. Try again in a moment.";
    }
  }
  return "We couldn't complete sign-in. Please try again.";
}

interface CallbackErrorState {
  message: string;
  destination: string;
  canRetry?: boolean;
}

export function OidcCallbackPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const { applySession } = useAuth();
  const code = params.get("code");
  const callbackState = params.get("state");
  const fallbackDestination = authDestinationFromState(location.state);

  // The OIDC state is one-use server-side: a double exchange (e.g. React
  // StrictMode's double effect-invoke) would 401 the second attempt. Guard
  // with a ref so each complete callback runs once per attempt.
  const exchangedRef = useRef(false);
  // Tracks mount state so a late-resolving exchange never calls setState after
  // unmount. We deliberately do NOT abort the in-flight exchange (the OIDC
  // state is one-use; the committed exchange must still apply) — we only skip
  // the state update if this component is gone.
  const mountedRef = useRef(true);
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState<CallbackErrorState | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (exchangedRef.current) {
      return;
    }

    if (!code || !callbackState) {
      // Synchronizing UI state from the URL query (an external system) during
      // the callback readiness effect.
      // eslint-disable-next-line react-hooks/set-state-in-effect -- derive error from missing URL params
      setError({
        message: "This sign-in link is missing required information.",
        destination: fallbackDestination,
      });
      return;
    }

    // The ref guard is the real lock, but it is only set after the URL has a
    // complete code/state pair. That lets router params hydrate on a later
    // render before the first exchange attempt.
    exchangedRef.current = true;
    setError(null);

    void (async () => {
      try {
        const payload = await completeOidcCallback({
          code,
          state: callbackState,
        });
        const destination =
          consumeOidcReturnDestination(callbackState) ?? fallbackDestination;
        // applySession itself no-ops its own setState when its provider is
        // unmounted; navigate is a no-op post-unmount too. Both are safe.
        await applySession(payload);
        void navigate(destination, { replace: true });
      } catch (caught) {
        const canRetry =
          caught instanceof ApiError &&
          (caught.status === 429 || caught.status === 503);
        const destination =
          (canRetry
            ? readOidcReturnDestination(callbackState)
            : consumeOidcReturnDestination(callbackState)) ??
          fallbackDestination;
        if (mountedRef.current) {
          setError({
            message: callbackErrorMessage(caught),
            destination,
            canRetry,
          });
        }
      }
    })();
  }, [
    applySession,
    attempt,
    callbackState,
    code,
    fallbackDestination,
    navigate,
  ]);

  if (error) {
    return (
      <AuthShell title="Sign-in failed">
        <div className="flex flex-col gap-4">
          <ErrorRegion error={error.message} testId="oidc-callback-error" />
          {error.canRetry && (
            <Button
              onClick={() => {
                if (exchangedRef.current) {
                  exchangedRef.current = false;
                  setAttempt((previous) => previous + 1);
                }
              }}
            >
              Retry sign-in
            </Button>
          )}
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
