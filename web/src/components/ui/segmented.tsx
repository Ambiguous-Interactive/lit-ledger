import * as React from "react";

import { cn } from "@/lib/utils";

type SegmentedSize = "sm" | "md";

interface SegmentedOption<TValue extends string = string> {
  value: TValue;
  label: React.ReactNode;
  disabled?: boolean;
  title?: string;
  icon?: React.ReactNode;
  "data-testid"?: string;
}

interface SegmentedProps<TValue extends string = string> extends Omit<
  React.HTMLAttributes<HTMLDivElement>,
  "onChange" | "onKeyDown"
> {
  value: TValue;
  options: ReadonlyArray<SegmentedOption<TValue>>;
  onValueChange: (value: TValue) => void;
  size?: SegmentedSize;
  disabled?: boolean;
}

const sizeClasses: Record<SegmentedSize, string> = {
  sm: "h-8 px-3 text-xs",
  md: "h-9 px-4 text-sm",
};

function enabledOptions<TValue extends string>(
  options: ReadonlyArray<SegmentedOption<TValue>>,
  disabled: boolean,
): Array<SegmentedOption<TValue>> {
  if (disabled) return [];
  return options.filter((option) => !option.disabled);
}

const Segmented = React.forwardRef<HTMLDivElement, SegmentedProps>(
  (
    {
      value,
      options,
      onValueChange,
      size = "md",
      disabled = false,
      className,
      ...props
    },
    ref,
  ) => {
    const buttonRefs = React.useRef(new Map<string, HTMLButtonElement>());
    const activeOptions = enabledOptions(options, disabled);
    const hasSelectedEnabled = activeOptions.some(
      (option) => option.value === value,
    );
    const firstEnabledValue = activeOptions[0]?.value;

    const commitValue = (nextValue: string) => {
      if (disabled) return;
      const option = options.find((candidate) => candidate.value === nextValue);
      if (!option || option.disabled) return;
      onValueChange(nextValue);
    };

    const focusValue = (nextValue: string) => {
      buttonRefs.current.get(nextValue)?.focus();
    };

    const handleKeyDown = (
      event: React.KeyboardEvent<HTMLButtonElement>,
      optionValue: string,
    ) => {
      if (event.defaultPrevented || activeOptions.length === 0) return;

      const currentIndex = activeOptions.findIndex(
        (option) => option.value === optionValue,
      );
      const fallbackIndex = hasSelectedEnabled
        ? activeOptions.findIndex((option) => option.value === value)
        : 0;
      const index = currentIndex >= 0 ? currentIndex : fallbackIndex;

      let nextIndex: number | undefined;
      switch (event.key) {
        case "ArrowRight":
        case "ArrowDown":
          nextIndex = (index + 1) % activeOptions.length;
          break;
        case "ArrowLeft":
        case "ArrowUp":
          nextIndex = (index - 1 + activeOptions.length) % activeOptions.length;
          break;
        case "Home":
          nextIndex = 0;
          break;
        case "End":
          nextIndex = activeOptions.length - 1;
          break;
        default:
          return;
      }

      event.preventDefault();
      const nextValue = activeOptions[nextIndex]?.value;
      if (nextValue === undefined) return;
      focusValue(nextValue);
      commitValue(nextValue);
    };

    return (
      <div
        {...props}
        ref={ref}
        role="radiogroup"
        className={cn(
          "inline-flex items-center gap-1 rounded-lg border border-border bg-muted p-1",
          disabled && "opacity-60",
          className,
        )}
      >
        {options.map((option) => {
          const selected = option.value === value;
          const optionDisabled = disabled || option.disabled === true;
          const tabbable =
            !optionDisabled &&
            (selected ||
              (!hasSelectedEnabled && option.value === firstEnabledValue));
          return (
            <button
              key={option.value}
              ref={(node) => {
                if (node) {
                  buttonRefs.current.set(option.value, node);
                } else {
                  buttonRefs.current.delete(option.value);
                }
              }}
              type="button"
              role="radio"
              aria-checked={selected}
              tabIndex={tabbable ? 0 : -1}
              disabled={optionDisabled}
              title={option.title}
              data-value={option.value}
              data-testid={option["data-testid"]}
              className={cn(
                "inline-flex cursor-pointer items-center justify-center gap-2 whitespace-nowrap rounded-md font-semibold transition-[background,color,box-shadow,transform] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50 disabled:active:translate-y-0",
                sizeClasses[size],
                selected
                  ? "bg-card text-foreground shadow-[var(--shadow-1)]"
                  : "text-muted-foreground hover:bg-hover hover:text-foreground",
              )}
              onClick={() => commitValue(option.value)}
              onKeyDown={(event) => handleKeyDown(event, option.value)}
            >
              {option.icon}
              {option.label}
            </button>
          );
        })}
      </div>
    );
  },
);
Segmented.displayName = "Segmented";

export { Segmented };
export type { SegmentedOption, SegmentedProps, SegmentedSize };
