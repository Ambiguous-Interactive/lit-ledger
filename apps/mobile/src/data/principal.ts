import { getAuthMe } from "@lit-ledger/api-client";
import type { AuthPrincipalPayload } from "@lit-ledger/domain";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";

import { useMobileAuth } from "../auth/AuthProvider";
import { useSessionApi } from "./MobileQueryProvider";

/**
 * The signed-in principal, starting from the one sign-in returned. It
 * refetches every time the app returns to the foreground, even while fresh,
 * so a revoked session answers 401, which ends the session and returns to
 * sign-in.
 */
export function useCurrentPrincipal(): UseQueryResult<AuthPrincipalPayload> {
  const { scope, options } = useSessionApi();
  const { principal } = useMobileAuth();
  return useQuery({
    queryKey: [...scope, "auth", "me"],
    queryFn: async () => (await getAuthMe(options)).data,
    initialData: principal ?? undefined,
    refetchOnWindowFocus: "always",
  });
}
