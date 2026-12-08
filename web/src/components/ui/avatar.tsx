import * as React from "react";
import { User } from "lucide-react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

const avatarVariants = cva(
  "relative inline-flex shrink-0 select-none items-center justify-center overflow-hidden rounded-full bg-accent font-semibold uppercase text-accent-foreground",
  {
    variants: {
      size: {
        sm: "h-7 w-7 text-[0.625rem]",
        md: "h-9 w-9 text-xs",
        lg: "h-12 w-12 text-sm",
      },
    },
    defaultVariants: {
      size: "md",
    },
  },
);

/**
 * Derives up to two uppercase initials from a display name. A multi-word name
 * uses the first and last word's first letter; a single word uses its first
 * two letters. Returns "" for a blank name so the icon fallback renders.
 */
function initialsFromName(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) {
    return "";
  }
  if (parts.length === 1) {
    return parts[0].slice(0, 2).toUpperCase();
  }
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

interface AvatarProps
  extends
    Omit<React.ComponentPropsWithoutRef<"span">, "role">,
    VariantProps<typeof avatarVariants> {
  /** Display name used for the accessible label and the initials fallback. */
  name: string;
  /** Optional image URL. Falls back to initials when absent or on load error. */
  src?: string | null;
}

/**
 * Avatar renders a user/contact image with a graceful fallback chain:
 * image → initials → generic person icon. When the image renders it carries
 * the `name` as alt text; otherwise the wrapper exposes `role="img"` with the
 * name as its accessible label so assistive tech announces identity either way.
 */
const Avatar = React.forwardRef<HTMLSpanElement, AvatarProps>(
  ({ className, size, name, src, ...props }, ref) => {
    const [errored, setErrored] = React.useState(false);
    const [renderedSrc, setRenderedSrc] = React.useState(src);

    // Reset the error latch during render whenever the source changes, so a
    // previously-failed avatar retries when reassigned a new URL. An effect
    // would paint the stale fallback first and render twice.
    if (src !== renderedSrc) {
      setRenderedSrc(src);
      setErrored(false);
    }

    const showImage = Boolean(src) && !errored;
    const initials = initialsFromName(name);

    return (
      <span
        ref={ref}
        className={cn(avatarVariants({ size }), className)}
        {...(showImage ? {} : { role: "img", "aria-label": name })}
        {...props}
      >
        {showImage ? (
          // onError is a resource load-failure hook (not a user interaction);
          // it drives the graceful fallback to initials when the URL is broken.
          // oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
          <img
            src={src ?? undefined}
            alt={name}
            className="h-full w-full object-cover"
            onError={() => setErrored(true)}
          />
        ) : initials ? (
          <span aria-hidden="true">{initials}</span>
        ) : (
          <User aria-hidden="true" className="h-1/2 w-1/2" />
        )}
      </span>
    );
  },
);
Avatar.displayName = "Avatar";

// oxlint-disable-next-line react/only-export-components
export { Avatar, avatarVariants };
export type { AvatarProps };
