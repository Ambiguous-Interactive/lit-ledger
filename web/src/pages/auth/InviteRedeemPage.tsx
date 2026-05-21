import { useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { ApiError } from "@lit-ledger/api-client";
import { AlertCircle, Loader2, Ticket } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { redeemInvitation } from "@/lib/auth-api";
import {
  authDestinationFromState,
  authStateForDestination,
} from "@/lib/auth-navigation";
import { useAuth } from "@/lib/auth-context";
import { AuthShell } from "@/pages/auth/LoginPage";

function redeemErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.status) {
      case 410:
        return "This invitation has expired or been revoked. Ask for a new one.";
      case 409:
        return "This invitation has already been redeemed.";
      case 401:
        return "We don't recognize that invitation code. Check it and try again.";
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
  const navigate = useNavigate();
  const location = useLocation();
  const { applySession } = useAuth();
  const destination = authDestinationFromState(location.state);

  const [invitationToken, setInvitationToken] = useState(
    params.get("token") ?? "",
  );
  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError(null);
    const trimmedToken = invitationToken.trim();
    if (trimmedToken === "") {
      setError("Please enter your invitation code.");
      return;
    }
    setSubmitting(true);
    try {
      const trimmedName = displayName.trim();
      const trimmedEmail = email.trim();
      const payload = await redeemInvitation({
        invitationToken: trimmedToken,
        ...(trimmedName !== "" ? { displayName: trimmedName } : {}),
        ...(trimmedEmail !== "" ? { email: trimmedEmail } : {}),
      });
      applySession(payload);
      void navigate(destination, { replace: true });
    } catch (caught) {
      setError(redeemErrorMessage(caught));
      setSubmitting(false);
    }
  };

  return (
    <AuthShell
      title="Redeem invitation"
      description="Enter your invitation code to join this library."
    >
      <form onSubmit={onSubmit} className="flex flex-col gap-4">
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
        <div aria-live="polite" role="alert" className="min-h-0">
          {error ? (
            <p
              data-testid="invite-error"
              className="flex items-center gap-2 text-sm text-destructive"
            >
              <AlertCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
              {error}
            </p>
          ) : null}
        </div>
        <Button type="submit" disabled={submitting}>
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
