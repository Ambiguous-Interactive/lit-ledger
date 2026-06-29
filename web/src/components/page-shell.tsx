import type { ReactNode } from "react";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { cn } from "@/lib/utils";

interface PageShellProps {
  kind: string;
  title: string;
  titleTestId?: string;
  eyebrow?: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  contentClassName?: string;
  "data-testid"?: string;
}

export function PageShell({
  kind,
  title,
  titleTestId,
  eyebrow,
  description,
  actions,
  children,
  className,
  contentClassName,
  "data-testid": testId,
}: PageShellProps) {
  const renderedEyebrow = normalizeRenderableSlot(eyebrow);
  const renderedDescription = normalizeRenderableSlot(description);
  const renderedActions = normalizeRenderableSlot(actions);

  return (
    <div
      data-testid={testId}
      data-page-shell={kind}
      className={cn("space-y-6", className)}
    >
      <header
        data-page-header={kind}
        className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between"
      >
        <div className="min-w-0 space-y-2">
          {renderedEyebrow !== null ? (
            <div className="ll-eyebrow">{renderedEyebrow}</div>
          ) : null}
          <div className="space-y-1.5">
            <h1
              className="ll-serif text-4xl font-medium leading-tight text-foreground"
              data-testid={titleTestId}
            >
              {title}
            </h1>
            {renderedDescription !== null ? (
              <div className="max-w-3xl text-muted-foreground">
                {renderedDescription}
              </div>
            ) : null}
          </div>
        </div>
        {renderedActions !== null ? (
          <div
            data-page-actions="true"
            className="flex shrink-0 flex-wrap items-center gap-2"
          >
            {renderedActions}
          </div>
        ) : null}
      </header>
      <div className={cn("space-y-6", contentClassName)}>{children}</div>
    </div>
  );
}

export default PageShell;
