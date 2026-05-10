import type { ReactElement } from "react";

import { useRealtimeStatus } from "@/hooks/useRealtimeStatus";
import { cn } from "@/lib/utils";

/**
 * Small status pill that mirrors the realtime bus connection state.
 * Green = open, amber = connecting / reconnecting, red = closed.
 *
 * The badge is purely presentational — it does NOT call `connect()`. A page
 * that wants the bus alive must subscribe via `useRealtimeInvalidate`; this
 * component only reflects the manager's state so multiple badges can exist
 * without fighting over the connection.
 */
export interface RealtimeStatusBadgeProps {
  /** Optional caller-supplied class names; merged with the defaults. */
  className?: string;
}

const TONES = {
  open: {
    label: "Live",
    dot: "bg-green-500",
    text: "text-green-700 dark:text-green-300",
    ring: "ring-green-500/20",
  },
  connecting: {
    label: "Connecting",
    dot: "bg-amber-500 animate-pulse",
    text: "text-amber-700 dark:text-amber-300",
    ring: "ring-amber-500/20",
  },
  reconnecting: {
    label: "Reconnecting",
    dot: "bg-amber-500 animate-pulse",
    text: "text-amber-700 dark:text-amber-300",
    ring: "ring-amber-500/20",
  },
  closed: {
    label: "Offline",
    dot: "bg-red-500",
    text: "text-red-700 dark:text-red-300",
    ring: "ring-red-500/20",
  },
} as const;

export function RealtimeStatusBadge({
  className,
}: RealtimeStatusBadgeProps): ReactElement {
  const status = useRealtimeStatus();
  const tone = TONES[status];
  return (
    <span
      role="status"
      aria-live="polite"
      title={`Realtime status: ${tone.label}`}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
        tone.text,
        tone.ring,
        className,
      )}
    >
      <span className={cn("h-1.5 w-1.5 rounded-full", tone.dot)} />
      {tone.label}
    </span>
  );
}
