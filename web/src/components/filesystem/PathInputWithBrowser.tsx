import { forwardRef, useEffect, useState, type ReactElement } from "react";
import { AlertCircle, CheckCircle2, Folder } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { useFSStat } from "@/lib/fs-api";

import { DirectoryBrowser } from "./DirectoryBrowser";
import { validatePurpose, type PurposeHint } from "./utils";

type InputProps = React.InputHTMLAttributes<HTMLInputElement>;

export interface PathInputWithBrowserProps extends Omit<
  InputProps,
  "onChange" | "value"
> {
  value: string;
  onChange: (value: string) => void;
  onBrowseSelect?: (value: string) => void;
  purposeHint?: PurposeHint;
  browseTitle?: string;
  browseDescription?: string;
  browseInitialPath?: string;
  browseDisabled?: boolean;
  mode?: "directory" | "file";
  fileExtensions?: string[];
  invalid?: boolean;
  validationMessage?: string;
  browseButtonLabel?: string;
}

const DEBOUNCE_MS = 400;

function useDebouncedValue<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), delay);
    return () => clearTimeout(t);
  }, [value, delay]);
  return debounced;
}

export const PathInputWithBrowser = forwardRef<
  HTMLInputElement,
  PathInputWithBrowserProps
>(function PathInputWithBrowser(props, ref) {
  const hasBrowseInitialPath = Object.prototype.hasOwnProperty.call(
    props,
    "browseInitialPath",
  );
  const {
    value,
    onChange,
    onBrowseSelect,
    purposeHint,
    browseTitle,
    browseDescription,
    browseInitialPath,
    browseDisabled = false,
    mode = "directory",
    fileExtensions,
    invalid,
    validationMessage,
    className,
    browseButtonLabel = "Browse…",
    id,
    ...rest
  } = props;
  const [open, setOpen] = useState(false);
  const debounced = useDebouncedValue(value, DEBOUNCE_MS);
  const browserInitialPath = open
    ? hasBrowseInitialPath
      ? browseInitialPath || undefined
      : value || undefined
    : undefined;

  const statEnabled =
    Boolean(purposeHint) && purposeHint !== "any" && debounced.length > 0;
  const statQuery = useFSStat(debounced, { enabled: statEnabled });

  let statusIcon: ReactElement | null = null;
  let statusMessage: string | null = null;
  if (statEnabled) {
    if (statQuery.isFetching && !statQuery.data) {
      statusIcon = null;
    } else if (statQuery.error) {
      statusIcon = (
        <AlertCircle
          aria-label="Invalid path"
          className="h-4 w-4 text-destructive"
        />
      );
      statusMessage = statQuery.error.message;
    } else if (statQuery.data) {
      const { ok, reason } = validatePurpose(statQuery.data, purposeHint);
      if (ok) {
        statusIcon = (
          <CheckCircle2
            aria-label="Valid path"
            className="h-4 w-4 text-success"
          />
        );
      } else {
        statusIcon = (
          <AlertCircle
            aria-label="Invalid path"
            className="h-4 w-4 text-destructive"
          />
        );
        statusMessage = reason ?? null;
      }
    }
  }

  const isInvalid = invalid === true || Boolean(statusMessage);
  const effectiveMessage = validationMessage ?? statusMessage ?? undefined;
  const describedById = effectiveMessage && id ? `${id}-error` : undefined;

  return (
    <div className={cn("flex flex-col gap-1", className)}>
      <div className="flex items-center gap-2">
        <div className="relative flex-1">
          <Input
            ref={ref}
            id={id}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            className={cn(
              "pr-8 font-mono",
              isInvalid && "border-destructive focus-visible:ring-destructive",
            )}
            aria-invalid={isInvalid ? "true" : undefined}
            aria-describedby={describedById}
            {...rest}
          />
          {statusIcon !== null && (
            <span className="pointer-events-none absolute inset-y-0 right-2 flex items-center">
              {statusIcon}
            </span>
          )}
        </div>
        <Button
          type="button"
          variant="outline"
          disabled={browseDisabled}
          onClick={() => setOpen(true)}
          data-testid="path-input-browse-btn"
        >
          <Folder className="h-4 w-4" />
          {browseButtonLabel}
        </Button>
      </div>
      {effectiveMessage && (
        <p id={describedById} role="alert" className="text-xs text-destructive">
          {effectiveMessage}
        </p>
      )}
      <DirectoryBrowser
        open={open}
        onOpenChange={setOpen}
        initialPath={browserInitialPath}
        onSelect={(picked) => {
          (onBrowseSelect ?? onChange)(picked);
          setOpen(false);
        }}
        purposeHint={purposeHint}
        title={browseTitle}
        description={browseDescription}
        mode={mode}
        fileExtensions={fileExtensions}
      />
    </div>
  );
});
