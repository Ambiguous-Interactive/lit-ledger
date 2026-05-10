/**
 * Reusable presentational panel rendering a list of in-flight jobs.
 *
 * Extracted from [EnrichmentJobs.tsx] so the shape is shared between:
 *   - the enrichment page (single active job),
 *   - the global `/activity` page (every active job),
 *   - and a future compact embed in the dashboard's QueueDepth panel.
 *
 * The component is intentionally framework-agnostic — no router imports,
 * no data fetching. Parents pass `entries` from any source (a snapshot
 * fetch, an SSE stream, a test fixture). State (loading, error, empty)
 * is fully expressed in props so the same panel renders consistently
 * across hosts.
 */
import { createElement, type ReactElement } from "react";
import { Link } from "react-router-dom";
import {
  Sparkles,
  Library as LibraryIcon,
  CloudUpload,
  Settings as SettingsIcon,
  Calendar,
  Activity as ActivityIcon,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import DataErrorState from "@/components/DataErrorState";
import { cn } from "@/lib/utils";
import { formatRelativeTime } from "@/lib/format";
import type {
  ActivityEntry,
  ActivityStatus,
  ActivityType,
} from "@/lib/activity-api";

export interface JobsPanelProps {
  /** Current entries to render. Empty array → empty state. */
  entries: ActivityEntry[];
  /** Surfaces a loading skeleton when no entries are yet available. */
  isLoading?: boolean;
  /** Surfaces an error state (with a destructive tone). */
  isError?: boolean;
  /**
   * Optional cancel handler. When provided, a `Cancel` button is rendered
   * next to entries whose `type` is currently cancelable (enrichment +
   * calibre_sync). Other types render no cancel control even if the
   * handler is set, so passing a single `onCancel` to a heterogeneous
   * list is safe.
   */
  onCancel?: (entry: ActivityEntry) => void;
  /** Compact layout — used when embedding inside another panel. */
  compact?: boolean;
}

const STATUS_VARIANT: Record<
  string,
  "default" | "secondary" | "destructive" | "outline"
> = {
  queued: "secondary",
  running: "default",
  completed: "outline",
  failed: "destructive",
  cancelled: "outline",
};

const TYPE_ICON: Record<ActivityType, LucideIcon> = {
  enrichment_job: Sparkles,
  calibre_sync: LibraryIcon,
  mega_backup: CloudUpload,
  dep: SettingsIcon,
  schedule: Calendar,
};

const TYPE_LABEL: Record<ActivityType, string> = {
  enrichment_job: "Enrichment",
  calibre_sync: "Calibre sync",
  mega_backup: "Mega backup",
  dep: "Dependency",
  schedule: "Schedule",
};

const CANCELABLE_TYPES: ReadonlySet<ActivityType> = new Set([
  "enrichment_job",
  "calibre_sync",
]);

const ACTIVE_STATUSES: ReadonlySet<ActivityStatus> = new Set([
  "queued",
  "running",
]);

function statusVariant(
  status: ActivityStatus,
): "default" | "secondary" | "destructive" | "outline" {
  return STATUS_VARIANT[status] ?? "secondary";
}

function typeIconFor(type: ActivityType | string): LucideIcon {
  if (type in TYPE_ICON) {
    return TYPE_ICON[type as ActivityType];
  }
  // Unknown type — render a generic icon rather than throwing so a
  // forward-compat backend addition still draws something useful.
  return ActivityIcon;
}

/**
 * Render the type-icon as JSX via [createElement] so the
 * `react-hooks/static-components` rule does not trip on a Pascal-cased
 * local being used as a JSX tag inside the render body. The icon
 * component itself is a stable module-level reference; we only need to
 * dispatch on the entry's `type` string.
 */
function renderTypeIcon(
  type: ActivityType | string,
  className: string,
): ReactElement {
  return createElement(typeIconFor(type), {
    className,
    "aria-hidden": "true",
  });
}

function typeLabelFor(type: ActivityType | string): string {
  if (type in TYPE_LABEL) {
    return TYPE_LABEL[type as ActivityType];
  }
  return type;
}

function progressPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  if (value < 0) return 0;
  if (value > 1) return 100;
  return Math.round(value * 100);
}

function stringDetail(entry: ActivityEntry, key: string): string | null {
  const value = entry.detail?.[key];
  return typeof value === "string" && value.trim() !== "" ? value : null;
}

function diagnosticText(entry: ActivityEntry): string | null {
  return stringDetail(entry, "diagnostic") ?? stringDetail(entry, "reason");
}

interface JobRowProps {
  entry: ActivityEntry;
  onCancel?: (entry: ActivityEntry) => void;
  compact?: boolean;
}

function JobRow({ entry, onCancel, compact }: JobRowProps) {
  const percent = progressPercent(entry.progress);
  const diagnostic = diagnosticText(entry);
  const showCancel =
    onCancel !== undefined &&
    CANCELABLE_TYPES.has(entry.type as ActivityType) &&
    ACTIVE_STATUSES.has(entry.status);

  return (
    <li
      data-testid="jobs-panel-row"
      data-activity-type={entry.type}
      data-activity-status={entry.status}
      className={cn(
        "flex flex-col gap-2 rounded-md border border-border bg-card p-3",
        compact && "p-2 gap-1",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <Link
          to={`/activity/${entry.type}/${entry.id}`}
          className="flex items-center gap-2 min-w-0 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm"
          aria-label={`Open ${entry.title} drill-down`}
          data-testid="jobs-panel-row-link"
        >
          {renderTypeIcon(
            entry.type,
            cn(
              "shrink-0 text-muted-foreground",
              compact ? "h-4 w-4" : "h-5 w-5",
            ),
          )}
          <div className="flex flex-col min-w-0">
            <span
              className={cn(
                "truncate font-medium text-foreground",
                compact ? "text-xs" : "text-sm",
              )}
              title={entry.title}
            >
              {entry.title}
            </span>
            <span className="text-xs text-muted-foreground">
              {typeLabelFor(entry.type)} · started{" "}
              {formatRelativeTime(entry.startedAt)}
            </span>
          </div>
        </Link>
        <div className="flex items-center gap-2 shrink-0">
          <Badge
            variant={statusVariant(entry.status)}
            aria-label={`status ${entry.status}`}
          >
            {entry.status}
          </Badge>
          {showCancel && (
            <Button
              size="sm"
              variant="destructive"
              onClick={() => onCancel(entry)}
              aria-label={`Cancel ${entry.title}`}
            >
              Cancel
            </Button>
          )}
        </div>
      </div>
      <div className="flex items-center gap-3">
        <div
          className={cn(
            "h-2 flex-1 overflow-hidden rounded-full bg-muted",
            compact && "h-1.5",
          )}
          role="progressbar"
          aria-valuenow={percent}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-label={`${entry.title} progress`}
        >
          <div
            className="h-full bg-primary transition-all duration-300"
            style={{ width: `${percent}%` }}
          />
        </div>
        <span
          className="w-10 text-right text-xs text-muted-foreground"
          data-testid="jobs-panel-row-pct"
        >
          {percent}%
        </span>
      </div>
      {diagnostic && (
        <p
          className={cn(
            "text-xs leading-5 text-muted-foreground",
            compact && "leading-4",
          )}
          data-testid="jobs-panel-row-diagnostic"
          title={diagnostic}
        >
          {diagnostic}
        </p>
      )}
    </li>
  );
}

function JobsPanel({
  entries,
  isLoading,
  isError,
  onCancel,
  compact,
}: JobsPanelProps) {
  if (isError) {
    return (
      <Card className={cn("p-4", compact && "p-3")} role="alert">
        <DataErrorState message="Couldn't load activity." compact={compact} />
      </Card>
    );
  }
  if (isLoading && entries.length === 0) {
    return (
      <Card className={cn("p-4", compact && "p-3")} aria-busy="true">
        <p className="text-sm text-muted-foreground">Loading activity…</p>
      </Card>
    );
  }
  if (entries.length === 0) {
    return (
      <Card
        className={cn("p-4", compact && "p-3")}
        data-testid="jobs-panel-empty"
      >
        <p className="text-sm text-muted-foreground">
          No active jobs right now.
        </p>
      </Card>
    );
  }
  return (
    <ul
      className={cn("flex flex-col gap-2", compact && "gap-1")}
      data-testid="jobs-panel-list"
    >
      {entries.map((entry) => (
        <JobRow
          key={`${entry.type}:${entry.id}`}
          entry={entry}
          onCancel={onCancel}
          compact={compact}
        />
      ))}
    </ul>
  );
}

export default JobsPanel;
