import { Fragment } from "react";
import { ChevronRight } from "lucide-react";

import { cn } from "@/lib/utils";

import { splitCrumbs } from "./utils";

interface BreadcrumbsProps {
  path: string;
  rootLabel?: string;
  onNavigate: (path: string) => void;
  className?: string;
}

export function Breadcrumbs({
  path,
  rootLabel,
  onNavigate,
  className,
}: BreadcrumbsProps) {
  const crumbs = splitCrumbs(path, rootLabel);
  if (crumbs.length === 0) return null;
  return (
    <nav aria-label="Breadcrumbs" className={cn("flex min-w-0", className)}>
      <ol
        className="flex min-w-0 items-center gap-1 overflow-x-auto text-sm"
        role="list"
      >
        {crumbs.map((crumb, i) => {
          const isLast = i === crumbs.length - 1;
          return (
            <Fragment key={crumb.path}>
              {i > 0 && (
                <ChevronRight
                  aria-hidden="true"
                  className="h-3.5 w-3.5 shrink-0 text-muted-foreground"
                />
              )}
              <li>
                {isLast ? (
                  // The last crumb represents the current location; render as
                  // a static span with `aria-current="location"` so assistive
                  // tech doesn't advertise a no-op button.
                  <span
                    aria-current="location"
                    data-testid={`fs-crumb-current`}
                    className="truncate rounded bg-accent px-1.5 py-0.5 font-mono text-accent-foreground"
                  >
                    {crumb.label}
                  </span>
                ) : (
                  <button
                    type="button"
                    onClick={() => onNavigate(crumb.path)}
                    className={cn(
                      "truncate rounded px-1.5 py-0.5 font-mono transition-colors focus:outline-none focus:ring-2 focus:ring-primary",
                      "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
                    )}
                  >
                    {crumb.label}
                  </button>
                )}
              </li>
            </Fragment>
          );
        })}
      </ol>
    </nav>
  );
}
