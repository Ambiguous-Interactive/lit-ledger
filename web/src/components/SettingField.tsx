import { RotateCcw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { SliderWithInput } from "@/components/ui/slider-with-input";
import { Textarea } from "@/components/ui/textarea";
import { Switch } from "@/components/ui/switch";
import { Badge } from "@/components/ui/badge";
import { PathInputWithBrowser } from "@/components/filesystem";
import type { Setting } from "@/lib/settings-registry";

// clampRatio coerces an unbounded numeric input into the [0.0, 1.0]
// range KindRatio enforces server-side. NaN / Infinity / non-finite
// inputs collapse to 0; this matches the backend's validateRatio
// rejection of the same shapes (the slider control prevents typing
// such values, but the paired numeric override input does NOT, so the
// clamp is the second line of defense before persistence).
function clampRatio(n: number): number {
  if (!Number.isFinite(n)) return 0;
  if (n < 0) return 0;
  if (n > 1) return 1;
  return n;
}

// -----------------------------------------------------------------------------
// SettingField — generic renderer for one entry from the settings registry
// (Phase 7 §4).
//
// The component picks the right input control based on `setting.kind`:
//
//   bool       → Radix checkbox (existing UI primitive)
//   string     → <Input>; password type when sensitivity > "public"
//   int        → <Input type="number">
//   url        → <Input type="url">
//   path       → <PathInputWithBrowser> (per .llm/skills/ui-path-inputs/SKILL.md)
//   enum       → <Select> with `setting.options` mapped to <option>
//   json       → <Textarea> as a fallback for complex shapes
//   dependency → read-only stub; the inline mode toggle is rendered by
//                `<DependencyModeToggle>` from the parent context (the
//                dependency settings carry no value of their own — see
//                the registry mirror's note about KindDependency entries
//                always carrying `default: null`).
//
// "Modified" badge: appears beside the label when `currentValue !==
// setting.default`. The badge is a quick visual pre-check for the reset
// affordance; the actual reset button is only rendered when:
//   1. The field is modified.
//   2. The caller passed an `onReset` handler (parent owns the API call).
//   3. The registry declares the setting as `resetable=true`.
//
// Secret fields render `***` in read-only form. A "Test connection" button
// is reserved for Phase 6's planned test endpoint; for now the button is
// simply hidden so the component never appears half-implemented.
// -----------------------------------------------------------------------------

export interface SettingFieldProps {
  setting: Setting;
  currentValue: string | null;
  onChange: (newValue: string) => void;
  /** When undefined, the inline reset button is hidden. Pass a handler
   *  even for read-only contexts that want the visual cue suppressed. */
  onReset?: () => void;
  disabled?: boolean;
}

function isBoolValue(value: string | null): boolean {
  // The Go `FormatDefault` writes `"true"`/`"false"` as the canonical
  // string form; treat anything else (incl. null) as false.
  return value === "true";
}

export function SettingField({
  setting,
  currentValue,
  onChange,
  onReset,
  disabled,
}: SettingFieldProps) {
  const isModified = currentValue !== setting.default;
  const showResetButton =
    isModified && setting.resetable && onReset !== undefined;
  const fieldId = `setting-${setting.key}`;
  const descriptionId = `${fieldId}-desc`;

  // Header: label + Modified badge + (when applicable) inline reset button.
  const header = (
    <div className="flex items-center justify-between gap-2">
      <label htmlFor={fieldId} className="text-sm font-medium text-foreground">
        {setting.label}
        {isModified && (
          <Badge
            variant="secondary"
            className="ml-2 align-middle"
            aria-hidden="true"
          >
            Modified
          </Badge>
        )}
      </label>
      {showResetButton && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onReset}
          disabled={disabled}
          aria-label={`Reset ${setting.label} to default`}
          data-testid={`reset-${setting.key}`}
        >
          <RotateCcw className="h-3.5 w-3.5" />
          Reset
        </Button>
      )}
    </div>
  );

  const description = setting.description ? (
    <p id={descriptionId} className="text-xs text-muted-foreground">
      {setting.description}
    </p>
  ) : null;

  // Secret renderer — server never returns the value, just a redaction
  // sentinel. The user resets via the per-field reset action; a future
  // "Test connection" affordance will live alongside this branch.
  if (setting.sensitivity === "secret") {
    return (
      <div
        className="flex flex-col gap-1.5"
        data-testid={`field-${setting.key}`}
      >
        {header}
        {description}
        <Input
          id={fieldId}
          value="***"
          readOnly
          aria-readonly="true"
          aria-describedby={description ? descriptionId : undefined}
          className="font-mono"
        />
      </div>
    );
  }

  // The actual input control varies by Kind. Keep one return per branch
  // (vs. a giant ternary) so the JSX stays grep-friendly.
  let control: React.ReactNode;
  switch (setting.kind) {
    case "bool":
      control = (
        <div className="flex items-center gap-2">
          <Switch
            id={fieldId}
            checked={isBoolValue(currentValue)}
            onCheckedChange={(next) => onChange(next ? "true" : "false")}
            disabled={disabled}
            aria-describedby={description ? descriptionId : undefined}
          />
          <span className="text-sm text-muted-foreground">
            {isBoolValue(currentValue) ? "Enabled" : "Disabled"}
          </span>
        </div>
      );
      break;
    case "int":
      control = (
        <Input
          id={fieldId}
          type="number"
          value={currentValue ?? ""}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
        />
      );
      break;
    case "ratio": {
      // KindRatio renders as the canonical SliderWithInput composite
      // (slider + numeric override + commit-on-blur semantics). The
      // backend stores the value as a 2-decimal string ("0.85") so we
      // serialize back to that shape via `toFixed(2)` in the
      // onValueChange handler — the parent's dirty-tracking and Reset
      // button logic stays unchanged regardless of which control the
      // user touched. The composite's aria-label is suffixed with
      // " value" by SliderWithInput on the inner <input>, so the
      // legacy "<label> numeric override" SR text becomes
      // "<label> numeric override value" — still distinct from the
      // slider's accessible name and still findable via the
      // /numeric override/ matcher in tests.
      const parsed = clampRatio(parseFloat(currentValue ?? "") || 0);
      control = (
        <SliderWithInput
          id={fieldId}
          value={parsed}
          onValueChange={(next) => onChange(clampRatio(next).toFixed(2))}
          min={0}
          max={1}
          step={0.01}
          decimals={2}
          disabled={disabled}
          aria-label={setting.label}
          aria-describedby={description ? descriptionId : undefined}
        />
      );
      break;
    }
    case "url":
      control = (
        <Input
          id={fieldId}
          type="url"
          value={currentValue ?? ""}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
        />
      );
      break;
    case "path":
      control = (
        <PathInputWithBrowser
          id={fieldId}
          value={currentValue ?? ""}
          onChange={onChange}
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
        />
      );
      break;
    case "enum":
      control = (
        <Select
          id={fieldId}
          value={currentValue ?? setting.default ?? ""}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
        >
          {setting.options.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </Select>
      );
      break;
    case "json":
      control = (
        <Textarea
          id={fieldId}
          value={currentValue ?? ""}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          rows={6}
          className="font-mono text-xs"
          aria-describedby={description ? descriptionId : undefined}
        />
      );
      break;
    case "dependency":
      // The dependency mode toggle is owned by `<DependencyModeToggle>`
      // mounted from a parent context (Settings page / SetupWizard); a
      // bare KindDependency setting renders as a read-only label so it
      // still appears in search results without offering an editable
      // surface that would conflict with the toggle.
      control = (
        <div className="rounded-md border border-border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
          Managed by the dependency status panel.
        </div>
      );
      break;
    case "string":
    default: {
      // `redactInList` settings carry `***` from `/api/config` list calls
      // but the per-key fetch returns the raw value. Render a password
      // input so the value is masked in the DOM by default.
      const isMasked = setting.sensitivity === "redactInList";
      control = (
        <Input
          id={fieldId}
          type={isMasked ? "password" : "text"}
          value={currentValue ?? ""}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          aria-describedby={description ? descriptionId : undefined}
          autoComplete={isMasked ? "off" : undefined}
        />
      );
      break;
    }
  }

  return (
    <div
      className="flex flex-col gap-1.5"
      data-testid={`field-${setting.key}`}
      data-setting-key={setting.key}
    >
      {header}
      {description}
      {control}
    </div>
  );
}
