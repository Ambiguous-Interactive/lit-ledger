import { forwardRef } from "react";
import { File, Folder, Link2 } from "lucide-react";

import { cn } from "@/lib/utils";
import type { FSEntry } from "@/lib/fs-api";

import { HintBadge } from "./HintBadge";
import { formatRelativeModTime, formatSize } from "./utils";

interface EntryRowProps {
  entry: FSEntry;
  focused: boolean;
  selected: boolean;
  onFocus: () => void;
  onActivate: () => void;
}

export const EntryRow = forwardRef<HTMLButtonElement, EntryRowProps>(
  function EntryRow({ entry, focused, selected, onFocus, onActivate }, ref) {
    const Icon = entry.isSymlink ? Link2 : entry.isDir ? Folder : File;
    const rowLabel = entry.isSymlink
      ? "symlink"
      : entry.isDir
        ? "directory"
        : "file";

    // Redacted symlink targets come back as "" — do not render the arrow.
    const showSymlinkTarget = entry.isSymlink && Boolean(entry.symlinkTarget);

    return (
      <button
        ref={ref}
        type="button"
        role="option"
        aria-selected={selected}
        data-testid={`fs-entry-${entry.name}`}
        data-focused={focused ? "true" : undefined}
        onClick={onActivate}
        onFocus={onFocus}
        tabIndex={focused ? 0 : -1}
        className={cn(
          "group flex w-full items-center gap-3 rounded-md px-3 py-2 text-left text-sm transition-colors",
          "hover:bg-accent hover:text-accent-foreground focus:outline-none",
          focused && "bg-accent/60 text-accent-foreground",
          selected && "ring-1 ring-primary",
        )}
      >
        <Icon
          aria-hidden="true"
          className={cn(
            "h-4 w-4 shrink-0",
            entry.isDir
              ? "text-amber-400"
              : entry.isSymlink
                ? "text-sky-400"
                : "text-muted-foreground",
          )}
        />
        <span className="min-w-0 flex-1 truncate">
          <span className="truncate">{entry.name}</span>
          {showSymlinkTarget && (
            <span className="ml-1 text-xs text-muted-foreground">
              → {entry.symlinkTarget}
            </span>
          )}
          <span className="sr-only"> ({rowLabel})</span>
        </span>
        {entry.hints?.map((hint) => (
          <HintBadge key={hint} hint={hint} />
        ))}
        {!entry.isDir && (
          <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
            {formatSize(entry.size)}
          </span>
        )}
        <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">
          {formatRelativeModTime(entry.modTime)}
        </span>
      </button>
    );
  },
);
