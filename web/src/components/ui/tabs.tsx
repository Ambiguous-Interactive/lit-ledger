import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn, mergeRefs } from "@/lib/utils";

type TabsVariant = "line" | "segmented";

interface TabsContextValue {
  value: string | undefined;
  setValue: (value: string) => void;
  baseId: string;
  orientation: "horizontal" | "vertical";
}

const TabsContext = React.createContext<TabsContextValue | undefined>(
  undefined,
);

function useTabs(component: string): TabsContextValue {
  const context = React.useContext(TabsContext);
  if (!context) {
    throw new Error(`${component} must be used within <Tabs>`);
  }
  return context;
}

interface TabsListContextValue {
  variant: TabsVariant;
  firstValue: string | undefined;
  hasActiveSelection: boolean;
}

const TabsListContext = React.createContext<TabsListContextValue>({
  variant: "line",
  firstValue: undefined,
  hasActiveSelection: false,
});

// IDs are derived deterministically from the shared base id + the panel value
// so a trigger and its panel always reference each other. The value is
// sanitized into an id-safe token (values should be slug-like).
function idPart(value: string): string {
  return value.replace(/[^A-Za-z0-9_-]/g, "-");
}
function triggerId(baseId: string, value: string): string {
  return `${baseId}-tab-${idPart(value)}`;
}
function panelId(baseId: string, value: string): string {
  return `${baseId}-panel-${idPart(value)}`;
}

// Collects enabled trigger values from the list's children, recursing through
// Fragments and arrays (the common `.map()` / `<>...</>` compositions). Used to
// pick the keyboard entry point and to detect whether the current selection
// matches any tab.
function collectTriggerValues(
  children: React.ReactNode,
  acc: { firstEnabled: string | undefined; enabled: Set<string> },
): void {
  React.Children.forEach(children, (child) => {
    if (!React.isValidElement(child)) return;
    if (child.type === TabsTrigger) {
      const childProps = child.props as TabsTriggerProps;
      if (!childProps.disabled) {
        acc.enabled.add(childProps.value);
        if (acc.firstEnabled === undefined) {
          acc.firstEnabled = childProps.value;
        }
      }
      return;
    }
    if (child.type === React.Fragment) {
      collectTriggerValues(
        (child.props as { children?: React.ReactNode }).children,
        acc,
      );
    }
  });
}

interface TabsProps extends Omit<
  React.ComponentPropsWithoutRef<"div">,
  "onChange"
> {
  /** Controlled selected value. */
  value?: string;
  /** Initial value for uncontrolled usage. */
  defaultValue?: string;
  onValueChange?: (value: string) => void;
  orientation?: "horizontal" | "vertical";
}

/**
 * Tabs is the accessible tab set / segmented-control primitive. Compose with
 * `TabsList`, `TabsTrigger`, and `TabsContent`. Selection uses the WAI-ARIA
 * automatic-activation pattern (arrow keys move focus and selection together),
 * roving tabindex, and Home/End support. Works controlled (`value` +
 * `onValueChange`) or uncontrolled (`defaultValue`). When no value matches a
 * tab, the first enabled tab stays the keyboard entry point. Triggers should be
 * direct children of `TabsList` (optionally grouped in Fragments or arrays).
 */
function Tabs({
  value: controlledValue,
  defaultValue,
  onValueChange,
  orientation = "horizontal",
  className,
  children,
  ...props
}: TabsProps) {
  const baseId = React.useId();
  const [uncontrolledValue, setUncontrolledValue] = React.useState<
    string | undefined
  >(defaultValue);

  const isControlled = controlledValue !== undefined;
  const value = isControlled ? controlledValue : uncontrolledValue;

  const setValue = React.useCallback(
    (next: string) => {
      if (!isControlled) {
        setUncontrolledValue(next);
      }
      onValueChange?.(next);
    },
    [isControlled, onValueChange],
  );

  const contextValue = React.useMemo<TabsContextValue>(
    () => ({ value, setValue, baseId, orientation }),
    [value, setValue, baseId, orientation],
  );

  return (
    <TabsContext.Provider value={contextValue}>
      <div
        className={cn(orientation === "vertical" && "flex gap-4", className)}
        {...props}
      >
        {children}
      </div>
    </TabsContext.Provider>
  );
}

const tabsListVariants = cva("inline-flex items-center", {
  variants: {
    variant: {
      line: "gap-1 border-b border-border",
      segmented: "gap-1 rounded-lg bg-muted p-1",
    },
    orientation: {
      horizontal: "",
      vertical: "flex-col items-stretch",
    },
  },
  defaultVariants: {
    variant: "line",
    orientation: "horizontal",
  },
});

interface TabsListProps
  extends
    React.ComponentPropsWithoutRef<"div">,
    Pick<VariantProps<typeof tabsListVariants>, "variant"> {}

/**
 * TabsList is the `role="tablist"` container that owns keyboard navigation. The
 * `segmented` variant is intended for horizontal orientation.
 */
const TabsList = React.forwardRef<HTMLDivElement, TabsListProps>(
  ({ className, variant = "line", children, onKeyDown, ...props }, ref) => {
    const { orientation, setValue, value: selected } = useTabs("TabsList");
    const listRef = React.useRef<HTMLDivElement>(null);
    const setListRef = React.useMemo(
      () => mergeRefs<HTMLDivElement>(listRef, ref),
      [ref],
    );

    const scan = {
      firstEnabled: undefined as string | undefined,
      enabled: new Set<string>(),
    };
    collectTriggerValues(children, scan);
    const hasActiveSelection =
      selected !== undefined && scan.enabled.has(selected);

    const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
      onKeyDown?.(event);
      if (event.defaultPrevented) return;

      const tabs = Array.from(
        listRef.current?.querySelectorAll<HTMLButtonElement>(
          '[role="tab"]:not([disabled])',
        ) ?? [],
      );
      if (tabs.length === 0) return;

      const horizontal = orientation === "horizontal";
      const nextKey = horizontal ? "ArrowRight" : "ArrowDown";
      const prevKey = horizontal ? "ArrowLeft" : "ArrowUp";
      const current = tabs.indexOf(document.activeElement as HTMLButtonElement);

      let nextIndex: number;
      if (event.key === nextKey) {
        nextIndex = current < 0 ? 0 : (current + 1) % tabs.length;
      } else if (event.key === prevKey) {
        nextIndex =
          current < 0
            ? tabs.length - 1
            : (current - 1 + tabs.length) % tabs.length;
      } else if (event.key === "Home") {
        nextIndex = 0;
      } else if (event.key === "End") {
        nextIndex = tabs.length - 1;
      } else {
        return;
      }

      event.preventDefault();
      const target = tabs[nextIndex];
      target.focus();
      const nextValue = target.dataset.value;
      if (nextValue !== undefined) {
        setValue(nextValue);
      }
    };

    const listContextValue = React.useMemo<TabsListContextValue>(
      () => ({
        variant: variant ?? "line",
        firstValue: scan.firstEnabled,
        hasActiveSelection,
      }),
      [variant, scan.firstEnabled, hasActiveSelection],
    );

    return (
      <TabsListContext.Provider value={listContextValue}>
        <div
          {...props}
          ref={setListRef}
          role="tablist"
          aria-orientation={orientation}
          // The tablist delegates arrow/Home/End handling for its tabs; roving
          // tabindex lives on the tabs themselves, so -1 keeps the list out of
          // the Tab order while remaining a valid focus target for the handler.
          tabIndex={-1}
          className={cn(tabsListVariants({ variant, orientation }), className)}
          onKeyDown={handleKeyDown}
        >
          {children}
        </div>
      </TabsListContext.Provider>
    );
  },
);
TabsList.displayName = "TabsList";

const tabsTriggerVariants = cva(
  "inline-flex cursor-pointer items-center justify-center whitespace-nowrap text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50",
  {
    variants: {
      variant: {
        line: "-mb-px h-9 border-b-2 border-transparent px-3 text-muted-foreground hover:text-foreground aria-selected:border-primary aria-selected:text-foreground",
        segmented:
          "h-8 rounded-md px-3 text-muted-foreground hover:text-foreground aria-selected:bg-card aria-selected:text-foreground aria-selected:shadow-[var(--shadow-1)]",
      },
    },
    defaultVariants: {
      variant: "line",
    },
  },
);

interface TabsTriggerProps extends React.ComponentPropsWithoutRef<"button"> {
  value: string;
}

/** TabsTrigger is a `role="tab"` button bound to a panel by value. */
const TabsTrigger = React.forwardRef<HTMLButtonElement, TabsTriggerProps>(
  ({ className, value, disabled, onClick, ...props }, ref) => {
    const { value: selected, setValue, baseId } = useTabs("TabsTrigger");
    const { variant, firstValue, hasActiveSelection } =
      React.useContext(TabsListContext);
    const isSelected = selected === value;
    // Roving tabindex: the selected tab is tabbable; when no tab matches the
    // current value, the first enabled tab is the keyboard entry point so the
    // tablist never becomes Tab-unreachable. A disabled tab is never tabbable
    // (even if it is the selected value).
    const tabbable =
      !disabled &&
      (isSelected || (!hasActiveSelection && value === firstValue));

    return (
      <button
        {...props}
        ref={ref}
        type="button"
        role="tab"
        id={triggerId(baseId, value)}
        aria-selected={isSelected}
        aria-controls={panelId(baseId, value)}
        data-value={value}
        tabIndex={tabbable ? 0 : -1}
        disabled={disabled}
        className={cn(tabsTriggerVariants({ variant }), className)}
        onClick={(event) => {
          onClick?.(event);
          if (!disabled) {
            setValue(value);
          }
        }}
      />
    );
  },
);
TabsTrigger.displayName = "TabsTrigger";

interface TabsContentProps extends React.ComponentPropsWithoutRef<"div"> {
  value: string;
}

interface TabsContentPanelProps extends React.ComponentPropsWithoutRef<"div"> {
  contentValue: string;
  selectedValue: string | undefined;
  baseId: string;
  innerRef: React.Ref<HTMLDivElement>;
}

interface TabsContentPanelState {
  contentValue: string;
  hasBeenSelected: boolean;
}

class TabsContentPanel extends React.Component<
  TabsContentPanelProps,
  TabsContentPanelState
> {
  state: TabsContentPanelState = {
    contentValue: this.props.contentValue,
    hasBeenSelected: this.props.selectedValue === this.props.contentValue,
  };

  static getDerivedStateFromProps(
    props: TabsContentPanelProps,
    state: TabsContentPanelState,
  ): Partial<TabsContentPanelState> | null {
    const isSelected = props.selectedValue === props.contentValue;
    if (state.contentValue !== props.contentValue) {
      return {
        contentValue: props.contentValue,
        hasBeenSelected: isSelected,
      };
    }
    if (isSelected && !state.hasBeenSelected) {
      return { hasBeenSelected: true };
    }
    return null;
  }

  render() {
    const {
      contentValue,
      selectedValue,
      baseId,
      innerRef,
      className,
      children,
      ...props
    } = this.props;
    const isSelected = selectedValue === contentValue;

    return (
      <div
        {...props}
        ref={innerRef}
        role="tabpanel"
        id={panelId(baseId, contentValue)}
        aria-labelledby={triggerId(baseId, contentValue)}
        hidden={!isSelected}
        tabIndex={isSelected ? 0 : -1}
        className={cn("focus-visible:outline-none", className)}
      >
        {this.state.hasBeenSelected ? children : null}
      </div>
    );
  }
}

/** TabsContent is the `role="tabpanel"` for a value. */
const TabsContent = React.forwardRef<HTMLDivElement, TabsContentProps>(
  ({ className, value, children, ...props }, ref) => {
    const { value: selected, baseId } = useTabs("TabsContent");

    return (
      <TabsContentPanel
        {...props}
        contentValue={value}
        selectedValue={selected}
        baseId={baseId}
        innerRef={ref}
        className={className}
      >
        {children}
      </TabsContentPanel>
    );
  },
);
TabsContent.displayName = "TabsContent";

export { Tabs, TabsList, TabsTrigger, TabsContent };
export type { TabsProps, TabsListProps, TabsTriggerProps, TabsContentProps };
