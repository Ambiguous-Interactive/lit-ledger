/**
 * Shared layout primitive for observability panels. Hosts the title, an
 * optional description, the loading / error / empty placeholders, and
 * the body slot. Every panel renders through this so the dashboard's
 * a11y + visual story stays consistent regardless of which data source
 * a panel is driven by.
 *
 * The panels are responsible for deciding which state to surface — this
 * primitive only wires the shared shell. Splitting the responsibilities
 * keeps the per-panel files small (~100-150 lines) and lets the tests
 * exercise the data-state branches without touching the chart layer.
 */
import type { ReactNode } from "react";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import EmptyState from "@/components/EmptyState";
import DataErrorState from "@/components/DataErrorState";
import { Skeleton } from "@/components/ui/skeleton";
import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { Inbox, type LucideIcon } from "lucide-react";

export type PanelDataState = "loading" | "error" | "empty" | "ready";

export interface PanelShellProps {
  title: string;
  description?: string;
  state: PanelDataState;
  emptyMessage?: string;
  emptyIcon?: LucideIcon;
  errorMessage?: string;
  onRetry?: () => void;
  /** Body to render when `state === "ready"`. */
  children: ReactNode;
  /** Test id forwarded to the outer card. */
  testId?: string;
  /** Extra controls rendered next to the title (filters, action buttons). */
  actions?: ReactNode;
}

export function PanelShell({
  title,
  description,
  state,
  emptyMessage = "No data yet.",
  emptyIcon = Inbox,
  errorMessage,
  onRetry,
  children,
  testId,
  actions,
}: PanelShellProps) {
  const renderedActions = normalizeRenderableSlot(actions);

  return (
    <Card data-testid={testId}>
      <CardHeader className="pb-3">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="min-w-0">
            <CardTitle className="text-base">{title}</CardTitle>
            {description ? (
              <p className="mt-1 text-xs text-muted-foreground">
                {description}
              </p>
            ) : null}
          </div>
          {renderedActions !== null ? (
            <div
              data-panel-actions="true"
              className="min-w-0 sm:w-auto sm:shrink-0"
            >
              {renderedActions}
            </div>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="pt-0">
        {state === "loading" ? (
          <div
            role="status"
            aria-live="polite"
            aria-busy="true"
            className="flex flex-col gap-2"
          >
            <Skeleton className="h-4 w-1/3" />
            <Skeleton className="h-32 w-full" />
            <span className="sr-only">Loading {title}</span>
          </div>
        ) : state === "error" ? (
          <DataErrorState message={errorMessage} onRetry={onRetry} />
        ) : state === "empty" ? (
          <EmptyState
            icon={emptyIcon}
            title={emptyMessage}
            description={description}
            compact
          />
        ) : (
          children
        )}
      </CardContent>
    </Card>
  );
}
