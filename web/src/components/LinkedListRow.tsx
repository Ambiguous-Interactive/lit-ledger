import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { cn } from "@/lib/utils";

export interface LinkedListRowProps {
  /** Route target — the row renders as a `<Link to={to}>`. */
  to: string;
  /** Primary label (e.g. book title). */
  primary: ReactNode;
  /** Optional secondary label rendered below the primary. */
  secondary?: ReactNode;
  /** Optional right-aligned content (timestamps, dates). */
  trailing?: ReactNode;
  /**
   * Optional badge cluster rendered under the primary/secondary text.
   * Pass already-rendered Badge / SourceBadge / MediaTypeBadge children.
   */
  badges?: ReactNode;
  className?: string;
  "data-testid"?: string;
}

/**
 * LinkedListRow is the shared clickable-row primitive for Dashboard
 * shelves, Recently Added, Recent Loans, and BookDetail's active-loan
 * list. It owns the hover + focus visuals so every list-row click
 * target behaves consistently across pages.
 */
export function LinkedListRow({
  to,
  primary,
  secondary,
  trailing,
  badges,
  className,
  "data-testid": testId = "linked-list-row",
}: LinkedListRowProps) {
  const renderedSecondary = normalizeRenderableSlot(secondary);
  const renderedBadges = normalizeRenderableSlot(badges);
  const renderedTrailing = normalizeRenderableSlot(trailing);

  return (
    <Link
      to={to}
      data-testid={testId}
      className={cn(
        "block rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2",
        className,
      )}
    >
      <div className="flex items-start justify-between gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
        <div className="min-w-0 flex-1">
          {/* `<div>` rather than `<p>` so callers may pass arbitrary
              inline/block badge clusters via `primary` without triggering
              invalid HTML nesting (Badge renders a `<div>`). */}
          <div className="truncate font-medium leading-snug">{primary}</div>
          {renderedSecondary !== null && (
            <div
              data-linked-list-row-secondary="true"
              className="truncate text-sm text-muted-foreground"
            >
              {renderedSecondary}
            </div>
          )}
          {renderedBadges !== null && (
            <div
              data-linked-list-row-badges="true"
              className="mt-1 flex flex-wrap items-center gap-1"
            >
              {renderedBadges}
            </div>
          )}
        </div>
        {renderedTrailing !== null && (
          <div
            data-linked-list-row-trailing="true"
            className="shrink-0 text-xs text-muted-foreground"
          >
            {renderedTrailing}
          </div>
        )}
      </div>
    </Link>
  );
}

export default LinkedListRow;
