import { AlertCircle, Loader2 } from "lucide-react";

import { cn } from "@/lib/utils";
import type { RootEntry } from "@/lib/fs-api";

interface DirectoryTreeProps {
  roots: RootEntry[] | undefined;
  loading: boolean;
  error: Error | null;
  currentPath: string;
  onSelectRoot: (path: string) => void;
  className?: string;
}

export function DirectoryTree({
  roots,
  loading,
  error,
  currentPath,
  onSelectRoot,
  className,
}: DirectoryTreeProps) {
  return (
    <aside
      className={cn(
        "flex w-48 flex-col border-r border-border bg-muted/10 p-3",
        className,
      )}
      aria-label="Filesystem roots"
    >
      <h3 className="mb-2 px-2 text-[0.65rem] font-semibold uppercase tracking-wider text-muted-foreground">
        Roots
      </h3>
      {loading && (
        <div className="flex items-center gap-2 px-2 py-1 text-xs text-muted-foreground">
          <Loader2 className="h-3.5 w-3.5 animate-spin" />
          Loading…
        </div>
      )}
      {error && (
        <div
          role="alert"
          className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-2 py-1 text-xs text-destructive"
        >
          <AlertCircle className="h-3.5 w-3.5" />
          <span>Failed to load roots</span>
        </div>
      )}
      <ul className="flex flex-col gap-0.5" role="list">
        {roots?.map((root, index) => {
          const active =
            currentPath === root.path ||
            currentPath.startsWith(
              root.path.endsWith("/") ? root.path : `${root.path}/`,
            );
          return (
            <li key={root.path}>
              <button
                type="button"
                onClick={() => onSelectRoot(root.path)}
                className={cn(
                  "w-full truncate rounded-md px-2 py-1.5 text-left text-sm transition-colors",
                  "hover:bg-accent hover:text-accent-foreground focus:outline-none focus:ring-2 focus:ring-primary",
                  active && "bg-accent text-accent-foreground",
                )}
                title={root.path}
                // Use the index-based testid so callers can target roots
                // whose `label` contains CSS-selector-hostile characters
                // like "$" or "/". We also expose the raw path via
                // `data-root-path` for assertions that prefer semantic keys.
                data-testid={`fs-root-${index}`}
                data-root-path={root.path}
              >
                <span className="block truncate font-medium">{root.label}</span>
                <span className="block truncate font-mono text-[0.7rem] text-muted-foreground">
                  {root.path}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </aside>
  );
}
