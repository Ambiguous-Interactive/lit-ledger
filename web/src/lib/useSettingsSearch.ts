import { useMemo } from "react";
import { matchSorter } from "match-sorter";

import type { Setting } from "@/lib/settings-registry";

// -----------------------------------------------------------------------------
// useSettingsSearch — fuzzy filter for the Settings page (Phase 7 §3).
//
// The hook joins the static registry mirror (`settings-registry.ts`) with
// the live `/api/config` snapshot so the user can search by label,
// description, key, group, OR the current value (e.g. typing "11434"
// surfaces `dep.ollama.url` even before the user has typed "ollama").
//
// When `query` is empty we return the full setting list, sorted by the
// registry's natural order (key-sorted at generation time). When non-empty
// we delegate to `match-sorter`, which ranks across the indexed keys.
//
// `currentValues` mirrors the shape of `listConfig()`'s result but flattened
// to a Record so callers can pass it without re-iterating the array on every
// keystroke. Missing keys render as `null` (not the empty string) so the
// modified-vs-default check stays correct for "key never written" rows.
//
// Defense-in-depth: settings with `Sensitivity === "secret"` are NOT
// surfaced through search — the registry mirror already drops `TestOnly`
// entries at generation time, so callers don't need to filter those, but
// the hook still guards against stray `secret` keys leaking through the
// index (the value is server-side only and would never be present in
// `currentValues` anyway).
// -----------------------------------------------------------------------------

export interface SettingsSearchResult {
  setting: Setting;
  /** The current value from `/api/config`. `null` when the key is unset
   *  (the equality check in the modified-vs-default badge compares to
   *  `setting.default`, which is also `string | null`). */
  currentValue: string | null;
  /** True iff the current value differs from the registry default. */
  isModified: boolean;
}

interface IndexedSetting {
  setting: Setting;
  currentValue: string | null;
  isModified: boolean;
  /** Joined search corpus — kept on the indexed entry so match-sorter
   *  doesn't have to recompute it per-keystroke. */
  searchHaystack: string;
}

function joinHaystack(setting: Setting, value: string | null): string {
  // Order matters for tie-breaking: label first (most-specific),
  // then group/key/description, then current value (least-specific).
  return [
    setting.label,
    setting.group,
    setting.key,
    setting.description,
    value ?? "",
  ]
    .filter(Boolean)
    .join(" ");
}

export function useSettingsSearch(
  query: string,
  settings: ReadonlyArray<Setting>,
  currentValues: Record<string, string>,
): SettingsSearchResult[] {
  // Build the indexed table once per (settings, currentValues) change.
  const indexed = useMemo<IndexedSetting[]>(() => {
    const out: IndexedSetting[] = [];
    for (const setting of settings) {
      // Defense-in-depth: skip secret settings entirely. The registry mirror
      // already excludes TestOnly settings at generation time; this filter
      // exists so a future "expose secret in list" mistake doesn't leak
      // a value through search results.
      if (setting.sensitivity === "secret") continue;

      const raw = currentValues[setting.key];
      const currentValue: string | null = raw === undefined ? null : raw;
      const isModified = currentValue !== setting.default;
      out.push({
        setting,
        currentValue,
        isModified,
        searchHaystack: joinHaystack(setting, currentValue),
      });
    }
    return out;
  }, [settings, currentValues]);

  return useMemo<SettingsSearchResult[]>(() => {
    const trimmed = query.trim();
    const toResult = (e: IndexedSetting): SettingsSearchResult => ({
      setting: e.setting,
      currentValue: e.currentValue,
      isModified: e.isModified,
    });

    if (trimmed.length === 0) {
      // No query: return the full list in registry order.
      return indexed.map(toResult);
    }

    const ranked = matchSorter(indexed, trimmed, {
      keys: [
        // Highest weight: human-readable label.
        (item) => item.setting.label,
        // Group label (e.g., "Calibre", "External APIs").
        (item) => item.setting.group,
        // Internal key — useful for power users searching for a known knob.
        (item) => item.setting.key,
        // Description / help text.
        (item) => item.setting.description,
        // Current value last — broadest-match, lowest signal.
        (item) => item.currentValue ?? "",
        // Combined haystack as a fallback so multi-word queries
        // (e.g., "calibre library path") still rank.
        (item) => item.searchHaystack,
      ],
    });
    return ranked.map(toResult);
  }, [indexed, query]);
}
