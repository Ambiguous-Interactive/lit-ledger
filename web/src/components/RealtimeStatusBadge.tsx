import type { ReactElement } from "react";

import { useRealtimeStatus } from "@/hooks/useRealtimeStatus";
import { cn } from "@/lib/utils";
import { Pill, type PillProps } from "@/components/ui/pill";

/**
 * Small status pill that mirrors the realtime bus connection state.
 * Uses design-system semantic tones rather than raw status colors.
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

type RealtimeTone = {
  label: string;
  tone: NonNullable<PillProps["tone"]>;
  pulse?: boolean;
};

const TONES: Record<ReturnType<typeof useRealtimeStatus>, RealtimeTone> = {
  open: {
    label: "Live",
    tone: "ok",
  },
  connecting: {
    label: "Connecting",
    tone: "warn",
    pulse: true,
  },
  reconnecting: {
    label: "Reconnecting",
    tone: "warn",
    pulse: true,
  },
  closed: {
    label: "Offline",
    tone: "error",
  },
};

export function RealtimeStatusBadge({
  className,
}: RealtimeStatusBadgeProps): ReactElement {
  const status = useRealtimeStatus();
  const tone = TONES[status];
  return (
    <Pill
      role="status"
      aria-live="polite"
      title={`Realtime status: ${tone.label}`}
      tone={tone.tone}
      size="sm"
      dot
      className={cn(
        tone.pulse && "[&>span:first-child]:animate-pulse",
        className,
      )}
    >
      {tone.label}
    </Pill>
  );
}
