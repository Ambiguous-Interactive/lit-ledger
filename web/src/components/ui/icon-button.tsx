import * as React from "react";
import { Slot } from "@radix-ui/react-slot";
import type { VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

import { buttonVariants } from "./button";

/**
 * Square button sizes. These layer on top of `buttonVariants({ size: "icon" })`
 * (which seeds a square 44px target with no horizontal padding); `tailwind-merge`
 * resolves the conflicting `h-*`/`w-*` utilities so the last value wins.
 */
const iconButtonSizes = {
  sm: "h-8 w-8 [&_svg]:size-4",
  default: "h-11 w-11",
  lg: "h-12 w-12 [&_svg]:size-5",
} as const;

type IconButtonSize = keyof typeof iconButtonSizes;

interface IconButtonProps
  extends
    Omit<React.ComponentPropsWithoutRef<"button">, "aria-label">,
    Pick<VariantProps<typeof buttonVariants>, "variant"> {
  /**
   * Required accessible name. Icon-only buttons have no visible text, so the
   * label is mandatory and is wired to both `aria-label` (for assistive tech)
   * and `title` (for a sighted hover tooltip).
   */
  label: string;
  size?: IconButtonSize;
  asChild?: boolean;
}

/**
 * IconButton is the sanctioned primitive for icon-only buttons. It reuses the
 * `Button` visual contract (variant, hover, focus ring, disabled state) at a
 * square size and forces an accessible name through the required `label` prop.
 * Defaults to the quiet `ghost` variant since icon buttons are typically
 * secondary affordances. See .llm/skills/ui-button-primitives/SKILL.md.
 */
const IconButton = React.forwardRef<HTMLButtonElement, IconButtonProps>(
  (
    {
      className,
      variant = "ghost",
      size = "default",
      label,
      asChild = false,
      title,
      children,
      ...props
    },
    ref,
  ) => {
    const Comp = asChild ? Slot : "button";
    return (
      <Comp
        ref={ref}
        aria-label={label}
        title={title ?? label}
        className={cn(
          buttonVariants({ variant, size: "icon" }),
          iconButtonSizes[size],
          className,
        )}
        {...props}
      >
        {children}
      </Comp>
    );
  },
);
IconButton.displayName = "IconButton";

export { IconButton };
export type { IconButtonProps };
