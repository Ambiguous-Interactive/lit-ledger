import { useEffect, useRef } from "react";
import { AlertTriangle } from "lucide-react";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Badge } from "@/components/ui/badge";
import type { Setting } from "@/lib/settings-registry";

// -----------------------------------------------------------------------------
// ResetConfirmDialog — destructive-action confirmation for "Reset to defaults"
// (Phase 7 §6, Fix 4).
//
// Two modes share the same dialog shell so the per-field reset path
// reuses the multi-key surface (no parallel SinglekeyResetDialog
// component):
//
//   Multi-key mode (default): the parent passes `keysToReset` (already
//     filtered by its own `includeSecrets` mirror), and on confirm the
//     parent fires `POST /api/config/reset` with the explicit list.
//
//   Single-key mode: the parent passes `singleSetting` + `currentValue`
//     and on confirm fires `POST /api/config/{key}/reset?includeSecrets=...`.
//     The "Also wipe credentials" checkbox is rendered ONLY when the
//     setting is `Sensitivity >= redactInList`; for public settings the
//     checkbox is hidden because no opt-in is required (the parent
//     short-circuits and never opens this dialog for public per-field
//     resets — see `Settings.tsx`).
//
// Settings with `Sensitivity >= SensRedactInList` (credentials: API
// keys, tokens, secrets) are preserved across a reset unless the caller
// explicitly passes `includeSecrets=true`. The opt-in is the user's
// affirmative consent to wipe credentials; both the dialog's row list
// AND the parent's `keysToReset` filter must observe the same flag, so
// the flag is owned by the parent and threaded in via `includeSecrets`
// / `onIncludeSecretsChange` — the dialog is fully controlled.
//
// The empty state ("no rows to reset") is context-aware: when the
// parent reports `hasHiddenCredentials=true`, the message coaches the
// user toward the opt-in checkbox instead of falsely claiming there
// is nothing to reset.
//
// Per `.llm/skills/web-accessibility/SKILL.md`: default focus lands on the
// Cancel button, not Confirm. The Dialog primitive handles the focus
// trap; we just point the initial-focus ref at the safer choice.
// -----------------------------------------------------------------------------

export interface ResetConfirmDialogProps {
  open: boolean;
  onClose: () => void;
  /** Called with the user's `includeSecrets` choice. The parent owns the
   *  actual API call and dialog teardown; this component does not close
   *  itself on confirm so the parent can keep it open if the request
   *  fails (showing a toast instead). */
  onConfirm: (includeSecrets: boolean) => void;
  /** Multi-key mode payload. Pre-computed list of registry settings
   *  whose values will revert. Each entry's `default` is the post-reset
   *  target value; the parent is expected to compute this from
   *  `currentValues vs defaults` AND to filter out credential-shaped
   *  (sensitivity != "public") rows when `includeSecrets` is false.
   *  Mutually exclusive with `singleSetting`. */
  keysToReset?: ReadonlyArray<{
    setting: Setting;
    currentValue: string | null;
  }>;
  /** Single-key mode: the registry entry being reset. When provided,
   *  the dialog skips the multi-row table and renders a single-key
   *  confirmation. The "Also wipe credentials" checkbox is shown only
   *  if `singleSetting.sensitivity !== "public"`. Mutually exclusive
   *  with `keysToReset`. */
  singleSetting?: Setting;
  /** Single-key mode: the live value being reset (for the now/default
   *  Badge row). Ignored when `singleSetting` is undefined. */
  singleCurrentValue?: string | null;
  title?: string;
  /** When true, the Confirm button is disabled (e.g. while the parent's
   *  mutation is in flight). */
  isSubmitting?: boolean;
  /** Controlled state: whether the user has opted into wiping
   *  credentials (Sensitivity >= SensRedactInList). The parent owns
   *  this flag because `keysToReset` is computed parent-side and must
   *  reflect the same gate. */
  includeSecrets: boolean;
  /** Setter for the controlled `includeSecrets` flag. Toggling this
   *  causes the parent to recompute `keysToReset` and re-render the
   *  dialog with the updated list/count. */
  onIncludeSecretsChange: (next: boolean) => void;
  /** Multi-key mode: when `keysToReset.length === 0` AND credential-
   *  shaped settings are still drifted (parent-side knows the
   *  unfiltered count), set this to `true` so the empty state coaches
   *  the user toward the opt-in checkbox. */
  hasHiddenCredentials?: boolean;
  /** Backend rejection text to surface inline (e.g. credential reset
   *  attempted without opt-in -> 400, rate limit -> 429). Renders
   *  below the row list, above the footer, with `role="alert"` so
   *  screen readers announce it. The dialog is intentionally NOT
   *  closed by the parent on error so this message stays visible
   *  next to the same Confirm button the user just clicked. */
  errorMessage?: string | null;
}

function renderValue(value: string | null): string {
  if (value === null || value === "") return "(unset)";
  return value;
}

export function ResetConfirmDialog({
  open,
  onClose,
  onConfirm,
  keysToReset,
  singleSetting,
  singleCurrentValue = null,
  title = "Reset settings to defaults",
  isSubmitting = false,
  includeSecrets,
  onIncludeSecretsChange,
  hasHiddenCredentials = false,
  errorMessage = null,
}: ResetConfirmDialogProps) {
  const cancelRef = useRef<HTMLButtonElement>(null);

  // Default focus on Cancel. Run after the Dialog primitive's own
  // requestAnimationFrame focus on the content, hence the layered timing.
  useEffect(() => {
    if (!open) return;
    const id = requestAnimationFrame(() => {
      cancelRef.current?.focus();
    });
    return () => cancelAnimationFrame(id);
  }, [open]);

  // Single-key mode short-circuits to a one-row confirmation; multi-key
  // mode uses the table. Treat "neither provided" as multi-key with an
  // empty list (existing behavior).
  const isSingleKey = singleSetting !== undefined;
  const singleIsCredential =
    isSingleKey && singleSetting!.sensitivity !== "public";
  const showCredentialCheckbox = isSingleKey ? singleIsCredential : true;

  const rows = keysToReset ?? [];
  const count = isSingleKey ? 1 : rows.length;

  // Build the descriptive header message per mode. The empty-state
  // message is context-aware in multi-key mode: when only credentials
  // have drifted, coach the user toward the opt-in checkbox instead of
  // claiming there is nothing to reset.
  let description: React.ReactNode;
  if (isSingleKey) {
    description = (
      <>
        <code className="text-xs">{singleSetting!.key}</code> will revert to its
        default value.
      </>
    );
  } else if (count === 0) {
    description = hasHiddenCredentials
      ? "Only credentials have drifted from defaults. Toggle the checkbox below to include them."
      : "No settings differ from their defaults. There's nothing to reset.";
  } else {
    description = `${count} ${count === 1 ? "setting" : "settings"} will revert to the defaults shown below.`;
  }

  // Confirm-button label: single-key is always "Reset"; multi-key uses
  // the count-aware copy that already shipped.
  const confirmLabel = isSingleKey
    ? isSubmitting
      ? "Resetting…"
      : "Reset"
    : isSubmitting
      ? "Resetting…"
      : `Reset ${count} ${count === 1 ? "setting" : "settings"}`;
  const confirmDisabled = isSubmitting || (!isSingleKey && count === 0);

  const singleTitle = isSingleKey
    ? `Reset ${singleSetting!.label} to default`
    : title;

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-2xl" data-testid="reset-confirm-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <AlertTriangle className="h-5 w-5 text-destructive" />
            {singleTitle}
          </DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>

        {!isSingleKey && count > 0 && (
          <div
            className="max-h-72 overflow-y-auto rounded-md border border-border"
            data-testid="reset-confirm-list"
          >
            <ul className="divide-y divide-border">
              {rows.map(({ setting, currentValue }) => (
                <li
                  key={setting.key}
                  className="flex flex-col gap-1 px-3 py-2"
                  data-setting-key={setting.key}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-medium text-foreground">
                      {setting.label}
                    </span>
                    <code className="text-xs text-muted-foreground">
                      {setting.key}
                    </code>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 text-xs">
                    <Badge variant="outline">
                      now: {renderValue(currentValue)}
                    </Badge>
                    <span className="text-muted-foreground">--</span>
                    <Badge variant="secondary">
                      default: {renderValue(setting.default)}
                    </Badge>
                    {setting.sensitivity !== "public" && (
                      <Badge variant="destructive">{setting.sensitivity}</Badge>
                    )}
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}

        {isSingleKey && (
          <div
            className="rounded-md border border-border px-3 py-2"
            data-testid="reset-confirm-single"
            data-setting-key={singleSetting!.key}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium text-foreground">
                {singleSetting!.label}
              </span>
              <code className="text-xs text-muted-foreground">
                {singleSetting!.key}
              </code>
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-2 text-xs">
              <Badge variant="outline">
                now: {renderValue(singleCurrentValue)}
              </Badge>
              <span className="text-muted-foreground">--</span>
              <Badge variant="secondary">
                default: {renderValue(singleSetting!.default)}
              </Badge>
              {singleSetting!.sensitivity !== "public" && (
                <Badge variant="destructive">
                  {singleSetting!.sensitivity}
                </Badge>
              )}
            </div>
          </div>
        )}

        {showCredentialCheckbox && (
          <div className="flex items-start gap-2">
            <Checkbox
              // Settings.tsx renders TWO dialog instances side-by-side
              // (multi-key bulk + single-key per-field). Both used to
              // carry the same DOM id, which violates the htmlFor↔id
              // contract: when the multi-key dialog also rendered (the
              // dialog primitive doesn't unmount on close, only hides),
              // a click on the single-key label would activate the bulk
              // dialog's checkbox. Suffixing per mode keeps the
              // labels reaching their intended controls.
              id={
                singleSetting
                  ? "reset-confirm-include-secrets-single"
                  : "reset-confirm-include-secrets-bulk"
              }
              checked={includeSecrets}
              onCheckedChange={(next) => onIncludeSecretsChange(next === true)}
            />
            <label
              htmlFor={
                singleSetting
                  ? "reset-confirm-include-secrets-single"
                  : "reset-confirm-include-secrets-bulk"
              }
              className="text-sm text-foreground"
            >
              Also wipe credentials (API keys, tokens, secrets)
              <span className="ml-1 text-xs text-muted-foreground">
                (off by default — credentials persist across reset)
              </span>
            </label>
          </div>
        )}

        {errorMessage && (
          <p
            className="text-sm text-destructive"
            role="alert"
            data-testid="reset-confirm-error"
          >
            {errorMessage}
          </p>
        )}

        <DialogFooter>
          <Button
            ref={cancelRef}
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={isSubmitting}
            data-testid="reset-confirm-cancel"
          >
            Cancel
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={() => onConfirm(includeSecrets)}
            disabled={confirmDisabled}
            data-testid="reset-confirm-confirm"
          >
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
