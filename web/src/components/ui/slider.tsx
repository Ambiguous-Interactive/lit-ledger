import * as React from "react";
import * as SliderPrimitive from "@radix-ui/react-slider";

import { cn } from "@/lib/utils";

// Slider — a single-thumb range control over Radix's `react-slider`
// primitive. The shape mirrors `checkbox.tsx`: a `forwardRef` that
// pipes the consumer's ref into the Radix root and merges the
// consumer's `className` over the brand-aligned defaults.
//
// Tailwind classes follow the project's design tokens (`bg-primary`,
// `bg-secondary`, `ring-primary`, `ring-offset-background`) so the
// slider visually agrees with `Checkbox`, `Button`, and `Input`. The
// track is full-width and `h-2`; the range fills with `bg-primary`;
// the thumb is a circle with the same focus-ring treatment as the
// checkbox (2px ring, offset, primary color).
//
// Accessibility:
//
//   - Radix wires `role="slider"`, `aria-valuemin`, `aria-valuemax`,
//     and `aria-valuenow` automatically.
//   - Keyboard support is built in (Arrow keys ±step, Home → min,
//     End → max, PageUp/PageDown ±10*step).
//   - The consumer is responsible for `aria-label` or
//     `aria-labelledby` on the root — the renderer in SettingField
//     pairs the slider with the field's <label htmlFor=...> via
//     aria-labelledby.
//
// Single-thumb only: callers pass `value={[n]}` and receive
// `onValueChange={([n]) => ...}`. A range-slider variant would
// require a second `<Thumb>` and a `data-orientation`-aware focus
// strategy; out of scope for the current SettingField usage.
const Slider = React.forwardRef<
  React.ElementRef<typeof SliderPrimitive.Root>,
  React.ComponentPropsWithoutRef<typeof SliderPrimitive.Root>
>(({ className, ...props }, ref) => (
  <SliderPrimitive.Root
    ref={ref}
    className={cn(
      "relative flex w-full touch-none select-none items-center",
      className,
    )}
    {...props}
  >
    <SliderPrimitive.Track className="relative h-2 w-full grow overflow-hidden rounded-full bg-secondary">
      <SliderPrimitive.Range className="absolute h-full bg-primary" />
    </SliderPrimitive.Track>
    <SliderPrimitive.Thumb
      className={cn(
        "block h-4 w-4 rounded-full border border-primary bg-background shadow-sm transition-colors",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background",
        "disabled:pointer-events-none disabled:opacity-50",
      )}
    />
  </SliderPrimitive.Root>
));
Slider.displayName = SliderPrimitive.Root.displayName;

export { Slider };
