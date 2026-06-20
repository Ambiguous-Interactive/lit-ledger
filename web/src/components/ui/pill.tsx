import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

const pillVariants = cva(
  "inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold transition-colors",
  {
    variants: {
      tone: {
        neutral: "bg-muted text-foreground",
        accent: "bg-accent text-foreground",
        ok: "bg-success-bg text-foreground",
        warn: "bg-warning-bg text-foreground",
        error: "bg-destructive/10 text-foreground",
        info: "bg-info-bg text-foreground",
      },
      size: {
        sm: "px-2 py-0.5 text-[0.6875rem]",
        md: "px-2.5 py-0.5 text-xs",
      },
    },
    defaultVariants: {
      tone: "neutral",
      size: "md",
    },
  },
);

interface PillProps
  extends
    Omit<React.ComponentPropsWithoutRef<"span">, "children">,
    VariantProps<typeof pillVariants> {
  children?: string | number;
  dot?: boolean;
}

const dotClassByTone: Record<NonNullable<PillProps["tone"]>, string> = {
  neutral: "bg-muted-foreground",
  accent: "bg-primary",
  ok: "bg-success",
  warn: "bg-warning",
  error: "bg-destructive",
  info: "bg-info",
};

const Pill = React.forwardRef<HTMLSpanElement, PillProps>(
  (
    {
      className,
      tone: toneProp = "neutral",
      size,
      dot = false,
      children,
      ...props
    },
    ref,
  ) => {
    const tone = toneProp ?? "neutral";
    return (
      <span
        ref={ref}
        className={cn(pillVariants({ tone, size }), className)}
        {...props}
      >
        {dot && (
          <span
            aria-hidden="true"
            className={cn("h-1.5 w-1.5 rounded-full", dotClassByTone[tone])}
          />
        )}
        {children}
      </span>
    );
  },
);
Pill.displayName = "Pill";

// eslint-disable-next-line react-refresh/only-export-components
export { Pill, pillVariants };
export type { PillProps };
