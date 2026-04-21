import { cn } from "@/lib/utils";

import { humanizeHint } from "./utils";

interface HintBadgeProps {
  hint: string;
  className?: string;
}

const HINT_META: Record<string, { label: string; tone: string }> = {
  calibre_library: {
    label: "Calibre",
    tone: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
  },
  book_format: {
    label: "Book",
    tone: "bg-sky-500/15 text-sky-300 border-sky-500/30",
  },
  archive: {
    label: "Archive",
    tone: "bg-amber-500/15 text-amber-300 border-amber-500/30",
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
