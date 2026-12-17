import { useLayoutEffect, useRef, useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { ApiError } from "@lit-ledger/api-client";
import { useQuery } from "@tanstack/react-query";
import type { RedeemInvitationRequest } from "@lit-ledger/domain";
import { Loader2, LogIn, Ticket } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  getAuthStatus,
  redeemInvitation,
  startOidcInvitation,
} from "@/lib/auth-api";
import {
  authDestinationFromState,
  authStateForDestination,
  persistOidcReturnDestination,
} from "@/lib/auth-navigation";
import { useAuth } from "@/lib/auth-context";
import { AuthShell, ErrorRegion } from "@/pages/auth/LoginPage";

function redeemErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.status) {
      case 410:
        return "This invitation has expired or been revoked. Ask for a new one.";
      case 409:
        return "This invitation has already been redeemed.";
      case 401:
        return "We don't recognize that invitation code. Check it and try again.";
      case 403:
        return "This invitation requires single sign-on.";
      case 400:
        return "This invitation is tied to a different email address.";
      default:
        break;
    }
  }
  return "We couldn't redeem that invitation. Please try again.";
}

export function InviteRedeemPage() {
  const [params] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const { applySession } = useAuth();
  const destination = authDestinationFromState(location.state);
  const fragmentToken = new URLSearchParams(location.hash.slice(1)).get(
    "token",
  );
  const code = fragmentToken?.trim() || params.get("token") || "";
  const activeCode = useRef<string | null>(null);
  const pendingRedemption = useRef(false);
  const [submitting, setSubmitting] = useState(false);
  const authStatus = useQuery({
    queryKey: ["auth", "status"],
    queryFn: () => getAuthStatus(),
    retry: false,
  });

  useLayoutEffect(() => {
    activeCode.current = code;
    return () => {
      activeCode.current = null;
    };
  }, [code]);

  async function submitInvitation(
    request: RedeemInvitationRequest,
    useOidc: boolean,
  ) {
    if (pendingRedemption.current) return;

    pendingRedemption.current = true;
    setSubmitting(true);
    try {
      if (useOidc) {
        const payload = await startOidcInvitation(request.invitationToken);
        if (activeCode.current === code) {
          persistOidcReturnDestination(payload.authorizationUrl, destination);
          window.location.assign(payload.authorizationUrl);
        }
        return;
      }
      const payload = await redeemInvitation(request);
      // The server has consumed the code, so retain the session even if the
      // reader has opened another invitation while the request was pending.
      await applySession(payload);
      if (activeCode.current === code) {
        void navigate(destination, { replace: true });
      }
    } finally {
      pendingRedemption.current = false;
      setSubmitting(false);
    }
  }

  return (
    <InviteRedeemForm
      key={code}
      code={code}
      destination={destination}
      submitting={submitting}
      oidcEnabled={authStatus.data?.oidcEnabled === true}
      retrySignInOptions={
        authStatus.isError && !authStatus.isFetching
          ? () => void authStatus.refetch()
          : undefined
      }
      submitInvitation={submitInvitation}
    />
  );
}

function InviteRedeemForm({
  code,
  destination,
  submitting,
  oidcEnabled,
  retrySignInOptions,
  submitInvitation,
}: {
  code: string;
  destination: string;
  submitting: boolean;
  oidcEnabled: boolean;
  retrySignInOptions?: () => void;
  submitInvitation: (
    request: RedeemInvitationRequest,
    useOidc: boolean,
  ) => Promise<void>;
}) {
  const [invitationToken, setInvitationToken] = useState(code);
  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [error, setError] = useState<string | null>(null);

  const submit = async (useOidc: boolean) => {
    setError(null);
    const trimmedToken = invitationToken.trim();
    if (trimmedToken === "") {
      setError("Please enter your invitation code.");
      return;
    }
    try {
      const trimmedName = displayName.trim();
      const trimmedEmail = email.trim();
      await submitInvitation(
        {
          invitationToken: trimmedToken,
          ...(trimmedName !== "" ? { displayName: trimmedName } : {}),
          ...(trimmedEmail !== "" ? { email: trimmedEmail } : {}),
        },
        useOidc,
      );
    } catch (caught) {
      setError(
        useOidc && caught instanceof ApiError && caught.status === 403
          ? "Single sign-on is unavailable for this invitation. Check with the person who sent it."
          : redeemErrorMessage(caught),
      );
    }
  };

  return (
    <AuthShell
      title="Redeem invitation"
      description="Enter your invitation code to join this library."
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit(false);
        }}
        className="flex flex-col gap-4"
      >
        <div className="flex flex-col gap-1.5">
          <label
            htmlFor="invite-token"
            className="text-sm font-medium text-foreground"
          >
            Invitation code
          </label>
          <Input
            id="invite-token"
            name="invitationToken"
            required
            value={invitationToken}
            onChange={(e) => setInvitationToken(e.target.value)}
            disabled={submitting}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <label
            htmlFor="invite-display-name"
            className="text-sm font-medium text-foreground"
          >
            Display name{" "}
            <span className="text-muted-foreground">(optional)</span>
          </label>
          <Input
            id="invite-display-name"
            name="displayName"
            autoComplete="name"
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            disabled={submitting}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <label
            htmlFor="invite-email"
            className="text-sm font-medium text-foreground"
          >
            Email <span className="text-muted-foreground">(optional)</span>
          </label>
          <Input
            id="invite-email"
            name="email"
            type="email"
            autoComplete="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            disabled={submitting}
          />
        </div>
        <ErrorRegion error={error} testId="invite-error" />
        {retrySignInOptions && (
          <>
            <ErrorRegion error="Couldn't load single sign-on options." />
            <Button
              type="button"
              variant="outline"
              onClick={retrySignInOptions}
              disabled={submitting}
            >
              Retry sign-in options
            </Button>
          </>
        )}
        {oidcEnabled && (
          <Button
            type="button"
            onClick={() => void submit(true)}
            disabled={submitting}
          >
            <LogIn aria-hidden="true" />
            Accept with single sign-on
          </Button>
        )}
        <Button
          type="submit"
          disabled={submitting}
          variant={oidcEnabled ? "outline" : "default"}
        >
          {submitting ? (
            <Loader2 className="animate-spin" />
          ) : (
            <Ticket aria-hidden="true" />
          )}
          Redeem invitation
        </Button>
        <p className="text-sm text-muted-foreground">
          <Link
            to="/login"
            state={authStateForDestination(destination)}
            className="text-primary underline-offset-4 hover:underline"
          >
            Back to sign in
          </Link>
        </p>
      </form>
    </AuthShell>
  );
}

export default InviteRedeemPage;
