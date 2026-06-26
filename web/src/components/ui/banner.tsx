import * as React from "react";
import { X, type LucideIcon } from "lucide-react";
import { cva, type VariantProps } from "class-variance-authority";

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

const bannerVariants = cva(
  "flex items-start gap-3 rounded-md border p-3 text-sm",
  {
    variants: {
      tone: statusToneSurface,
    },
    defaultVariants: {
      tone: "info",
    },
  },
);

type BannerTone = StatusTone;

interface BannerProps
  extends
    Omit<React.ComponentPropsWithoutRef<"div">, "title">,
    VariantProps<typeof bannerVariants> {
  /** Bold lead-in line. */
  title?: React.ReactNode;
  /** Override the tone's default leading icon. Pass `null` to omit it. */
  icon?: LucideIcon | null;
  /** When provided, renders a dismiss control wired to this handler. */
  onDismiss?: () => void;
  /**
   * Live-region politeness. Defaults to `alert` for the error tone (a failed
   * user intent) and `status` otherwise, per the design-system rules. Override
   * when the tone does not match urgency.
   */
  role?: "status" | "alert";
}

/**
 * Banner is the inline status/callout primitive for non-transient messages
 * (form errors, degraded modes, informational notes). For transient,
 * auto-dismissing feedback use the Toast system instead.
 */
const Banner = React.forwardRef<HTMLDivElement, BannerProps>(
  (
    { className, tone, title, icon, onDismiss, role, children, ...props },
    ref,
  ) => {
    const resolvedTone: BannerTone = tone ?? "info";
    const Icon = icon === null ? null : (icon ?? statusToneIcon[resolvedTone]);
    const resolvedRole = role ?? statusToneRole(resolvedTone);
    const renderedTitle = normalizeRenderableSlot(title);
    const renderedChildren = normalizeRenderableSlot(children);

    return (
      <div
        ref={ref}
        role={resolvedRole}
        className={cn(bannerVariants({ tone: resolvedTone }), className)}
        {...props}
      >
        {Icon && (
          <Icon
            aria-hidden="true"
            className={cn(
              "mt-0.5 size-4 shrink-0",
              statusToneIconColor[resolvedTone],
            )}
          />
        )}
        <div className="min-w-0 flex-1 space-y-1">
          {renderedTitle !== null && (
            <div
              data-banner-title="true"
              className="font-semibold leading-snug"
            >
              {renderedTitle}
            </div>
          )}
          {renderedChildren !== null && (
            <div
              data-banner-body="true"
              className="text-muted-foreground [&_a]:text-primary [&_a]:underline"
            >
              {renderedChildren}
            </div>
          )}
        </div>
        {onDismiss && (
          <IconButton
            label="Dismiss"
            size="sm"
            variant="ghost"
            className="-mr-1 -mt-1 shrink-0"
            onClick={onDismiss}
          >
            <X aria-hidden="true" />
          </IconButton>
        )}
      </div>
    );
  },
);
Banner.displayName = "Banner";

// eslint-disable-next-line react-refresh/only-export-components
export { Banner, bannerVariants };
export type { BannerProps, BannerTone };
