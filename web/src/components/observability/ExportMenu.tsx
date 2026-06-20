/**
 * ExportMenu — small "Export ▾" dropdown for the observability panels.
 *
 * The menu offers exactly three actions:
 *   1. Download JSON
 *   2. Download CSV
 *   3. Copy as text
 *
 * The shared dropdown primitive owns menu focus restoration, outside-click
 * dismissal, and keyboard navigation; this component only wires the
 * observability export actions.
 *
 * Each panel passes the action handlers in directly (no per-call API
 * coupling here) so the same menu surfaces under LogsPanel / EventTail
 * / future panels with whatever filter context that panel already owns.
 */
import { useEffect, useState } from "react";
import { ChevronDown, Download } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

export interface ExportMenuProps {
  /** Hidden label for screen readers when the trigger has only an icon. */
  label?: string;
  /**
   * Optional tooltip rendered on the trigger (HTML title). Used by
   * EventTailPanel to clarify that exports come from the ring buffer
   * (snapshot) rather than the live tail.
   */
  tooltip?: string;
  /** Async download as JSON; resolves once the browser save dialog opens. */
  onDownloadJSON: () => Promise<void> | void;
  /** Async download as CSV. */
  onDownloadCSV: () => Promise<void> | void;
  /** Async copy as plain text to the clipboard. */
  onCopyAsText: () => Promise<void> | void;
}

export function ExportMenu({
  label = "Export",
  tooltip,
  onDownloadJSON,
  onDownloadCSV,
  onCopyAsText,
}: ExportMenuProps) {
  const [feedback, setFeedback] = useState<string | null>(null);

  // Auto-clear the inline feedback ("Copied!" / "Failed") after 2 s so
  // it doesn't accumulate stale state on re-open.
  useEffect(() => {
    if (!feedback) return;
    const handle = window.setTimeout(() => setFeedback(null), 2000);
    return () => window.clearTimeout(handle);
  }, [feedback]);

  async function handleAction(
    actionName: string,
    fn: () => Promise<void> | void,
    successMessage?: string,
  ) {
    try {
      await fn();
      if (successMessage) setFeedback(successMessage);
    } catch (err) {
      const reason = err instanceof Error ? err.message : "Failed";
      setFeedback(`${actionName} failed: ${reason}`);
    }
  }

  return (
    <div className="inline-flex items-center">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="outline"
            size="sm"
            title={tooltip}
            data-testid="observability-export-trigger"
          >
            <Download aria-hidden="true" />
            <span>{label}</span>
            <ChevronDown aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          aria-label={label}
          data-testid="observability-export-menu"
        >
          <DropdownMenuItem
            onSelect={() => void handleAction("Download JSON", onDownloadJSON)}
            data-testid="observability-export-download-json"
          >
            Download JSON
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => void handleAction("Download CSV", onDownloadCSV)}
            data-testid="observability-export-download-csv"
          >
            Download CSV
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() =>
              void handleAction("Copy as text", onCopyAsText, "Copied!")
            }
            data-testid="observability-export-copy-text"
          >
            Copy as text
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {feedback && (
        <span
          role="status"
          className="ml-2 text-xs text-muted-foreground"
          data-testid="observability-export-feedback"
        >
          {feedback}
        </span>
      )}
    </div>
  );
}
