import { Pill, type PillProps } from "@/components/ui/pill";

interface ReadingStatusBadgeProps {
  status: string | null; // null means no status set
  onStatusChange: (status: string) => void;
  onClear?: () => void;
  compact?: boolean;
}

const STATUS_CONFIG: Record<
  string,
  { label: string; tone: NonNullable<PillProps["tone"]> }
> = {
  want_to_read: { label: "Want to Read", tone: "info" },
  reading: { label: "Reading", tone: "ok" },
  read: { label: "Read", tone: "accent" },
  abandoned: { label: "Abandoned", tone: "neutral" },
};

const ALL_STATUSES = ["want_to_read", "reading", "read", "abandoned"] as const;

export function ReadingStatusBadge({
  status,
  onStatusChange,
  onClear,
  compact = false,
}: ReadingStatusBadgeProps) {
  if (compact && status) {
    const config = STATUS_CONFIG[status] ?? { label: status, tone: "neutral" };
    return <Pill tone={config.tone}>{config.label}</Pill>;
  }

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {ALL_STATUSES.map((s) => {
        const config = STATUS_CONFIG[s];
        const isActive = status === s;
        return (
          <button
            key={s}
            type="button"
            onClick={() => onStatusChange(s)}
            className={`rounded-full px-3 py-1 text-xs font-semibold transition-colors ${
              isActive
                ? "bg-accent text-foreground ring-2 ring-primary ring-offset-1 ring-offset-background"
                : "bg-muted text-muted-foreground hover:bg-hover hover:text-foreground"
            }`}
          >
            {config.label}
          </button>
        );
      })}
      {status && onClear && (
        <button
          type="button"
          onClick={onClear}
          className="text-xs text-muted-foreground hover:text-foreground"
        >
          Clear
        </button>
      )}
    </div>
  );
}
