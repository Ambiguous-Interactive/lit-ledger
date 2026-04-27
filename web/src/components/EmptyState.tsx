import { Link } from "react-router-dom";
import type { LucideIcon } from "lucide-react";

import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export interface EmptyStateProps {
  icon: LucideIcon;
  title: string;
  description?: string;
  // Internal-only route: enforced via `/`-prefix to prevent passing external
  // URLs to <Link>, which would silently no-op for navigation.
  action?: { label: string; to: `/${string}` };
  compact?: boolean;
}

function EmptyState({
  icon: Icon,
  title,
  description,
  action,
  compact = false,
}: EmptyStateProps) {
  return (
    <div
      role="status"
      data-empty-state="true"
      data-compact={compact ? "true" : "false"}
      className={cn(
        "flex items-center justify-center text-center",
        compact ? "flex-row gap-3 py-4" : "flex-col py-8",
      )}
    >
      <Icon
        className={cn(
          "text-muted-foreground",
          compact ? "h-6 w-6" : "mb-3 h-10 w-10",
        )}
      />
      <p className="text-sm font-semibold text-foreground">{title}</p>
      {description ? (
        <p className={cn("text-sm text-muted-foreground", !compact && "mt-1")}>
          {description}
        </p>
      ) : null}
      {action ? (
        <Link
          to={action.to}
          className={buttonVariants({
            className: compact ? undefined : "mt-4",
          })}
        >
          {action.label}
        </Link>
      ) : null}
    </div>
  );
}

export default EmptyState;
