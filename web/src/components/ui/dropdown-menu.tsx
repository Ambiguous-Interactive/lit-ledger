import * as React from "react";
import { Slot } from "@radix-ui/react-slot";

import { cn, mergeRefs } from "@/lib/utils";

interface DropdownMenuContextValue {
  open: boolean;
  setOpen: (open: boolean) => void;
  triggerRef: React.RefObject<HTMLButtonElement | null>;
  contentRef: React.RefObject<HTMLDivElement | null>;
  pendingFocusRef: React.MutableRefObject<"first" | "last">;
  baseId: string;
}

const DropdownMenuContext = React.createContext<
  DropdownMenuContextValue | undefined
>(undefined);

function useDropdownMenu(component: string): DropdownMenuContextValue {
  const context = React.useContext(DropdownMenuContext);
  if (!context) {
    throw new Error(`${component} must be used within <DropdownMenu>`);
  }
  return context;
}

// Enabled menuitems within THIS menu. The query is descendant-scoped, so nested
// menus are not a supported composition (it would also match a submenu's items).
function enabledItems(container: HTMLElement | null): HTMLButtonElement[] {
  return Array.from(
    container?.querySelectorAll<HTMLButtonElement>(
      '[role="menuitem"]:not([aria-disabled="true"])',
    ) ?? [],
  );
}

interface DropdownMenuProps {
  children: React.ReactNode;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
}

/**
 * DropdownMenu is the accessible action-menu primitive (a WAI-ARIA menu button).
 * Compose with `DropdownMenuTrigger`, `DropdownMenuContent`, and
 * `DropdownMenuItem`. It manages open state, roving focus, arrow/Home/End
 * navigation, first-character type-ahead, close on Escape/Tab, outside-click
 * dismissal, and focus restoration to the trigger. Works controlled (`open` +
 * `onOpenChange`) or uncontrolled (`defaultOpen`).
 */
function DropdownMenu({
  children,
  open: controlledOpen,
  defaultOpen = false,
  onOpenChange,
}: DropdownMenuProps) {
  const [uncontrolledOpen, setUncontrolledOpen] = React.useState(defaultOpen);
  const isControlled = controlledOpen !== undefined;
  const open = isControlled ? controlledOpen : uncontrolledOpen;

  const triggerRef = React.useRef<HTMLButtonElement | null>(null);
  const contentRef = React.useRef<HTMLDivElement | null>(null);
  const pendingFocusRef = React.useRef<"first" | "last">("first");
  const baseId = React.useId();

  const setOpen = React.useCallback(
    (next: boolean) => {
      if (!isControlled) {
        setUncontrolledOpen(next);
      }
      onOpenChange?.(next);
    },
    [isControlled, onOpenChange],
  );

  const contextValue = React.useMemo<DropdownMenuContextValue>(
    () => ({ open, setOpen, triggerRef, contentRef, pendingFocusRef, baseId }),
    [open, setOpen, baseId],
  );

  return (
    <DropdownMenuContext.Provider value={contextValue}>
      <div className="relative inline-block text-left">{children}</div>
    </DropdownMenuContext.Provider>
  );
}

interface DropdownMenuTriggerProps extends React.ComponentPropsWithoutRef<"button"> {
  asChild?: boolean;
}

/** DropdownMenuTrigger is the button that toggles the menu. */
const DropdownMenuTrigger = React.forwardRef<
  HTMLButtonElement,
  DropdownMenuTriggerProps
>(({ asChild = false, onClick, onKeyDown, ...props }, forwardedRef) => {
  const { open, setOpen, triggerRef, pendingFocusRef, baseId } =
    useDropdownMenu("DropdownMenuTrigger");
  const setRef = React.useMemo(
    () => mergeRefs<HTMLButtonElement>(triggerRef, forwardedRef),
    [triggerRef, forwardedRef],
  );

  const handleClick = (event: React.MouseEvent<HTMLButtonElement>) => {
    onClick?.(event);
    setOpen(!open);
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    onKeyDown?.(event);
    if (
      event.key === "ArrowDown" ||
      event.key === "Enter" ||
      event.key === " "
    ) {
      event.preventDefault();
      pendingFocusRef.current = "first";
      setOpen(true);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      pendingFocusRef.current = "last";
      setOpen(true);
    }
  };

  const Comp = asChild ? Slot : "button";

  return (
    <Comp
      ref={setRef}
      aria-haspopup="menu"
      aria-expanded={open}
      aria-controls={open ? `${baseId}-menu` : undefined}
      id={`${baseId}-trigger`}
      onClick={handleClick}
      onKeyDown={handleKeyDown}
      {...(asChild ? {} : { type: "button" as const })}
      {...props}
    />
  );
});
DropdownMenuTrigger.displayName = "DropdownMenuTrigger";

interface DropdownMenuContentProps extends React.ComponentPropsWithoutRef<"div"> {
  /** Horizontal alignment relative to the trigger. */
  align?: "start" | "end";
}

/** DropdownMenuContent is the `role="menu"` surface; renders only when open. */
const DropdownMenuContent = React.forwardRef<
  HTMLDivElement,
  DropdownMenuContentProps
>(({ className, align = "start", children, ...props }, forwardedRef) => {
  const { open, setOpen, triggerRef, contentRef, pendingFocusRef, baseId } =
    useDropdownMenu("DropdownMenuContent");
  const setRef = React.useMemo(
    () => mergeRefs<HTMLDivElement>(contentRef, forwardedRef),
    [contentRef, forwardedRef],
  );
  const typeaheadRef = React.useRef<{ buffer: string; timer: number | null }>({
    buffer: "",
    timer: null,
  });

  React.useEffect(() => {
    if (!open) return;

    // Stable ref object captured once so the cleanup clears the same timer the
    // keydown handler mutates (it is never reassigned, only mutated in place).
    const typeahead = typeaheadRef.current;
    const items = enabledItems(contentRef.current);
    const target =
      pendingFocusRef.current === "last" ? items[items.length - 1] : items[0];
    // Fall back to the menu container when there are no enabled items, so focus
    // is never stranded on a trigger whose menu is open.
    (target ?? contentRef.current)?.focus();
    pendingFocusRef.current = "first";

    const handlePointerDown = (event: PointerEvent) => {
      const node = event.target as Node;
      if (
        !contentRef.current?.contains(node) &&
        !triggerRef.current?.contains(node)
      ) {
        setOpen(false);
      }
    };
    document.addEventListener("pointerdown", handlePointerDown);
    return () => {
      document.removeEventListener("pointerdown", handlePointerDown);
      if (typeahead.timer) {
        window.clearTimeout(typeahead.timer);
        typeahead.timer = null;
        typeahead.buffer = "";
      }
    };
  }, [open, contentRef, triggerRef, pendingFocusRef, setOpen]);

  if (!open) return null;

  const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      setOpen(false);
      triggerRef.current?.focus();
      return;
    }
    // Tab closes and returns focus to the trigger so focus is never lost to the
    // document body when the focused item unmounts.
    if (event.key === "Tab") {
      event.preventDefault();
      setOpen(false);
      triggerRef.current?.focus();
      return;
    }

    const items = enabledItems(contentRef.current);
    if (items.length === 0) return;
    const current = items.indexOf(document.activeElement as HTMLButtonElement);

    if (event.key === "ArrowDown") {
      event.preventDefault();
      items[current < 0 ? 0 : (current + 1) % items.length].focus();
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      items[
        current < 0
          ? items.length - 1
          : (current - 1 + items.length) % items.length
      ].focus();
      return;
    }
    if (event.key === "Home") {
      event.preventDefault();
      items[0].focus();
      return;
    }
    if (event.key === "End") {
      event.preventDefault();
      items[items.length - 1].focus();
      return;
    }

    // First-character type-ahead: focus the next item whose label starts with
    // the recently typed characters. Space is excluded (it activates an item).
    if (
      event.key.length === 1 &&
      event.key !== " " &&
      !event.metaKey &&
      !event.ctrlKey &&
      !event.altKey
    ) {
      const typeahead = typeaheadRef.current;
      if (typeahead.timer) window.clearTimeout(typeahead.timer);
      typeahead.buffer += event.key.toLowerCase();
      typeahead.timer = window.setTimeout(() => {
        typeahead.buffer = "";
        typeahead.timer = null;
      }, 500);
      const match = items.find((item) =>
        (item.textContent ?? "")
          .trim()
          .toLowerCase()
          .startsWith(typeahead.buffer),
      );
      if (match) {
        event.preventDefault();
        match.focus();
      }
    }
  };

  return (
    <div
      ref={setRef}
      role="menu"
      id={`${baseId}-menu`}
      aria-labelledby={`${baseId}-trigger`}
      aria-orientation="vertical"
      // Programmatically focusable container; item focus is managed via the
      // roving handler below, so the menu stays out of the Tab order at -1.
      tabIndex={-1}
      onKeyDown={handleKeyDown}
      className={cn(
        "absolute z-50 mt-1 min-w-[10rem] overflow-hidden rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-[var(--shadow-2)] focus:outline-none",
        align === "end" ? "right-0" : "left-0",
        className,
      )}
      {...props}
    >
      {children}
    </div>
  );
});
DropdownMenuContent.displayName = "DropdownMenuContent";

interface DropdownMenuItemProps extends Omit<
  React.ComponentPropsWithoutRef<"button">,
  "disabled"
> {
  /** Invoked when the item is chosen; the menu closes afterward. */
  onSelect?: () => void;
  disabled?: boolean;
}

/** DropdownMenuItem is a single `role="menuitem"` action. */
const DropdownMenuItem = React.forwardRef<
  HTMLButtonElement,
  DropdownMenuItemProps
>(({ className, onSelect, disabled = false, onClick, ...props }, ref) => {
  const { setOpen, triggerRef } = useDropdownMenu("DropdownMenuItem");

  return (
    <button
      ref={ref}
      type="button"
      role="menuitem"
      tabIndex={-1}
      aria-disabled={disabled || undefined}
      className={cn(
        "flex w-full cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm text-foreground outline-none transition-colors hover:bg-hover focus:bg-hover aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-transparent [&_svg]:size-4 [&_svg]:shrink-0",
        className,
      )}
      onClick={(event) => {
        onClick?.(event);
        if (disabled) return;
        onSelect?.();
        setOpen(false);
        triggerRef.current?.focus();
      }}
      {...props}
    />
  );
});
DropdownMenuItem.displayName = "DropdownMenuItem";

/** DropdownMenuSeparator is a non-interactive divider between item groups. */
const DropdownMenuSeparator = React.forwardRef<
  HTMLDivElement,
  React.ComponentPropsWithoutRef<"div">
>(({ className, ...props }, ref) => (
  <div
    ref={ref}
    role="separator"
    className={cn("-mx-1 my-1 h-px bg-border", className)}
    {...props}
  />
));
DropdownMenuSeparator.displayName = "DropdownMenuSeparator";

/** DropdownMenuLabel is a non-interactive group heading inside the menu. */
const DropdownMenuLabel = React.forwardRef<
  HTMLDivElement,
  React.ComponentPropsWithoutRef<"div">
>(({ className, ...props }, ref) => (
  <div
    ref={ref}
    className={cn(
      "px-2 py-1.5 text-xs font-semibold text-muted-foreground",
      className,
    )}
    {...props}
  />
));
DropdownMenuLabel.displayName = "DropdownMenuLabel";

export {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuLabel,
};
export type {
  DropdownMenuProps,
  DropdownMenuTriggerProps,
  DropdownMenuContentProps,
  DropdownMenuItemProps,
};
