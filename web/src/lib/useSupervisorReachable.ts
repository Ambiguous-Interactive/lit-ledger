import { useQuery } from "@tanstack/react-query";

import { getSystemStatus } from "@/lib/api";

// -----------------------------------------------------------------------------
// useSupervisorReachable — Phase 7 §10 pre-flight helper.
//
// Returns a simple boolean derived from `GET /api/system/status`. We treat
// the supervisor as "reachable" iff every auto-mode dep in the response is
// either healthy OR fell back to external for non-supervisor reasons. The
// system-status endpoint already aggregates this on the backend; the hook
// just unwraps it for the wizard / settings page.
//
// During the loading window we return `true` (assume-reachable) so the
// wizard doesn't flash a misleading warning before the first request
// returns; the caller can observe `isLoading` separately if they want a
// stricter behaviour.
// -----------------------------------------------------------------------------

export interface SupervisorReachability {
  reachable: boolean;
  isLoading: boolean;
  error: Error | null;
}

export function useSupervisorReachable(): SupervisorReachability {
  const query = useQuery({
    queryKey: ["system", "status"],
    queryFn: getSystemStatus,
    retry: false,
    // 15 s stale window — long enough to dedupe wizard step transitions,
    // short enough that retoggling settings sees a fresh status.
    staleTime: 15_000,
  });

  if (query.isLoading) {
    return { reachable: true, isLoading: true, error: null };
  }
  if (query.error) {
    return {
      reachable: false,
      isLoading: false,
      error: query.error as Error,
    };
  }

  const data = query.data;
  if (!data) {
    return { reachable: false, isLoading: false, error: null };
  }

  // Reachable iff at least one auto-mode dep is healthy OR no auto-mode
  // dep reports a supervisor-related reason. We approximate by checking
  // that no dep's reason mentions "supervisor".
  const hasSupervisorFault = data.deps.some(
    (dep) =>
      !dep.healthy &&
      dep.reason !== undefined &&
      dep.reason.toLowerCase().includes("supervisor"),
  );

  return {
    reachable: !hasSupervisorFault,
    isLoading: false,
    error: null,
  };
}
