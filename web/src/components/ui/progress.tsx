import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

const progressIndicatorVariants = cva(
  "h-full rounded-full transition-[width] duration-300 ease-out",
  {
    variants: {
      tone: {
        default: "bg-primary",
        success: "bg-success",
        warning: "bg-warning",
        error: "bg-destructive",
        info: "bg-info",
      },
    },
    defaultVariants: {
      tone: "default",
    },
  },
);

interface ProgressProps
  extends
    Omit<React.ComponentPropsWithoutRef<"div">, "role">,
    VariantProps<typeof progressIndicatorVariants> {
  /**
   * Completion amount in the range `[0, max]`. Values are clamped. Omit, pass
   * `null`, or pass a non-finite number (`NaN`/`Infinity`, e.g. from `0/0`) for
   * an indeterminate bar, which animates and reports no `aria-valuenow`.
   */
  value?: number | null;
  /** Upper bound for `value`. Defaults to 100; non-positive values fall back to 100. */
  max?: number;
  /** Accessible name. Provide this or an `aria-labelledby`/`aria-label` prop. */
  label?: string;
  /** Extra classes for the inner fill indicator (the track is styled via `className`). */
  indicatorClassName?: string;
}

/**
 * Progress is the canonical determinate/indeterminate progress bar. It renders
 * an accessible `progressbar` carrying `aria-valuemin`/`aria-valuemax` always
 * and `aria-valuenow` only when determinate (its absence signals indeterminate).
 * `className` styles the outer track (the component root); `indicatorClassName`
 * styles the fill. Pass `label` for the accessible name, or wire
 * `aria-labelledby` to an existing heading.
 */
const Progress = React.forwardRef<HTMLDivElement, ProgressProps>(
  (
    { className, indicatorClassName, tone, value, max = 100, label, ...props },
    ref,
  ) => {
    const safeMax = max > 0 ? max : 100;
    const isDeterminate = typeof value === "number" && Number.isFinite(value);
    const clamped = isDeterminate ? Math.min(Math.max(value, 0), safeMax) : 0;
    const percent = isDeterminate ? (clamped / safeMax) * 100 : 100;

    return (
      <div
        ref={ref}
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={safeMax}
        aria-valuenow={isDeterminate ? clamped : undefined}
        className={cn(
          "h-1.5 w-full overflow-hidden rounded-full bg-muted",
          className,
        )}
        {...props}
      >
        <div
          className={cn(
            progressIndicatorVariants({ tone }),
            !isDeterminate && "animate-pulse motion-reduce:animate-none",
            indicatorClassName,
          )}
          style={{ width: `${percent}%` }}
        />
      </div>
    );
  },
);
Progress.displayName = "Progress";

// eslint-disable-next-line react-refresh/only-export-components
export { Progress, progressIndicatorVariants };
export type { ProgressProps };
