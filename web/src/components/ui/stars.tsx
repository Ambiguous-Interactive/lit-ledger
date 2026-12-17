import * as React from "react";
import { Star } from "lucide-react";

import { cn } from "@/lib/utils";

type StarsSize = "sm" | "md" | "lg";

interface StarsProps extends React.HTMLAttributes<HTMLDivElement> {
  value: number;
  max?: number;
  label?: string;
  readOnly?: boolean;
  disabled?: boolean;
  size?: StarsSize;
  onValueChange?: (value: number) => void;
}

const sizeClasses: Record<StarsSize, string> = {
  sm: "h-4 w-4",
  md: "h-5 w-5",
  lg: "h-6 w-6",
};

function clampRating(value: number, max: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(max, Math.round(value)));
}

function clampInteractiveRating(value: number, max: number): number {
  if (!Number.isFinite(value)) return 1;
  return Math.max(1, Math.min(max, Math.round(value)));
}

function starLabel(value: number): string {
  return `${value} star${value === 1 ? "" : "s"}`;
}

const Stars = React.forwardRef<HTMLDivElement, StarsProps>(
  (
    {
      value,
      max = 5,
      label = "Rating",
      readOnly = false,
      disabled = false,
      size = "md",
      onValueChange,
      className,
      ...props
    },
    ref,
  ) => {
    const normalizedMax = Math.max(1, Math.floor(max));
    const normalizedValue = clampRating(value, normalizedMax);
    const [previewValue, setPreviewValue] = React.useState<number | null>(null);
    const displayValue = previewValue ?? normalizedValue;
    const interactive = !readOnly && onValueChange !== undefined;
    const iconClassName = sizeClasses[size];

    const commitValue = (nextValue: number) => {
      if (disabled || !interactive) return;
      onValueChange(clampInteractiveRating(nextValue, normalizedMax));
    };

    const handleKeyDown = (
      event: React.KeyboardEvent<HTMLButtonElement>,
      star: number,
    ) => {
      switch (event.key) {
        case "ArrowRight":
        case "ArrowUp":
          event.preventDefault();
          commitValue(star + 1);
          break;
        case "ArrowLeft":
        case "ArrowDown":
          event.preventDefault();
          commitValue(star - 1);
          break;
        case "Home":
          event.preventDefault();
          commitValue(1);
          break;
        case "End":
          event.preventDefault();
          commitValue(normalizedMax);
          break;
      }
    };

    if (!interactive) {
      return (
        <div
          ref={ref}
          role="img"
          aria-label={`${label}: ${normalizedValue} out of ${normalizedMax} stars`}
          className={cn("inline-flex items-center gap-1", className)}
          {...props}
        >
          {Array.from({ length: normalizedMax }, (_, index) => {
            const star = index + 1;
            const filled = star <= normalizedValue;
            return (
              <Star
                key={star}
                aria-hidden="true"
                data-star-filled={filled ? "true" : "false"}
                className={cn(
                  iconClassName,
                  filled
                    ? "fill-current text-warning"
                    : "fill-none text-muted-foreground/40",
                )}
              />
            );
          })}
        </div>
      );
    }

    return (
      <div
        ref={ref}
        role="radiogroup"
        aria-label={label}
        tabIndex={-1}
        className={cn("inline-flex items-center gap-1", className)}
        onMouseLeave={() => setPreviewValue(null)}
        {...props}
      >
        {Array.from({ length: normalizedMax }, (_, index) => {
          const star = index + 1;
          const filled = star <= displayValue;
          return (
            <button
              key={star}
              type="button"
              role="radio"
              aria-checked={star === normalizedValue}
              aria-label={starLabel(star)}
              disabled={disabled}
              className={cn(
                "rounded-sm text-muted-foreground/40 transition-[color,transform] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50",
                disabled
                  ? "cursor-not-allowed"
                  : "cursor-pointer hover:scale-110 hover:text-warning",
                filled && "text-warning",
              )}
              onMouseEnter={() => !disabled && setPreviewValue(star)}
              onFocus={() => !disabled && setPreviewValue(star)}
              onBlur={() => setPreviewValue(null)}
              onClick={() => commitValue(star)}
              onKeyDown={(event) => handleKeyDown(event, star)}
            >
              <Star
                aria-hidden="true"
                data-star-filled={filled ? "true" : "false"}
                className={cn(
                  iconClassName,
                  filled ? "fill-current" : "fill-none",
                )}
              />
            </button>
          );
        })}
      </div>
    );
  },
);
Stars.displayName = "Stars";

export { Stars };
export type { StarsProps, StarsSize };
