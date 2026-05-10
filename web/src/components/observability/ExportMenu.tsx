/**
 * ExportMenu — small "Export ▾" dropdown for the observability panels.
 *
 * The menu offers exactly three actions:
 *   1. Download JSON
 *   2. Download CSV
 *   3. Copy as text
 *
 * Composition rather than a generic dropdown primitive keeps the file
 * boundary tight: the project does not yet ship a Radix menu wrapper, so
 * this implements the minimum click-out / keyboard-close behavior the
 * affordance needs without dragging in another dependency.
 *
 * Each panel passes the action handlers in directly (no per-call API
 * coupling here) so the same menu surfaces under LogsPanel / EventTail
 * / future panels with whatever filter context that panel already owns.
 */
import { useEffect, useRef, useState } from "react";
import { ChevronDown, Download } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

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
  const [open, setOpen] = useState(false);
  const [feedback, setFeedback] = useState<string | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);

  // Close on outside click + Escape.
  useEffect(() => {
    if (!open) return;
    function handleClick(event: MouseEvent) {
      if (
        containerRef.current &&
        !containerRef.current.contains(event.target as Node)
      ) {
        setOpen(false);
      }
    }
    function handleKey(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false);
    }
    window.addEventListener("mousedown", handleClick);
    window.addEventListener("keydown", handleKey);
    return () => {
      window.removeEventListener("mousedown", handleClick);
      window.removeEventListener("keydown", handleKey);
    };
  }, [open]);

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
    setOpen(false);
    try {
      await fn();
      if (successMessage) setFeedback(successMessage);
    } catch (err) {
      const reason = err instanceof Error ? err.message : "Failed";
      setFeedback(`${actionName} failed: ${reason}`);
    }
  }

  return (
    <div ref={containerRef} className="relative inline-block">
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-haspopup="menu"
        aria-expanded={open}
        title={tooltip}
        onClick={() => setOpen((prev) => !prev)}
        data-testid="observability-export-trigger"
      >
        <Download aria-hidden="true" />
        <span>{label}</span>
        <ChevronDown aria-hidden="true" />
      </Button>
      {open && (
        <div
          role="menu"
          aria-label={label}
          className={cn(
            "absolute right-0 z-20 mt-1 min-w-[12rem] overflow-hidden rounded-md border border-border bg-background shadow-md",
          )}
          data-testid="observability-export-menu"
        >
          <button
            type="button"
            role="menuitem"
            className="block w-full cursor-pointer px-3 py-2 text-left text-sm hover:bg-accent hover:text-accent-foreground"
            onClick={() => void handleAction("Download JSON", onDownloadJSON)}
            data-testid="observability-export-download-json"
          >
            Download JSON
          </button>
          <button
            type="button"
            role="menuitem"
            className="block w-full cursor-pointer px-3 py-2 text-left text-sm hover:bg-accent hover:text-accent-foreground"
            onClick={() => void handleAction("Download CSV", onDownloadCSV)}
            data-testid="observability-export-download-csv"
          >
            Download CSV
          </button>
          <button
            type="button"
            role="menuitem"
            className="block w-full cursor-pointer px-3 py-2 text-left text-sm hover:bg-accent hover:text-accent-foreground"
            onClick={() =>
              void handleAction("Copy as text", onCopyAsText, "Copied!")
            }
            data-testid="observability-export-copy-text"
          >
            Copy as text
          </button>
        </div>
      )}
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
