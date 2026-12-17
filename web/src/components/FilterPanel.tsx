import { useState, useEffect, useRef, useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Filter, X } from "lucide-react";

import { getCategories, getTags } from "@/lib/api";
import { useSources } from "@/lib/sources";
import {
  CANONICAL_MEDIA_TYPES,
  type BookFilters,
  type MediaType,
} from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Checkbox } from "@/components/ui/checkbox";
import { FormField } from "@/components/ui/form-field";

interface FilterPanelProps {
  filters: BookFilters;
  onFiltersChange: (filters: BookFilters) => void;
}

const SORT_OPTIONS = [
  { value: "", label: "Default" },
  { value: "title", label: "Title A-Z" },
  { value: "-title", label: "Title Z-A" },
  { value: "-created", label: "Newest First" },
  { value: "created", label: "Oldest First" },
  { value: "-updated", label: "Recently Updated" },
] as const;

function FilterPanel({ filters, onFiltersChange }: FilterPanelProps) {
  const [languageInputDraft, setLanguageInputDraft] = useState<string | null>(
    null,
  );
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined);
  const languageInput = languageInputDraft ?? filters.language ?? "";

  // Keep refs to latest values so debounce callback never captures stale state
  const onFiltersChangeRef = useRef(onFiltersChange);
  const filtersRef = useRef(filters);

  useEffect(() => {
    onFiltersChangeRef.current = onFiltersChange;
  }, [onFiltersChange]);

  useEffect(() => {
    filtersRef.current = filters;
  }, [filters]);

  const { data: categoriesData } = useQuery({
    queryKey: ["categories"],
    queryFn: getCategories,
  });

  const { data: tagsData } = useQuery({
    queryKey: ["tags"],
    queryFn: getTags,
  });

  const categories = categoriesData?.data ?? [];
  const tags = tagsData?.data ?? [];
  const { surfaced: surfacedSources } = useSources();

  const selectedSources = filters.sources ?? [];
  const selectedMediaTypes = filters.mediaTypes ?? [];

  const toggleSource = (id: string) => {
    const next = selectedSources.includes(id)
      ? selectedSources.filter((s) => s !== id)
      : [...selectedSources, id];
    onFiltersChange({
      ...filters,
      sources: next.length > 0 ? next : undefined,
    });
  };

  const toggleMediaType = (id: MediaType) => {
    const next = selectedMediaTypes.includes(id)
      ? selectedMediaTypes.filter((m) => m !== id)
      : [...selectedMediaTypes, id];
    onFiltersChange({
      ...filters,
      mediaTypes: next.length > 0 ? next : undefined,
    });
  };

  const hasActiveFilters =
    filters.category !== undefined ||
    filters.tag !== undefined ||
    (filters.language !== undefined && filters.language !== "") ||
    (filters.sort !== undefined && filters.sort !== "") ||
    (filters.readingStatus !== undefined && filters.readingStatus !== "") ||
    (filters.sources !== undefined && filters.sources.length > 0) ||
    (filters.mediaTypes !== undefined && filters.mediaTypes.length > 0);

  // Debounced language handler uses refs for current values to avoid stale closures
  const debouncedLanguageChange = useMemo(() => {
    return (value: string) => {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = setTimeout(() => {
        onFiltersChangeRef.current({
          ...filtersRef.current,
          language: value || undefined,
        });
        setLanguageInputDraft(null);
      }, 300);
    };
  }, []); // no deps needed since we use refs

  const handleLanguageChange = (value: string) => {
    setLanguageInputDraft(value);
    debouncedLanguageChange(value);
  };

  useEffect(() => {
    return () => {
      clearTimeout(debounceTimerRef.current);
    };
  }, []);

  const clearFilters = () => {
    clearTimeout(debounceTimerRef.current);
    setLanguageInputDraft(null);
    onFiltersChange({});
  };

  return (
    <section
      aria-labelledby="library-filters-heading"
      className="flex flex-col gap-4 rounded-md border border-border bg-card p-3 shadow-[var(--shadow-1)]"
      data-active-filters={hasActiveFilters ? "true" : "false"}
      data-testid="library-filter-panel"
    >
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
          <Filter className="h-4 w-4 text-muted-foreground" />
          <h2 id="library-filters-heading" className="text-sm font-semibold">
            Filter and sort library
          </h2>
        </div>

        {hasActiveFilters && (
          <Button
            variant="ghost"
            size="sm"
            onClick={clearFilters}
            className="w-full justify-center text-muted-foreground hover:text-foreground sm:w-auto"
            data-testid="filter-panel-clear"
          >
            <X className="h-3 w-3" />
            Clear filters
          </Button>
        )}
      </div>

      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-5">
        <FormField id="filter-category" label="Category">
          <Select
            value={filters.category?.toString() ?? ""}
            onChange={(e) =>
              onFiltersChange({
                ...filters,
                category: e.target.value ? Number(e.target.value) : undefined,
              })
            }
          >
            <option value="">All Categories</option>
            {categories.map((cat) => (
              <option key={cat.id} value={cat.id}>
                {cat.name}
              </option>
            ))}
          </Select>
        </FormField>

        <FormField id="filter-tag" label="Tag">
          <Select
            value={filters.tag?.toString() ?? ""}
            onChange={(e) =>
              onFiltersChange({
                ...filters,
                tag: e.target.value ? Number(e.target.value) : undefined,
              })
            }
          >
            <option value="">All Tags</option>
            {tags.map((tag) => (
              <option key={tag.id} value={tag.id}>
                {tag.color ? "\u25CF " : ""}
                {tag.name}
              </option>
            ))}
          </Select>
        </FormField>

        <FormField id="filter-language" label="Language">
          <Input
            value={languageInput}
            onChange={(e) => handleLanguageChange(e.target.value)}
            placeholder="Filter by language..."
          />
        </FormField>

        <FormField id="filter-reading-status" label="Reading status">
          <Select
            value={filters.readingStatus ?? ""}
            onChange={(e) =>
              onFiltersChange({
                ...filters,
                readingStatus: e.target.value || undefined,
              })
            }
          >
            <option value="">All Statuses</option>
            <option value="want_to_read">Want to Read</option>
            <option value="reading">Currently Reading</option>
            <option value="read">Read</option>
            <option value="abandoned">Abandoned</option>
          </Select>
        </FormField>

        <FormField id="filter-sort" label="Sort by">
          <Select
            value={filters.sort ?? ""}
            onChange={(e) =>
              onFiltersChange({
                ...filters,
                sort: e.target.value || undefined,
              })
            }
          >
            {SORT_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </Select>
        </FormField>
      </div>

      <div className="grid gap-3 lg:grid-cols-2">
        {surfacedSources.length > 0 && (
          <fieldset
            className="min-w-0 rounded-md border border-border bg-elev/50 px-3 pb-3 pt-2"
            data-testid="filter-panel-sources"
          >
            <legend className="px-1 text-xs font-semibold uppercase text-muted-foreground">
              Source
            </legend>
            <div className="flex flex-wrap gap-x-4 gap-y-2">
              {surfacedSources.map((s) => {
                const checkboxId = `filter-source-${s.id}`;
                const checked = selectedSources.includes(s.id);
                return (
                  <label
                    key={s.id}
                    htmlFor={checkboxId}
                    className="inline-flex min-h-9 cursor-pointer items-center gap-2 pr-2 text-sm text-foreground"
                  >
                    <Checkbox
                      id={checkboxId}
                      checked={checked}
                      onCheckedChange={() => toggleSource(s.id)}
                      data-testid={`filter-source-${s.id}`}
                    />
                    {s.displayName}
                  </label>
                );
              })}
            </div>
          </fieldset>
        )}

        <fieldset
          className="min-w-0 rounded-md border border-border bg-elev/50 px-3 pb-3 pt-2"
          data-testid="filter-panel-media-types"
        >
          <legend className="px-1 text-xs font-semibold uppercase text-muted-foreground">
            Media type
          </legend>
          <div className="flex flex-wrap gap-x-4 gap-y-2">
            {CANONICAL_MEDIA_TYPES.map((mt) => {
              const checkboxId = `filter-media-${mt}`;
              const checked = selectedMediaTypes.includes(mt);
              const label = mt.charAt(0).toUpperCase() + mt.slice(1);
              return (
                <label
                  key={mt}
                  htmlFor={checkboxId}
                  className="inline-flex min-h-9 cursor-pointer items-center gap-2 pr-2 text-sm text-foreground"
                >
                  <Checkbox
                    id={checkboxId}
                    checked={checked}
                    onCheckedChange={() => toggleMediaType(mt)}
                    data-testid={`filter-media-${mt}`}
                  />
                  {label}
                </label>
              );
            })}
          </div>
        </fieldset>
      </div>
    </section>
  );
}

export default FilterPanel;
