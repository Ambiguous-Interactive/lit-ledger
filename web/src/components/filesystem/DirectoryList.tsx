import { useEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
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
      <div className="m-3">
        <DataErrorState
          message="Couldn't load this directory."
          onRetry={onRetry}
        />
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
