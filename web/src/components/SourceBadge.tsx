import {
  BookOpen,
  Library,
  FileText,
  FileJson,
  Pencil,
  RefreshCw,
  HelpCircle,
  type LucideIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { useSources, sourceBadgeLabel } from "@/lib/sources";

/**
 * Map of lucide icon id strings (as stored in the registry) to the
 * corresponding lucide-react component. Kept local to this component
 * because dynamically resolving lucide icons by string at runtime is not
 * supported by the icon package — the JSX pipeline needs a concrete
 * component reference for tree-shaking and type-checking.
 *
 * When a new surfaced source is added to `internal/sources/registry.go`,
 * add its `Icon` string here as well. Unknown icons fall back to
 * {@link HelpCircle}; we also emit a dev-only console warning to nudge
 * the author toward completing the mapping.
 */
const ICON_MAP: Record<string, LucideIcon> = {
  "book-open": BookOpen,
  library: Library,
  "file-text": FileText,
  "file-json": FileJson,
  pencil: Pencil,
  "refresh-cw": RefreshCw,
};

const warnedIcons = new Set<string>();

/** Test helper: reset the once-per-id warn cache between test cases. */
// eslint-disable-next-line react-refresh/only-export-components
export function __resetIconWarnCache(): void {
  warnedIcons.clear();
}

const ICON_CLASS = "h-3 w-3";

/**
 * Renders the lucide icon keyed by `iconId`. The switch form (rather than
 * `const Icon = map[iconId]; return <Icon />`) satisfies the React
 * Compiler's `static-components` rule, which forbids assigning component
 * references during render.
 */
function SourceIcon({ iconId }: { iconId: string | undefined }) {
  if (iconId && !ICON_MAP[iconId] && !warnedIcons.has(iconId)) {
    warnedIcons.add(iconId);
    console.warn(
      `[SourceBadge] No icon mapping for "${iconId}"; update ICON_MAP in SourceBadge.tsx.`,
    );
  }
  switch (iconId) {
    case "book-open":
      return <BookOpen className={ICON_CLASS} aria-hidden="true" />;
    case "library":
      return <Library className={ICON_CLASS} aria-hidden="true" />;
    case "file-text":
      return <FileText className={ICON_CLASS} aria-hidden="true" />;
    case "file-json":
      return <FileJson className={ICON_CLASS} aria-hidden="true" />;
    case "pencil":
      return <Pencil className={ICON_CLASS} aria-hidden="true" />;
    case "refresh-cw":
      return <RefreshCw className={ICON_CLASS} aria-hidden="true" />;
    default:
      return <HelpCircle className={ICON_CLASS} aria-hidden="true" />;
  }
}

export interface SourceBadgeProps {
  /** Source id — must match an entry in `internal/sources/registry.go`. */
  source: string;
  /** Extra class name merged into the Badge. */
  className?: string;
}

/**
 * Visual affordance that identifies a book's originating source. Always
 * renders a Badge with a small lucide icon and the registry's
 * `displayName`. Unknown ids render a neutral "Unknown source" fallback
 * and emit one console warning per id via {@link sourceBadgeLabel}.
 *
 * Exposes `data-testid="source-badge"` and `data-source={source}` for
 * selector-stable testing (e.g. in Vitest + Playwright).
 */
export function SourceBadge({ source, className }: SourceBadgeProps) {
  const { byId, isLoading } = useSources();
  const entry = byId.get(source);
  const label = sourceBadgeLabel(source, byId);
  const known = Boolean(entry);

  return (
    <Badge
      variant={known ? "secondary" : "outline"}
      className={cn(
        "inline-flex items-center gap-1",
        !known && "text-muted-foreground",
        className,
      )}
      data-testid="source-badge"
      data-source={source}
      data-source-known={known ? "true" : "false"}
      title={known ? `Source: ${label}` : `Unknown source id: ${source}`}
    >
      <SourceIcon iconId={entry?.icon} />
      <span>{isLoading && !known ? "\u2026" : label}</span>
    </Badge>
  );
}

export default SourceBadge;
