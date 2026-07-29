import { Link } from "react-router-dom";
import type { LucideIcon } from "lucide-react";

import {
  Button,
  buttonVariants,
  type ButtonProps,
} from "@/components/ui/button";
import { cn } from "@/lib/utils";

type EmptyStateActionBase = {
  label: string;
  icon?: LucideIcon;
  variant?: ButtonProps["variant"];
};

type EmptyStateLinkAction = EmptyStateActionBase & {
  // Internal-only route: enforced via `/`-prefix to prevent passing external
  // URLs to <Link>, which would silently no-op for navigation.
  to: `/${string}`;
  onClick?: never;
};

type EmptyStateCommandAction = EmptyStateActionBase & {
  onClick: () => void;
  to?: never;
};

export interface EmptyStateProps {
  icon: LucideIcon;
  title: string;
  description?: string;
  action?: EmptyStateLinkAction | EmptyStateCommandAction;
  compact?: boolean;
}

function isLinkAction(
  action: EmptyStateProps["action"],
): action is EmptyStateLinkAction {
  return typeof action?.to === "string";
}

function EmptyState({
  icon: Icon,
  title,
  description,
  action,
  compact = false,
}: EmptyStateProps) {
  const actionClassName = compact ? undefined : "mt-4";

  return (
    <div
      role="status"
      data-empty-state="true"
      data-compact={compact ? "true" : "false"}
      className={cn(
        "flex items-center justify-center text-center",
        // Compact lays icon/title/description/action on one row. It must wrap:
        // a long dynamic title (a search query echoed back) plus an action
        // otherwise overflows its container at mobile widths.
        compact ? "flex-row flex-wrap gap-3 py-4" : "flex-col py-8",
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
      {isLinkAction(action) ? (
        <Link
          to={action.to}
          className={buttonVariants({
            variant: action.variant,
            className: actionClassName,
          })}
        >
          {action.icon ? <action.icon /> : null}
          {action.label}
        </Link>
      ) : action ? (
        <Button
          type="button"
          variant={action.variant}
          className={actionClassName}
          onClick={action.onClick}
        >
          {action.icon ? <action.icon /> : null}
          {action.label}
        </Button>
      ) : null}
    </div>
  );
}

export default EmptyState;
