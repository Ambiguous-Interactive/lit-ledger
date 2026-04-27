import {
  AlertCircle,
  CheckCircle2,
  ExternalLink,
  Power,
  Wrench,
} from "lucide-react";

import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import type { DepStatus } from "@/lib/types";

// -----------------------------------------------------------------------------
// DependencyStatusCard — one row of the Settings "Dependencies" panel
// (Phase 7 §7).
//
// Surfaces the configured-vs-effective mode, health snapshot, and resolved
// endpoint URL for one entry from `GET /api/deps`. Phase 6 may add Test /
// Restart endpoints; the buttons render disabled until the parent passes
// real handlers, so the card never appears half-implemented.
// -----------------------------------------------------------------------------

export interface DependencyStatusCardProps {
  dep: DepStatus;
  /** Optional human label override — falls back to the dep id capitalised
   *  when absent (the registry doesn't carry a per-dep display name yet,
   *  so callers can supply one based on the id-to-Group mapping). */
  displayLabel?: string;
  /** Phase 6 placeholder: when supplied, the "Test connection" button
   *  becomes interactive. */
  onTest?: () => void;
  /** Phase 6 placeholder: same idea for "Restart" (admin-only). */
  onRestart?: () => void;
  isTesting?: boolean;
  isRestarting?: boolean;
}

function defaultLabel(id: string): string {
  if (!id) return "Dependency";
  return id.charAt(0).toUpperCase() + id.slice(1);
}

export function DependencyStatusCard({
  dep,
  displayLabel,
  onTest,
  onRestart,
  isTesting = false,
  isRestarting = false,
}: DependencyStatusCardProps) {
  const label = displayLabel ?? defaultLabel(dep.id);
  const healthy = dep.health.healthy;
  const reportedMode = dep.health.reportedMode;
  const effectiveMode = dep.health.effectiveMode;
  const modeMismatch = reportedMode !== effectiveMode;

  return (
    <Card data-testid={`dep-status-card-${dep.id}`}>
      <CardHeader className="pb-3">
        <div className="flex items-start justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            {healthy ? (
              <CheckCircle2
                className="h-5 w-5 text-emerald-500"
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
            <Badge variant={healthy ? "default" : "destructive"}>
              {healthy ? "healthy" : "unhealthy"}
            </Badge>
            <Badge variant="outline">{effectiveMode}</Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 pt-0 text-sm">
        {modeMismatch && (
          <div
            role="status"
            className="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground"
            data-testid={`dep-mode-mismatch-${dep.id}`}
          >
            Configured as <code>{reportedMode}</code> but currently
            running as <code>{effectiveMode}</code>.
          </div>
        )}

        {!healthy && dep.health.reason && (
          <p className="text-xs text-destructive">{dep.health.reason}</p>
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

        <div className="flex flex-wrap gap-2 pt-1">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onTest}
            disabled={onTest === undefined || isTesting}
            data-testid={`dep-test-${dep.id}`}
          >
            <Wrench className="h-3.5 w-3.5" />
            {isTesting ? "Testing…" : "Test connection"}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onRestart}
            disabled={onRestart === undefined || isRestarting}
            data-testid={`dep-restart-${dep.id}`}
          >
            <Power className="h-3.5 w-3.5" />
            {isRestarting ? "Restarting…" : "Restart"}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
