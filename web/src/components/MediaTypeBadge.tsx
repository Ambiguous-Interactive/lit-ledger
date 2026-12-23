import {
  Tablet,
  BookMarked,
  Library as LibraryIcon,
  HelpCircle,
  type LucideIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import type { MediaType } from "@/lib/types";

/**
 * MediaTypeBadge renders the visual indicator for a book's media-type
 * axis (digital ebook file / physical copy / both / unknown). Styled to
 * match SourceBadge for visual consistency so the two badges can sit
 * side-by-side on a book card without one dominating the other.
 *
 * Adding a new MediaType value is a four-touchpoint change: update the
 * MediaType union in `web/src/lib/types.ts`, the MEDIA_TYPE_META table
 * here, FilterPanel, Dashboard, and the backfill migration — see
 * `.llm/skills/media-type-coverage/SKILL.md`.
 */
export interface MediaTypeBadgeProps {
  mediaType: MediaType;
  className?: string;
}

interface MediaTypeMeta {
  label: string;
  Icon: LucideIcon;
  /** Secondary vs outline variant — `unknown` gets outline to visually
   *  signal "no stamp yet". */
  variant: "secondary" | "outline";
}

const MEDIA_TYPE_META: Record<MediaType, MediaTypeMeta> = {
  digital: { label: "Digital", Icon: Tablet, variant: "secondary" },
  physical: { label: "Physical", Icon: BookMarked, variant: "secondary" },
  // `both` uses the Library icon which reads as "a collection of forms";
  // the label makes the semantic explicit so users don't have to decode
  // the icon.
  both: { label: "Both", Icon: LibraryIcon, variant: "secondary" },
  unknown: { label: "Unknown", Icon: HelpCircle, variant: "outline" },
};

const ICON_CLASS = "h-3 w-3";

export function MediaTypeBadge({ mediaType, className }: MediaTypeBadgeProps) {
  const meta = MEDIA_TYPE_META[mediaType];
  const Icon = meta.Icon;
  return (
    <Badge
      variant={meta.variant}
      className={cn("inline-flex items-center gap-1", className)}
      data-testid={`media-type-badge-${mediaType}`}
      data-media-type={mediaType}
      title={`Media type: ${meta.label}`}
      aria-label={`Media type: ${meta.label}`}
    >
      <Icon className={ICON_CLASS} aria-hidden="true" />
      <span>{meta.label}</span>
    </Badge>
  );
}

export default MediaTypeBadge;
