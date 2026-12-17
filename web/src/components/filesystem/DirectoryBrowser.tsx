import { useCallback, useRef } from "react";
import { ArrowUp } from "lucide-react";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useFSBrowse, useFSRoots, useFSStat, type FSEntry } from "@/lib/fs-api";

import { Breadcrumbs } from "./Breadcrumbs";
import { BrowserFooter } from "./BrowserFooter";
import { DirectoryList } from "./DirectoryList";
import { DirectoryTree } from "./DirectoryTree";
import { NewFolderInline } from "./NewFolderInline";
import {
  useBrowserKeyboard,
  useBrowserPathState,
  useSelectGate,
} from "./hooks";
import { type PurposeHint } from "./utils";

export interface DirectoryBrowserProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialPath?: string;
  onSelect: (path: string) => void;
  purposeHint?: PurposeHint;
  title?: string;
  description?: string;
  mode?: "directory" | "file";
  fileExtensions?: string[];
}

export function DirectoryBrowser({
  open,
  onOpenChange,
  initialPath,
  onSelect,
  purposeHint = "any",
  title = "Select a directory",
  description,
  mode = "directory",
  fileExtensions,
}: DirectoryBrowserProps) {
  const rootsQuery = useFSRoots();
  const roots = rootsQuery.data;

  const state = useBrowserPathState({ open, initialPath, roots });
  const pathEditorRef = useRef<HTMLInputElement>(null);

  const browseQuery = useFSBrowse(state.path, state.showHidden);
  const statQuery = useFSStat(state.path, {
    enabled: open && Boolean(state.path) && purposeHint !== "any",
  });

  const navigate = useCallback(
    (next: string) => {
      state.setPath(next);
    },
    [state],
  );

  const onEntryActivate = useCallback(
    (entry: FSEntry) => {
      if (entry.isDir) {
        navigate(entry.path);
      } else if (mode === "file") {
        state.setSelectedEntry(entry);
      }
    },
    [navigate, mode, state],
  );

  const goUp = useCallback(() => {
    const parent = browseQuery.data?.parent;
    if (parent) navigate(parent);
  }, [browseQuery.data?.parent, navigate]);

  const focusPathEditor = useCallback(() => {
    requestAnimationFrame(() => pathEditorRef.current?.focus());
  }, []);

  const onKeyDown = useBrowserKeyboard({
    entries: browseQuery.data?.entries ?? [],
    focusedIndex: state.focusedIndex,
    path: state.path,
    setFocusedIndex: state.setFocusedIndex,
    setPathEditorValue: state.setPathEditorValue,
    setShowPathEditor: state.setShowPathEditor,
    focusPathEditor,
    onEntryActivate,
    goUp,
  });

  const selectState = useSelectGate({
    mode,
    path: state.path,
    purposeHint,
    fileExtensions,
    selectedEntry: state.selectedEntry,
    stat: statQuery.data,
    browse: browseQuery.data,
  });

  const onConfirm = () => {
    if (!selectState.enabled || !selectState.value) return;
    onSelect(selectState.value);
    onOpenChange(false);
  };

  const truncated = browseQuery.data?.truncated === true;
  const rootLabel = browseQuery.data?.rootLabel;
  const renderedDescription =
    description !== undefined && description.trim().length > 0
      ? description
      : null;

  // "New folder" is only safe when we have a resolved directory that stat
  // confirms is writable. If stat hasn't run (purposeHint="any") we defer to
  // the presence of a browse response — the backend still enforces
  // permissions on mkdir, so the worst case is a surfaced error.
  const statWritable = statQuery.data?.writable;
  const newFolderDisabled = !browseQuery.data || statWritable === false;
  const newFolderLabel = statWritable === false ? "Not writable" : undefined;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onKeyDown={onKeyDown}
        className="flex h-[32rem] w-full max-w-3xl flex-col overflow-hidden p-0 sm:h-[36rem]"
      >
        <DialogHeader className="border-b border-border p-4">
          <DialogTitle>{title}</DialogTitle>
          {renderedDescription !== null && (
            <DialogDescription>{renderedDescription}</DialogDescription>
          )}
        </DialogHeader>

        <div className="flex min-h-0 flex-1 overflow-hidden">
          <DirectoryTree
            roots={roots}
            loading={rootsQuery.isLoading}
            error={rootsQuery.error as Error | null}
            currentPath={state.path}
            onSelectRoot={navigate}
            onRetry={() => rootsQuery.refetch()}
            className="hidden sm:flex"
          />

          <section className="flex min-w-0 flex-1 flex-col">
            <div className="flex items-center gap-2 border-b border-border bg-muted/5 p-2">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={goUp}
                disabled={!browseQuery.data?.parent}
                aria-label="Go up one directory"
                title="Go up (Backspace or Alt+ArrowUp)"
                data-testid="fs-go-up"
              >
                <ArrowUp className="h-3.5 w-3.5" />
              </Button>
              {state.showPathEditor ? (
                <Input
                  ref={pathEditorRef}
                  value={state.pathEditorValue}
                  onChange={(e) => state.setPathEditorValue(e.target.value)}
                  onBlur={() => state.setShowPathEditor(false)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      navigate(state.pathEditorValue);
                      state.setShowPathEditor(false);
                    } else if (e.key === "Escape") {
                      e.preventDefault();
                      state.setShowPathEditor(false);
                    }
                  }}
                  className="h-8 font-mono text-xs"
                  aria-label="Path"
                  data-testid="fs-path-editor"
                />
              ) : (
                <Breadcrumbs
                  path={state.path}
                  rootLabel={rootLabel}
                  onNavigate={navigate}
                  className="min-w-0 flex-1"
                />
              )}
            </div>

            {truncated && (
              <Banner
                tone="warning"
                className="rounded-none border-x-0 border-t-0 px-3 py-1.5 text-xs"
                title="Listing truncated for this directory; refine your path to see more."
              />
            )}

            <div className="flex min-h-0 flex-1 flex-col">
              <DirectoryList
                entries={browseQuery.data?.entries}
                loading={browseQuery.isLoading}
                error={browseQuery.error as Error | null}
                onRetry={() => browseQuery.refetch()}
                focusedIndex={state.focusedIndex}
                selectedPath={state.selectedEntry?.path ?? null}
                onFocusIndex={state.setFocusedIndex}
                onActivate={onEntryActivate}
                showHidden={state.showHidden}
                onShowHidden={() => state.setShowHidden(true)}
              />
            </div>

            {state.newFolderOpen && (
              <div className="border-t border-border p-2">
                <NewFolderInline
                  parent={state.path}
                  onCreated={() => {
                    state.setNewFolderOpen(false);
                    void browseQuery.refetch();
                  }}
                  onCancel={() => state.setNewFolderOpen(false)}
                />
              </div>
            )}
          </section>
        </div>

        <BrowserFooter
          showHidden={state.showHidden}
          onShowHiddenChange={(v) => state.setShowHidden(v)}
          onNewFolderToggle={() => state.setNewFolderOpen((v) => !v)}
          newFolderDisabled={newFolderDisabled}
          newFolderLabel={newFolderLabel}
          onCancel={() => onOpenChange(false)}
          onConfirm={onConfirm}
          selectEnabled={selectState.enabled}
        />
      </DialogContent>
    </Dialog>
  );
}
