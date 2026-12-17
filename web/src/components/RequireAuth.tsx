import type { ReactNode } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { Loader2 } from "lucide-react";

import { useAuth } from "@/lib/auth-context";

/**
 * Full-screen blocking gate for the authenticated app subtree.
 *
 *   - `loading`         → spinner (mirrors App.tsx's GateLoader markup, with a
 *                         distinct `auth-gate-loading` testid so existing
 *                         wizard-flash assertions stay unambiguous).
 *   - `unauthenticated` → redirect to `/login`, stashing the attempted
 *                         location in router state so the login flow can send
 *                         the user back where they were headed.
 *   - `authenticated`   → render children.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { status } = useAuth();
  const location = useLocation();

  if (status === "loading") {
    return (
      <div
        role="status"
        aria-live="polite"
        aria-busy="true"
        data-testid="auth-gate-loading"
        className="flex min-h-screen items-center justify-center"
      >
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
        <span className="sr-only">Loading</span>
      </div>
    );
  }

  if (status === "unauthenticated") {
    return <Navigate to="/login" replace state={{ from: location }} />;
  }

  return <>{children}</>;
}

export default RequireAuth;
