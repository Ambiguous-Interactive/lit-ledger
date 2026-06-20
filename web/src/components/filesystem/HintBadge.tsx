import { cn } from "@/lib/utils";

import { humanizeHint } from "./utils";

interface HintBadgeProps {
  hint: string;
  className?: string;
}

const HINT_META: Record<string, { label: string; tone: string }> = {
  calibre_library: {
    label: "Calibre",
    tone: "bg-success-bg text-foreground border-success/30",
  },
  book_format: {
    label: "Book",
    tone: "bg-info-bg text-foreground border-info/30",
  },
  archive: {
    label: "Archive",
    tone: "bg-warning-bg text-foreground border-warning/40",
  },
};

export function HintBadge({ hint, className }: HintBadgeProps) {
  const meta = HINT_META[hint] ?? {
    label: humanizeHint(hint),
    tone: "bg-muted text-muted-foreground border-border",
  };
  return (
    <span
      data-hint={hint}
      className={cn(
        "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[0.65rem] font-medium",
        meta.tone,
        className,
      )}
    >
      {meta.label}
    </span>
  );
}
