import { AlertTriangle, ExternalLink } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { Setting } from "@/lib/settings-registry";
import type { DependencyMode } from "@/lib/types";

// -----------------------------------------------------------------------------
// DependencyModeToggle — inline `auto` / `external` switch (Phase 7 §8).
//
// Used by the Settings page next to per-dep cards and by the SetupWizard's
// Calibre + LLM steps before path inputs. When the supervisor isn't
// reachable, `auto` is disabled and we surface a one-line remediation
// pointing to the docs / wizard help. Choosing `external` is always safe
// — that path is a no-op (the supervisor only matters for ModeAuto).
//
// The component is purely presentational; the parent owns the actual
// `setConfig` mutation and surfaces the result.
// -----------------------------------------------------------------------------

export interface DependencyModeToggleProps {
  /** The `dep.<id>.mode` setting from the registry. Used for the visible
   *  label / description (the toggle doesn't read the kind itself — the
   *  value space is fixed at `auto` | `external`). */
  setting: Setting;
  currentMode: DependencyMode;
  onModeChange: (next: DependencyMode) => void;
  /** When false, `auto` is grayed out and a remediation banner appears
   *  underneath the toggle. */
  supervisorReachable: boolean;
  /** Optional URL pointing to the doc / wizard help for the supervisor.
   *  Defaults to "#" so the component renders sensibly under tests. */
  docsHref?: string;
  disabled?: boolean;
}

const MODES: ReadonlyArray<{
  value: DependencyMode;
  label: string;
  hint: string;
}> = [
  {
    value: "auto",
    label: "Auto",
    hint: "lit-ledger-supervisor manages a sidecar container",
  },
  {
    value: "external",
    label: "External",
    hint: "Point at a service you already run",
  },
];

export function DependencyModeToggle({
  setting,
  currentMode,
  onModeChange,
  supervisorReachable,
  docsHref = "#",
  disabled = false,
}: DependencyModeToggleProps) {
  return (
    <div
      className="flex flex-col gap-2"
      data-testid={`dep-mode-toggle-${setting.key}`}
      data-setting-key={setting.key}
    >
      <span className="text-sm font-medium text-foreground">
        {setting.label}
      </span>
      <div className="inline-flex items-center gap-2">
        {MODES.map((mode) => {
          const isActive = currentMode === mode.value;
          const autoBlocked =
            mode.value === "auto" && !supervisorReachable;
          return (
            <Button
              key={mode.value}
              type="button"
              variant={isActive ? "default" : "outline"}
              size="sm"
              onClick={() => onModeChange(mode.value)}
              disabled={disabled || autoBlocked}
              aria-pressed={isActive}
              title={autoBlocked ? "Supervisor unreachable" : mode.hint}
              data-testid={`dep-mode-${mode.value}`}
            >
              {mode.label}
            </Button>
          );
        })}
      </div>
      {!supervisorReachable && (
        <div
          role="status"
          className="flex items-start gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground"
          data-testid={`dep-mode-toggle-warning-${setting.key}`}
        >
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          <div className="flex flex-col gap-1">
            <span>
              Auto-host requires the lit-ledger-supervisor sidecar.
              External mode works without it.
            </span>
            <a
              href={docsHref}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 text-primary underline-offset-2 hover:underline"
            >
              Show me how
              <ExternalLink className="h-3 w-3" />
            </a>
          </div>
        </div>
      )}
    </div>
  );
}
