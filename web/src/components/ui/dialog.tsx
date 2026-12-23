import * as React from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";

import { cn } from "@/lib/utils";

interface DialogContextValue {
  open: boolean;
  setOpen: React.Dispatch<React.SetStateAction<boolean>>;
}

const DialogContext = React.createContext<DialogContextValue | undefined>(
  undefined,
);

function useDialog() {
  const context = React.useContext(DialogContext);
  if (!context) {
    throw new Error("Dialog components must be used within a Dialog provider");
  }
  return context;
}

// Auto-wired aria-labelledby/aria-describedby: DialogContent seeds two IDs
// and DialogTitle/DialogDescription consume them so screen readers announce
// the title+description on open without any caller wiring.
interface DialogTitleContextValue {
  titleId: string;
  descriptionId: string;
  registerTitle: (id: string) => () => void;
  registerDescription: (id: string) => () => void;
}

const DialogTitleContext = React.createContext<
  DialogTitleContextValue | undefined
>(undefined);

function Dialog({
  children,
  defaultOpen = false,
  open: controlledOpen,
  onOpenChange,
}: {
  children: React.ReactNode;
  defaultOpen?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [uncontrolledOpen, setUncontrolledOpen] = React.useState(defaultOpen);

  const isControlled = controlledOpen !== undefined;
  const open = isControlled ? controlledOpen : uncontrolledOpen;

  const setOpen = React.useCallback(
    (value: React.SetStateAction<boolean>) => {
      const nextValue = typeof value === "function" ? value(open) : value;
      if (!isControlled) {
        setUncontrolledOpen(nextValue);
      }
      onOpenChange?.(nextValue);
    },
    [open, isControlled, onOpenChange],
  );

  return (
    <DialogContext.Provider value={{ open, setOpen }}>
      {children}
    </DialogContext.Provider>
  );
}

function DialogTrigger({
  children,
  asChild = false,
  ...props
}: React.ComponentPropsWithoutRef<"button"> & { asChild?: boolean }) {
  const { setOpen } = useDialog();

  const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    props.onClick?.(e);
    setOpen(true);
  };

  if (asChild && React.isValidElement(children)) {
    const child = children as React.ReactElement<Record<string, unknown>>;
    const childOnClick = child.props.onClick as
      ((e: React.MouseEvent<HTMLButtonElement>) => void) | undefined;
    return React.cloneElement(child, {
      onClick: (e: React.MouseEvent<HTMLButtonElement>) => {
        childOnClick?.(e);
        handleClick(e);
      },
    });
  }

  return (
    <button type="button" onClick={handleClick} {...props}>
      {children}
    </button>
  );
}
DialogTrigger.displayName = "DialogTrigger";

function DialogPortal({ children }: { children: React.ReactNode }) {
  return createPortal(children, document.body);
}

function DialogOverlay({
  className,
  ...props
}: React.ComponentPropsWithoutRef<"div">) {
  return (
    <div
      className={cn("fixed inset-0 z-50 bg-black/80", className)}
      {...props}
    />
  );
}
DialogOverlay.displayName = "DialogOverlay";

function DialogContent({
  className,
  children,
  closeButtonDisabled = false,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
  ...props
}: React.ComponentPropsWithoutRef<"div"> & { closeButtonDisabled?: boolean }) {
  const { open, setOpen } = useDialog();
  const contentRef = React.useRef<HTMLDivElement>(null);
  const autoTitleId = React.useId();
  const autoDescriptionId = React.useId();
  const [titleIds, setTitleIds] = React.useState<string[]>([]);
  const [descriptionIds, setDescriptionIds] = React.useState<string[]>([]);

  const registerTitle = React.useCallback((id: string) => {
    setTitleIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
    return () => {
      setTitleIds((prev) => prev.filter((current) => current !== id));
    };
  }, []);

  const registerDescription = React.useCallback((id: string) => {
    setDescriptionIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
    return () => {
      setDescriptionIds((prev) => prev.filter((current) => current !== id));
    };
  }, []);

  const titleContextValue = React.useMemo(
    () => ({
      titleId: autoTitleId,
      descriptionId: autoDescriptionId,
      registerTitle,
      registerDescription,
    }),
    [autoTitleId, autoDescriptionId, registerTitle, registerDescription],
  );
  const labelledBy = ariaLabelledBy ?? titleIds[0];
  const autoDescribedBy =
    descriptionIds.length > 0 ? descriptionIds.join(" ") : undefined;
  const describedBy = ariaDescribedBy ?? autoDescribedBy;

  React.useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        return;
      }

      // Focus trap: keep Tab cycling within the dialog
      if (e.key === "Tab" && contentRef.current) {
        const focusable = Array.from(
          contentRef.current.querySelectorAll<HTMLElement>(
            'a[href], button, textarea, input:not([type="hidden"]), select, [tabindex]',
          ),
        ).filter(
          (element) =>
            element.tabIndex >= 0 &&
            !element.matches(":disabled") &&
            element.getClientRects().length > 0 &&
            getComputedStyle(element).visibility === "visible",
        );
        if (focusable.length === 0) {
          e.preventDefault();
          contentRef.current.focus();
          return;
        }

        const active = document.activeElement;
        const first = focusable[0];
        const last = focusable[focusable.length - 1];
        const boundary = e.shiftKey ? first : last;
        // Async dialogs can focus a status message while their controls are disabled.
        const focusedNonTabbable =
          contentRef.current.contains(active) &&
          !focusable.some((element) => element === active);
        if (active === boundary || focusedNonTabbable) {
          e.preventDefault();
          (e.shiftKey ? last : first).focus();
        }
      }
    };

    if (open) {
      document.addEventListener("keydown", handleKeyDown);
      document.body.style.overflow = "hidden";
    }
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
      document.body.style.overflow = "";
    };
  }, [open, setOpen]);

  React.useEffect(() => {
    if (!open) return;
    // Opening moves focus into the dialog. Rerenders can change setOpen but
    // must leave the user's current control focused.
    const frame = requestAnimationFrame(() => {
      const content = contentRef.current;
      if (content && !content.contains(document.activeElement)) content.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, [open, closeButtonDisabled]);

  if (!open) return null;

  return (
    <DialogPortal>
      <DialogOverlay onClick={() => setOpen(false)} />
      {/*
        The dialog body's onClick exists solely to stop click propagation
        so clicks inside the modal don't bubble to the overlay and
        dismiss it. It is not an interactive target itself (focus lives
        on the dialog via tabIndex={-1} + keyboard listeners at the
        document level). See .llm/skills/ui-cursor-affordance/SKILL.md for the
        "stop-propagation container" escape hatch.
      */}
      {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events */}
      <div
        ref={contentRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={labelledBy}
        aria-describedby={describedBy}
        tabIndex={-1}
        className={cn(
          "fixed left-1/2 top-1/2 z-50 grid w-full max-w-lg -translate-x-1/2 -translate-y-1/2 gap-4 border border-border bg-background p-6 shadow-lg duration-200 sm:rounded-lg",
          className,
        )}
        onClick={(e) => e.stopPropagation()}
        {...props}
      >
        <DialogTitleContext.Provider value={titleContextValue}>
          {children}
        </DialogTitleContext.Provider>
        <button
          type="button"
          className="absolute right-4 top-4 rounded-sm opacity-70 ring-offset-background transition-opacity hover:opacity-100 focus:outline-none focus:ring-2 focus:ring-primary focus:ring-offset-2 disabled:pointer-events-none"
          disabled={closeButtonDisabled}
          onClick={() => setOpen(false)}
        >
          <X className="h-4 w-4" />
          <span className="sr-only">Close</span>
        </button>
      </div>
    </DialogPortal>
  );
}
DialogContent.displayName = "DialogContent";

function DialogHeader({
  className,
  ...props
}: React.ComponentPropsWithoutRef<"div">) {
  return (
    <div
      className={cn(
        "flex flex-col space-y-1.5 text-center sm:text-left",
        className,
      )}
      {...props}
    />
  );
}
DialogHeader.displayName = "DialogHeader";

function DialogTitle({
  className,
  id,
  ...props
}: React.ComponentPropsWithoutRef<"h2">) {
  const ctx = React.useContext(DialogTitleContext);
  const resolvedId = id ?? ctx?.titleId;
  React.useLayoutEffect(() => {
    if (!ctx || !resolvedId) return;
    return ctx.registerTitle(resolvedId);
  }, [ctx, resolvedId]);

  return (
    <h2
      id={resolvedId}
      className={cn(
        "text-lg font-semibold leading-none tracking-tight",
        className,
      )}
      {...props}
    />
  );
}
DialogTitle.displayName = "DialogTitle";

function DialogDescription({
  className,
  id,
  ...props
}: React.ComponentPropsWithoutRef<"div">) {
  const ctx = React.useContext(DialogTitleContext);
  const resolvedId = id ?? ctx?.descriptionId;
  React.useLayoutEffect(() => {
    if (!ctx || !resolvedId) return;
    return ctx.registerDescription(resolvedId);
  }, [ctx, resolvedId]);

  return (
    <div
      id={resolvedId}
      className={cn("text-sm text-muted-foreground", className)}
      {...props}
    />
  );
}
DialogDescription.displayName = "DialogDescription";

function DialogFooter({
  className,
  ...props
}: React.ComponentPropsWithoutRef<"div">) {
  return (
    <div
      className={cn(
        "flex flex-col-reverse sm:flex-row sm:justify-end sm:space-x-2",
        className,
      )}
      {...props}
    />
  );
}
DialogFooter.displayName = "DialogFooter";

function DialogClose({
  children,
  asChild = false,
  ...props
}: React.ComponentPropsWithoutRef<"button"> & { asChild?: boolean }) {
  const { setOpen } = useDialog();

  const handleClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    props.onClick?.(e);
    setOpen(false);
  };

  if (asChild && React.isValidElement(children)) {
    const child = children as React.ReactElement<Record<string, unknown>>;
    const childOnClick = child.props.onClick as
      ((e: React.MouseEvent<HTMLButtonElement>) => void) | undefined;
    return React.cloneElement(child, {
      onClick: (e: React.MouseEvent<HTMLButtonElement>) => {
        childOnClick?.(e);
        handleClick(e);
      },
    });
  }

  return (
    <button type="button" onClick={handleClick} {...props}>
      {children}
    </button>
  );
}
DialogClose.displayName = "DialogClose";

export {
  Dialog,
  DialogTrigger,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
  DialogClose,
};
