import { useEffect, useState } from "react";

import realtimeManager, { type RealtimeStatus } from "@/lib/realtime";

/**
 * Returns the singleton manager's current connection status. Consumed by
 * `RealtimeStatusBadge` and other passive indicators that should not
 * themselves drive `connect()` (the badge can't tell whether anyone wants
 * the bus open — a subscriber must opt in).
 *
 * Status updates arrive synchronously on subscribe, so the first render
 * reflects the live value rather than a placeholder.
 *
 * Render economy:
 *   The manager only invokes status listeners when the status string
 *   actually changes (see `RealtimeManager.setStatus`'s no-op short-circuit
 *   on identical values). React's `useState` setter further bails on
 *   `Object.is`-equal values, so this hook never schedules a re-render for
 *   incoming events — only for `closed`/`connecting`/`open`/`reconnecting`
 *   transitions.
 */
export function useRealtimeStatus(): RealtimeStatus {
  const [status, setStatus] = useState<RealtimeStatus>(() =>
    realtimeManager.getStatus(),
  );

  useEffect(() => {
    return realtimeManager.onStatusChange(setStatus);
  }, []);

  return status;
}
