import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ApiError } from "@lit-ledger/api-client";
import { AlertCircle, BookOpen, Loader2, LogIn } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import {
  bootstrapFirstAdmin,
  getAuthStatus,
  startOidcLogin,
} from "@/lib/auth-api";
import {
  authDestinationFromState,
  persistOidcReturnDestination,
} from "@/lib/auth-navigation";
import { useAuth } from "@/lib/auth-context";

function bootstrapErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 409) {
      return "This server is already set up — sign in instead.";
    }
    if (error.status === 400) {
      return "Please provide a valid display name.";
    }
  }
  return "Something went wrong creating the first admin. Please try again.";
}

export function LoginPage() {
  const navigate = useNavigate();
  const location = useLocation();
  const { status, applySession } = useAuth();
  const destination = authDestinationFromState(location.state);

  const statusQuery = useQuery({
    queryKey: ["auth", "status"],
    queryFn: () => getAuthStatus(),
    retry: false,
    staleTime: 0,
  });

  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Already-authenticated users hitting /login should not see it.
  useEffect(() => {
    if (status === "authenticated") {
      void navigate(destination, { replace: true });
    }
  }, [status, destination, navigate]);

  if (status === "authenticated") {
    return null;
  }

  if (statusQuery.isPending) {
    return (
      <AuthShell>
        <div
          role="status"
          aria-busy="true"
          aria-live="polite"
          data-testid="login-loading"
          className="flex items-center justify-center py-8"
        >
          <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          <span className="sr-only">Loading sign-in options</span>
        </div>
      </AuthShell>
    );
  }

  if (statusQuery.isError) {
    return (
      <AuthShell>
        <p data-testid="login-status-error" aria-live="polite" role="alert">
          Couldn&apos;t reach the server to load sign-in options. Try again
          shortly.
        </p>
      </AuthShell>
    );
  }

  const { bootstrapRequired, oidcEnabled } = statusQuery.data;

  if (bootstrapRequired) {
    const onSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
      event.preventDefault();
      setError(null);
      const trimmedName = displayName.trim();
      if (trimmedName === "") {
        setError("Please provide a display name.");
        return;
      }
      setSubmitting(true);
      try {
        const trimmedEmail = email.trim();
        const payload = await bootstrapFirstAdmin({
          displayName: trimmedName,
          ...(trimmedEmail !== "" ? { email: trimmedEmail } : {}),
        });
        applySession(payload);
        void navigate(destination, { replace: true });
      } catch (caught) {
        setError(bootstrapErrorMessage(caught));
        setSubmitting(false);
      }
    };

    return (
      <AuthShell
        title="Set up your library"
        description="Create the first administrator account to finish setup."
      >
        <form onSubmit={onSubmit} className="flex flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <label
              htmlFor="bootstrap-display-name"
              className="text-sm font-medium text-foreground"
            >
              Display name
            </label>
            <Input
              id="bootstrap-display-name"
              name="displayName"
              autoComplete="name"
              required
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              disabled={submitting}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label
              htmlFor="bootstrap-email"
              className="text-sm font-medium text-foreground"
            >
              Email <span className="text-muted-foreground">(optional)</span>
            </label>
            <Input
              id="bootstrap-email"
              name="email"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              disabled={submitting}
            />
          </div>
          <ErrorRegion error={error} />
          <Button type="submit" disabled={submitting}>
            {submitting ? (
              <Loader2 className="animate-spin" />
            ) : (
              <BookOpen aria-hidden="true" />
            )}
            Create admin account
          </Button>
        </form>
      </AuthShell>
    );
  }

  // Already bootstrapped → sign-in surface.
  const onOidcSignIn = async () => {
    setError(null);
    setSubmitting(true);
    try {
      const payload = await startOidcLogin();
      persistOidcReturnDestination(payload.authorizationUrl, destination);
      window.location.assign(payload.authorizationUrl);
    } catch {
      setError("Couldn't start sign-in. Please try again.");
      setSubmitting(false);
    }
  };

  return (
    <AuthShell title="Sign in" description="Sign in to access your library.">
      <div className="flex flex-col gap-4">
        {oidcEnabled ? (
          <Button
            type="button"
            onClick={() => void onOidcSignIn()}
            disabled={submitting}
          >
            {submitting ? (
              <Loader2 className="animate-spin" />
            ) : (
              <LogIn aria-hidden="true" />
            )}
            Sign in
          </Button>
        ) : (
          <p className="text-sm text-muted-foreground">
            Single sign-on is not configured for this server. Ask an
            administrator for an invitation to get access.
          </p>
        )}
        <ErrorRegion error={error} />
        <p className="text-sm text-muted-foreground">
          Have an invitation?{" "}
          <Link
            to="/invite"
            state={location.state}
            className="text-primary underline-offset-4 hover:underline"
          >
            Redeem it
          </Link>
          .
        </p>
      </div>
    </AuthShell>
  );
}

// ---------------------------------------------------------------------------
// Shared presentational helpers for the auth surfaces.
// ---------------------------------------------------------------------------

export function AuthShell({
  children,
  title,
  description,
}: {
  children: React.ReactNode;
  title?: string;
  description?: string;
}) {
  return (
    <div
      className="flex min-h-screen items-center justify-center bg-background p-4 text-foreground"
      data-testid="auth-shell"
    >
      <Card className="w-full max-w-sm">
        <CardHeader>
          <div className="mb-2 flex items-center gap-3">
            <BookOpen className="h-7 w-7 text-primary" />
            <span className="text-xl font-bold">Lit Ledger</span>
          </div>
          {title ? <CardTitle className="text-2xl">{title}</CardTitle> : null}
          {description ? (
            <CardDescription>{description}</CardDescription>
          ) : null}
        </CardHeader>
        <CardContent>{children}</CardContent>
      </Card>
    </div>
  );
}

export function ErrorRegion({ error }: { error: string | null }) {
  return (
    <div aria-live="polite" role="alert" className="min-h-0">
      {error ? (
        <p
          data-testid="auth-error"
          className="flex items-center gap-2 text-sm text-destructive"
        >
          <AlertCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
          {error}
        </p>
      ) : null}
    </div>
  );
}

export default LoginPage;
