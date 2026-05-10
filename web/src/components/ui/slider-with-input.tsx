import * as React from "react";

import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Slider } from "@/components/ui/slider";

// SliderWithInput — composite control that pairs a Radix Slider with a
// numeric <Input> mirror so an operator can either drag the slider for
// quick approximate adjustments or type a precise value into the input
// for fine-grained overrides. Designed for bounded ratios / percents
// (defaults `[0, 1]`) but the bounds and step are configurable so the
// same primitive can host any bounded numeric setting.
//
// Behaviors that distinguish this from a bare `<input type="number">`:
//
//   - The input keeps an internal `inputText` state mirror so half-typed
//     values like `"0."` (no digit yet), `"-"`, or an empty string
//     during a delete-then-retype don't snap the slider back to the
//     last committed numeric value. The input only commits to the
//     parent (`onValueChange`) on blur, Enter, or Escape (where
//     Escape REVERTS to the last committed value).
//   - Dragging the slider commits IMMEDIATELY (matches the standard
//     slider UX) and the input's text is updated to the new value so
//     the two controls stay visually synchronized.
//   - Non-numeric text (`"abc"`) does NOT call onValueChange; the input
//     is marked `aria-invalid="true"` and visually flagged with
//     `border-destructive` so screen readers and sighted users both
//     see the rejection without losing the typed text. The next valid
//     keystroke clears the invalid state.
//   - Out-of-range values are clamped to `[min, max]` on commit and the
//     input text is rewritten to the clamped value so the user sees
//     what was actually accepted.
//   - Optional `onReset` renders a small ghost "Reset" button after the
//     input — used by the EnrichmentFilterDialog to restore the
//     server-default sentinel (`null` in caller state).
//
// Layout: slider grows to fill the row (`flex-1`); input is a fixed
// `w-20` (5rem) box on the right — wide enough for 4-character
// signed-decimal display values like `"-0.50"` without truncation;
// Reset (when present) follows. Tailwind classes are consistent with
// the project's existing UI primitives (`Input`, `Button`, `Slider`)
// so the composite slots cleanly into any form that already uses
// those tokens.
//
// Accessibility:
//
//   - The Slider gets `aria-label` from the prop (Radix wires
//     `role="slider"`, `aria-valuemin/max/now` automatically).
//   - The Input gets the same `aria-label` suffixed with " value" so
//     screen-reader users hear them as a paired control rather than
//     one anonymous extra textbox.
//   - The Input's `onKeyDown` handles Enter (commit) and Escape (revert)
//     for keyboard-only operation; the Slider's keyboard handling is
//     inherited from Radix (Arrow keys ±step, Home/End, PgUp/PgDn).
//   - The Reset button always carries an accessible name via its text
//     children (default "Reset"; configurable via `resetLabel`).
//   - The Input is the de-facto labeled control for the composite (the
//     Radix Slider thumb is not a `<label htmlFor>` target). Callers
//     pass `id` to wire up `<label htmlFor={id}>` and
//     `aria-describedby` to point at any external description text;
//     both attributes are forwarded onto the inner `<input>` element.
//
// First adopter: EnrichmentFilterDialog (confidence floor). The
// SettingField KindRatio renderer is migrated to use this composite as
// of the same change so the two surfaces stay visually consistent.
export interface SliderWithInputProps {
  /** Controlled numeric value, expected to lie within `[min, max]`. */
  value: number;
  /** Called when the value commits (slider drag, input blur, Enter). */
  onValueChange: (n: number) => void;
  /** Lower bound (inclusive). Defaults to 0. */
  min?: number;
  /** Upper bound (inclusive). Defaults to 1. */
  max?: number;
  /** Slider step granularity. Defaults to 0.01. The input accepts any
   * finer value the user types — only the slider is quantized. */
  step?: number;
  /** Decimal places shown in the input's display value. Defaults to 2. */
  decimals?: number;
  /** When true, both slider and input are disabled. */
  disabled?: boolean;
  /** Forwarded to the Slider's accessible name AND used (with " value"
   * suffix) on the Input so the composite has two distinguishable
   * a11y handles. */
  "aria-label"?: string;
  /** Forwarded to the inner `<input>` element. The input is the
   * de-facto labeled control for this composite (the Radix Slider
   * thumb is not a `<label htmlFor>` target), so callers wire their
   * `<label htmlFor={id}>` to this `id`. */
  id?: string;
  /** Forwarded to the inner `<input>` so screen readers announce the
   * caller's description text (typically a sibling `<p>` carrying the
   * help blurb) when the input gets focus. */
  "aria-describedby"?: string;
  /** Forwarded to the outer wrapper for test selectors. */
  "data-testid"?: string;
  /** Forwarded to the underlying numeric `<input>` so existing test
   * selectors (e.g. the EnrichmentFilterDialog's
   * `confidence-floor-input`) keep working unchanged. */
  inputTestId?: string;
  /** When provided, renders a Reset button after the input that calls
   * this handler on click. The handler is responsible for restoring
   * whatever sentinel the parent uses (`null` for "use server
   * default"); this component does not interpret the reset semantics. */
  onReset?: () => void;
  /** Visible label for the Reset button. Defaults to "Reset". */
  resetLabel?: string;
  /** Extra classes merged onto the outer wrapper. */
  className?: string;
}

/**
 * formatDisplay rounds `value` to `decimals` places using `toFixed`,
 * which is the standard Number-to-decimal-string serialization. We
 * accept the standard half-to-even rounding bias because it matches
 * what the backend's `KindRatio` settings round-trip through.
 */
function formatDisplay(value: number, decimals: number): string {
  if (!Number.isFinite(value)) return "";
  return value.toFixed(decimals);
}

function clamp(value: number, min: number, max: number): number {
  if (value < min) return min;
  if (value > max) return max;
  return value;
}

export function SliderWithInput({
  value,
  onValueChange,
  min = 0,
  max = 1,
  step = 0.01,
  decimals = 2,
  disabled = false,
  "aria-label": ariaLabel,
  id,
  "aria-describedby": ariaDescribedBy,
  "data-testid": dataTestId,
  inputTestId,
  onReset,
  resetLabel = "Reset",
  className,
}: SliderWithInputProps) {
  // The internal `inputText` mirror is what the user actually sees in
  // the input. It's seeded from `value` on mount and re-synced whenever
  // `value` changes from outside (parent reset, slider drag, Enter
  // commit). While the user is typing, this state is the single source
  // of truth — only on commit do we parse it back to a number and
  // bubble through `onValueChange`.
  const [inputText, setInputText] = React.useState<string>(() =>
    formatDisplay(value, decimals),
  );
  const [invalid, setInvalid] = React.useState(false);

  // Mirror external value changes into the input text so a parent-driven
  // value update (e.g. slider drag → onValueChange → controlled value
  // prop changes) keeps the input visually synchronized. Skip the
  // re-sync while the input is focused because that would clobber a
  // half-typed value the user is in the middle of editing.
  const inputRef = React.useRef<HTMLInputElement | null>(null);
  React.useEffect(() => {
    if (inputRef.current && document.activeElement === inputRef.current) {
      // User is mid-edit; do not interrupt their typed text.
      return;
    }
    setInputText(formatDisplay(value, decimals));
    setInvalid(false);
  }, [value, decimals]);

  const commit = React.useCallback(
    (raw: string) => {
      const parsed = parseFloat(raw);
      if (!Number.isFinite(parsed)) {
        // Non-numeric — leave the controlled value untouched and flag
        // the input. Caller sees no `onValueChange`.
        setInvalid(true);
        return;
      }
      const clamped = clamp(parsed, min, max);
      setInvalid(false);
      // Always rewrite the visible text to the clamped + formatted form
      // so the user can see "you typed 1.5, we accepted 1.00".
      setInputText(formatDisplay(clamped, decimals));
      onValueChange(clamped);
    },
    [decimals, max, min, onValueChange],
  );

  const handleSliderChange = React.useCallback(
    (values: number[]) => {
      const next = values[0];
      if (!Number.isFinite(next)) return;
      const clamped = clamp(next, min, max);
      setInvalid(false);
      setInputText(formatDisplay(clamped, decimals));
      onValueChange(clamped);
    },
    [decimals, max, min, onValueChange],
  );

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setInputText(e.target.value);
    // Live-clear the invalid flag the moment the user keeps typing —
    // we don't re-validate until commit so half-typed values like "0."
    // remain unflagged.
    if (invalid) setInvalid(false);
  };

  const handleInputBlur = () => {
    commit(inputText);
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      commit(inputText);
    } else if (e.key === "Escape") {
      e.preventDefault();
      // Revert to the last committed value's text representation.
      setInputText(formatDisplay(value, decimals));
      setInvalid(false);
    }
  };

  const inputAriaLabel = ariaLabel ? `${ariaLabel} value` : undefined;

  return (
    <div
      className={cn("flex items-center gap-3", className)}
      data-testid={dataTestId}
    >
      <Slider
        min={min}
        max={max}
        step={step}
        value={[clamp(value, min, max)]}
        onValueChange={handleSliderChange}
        disabled={disabled}
        aria-label={ariaLabel}
        className="flex-1"
      />
      <Input
        ref={inputRef}
        id={id}
        type="text"
        inputMode="decimal"
        value={inputText}
        onChange={handleInputChange}
        onBlur={handleInputBlur}
        onKeyDown={handleInputKeyDown}
        disabled={disabled}
        aria-label={inputAriaLabel}
        aria-describedby={ariaDescribedBy}
        aria-invalid={invalid || undefined}
        data-testid={inputTestId}
        className={cn(
          "w-20 text-right font-mono",
          invalid && "border-destructive focus-visible:ring-destructive",
        )}
      />
      {onReset !== undefined && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onReset}
          disabled={disabled}
        >
          {resetLabel}
        </Button>
      )}
    </div>
  );
}
