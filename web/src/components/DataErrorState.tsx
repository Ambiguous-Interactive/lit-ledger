import { AlertTriangle } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export interface DataErrorStateProps {
  message?: string;
  onRetry?: () => void;
  compact?: boolean;
}

const DEFAULT_MESSAGE = "Couldn't load this. Try again.";

function DataErrorState({
  message = DEFAULT_MESSAGE,
  onRetry,
  compact = false,
}: DataErrorStateProps) {
  return (
    // role="status" lives on the message span, not the wrapper, so the Retry
    // button isn't inside an implicit aria-live region.
    <div
      data-error-state="true"
      data-compact={compact ? "true" : "false"}
      className={cn(
        "text-muted-foreground",
        compact
          ? "flex flex-row items-center gap-2 text-sm"
          : "flex flex-col items-center justify-center gap-2 py-6 text-center text-sm",
      )}
    >
      <AlertTriangle className="h-5 w-5" />
      <span role="status">{message}</span>
      {onRetry ? (
        <Button type="button" variant="ghost" size="sm" onClick={onRetry}>
          Retry
        </Button>
      ) : null}
    </div>
  );
}

export default DataErrorState;
