import { useCallback, useState } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Copy,
  ExternalLink,
  Loader2,
  Power,
  Wrench,
} from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ensureDep, restartDep } from "@/lib/api";
import type { DependencyPhase, DepStatus, EnsureResponse } from "@/lib/types";

// -----------------------------------------------------------------------------
// DependencyStatusCard — one row of the Settings "Dependencies" panel
// (Phase 7 §7).
//
// Surfaces the configured-vs-effective mode, health snapshot, lifecycle
// phase, and resolved endpoint URL for one entry from `GET /api/deps`.
// The Test/Restart buttons drive `POST /api/deps/:id/{ensure,restart}`
// through TanStack Query mutations; callers may override via the
// `onTest`/`onRestart` props (the parent owns the mutation in that case).
// -----------------------------------------------------------------------------

export interface DependencyStatusCardProps {
  dep: DepStatus;
  /** Optional human label override — falls back to the dep id capitalised
   *  when absent (the registry doesn't carry a per-dep display name yet,
   *  so callers can supply one based on the id-to-Group mapping). */
  displayLabel?: string;
  /**
   * Optional override for the Test-connection button. When supplied the
   * card calls this instead of the internal `ensureDep` mutation. The
   * default behaviour POSTs to `/api/deps/:id/ensure` and invalidates
   * the `["deps"]` query on success.
   */
  onTest?: () => void;
  /**
   * Optional override for the Restart button. When supplied the card
   * calls this instead of the internal `restartDep` mutation. The
   * default behaviour POSTs to `/api/deps/:id/restart` and invalidates
   * the `["deps"]` query on success.
   */
  onRestart?: () => void;
  /** External signal that the parent's `onTest` is in flight. Ignored
   *  when `onTest` is undefined (the card uses the mutation's own
   *  `isPending` instead). */
  isTesting?: boolean;
  /** External signal that the parent's `onRestart` is in flight. Same
   *  semantics as `isTesting`. */
  isRestarting?: boolean;
}

function defaultLabel(id: string): string {
  if (!id) return "Dependency";
  return id.charAt(0).toUpperCase() + id.slice(1);
}

/**
 * Phase-pill descriptor: visible label + the badge variant + extra
 * Tailwind classes for the in-flight states (yellow/amber for
 * `pulling`/`starting`, green for `running`). The map is kept as a
 * single object rather than scattered ternaries so adding a new phase
 * requires exactly one edit. Colour tokens follow the existing
 * `success-foreground` / `warning-foreground` / `destructive` /
 * `muted-foreground` conventions used elsewhere in the app (see
 * `themes.ts`).
 */
type PhaseDescriptor = {
  label: string;
  variant: "default" | "secondary" | "destructive" | "outline";
  /** Tailwind classes layered on top of the variant. Empty for variants
   *  that already carry the right palette. */
  className?: string;
  /** Whether to render a small spinning icon inside the pill. */
  showSpinner?: boolean;
};

const PHASE_DESCRIPTORS: Record<DependencyPhase, PhaseDescriptor> = {
  pulling: {
    label: "Pulling",
    variant: "outline",
    className: "border-warning/40 bg-warning/15 text-warning-foreground",
    showSpinner: true,
  },
  starting: {
    label: "Starting",
    variant: "outline",
    className: "border-warning/40 bg-warning/15 text-warning-foreground",
  },
  running: {
    label: "Running",
    variant: "outline",
    className: "border-success/40 bg-success/15 text-success-foreground",
  },
  failed: {
    label: "Failed",
    variant: "destructive",
  },
  disabled: {
    label: "Disabled",
    variant: "outline",
    className: "text-muted-foreground",
  },
  idle: {
    label: "Idle",
    variant: "outline",
    className: "text-muted-foreground",
  },
};

/**
 * Resolves the descriptor for a possibly-undefined phase. Empty/undefined
 * collapses to `idle` so older servers (pre-reconciler) get a sensible
 * grey pill instead of a layout gap.
 */
function descriptorFor(phase: DependencyPhase | undefined): PhaseDescriptor {
  if (!phase) return PHASE_DESCRIPTORS.idle;
  return PHASE_DESCRIPTORS[phase] ?? PHASE_DESCRIPTORS.idle;
}

/**
 * Phases that prevent the operator from clicking Test/Restart again
 * — the reconciler is mid-attempt and a second click would either
 * duplicate work or race the in-flight RPC.
 */
const IN_FLIGHT_PHASES: ReadonlySet<DependencyPhase> = new Set([
  "pulling",
  "starting",
]);

interface DevNoSupervisorBannerProps {
  depId: string;
  command: string;
}

interface HostBindMissingBannerProps {
  depId: string;
  doc: string;
}

interface RunbookRemediationBannerProps {
  depId: string;
  doc: string;
  message: string;
}

const RUNBOOK_REMEDIATION_MESSAGES: Record<string, string> = {
  "dep-runtime-spec-incompatible":
    "The dependency image is incompatible with the current supervisor runtime profile. Open the runbook for the supported container profile and remediation steps.",
  "dep-data-dir-unwritable":
    "The dependency could not write required bootstrap state into its data directory. Open the runbook to verify bind-mount ownership, permissions, and writable paths.",
  "dep-restart-loop":
    "The dependency is stuck in a restart loop. Open the runbook to inspect the latest supervisor diagnostics and container logs before retrying.",
};

/**
 * HostBindMissingBanner — yellow/warning branch surfaced when the
 * supervisor forwarded a bind source the host docker daemon could not
 * resolve ("bind source path does not exist"). The fix is operator-side
 * compose config (edit SUPERVISOR_*_HOST_PATH to a host filesystem path),
 * so we do NOT offer a copy-able shell command — instead we link to the
 * runbook the backend supplies via `remediation.doc`. Mirror styling with
 * DevNoSupervisorBanner so the two share the same visual language.
 */
function HostBindMissingBanner({ depId, doc }: HostBindMissingBannerProps) {
  return (
    <Banner
      role="alert"
      tone="warning"
      data-testid={`dep-remediation-host-bind-missing-${depId}`}
      className="px-3 py-2 text-xs"
    >
      <p>
        The supervisor tried to bind-mount a path the host docker daemon cannot
        find. This usually means <code>SUPERVISOR_*_HOST_PATH</code> in your
        compose file points at the supervisor&apos;s in-container view (
        <code>/var/lib/lit-ledger/...</code>) instead of a real host filesystem
        path.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <a
          href={doc}
          target="_blank"
          rel="noreferrer noopener"
          data-testid={`dep-remediation-doc-${depId}`}
          // Banner's body styles every descendant anchor `text-primary
          // underline` (specificity 0,1,1), which outranks a plain
          // `text-foreground` utility and would strip this chip's appearance.
          // The `!` suffix is Tailwind v4's important modifier.
          className="inline-flex items-center gap-1 rounded border border-warning/40 bg-background/60 px-2 py-1 font-medium text-foreground! no-underline! hover:bg-warning/20"
        >
          <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />
          Open runbook
        </a>
      </div>
    </Banner>
  );
}

function RunbookRemediationBanner({
  depId,
  doc,
  message,
}: RunbookRemediationBannerProps) {
  return (
    <Banner
      role="alert"
      tone="warning"
      data-testid={`dep-remediation-runbook-${depId}`}
      className="px-3 py-2 text-xs"
    >
      <p>{message}</p>
      <div className="flex flex-wrap items-center gap-2">
        <a
          href={doc}
          target="_blank"
          rel="noreferrer noopener"
          data-testid={`dep-remediation-doc-${depId}`}
          // Banner's body styles every descendant anchor `text-primary
          // underline` (specificity 0,1,1), which outranks a plain
          // `text-foreground` utility and would strip this chip's appearance.
          // The `!` suffix is Tailwind v4's important modifier.
          className="inline-flex items-center gap-1 rounded border border-warning/40 bg-background/60 px-2 py-1 font-medium text-foreground! no-underline! hover:bg-warning/20"
        >
          <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />
          Open runbook
        </a>
      </div>
    </Banner>
  );
}

/**
 * DevNoSupervisorBanner — actionable yellow hint surfaced when the
 * backend recognises a dev-environment failure (auto-mode dep cannot
 * reach the supervisor unix socket because `scripts/dev.sh` was launched
 * without the deps stack). Renders BELOW the existing red error reason
 * (which is still useful for debugging) with a Copy-to-clipboard button
 * so the operator can paste the suggested command into a terminal
 * without retyping. Falls back gracefully when `navigator.clipboard` is
 * unavailable (older browsers, insecure context) — the button still
 * renders but reports the error inline rather than throwing.
 */
function DevNoSupervisorBanner({ depId, command }: DevNoSupervisorBannerProps) {
  const [copied, setCopied] = useState(false);
  const [copyError, setCopyError] = useState<string | null>(null);

  const handleCopy = useCallback(async () => {
    setCopyError(null);
    try {
      if (
        typeof navigator === "undefined" ||
        !navigator.clipboard ||
        typeof navigator.clipboard.writeText !== "function"
      ) {
        throw new Error("clipboard unavailable");
      }
      await navigator.clipboard.writeText(command);
      setCopied(true);
      // Reset the "copied" affordance after a short window so the
      // operator who clicks twice gets a fresh confirmation.
      window.setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      setCopyError(err instanceof Error ? err.message : "copy failed");
    }
  }, [command]);

  return (
    <Banner
      // role="alert" (NOT "status") because this banner surfaces an
      // actionable failure that requires operator attention — assistive
      // tech announces it immediately rather than waiting for the user
      // to navigate to it. The non-actionable mode-mismatch hint above
      // intentionally uses role="status" because it is informational.
      role="alert"
      tone="warning"
      data-testid={`dep-remediation-dev-no-supervisor-${depId}`}
      className="px-3 py-2 text-xs"
    >
      <p>
        Dev tip: the supervisor sidecar isn't running. Start it with the command
        below (or restart your dev launcher with <code>--with-deps</code>) and
        the auto-mode dep will recover.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="break-all rounded bg-background/60 px-2 py-1 font-mono text-[11px] text-foreground">
          {command}
        </code>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={handleCopy}
          data-testid={`dep-remediation-copy-${depId}`}
          aria-label={`Copy remediation command for ${depId}`}
        >
          <Copy className="h-3.5 w-3.5" />
          {/* aria-live="polite" so screen readers announce the
              "Copied" → "Copy" state change without interrupting other
              announcements. The visible label still toggles for
              sighted users. */}
          <span aria-live="polite">{copied ? "Copied" : "Copy"}</span>
        </Button>
      </div>
      {copyError && (
        <p
          className="text-[11px] text-destructive"
          data-testid={`dep-remediation-copy-error-${depId}`}
        >
          Could not copy: {copyError}
        </p>
      )}
    </Banner>
  );
}

export function DependencyStatusCard({
  dep,
  displayLabel,
  onTest,
  onRestart,
  isTesting = false,
  isRestarting = false,
}: DependencyStatusCardProps) {
  const queryClient = useQueryClient();
  const label = displayLabel ?? defaultLabel(dep.id);
  const healthy = dep.health.healthy;
  const reportedMode = dep.health.reportedMode;
  const effectiveMode = dep.health.effectiveMode;
  const modeMismatch = reportedMode !== effectiveMode;
  const phase = dep.health.phase;
  const phaseDescriptor = descriptorFor(phase);
  const phaseInFlight = phase !== undefined && IN_FLIGHT_PHASES.has(phase);
  const runbookMessage =
    dep.remediation?.kind && dep.remediation.doc
      ? (RUNBOOK_REMEDIATION_MESSAGES[dep.remediation.kind] ??
        "Operator guidance is available for this dependency failure. Open the runbook for the next steps.")
      : null;

  // Mutations only fire when the parent does not provide an override —
  // we still construct them unconditionally so the hook order stays
  // stable across re-renders. `mutateAsync` is preferred so the card
  // surfaces the rejection inline; the default `onError` is silent.
  const ensureMutation = useMutation<EnsureResponse, Error, void>({
    mutationFn: () => ensureDep(dep.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deps"] });
    },
  });
  const restartMutation = useMutation<EnsureResponse, Error, void>({
    mutationFn: () => restartDep(dep.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["deps"] });
    },
  });

  // Effective in-flight states fold the parent's `isTesting`/`isRestarting`
  // signals (when the parent owns the mutation) together with our own
  // mutation pending state and the phase-driven gate.
  const effectiveTesting =
    onTest !== undefined ? isTesting : ensureMutation.isPending;
  const effectiveRestarting =
    onRestart !== undefined ? isRestarting : restartMutation.isPending;
  const buttonsBusy = phaseInFlight || effectiveTesting || effectiveRestarting;

  const ensureError =
    onTest === undefined && ensureMutation.isError
      ? ensureMutation.error.message
      : null;
  const restartError =
    onRestart === undefined && restartMutation.isError
      ? restartMutation.error.message
      : null;

  const handleTest = onTest
    ? onTest
    : () => {
        ensureMutation.mutate();
      };
  const handleRestart = onRestart
    ? onRestart
    : () => {
        restartMutation.mutate();
      };

  return (
    <Card data-testid={`dep-status-card-${dep.id}`}>
      <CardHeader className="pb-3">
        <div className="flex items-start justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            {healthy ? (
              <CheckCircle2
                className="h-5 w-5 text-success"
                aria-label="Healthy"
              />
            ) : (
              <AlertCircle
                className="h-5 w-5 text-destructive"
                aria-label="Unhealthy"
              />
            )}
            {label}
            <code className="text-xs font-normal text-muted-foreground">
              {dep.id}
            </code>
          </CardTitle>
          <div className="flex items-center gap-1">
            <Badge
              variant={phaseDescriptor.variant}
              className={phaseDescriptor.className}
              aria-label={`Dependency phase: ${phaseDescriptor.label.toLowerCase()}`}
              data-testid={`dep-phase-pill-${dep.id}`}
            >
              {phaseDescriptor.showSpinner && (
                <Loader2
                  aria-hidden="true"
                  className="mr-1 h-3 w-3 animate-spin"
                />
              )}
              {phaseDescriptor.label}
            </Badge>
            <Badge variant="outline">{effectiveMode}</Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 pt-0 text-sm">
        {modeMismatch && (
          <Banner
            role="status"
            tone="warning"
            className="px-3 py-2 text-xs"
            data-testid={`dep-mode-mismatch-${dep.id}`}
          >
            Configured as <code>{reportedMode}</code> but currently running as{" "}
            <code>{effectiveMode}</code>.
          </Banner>
        )}

        {!healthy && dep.health.reason && (
          <p className="text-xs text-destructive">{dep.health.reason}</p>
        )}

        {dep.remediation?.kind === "dev-no-supervisor" &&
          dep.remediation.command && (
            <DevNoSupervisorBanner
              depId={dep.id}
              command={dep.remediation.command}
            />
          )}

        {dep.remediation?.kind === "host-bind-missing" &&
          dep.remediation.doc && (
            <HostBindMissingBanner depId={dep.id} doc={dep.remediation.doc} />
          )}

        {dep.remediation?.kind !== "host-bind-missing" &&
          dep.remediation?.doc &&
          runbookMessage && (
            <RunbookRemediationBanner
              depId={dep.id}
              doc={dep.remediation.doc}
              message={runbookMessage}
            />
          )}

        {dep.endpoint.ready ? (
          <div className="flex items-center gap-2 text-xs">
            <ExternalLink
              aria-hidden="true"
              className="h-3.5 w-3.5 text-muted-foreground"
            />
            <span className="text-muted-foreground">Endpoint:</span>
            <code className="break-all text-foreground">
              {dep.endpoint.url}
            </code>
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">
            Endpoint unavailable
            {dep.endpoint.reason ? `: ${dep.endpoint.reason}` : "."}
          </p>
        )}

        <div className="flex flex-col gap-2 pt-1">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleTest}
              disabled={buttonsBusy}
              data-testid={`dep-test-${dep.id}`}
            >
              <Wrench className="h-3.5 w-3.5" />
              {effectiveTesting
                ? "Testing…"
                : phaseInFlight
                  ? "In progress…"
                  : "Test connection"}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleRestart}
              disabled={buttonsBusy}
              data-testid={`dep-restart-${dep.id}`}
            >
              <Power className="h-3.5 w-3.5" />
              {effectiveRestarting
                ? "Restarting…"
                : phaseInFlight
                  ? "In progress…"
                  : "Restart"}
            </Button>
          </div>
          {/* Inline mutation errors surface here rather than replacing the
              card's main red banner — the banner is reserved for the
              backend's authoritative `health.reason`. */}
          {ensureError && (
            <p
              className="text-xs text-destructive"
              data-testid={`dep-test-error-${dep.id}`}
              role="alert"
            >
              Test failed: {ensureError}
            </p>
          )}
          {restartError && (
            <p
              className="text-xs text-destructive"
              data-testid={`dep-restart-error-${dep.id}`}
              role="alert"
            >
              Restart failed: {restartError}
            </p>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
