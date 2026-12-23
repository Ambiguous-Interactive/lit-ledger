import { Search, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

// -----------------------------------------------------------------------------
// SettingsSearch — sticky filter input for the Settings page (Phase 7 §5).
//
// Honors the empty-vs-error distinction from
// `.llm/skills/ui-empty-error-states/SKILL.md`: this component is purely the
// controlled search input. The "no results" state — when matchCount === 0
// while query !== "" — is rendered by the parent (Settings.tsx) so it can
// own the "Reset filter" affordance and keep keyboard focus correct.
//
// `matchCount` is optional: pass it whenever the parent already has a
// filtered list to display a live count next to the input. Omitting it is
// fine for tests / standalone usage.
// -----------------------------------------------------------------------------

export interface SettingsSearchProps {
  query: string;
  onQueryChange: (q: string) => void;
  /** Optional — when present, the result count is rendered inline. */
  matchCount?: number;
}

export function SettingsSearch({
  query,
  onQueryChange,
  matchCount,
}: SettingsSearchProps) {
  const trimmed = query.trim();
  const hasQuery = trimmed.length > 0;

  return (
    <div
      className="flex items-center gap-2"
      data-testid="settings-search"
    >
      <div className="relative flex-1">
        <Search
          aria-hidden="true"
          className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
        />
        <Input
          id="settings-search-input"
          type="search"
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          placeholder="Search settings…"
          aria-label="Search settings"
          className="pl-9"
        />
      </div>
      {hasQuery && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => onQueryChange("")}
          aria-label="Clear settings search"
          data-testid="settings-search-clear"
        >
          <X className="h-4 w-4" />
          Clear
        </Button>
      )}
      {matchCount !== undefined && (
        <span
          className="whitespace-nowrap text-xs text-muted-foreground"
          aria-live="polite"
          data-testid="settings-search-count"
        >
          {matchCount} {matchCount === 1 ? "match" : "matches"}
        </span>
      )}
    </div>
  );
}
