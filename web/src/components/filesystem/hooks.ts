import { useCallback, useMemo, useState } from "react";

import type { BrowseResponse, FSEntry, RootEntry } from "@/lib/fs-api";

import { matchesExtension, validatePurpose, type PurposeHint } from "./utils";

// ---------------------------------------------------------------------------
// useBrowserPathState
// ---------------------------------------------------------------------------
//
// Manages the mutually-dependent `path` / focus / selection / dialog UI state
// inside DirectoryBrowser. Keeping it here (instead of as a pile of top-level
// useState + derived-state comparisons in the component body) shrinks the
// component, documents the invariants, and preserves the existing pattern of
// using setState-during-render instead of setState-in-useEffect (which ESLint
// flags).

export interface BrowserPathState {
  path: string;
  showHidden: boolean;
  focusedIndex: number;
  selectedEntry: FSEntry | null;
  newFolderOpen: boolean;
  showPathEditor: boolean;
  pathEditorValue: string;
  setPath: React.Dispatch<React.SetStateAction<string>>;
  setShowHidden: React.Dispatch<React.SetStateAction<boolean>>;
  setFocusedIndex: React.Dispatch<React.SetStateAction<number>>;
  setSelectedEntry: React.Dispatch<React.SetStateAction<FSEntry | null>>;
  setNewFolderOpen: React.Dispatch<React.SetStateAction<boolean>>;
  setShowPathEditor: React.Dispatch<React.SetStateAction<boolean>>;
  setPathEditorValue: React.Dispatch<React.SetStateAction<string>>;
}

export function useBrowserPathState(args: {
  open: boolean;
  initialPath: string | undefined;
  roots: RootEntry[] | undefined;
}): BrowserPathState {
  const { open, initialPath, roots } = args;

  const [path, setPath] = useState<string>(initialPath ?? "");
  const [showHidden, setShowHidden] = useState(false);
  const [focusedIndex, setFocusedIndex] = useState(-1);
  const [selectedEntry, setSelectedEntry] = useState<FSEntry | null>(null);
  const [newFolderOpen, setNewFolderOpen] = useState(false);
  const [showPathEditor, setShowPathEditor] = useState(false);
  const [pathEditorValue, setPathEditorValue] = useState("");

  // Sync to `open` flipping: derived-state pattern avoids setState-in-effect
  // and the matching ESLint warning.
  const [prevOpen, setPrevOpen] = useState(open);
  if (prevOpen !== open) {
    setPrevOpen(open);
    if (open) {
      if (initialPath) {
        setPath(initialPath);
      } else if (roots && roots.length > 0) {
        setPath(roots[0].path);
      }
    } else {
      setFocusedIndex(-1);
      setSelectedEntry(null);
      setNewFolderOpen(false);
      setShowPathEditor(false);
    }
  }

  // Seed the path when roots resolve while already open.
  if (open && !path && !initialPath && roots && roots.length > 0) {
    setPath(roots[0].path);
  }

  // Reset focus/selection whenever the path itself changes.
  const [prevPath, setPrevPath] = useState(path);
  if (prevPath !== path) {
    setPrevPath(path);
    setFocusedIndex(-1);
    setSelectedEntry(null);
  }

  return {
    path,
    showHidden,
    focusedIndex,
    selectedEntry,
    newFolderOpen,
    showPathEditor,
    pathEditorValue,
    setPath,
    setShowHidden,
    setFocusedIndex,
    setSelectedEntry,
    setNewFolderOpen,
    setShowPathEditor,
    setPathEditorValue,
  };
}

// ---------------------------------------------------------------------------
// useSelectGate
// ---------------------------------------------------------------------------
//
// Encapsulates the (mode + purpose + stat) decision of whether the "Select"
// button in DirectoryBrowser should be enabled, and what value it will emit.
// Extracted so DirectoryBrowser stays focused on rendering + keyboard glue.

export interface SelectGateArgs {
  mode: "directory" | "file";
  path: string;
  purposeHint: PurposeHint;
  fileExtensions: readonly string[] | undefined;
  selectedEntry: FSEntry | null;
  stat: FSEntry | undefined;
  browse: BrowseResponse | undefined;
}

export interface SelectGateResult {
  enabled: boolean;
  value: string;
}

export function useSelectGate({
  mode,
  path,
  purposeHint,
  fileExtensions,
  selectedEntry,
  stat,
  browse,
}: SelectGateArgs): SelectGateResult {
  return useMemo<SelectGateResult>(() => {
    if (mode === "file") {
      if (!selectedEntry || selectedEntry.isDir) {
        return { enabled: false, value: "" };
      }
      if (!matchesExtension(selectedEntry.name, fileExtensions)) {
        return { enabled: false, value: "" };
      }
      return { enabled: true, value: selectedEntry.path };
    }
    if (!path) return { enabled: false, value: "" };
    if (purposeHint === "any") {
      // When no stat is required, fall back to the browse response as proof
      // the path is a readable directory.
      const resolvedDir = stat?.isDir ?? Boolean(browse);
      return { enabled: resolvedDir, value: path };
    }
    if (!stat) return { enabled: false, value: path };
    const { ok } = validatePurpose(stat, purposeHint);
    return { enabled: ok, value: path };
  }, [mode, path, purposeHint, fileExtensions, selectedEntry, stat, browse]);
}

// ---------------------------------------------------------------------------
// useBrowserKeyboard
// ---------------------------------------------------------------------------
//
// The keyboard handler for the DirectoryBrowser dialog. Keeping it in its own
// hook means DirectoryBrowser's render body is legible, and the behavior can
// be tested in isolation via small wrappers if needed.

export interface BrowserKeyboardArgs {
  entries: FSEntry[];
  focusedIndex: number;
  path: string;
  setFocusedIndex: (updater: (prev: number) => number) => void;
  setPathEditorValue: (value: string) => void;
  setShowPathEditor: (value: boolean) => void;
  focusPathEditor: () => void;
  onEntryActivate: (entry: FSEntry) => void;
  goUp: () => void;
}

export function useBrowserKeyboard({
  entries,
  focusedIndex,
  path,
  setFocusedIndex,
  setPathEditorValue,
  setShowPathEditor,
  focusPathEditor,
  onEntryActivate,
  goUp,
}: BrowserKeyboardArgs): (e: React.KeyboardEvent) => void {
  return useCallback(
    (e: React.KeyboardEvent) => {
      const target = e.target as HTMLElement;
      const activeTag = target.tagName;
      const isTypingInField =
        activeTag === "INPUT" ||
        activeTag === "TEXTAREA" ||
        target.isContentEditable;

      // Ctrl/Cmd+L is the dedicated "edit path" affordance. When the user is
      // already typing in a field (notably the path editor itself) we must
      // NOT reset the value or fight their input, so let the event pass
      // through untouched.
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "l") {
        if (isTypingInField) return;
        e.preventDefault();
        setPathEditorValue(path);
        setShowPathEditor(true);
        focusPathEditor();
        return;
      }

      // All remaining shortcuts only make sense when focus is on the dialog
      // body, not inside a text field.
      if (isTypingInField) return;

      if (e.key === "ArrowDown") {
        e.preventDefault();
        setFocusedIndex((i) => Math.min(entries.length - 1, i + 1));
        return;
      }
      if (e.key === "ArrowUp") {
        // Alt+ArrowUp mirrors the "go up one directory" behavior that native
        // file browsers offer in addition to Backspace.
        if (e.altKey) {
          e.preventDefault();
          goUp();
          return;
        }
        e.preventDefault();
        setFocusedIndex((i) => Math.max(0, i - 1));
        return;
      }
      if (e.key === "Enter") {
        const entry = entries[focusedIndex];
        if (entry) {
          e.preventDefault();
          onEntryActivate(entry);
        }
        return;
      }
      if (e.key === "Backspace") {
        e.preventDefault();
        goUp();
      }
    },
    [
      entries,
      focusedIndex,
      path,
      setFocusedIndex,
      setPathEditorValue,
      setShowPathEditor,
      focusPathEditor,
      onEntryActivate,
      goUp,
    ],
  );
}
