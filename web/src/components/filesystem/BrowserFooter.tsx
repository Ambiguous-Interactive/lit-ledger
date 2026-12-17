import { Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { DialogFooter } from "@/components/ui/dialog";

export interface BrowserFooterProps {
  showHidden: boolean;
  onShowHiddenChange: (next: boolean) => void;
  onNewFolderToggle: () => void;
  newFolderDisabled: boolean;
  newFolderLabel: string | undefined;
  onCancel: () => void;
  onConfirm: () => void;
  selectEnabled: boolean;
}

/**
 * Dense, purely presentational footer for DirectoryBrowser. Lives in its own
 * file so DirectoryBrowser.tsx stays under the agreed 250-line target — the
 * reviewer flagged the original 339-line monolith as hard to read.
 */
export function BrowserFooter({
  showHidden,
  onShowHiddenChange,
  onNewFolderToggle,
  newFolderDisabled,
  newFolderLabel,
  onCancel,
  onConfirm,
  selectEnabled,
}: BrowserFooterProps) {
  return (
    <DialogFooter className="items-center justify-between gap-2 border-t border-border p-3">
      <div className="flex items-center gap-3">
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <Checkbox
            checked={showHidden}
            onCheckedChange={(v) => onShowHiddenChange(v === true)}
            data-testid="fs-show-hidden"
            aria-label="Show hidden files"
          />
          Show hidden
        </label>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onNewFolderToggle}
          disabled={newFolderDisabled}
          aria-label={newFolderLabel}
          title={newFolderLabel}
          data-testid="fs-new-folder-btn"
        >
          <Plus className="h-3.5 w-3.5" />
          New folder
        </Button>
      </div>
      <div className="flex items-center gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button
          type="button"
          size="sm"
          onClick={onConfirm}
          disabled={!selectEnabled}
          data-testid="fs-select-btn"
        >
          Select
        </Button>
      </div>
    </DialogFooter>
  );
}
