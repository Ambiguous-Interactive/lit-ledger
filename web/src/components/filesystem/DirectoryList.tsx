import { useEffect, useRef } from "react";
import { AlertCircle, Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { FSEntry } from "@/lib/fs-api";

import { EntryRow } from "./EntryRow";
import { sortEntries } from "./utils";

interface DirectoryListProps {
  entries: FSEntry[] | undefined;
  loading: boolean;
  error: Error | null;
  onRetry: () => void;
  focusedIndex: number;
  selectedPath: string | null;
  onFocusIndex: (index: number) => void;
  onActivate: (entry: FSEntry) => void;
  showHidden: boolean;
  onShowHidden?: () => void;
}

export function DirectoryList({
  entries,
  loading,
  error,
  onRetry,
  focusedIndex,
  selectedPath,
  onFocusIndex,
  onActivate,
  showHidden,
  onShowHidden,
}: DirectoryListProps) {
  const listRef = useRef<HTMLUListElement>(null);
  const sorted = entries ? sortEntries(entries) : [];

  useEffect(() => {
    if (focusedIndex < 0) return;
    const rows =
      listRef.current?.querySelectorAll<HTMLElement>('[role="option"]');
    rows?.[focusedIndex]?.focus();
  }, [focusedIndex]);

  if (loading) {
    return (
      <div className="flex flex-col gap-2 p-3" aria-busy="true">
        {Array.from({ length: 6 }).map((_, i) => (
          <Skeleton key={i} className="h-9 w-full rounded-md" />
        ))}
      </div>
    );
  }

  if (error) {
    return (
      <div
        role="alert"
        className="m-3 flex flex-col items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive"
      >
        <div className="flex items-center gap-2">
          <AlertCircle className="h-4 w-4" />
          <span className="font-medium">Could not load this directory</span>
        </div>
        <p className="text-xs text-destructive/80">{error.message}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={onRetry}
          className="mt-1"
        >
          <Loader2 className="h-3.5 w-3.5" />
          Retry
        </Button>
      </div>
    );
  }

  if (!entries || entries.length === 0) {
    return (
      <div className="m-3 flex flex-col items-center justify-center gap-2 rounded-md border border-dashed border-border p-8 text-sm text-muted-foreground">
        <p>This directory is empty</p>
        {!showHidden && onShowHidden && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={onShowHidden}
          >
            Try showing hidden entries
          </Button>
        )}
      </div>
    );
  }

  return (
    <ul
      ref={listRef}
      role="listbox"
      aria-label="Directory contents"
      className="flex flex-1 flex-col gap-0.5 overflow-y-auto p-2"
    >
      {sorted.map((entry, i) => (
        <li key={entry.path}>
          <EntryRow
            entry={entry}
            focused={i === focusedIndex}
            selected={entry.path === selectedPath}
            onFocus={() => onFocusIndex(i)}
            onActivate={() => onActivate(entry)}
          />
        </li>
      ))}
    </ul>
  );
}
