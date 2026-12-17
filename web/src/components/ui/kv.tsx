import * as React from "react";

import { cn } from "@/lib/utils";

type KVTone = "default" | "muted" | "success" | "warning" | "destructive";

type KVListProps = React.ComponentPropsWithoutRef<"dl">;

interface KVProps extends React.ComponentPropsWithoutRef<"div"> {
  label: React.ReactNode;
  value: React.ReactNode;
  mono?: boolean;
  valueTone?: KVTone;
  labelClassName?: string;
  valueClassName?: string;
}

const valueToneClasses: Record<KVTone, string> = {
  default: "text-foreground",
  muted: "text-muted-foreground",
  success: "text-success-text",
  warning: "text-warning-text",
  destructive: "text-destructive-text",
};

const KVList = React.forwardRef<HTMLDListElement, KVListProps>(
  ({ className, ...props }, ref) => (
    <dl ref={ref} className={cn("grid gap-3", className)} {...props} />
  ),
);
KVList.displayName = "KVList";

const KV = React.forwardRef<HTMLDivElement, KVProps>(
  (
    {
      label,
      value,
      mono = false,
      valueTone = "default",
      className,
      labelClassName,
      valueClassName,
      ...props
    },
    ref,
  ) => (
    <div
      ref={ref}
      className={cn(
        "grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] items-baseline gap-3 py-1",
        className,
      )}
      {...props}
    >
      <dt
        className={cn(
          "min-w-0 text-sm font-medium text-muted-foreground",
          labelClassName,
        )}
      >
        {label}
      </dt>
      <dd
        className={cn(
          "min-w-0 text-right text-sm",
          valueToneClasses[valueTone],
          mono && "font-mono tabular-nums",
          valueClassName,
        )}
      >
        {value}
      </dd>
    </div>
  ),
);
KV.displayName = "KV";

export { KV, KVList };
export type { KVListProps, KVProps, KVTone };
