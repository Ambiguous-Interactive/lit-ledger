import * as React from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";
import { cva } from "class-variance-authority";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { cn } from "@/lib/utils";

import { IconButton } from "./icon-button";
import {
  statusToneIcon,
  statusToneIconColor,
  statusToneRole,
  statusToneSurface,
  type StatusTone,
} from "./status-tone";

type ToastTone = StatusTone;

interface ToastOptions {
  title: React.ReactNode;
  description?: React.ReactNode;
  tone?: ToastTone;
  /**
   * Milliseconds before auto-dismiss. Pass `null` (or `<= 0`) to keep the toast
   * until the user dismisses it. Omit to use the provider's `duration`; an
   * explicit `undefined` is treated the same as omitting it.
   */
  duration?: number | null;
}

interface ToastRecord extends Omit<ToastOptions, "duration"> {
  id: string;
  duration: number | null;
}

interface ToastContextValue {
  /** Show a toast; returns its id so it can be dismissed programmatically. */
  toast: (options: ToastOptions) => string;
  /** Dismiss a toast by id. */
  dismiss: (id: string) => void;
}

const ToastContext = React.createContext<ToastContextValue | undefined>(
  undefined,
);

function useToast(): ToastContextValue {
  const context = React.useContext(ToastContext);
  if (!context) {
    throw new Error("useToast must be used within <ToastProvider>");
  }
  return context;
}

const toastVariants = cva(
  "pointer-events-auto flex w-full items-start gap-3 rounded-md border p-3 text-sm shadow-[var(--shadow-2)]",
  {
    variants: {
      // Floating toasts sit on an elevated popover surface for the neutral tone;
      // the tinted tones are shared with Banner via statusToneSurface.
      tone: {
        ...statusToneSurface,
        neutral: "border-border bg-popover text-foreground",
      },
    },
    defaultVariants: {
      tone: "neutral",
    },
  },
);

function ToastItem({
  toast,
  onDismiss,
}: {
  toast: ToastRecord;
  onDismiss: (id: string) => void;
}) {
  const { id, duration } = toast;

  React.useEffect(() => {
    if (duration === null || duration <= 0) {
      return;
    }
    const handle = window.setTimeout(() => onDismiss(id), duration);
    return () => window.clearTimeout(handle);
  }, [id, duration, onDismiss]);

  const tone = toast.tone ?? "neutral";
  const Icon = statusToneIcon[tone];
  const renderedTitle = normalizeRenderableSlot(toast.title);
  const renderedDescription = normalizeRenderableSlot(toast.description);

  return (
    <div className={cn(toastVariants({ tone }))}>
      <Icon
        aria-hidden="true"
        className={cn("mt-0.5 size-4 shrink-0", statusToneIconColor[tone])}
      />
      <div className="min-w-0 flex-1 space-y-0.5">
        {renderedTitle !== null && (
          <div data-toast-title="true" className="font-semibold leading-snug">
            {renderedTitle}
          </div>
        )}
        {renderedDescription !== null && (
          <div data-toast-description="true" className="text-muted-foreground">
            {renderedDescription}
          </div>
        )}
      </div>
      <IconButton
        label="Dismiss"
        size="sm"
        variant="ghost"
        className="-mr-1 -mt-1 shrink-0"
        onClick={() => onDismiss(id)}
      >
        <X aria-hidden="true" />
      </IconButton>
    </div>
  );
}

function ToastViewport({
  toasts,
  onDismiss,
}: {
  toasts: ToastRecord[];
  onDismiss: (id: string) => void;
}) {
  if (typeof document === "undefined") {
    return null;
  }
  const assertive = toasts.filter(
    (toast) => statusToneRole(toast.tone ?? "neutral") === "alert",
  );
  const polite = toasts.filter(
    (toast) => statusToneRole(toast.tone ?? "neutral") === "status",
  );

  // Two always-mounted live regions: assistive tech announces a node inserted
  // into an EXISTING live region far more reliably than one whose role/text are
  // created together. Errors land in the assertive region, everything else in
  // the polite one. aria-atomic=false so only the newly added toast is read,
  // not the whole stack.
  return createPortal(
    <div className="pointer-events-none fixed bottom-0 right-0 z-[100] flex w-full max-w-sm flex-col gap-2 p-4">
      <div role="alert" aria-atomic="false" className="flex flex-col gap-2">
        {assertive.map((toast) => (
          <ToastItem key={toast.id} toast={toast} onDismiss={onDismiss} />
        ))}
      </div>
      <div role="status" aria-atomic="false" className="flex flex-col gap-2">
        {polite.map((toast) => (
          <ToastItem key={toast.id} toast={toast} onDismiss={onDismiss} />
        ))}
      </div>
    </div>,
    document.body,
  );
}

/**
 * ToastProvider owns the transient-notification queue and renders the portal
 * viewport. Wrap the app once near the root, then call `useToast().toast(...)`
 * from anywhere. Toasts auto-dismiss after `duration` (default 5s) unless a
 * per-toast `duration` of `null` keeps them sticky.
 */
function ToastProvider({
  children,
  duration = 5000,
}: {
  children: React.ReactNode;
  duration?: number;
}) {
  const [toasts, setToasts] = React.useState<ToastRecord[]>([]);
  const idRef = React.useRef(0);
  const baseId = React.useId();

  const dismiss = React.useCallback((id: string) => {
    setToasts((prev) => prev.filter((toast) => toast.id !== id));
  }, []);

  const toast = React.useCallback(
    (options: ToastOptions) => {
      const { duration: optionDuration, ...rest } = options;
      idRef.current += 1;
      const id = `${baseId}-${idRef.current}`;
      // Distinguish "omitted" (undefined) from an explicit null/number: only an
      // absent/undefined duration falls back to the provider default.
      const resolvedDuration =
        optionDuration === undefined ? duration : optionDuration;
      setToasts((prev) => [
        ...prev,
        { id, duration: resolvedDuration, ...rest },
      ]);
      return id;
    },
    [duration, baseId],
  );

  const value = React.useMemo<ToastContextValue>(
    () => ({ toast, dismiss }),
    [toast, dismiss],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      <ToastViewport toasts={toasts} onDismiss={dismiss} />
    </ToastContext.Provider>
  );
}

// eslint-disable-next-line react-refresh/only-export-components
export { ToastProvider, useToast };
export type { ToastOptions, ToastTone };
