import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  enqueueEnrichmentJob,
  getSources,
  previewEnrichmentJob,
} from "@/lib/api";
import type {
  EnrichmentFilter,
  EnrichmentMissingField,
  MediaType,
} from "@/lib/types";
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";
import { useDebouncedValue } from "@/hooks/useDebouncedValue";

// PREVIEW_DEBOUNCE_MS is the trailing-edge wait before the assembled
// filter is allowed into the React Query key. 400ms is the same value
// used by PathInputWithBrowser and is conservative enough that fast
// typing settles to a single preview request without feeling laggy.
const PREVIEW_DEBOUNCE_MS = 400;

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";

const MISSING_FIELDS: { value: EnrichmentMissingField; label: string }[] = [
  { value: "cover", label: "Cover image" },
  { value: "description", label: "Description" },
  { value: "pageCount", label: "Page count" },
  { value: "publicationDate", label: "Publication date" },
];

export interface EnrichmentFilterDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** When supplied, the dialog short-circuits the filter to these book ids
   * (multi-select path). The other filter inputs are hidden in that mode. */
  bookIds?: number[];
  /** Called after a successful enqueue. The caller typically opens the
   * progress modal or refetches the active-job query. */
  onEnqueued?: (jobId: number) => void;
}

function EnrichmentFilterDialog({
  open,
  onOpenChange,
  bookIds,
  onEnqueued,
}: EnrichmentFilterDialogProps) {
  const [mediaType, setMediaType] = useState<MediaType | "">("");
  const [source, setSource] = useState("");
  const [authorContains, setAuthorContains] = useState("");
  const [titleContains, setTitleContains] = useState("");
  const [missing, setMissing] = useState<EnrichmentMissingField[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const sourcesQuery = useQuery({
    queryKey: ["sources"],
    queryFn: getSources,
    enabled: open,
  });

  const filter: EnrichmentFilter =
    bookIds && bookIds.length > 0
      ? { bookIds }
      : {
          mediaType: mediaType || undefined,
          source: source || undefined,
          authorContains: authorContains || undefined,
          titleContains: titleContains || undefined,
          missing: missing.length > 0 ? missing : undefined,
        };

  // Live preview count. The filter is debounced so fast typing into
  // authorContains/titleContains settles to a single preview request
  // rather than firing one per keystroke; the server-side rate limit
  // on /preview was also dropped (read-only endpoint, no DoS surface
  // beyond a DB read) so the worst-case interleaving with Enqueue can
  // no longer cooldown out the actual submit click.
  const filterKey = JSON.stringify(filter);
  const debouncedFilterKey = useDebouncedValue(filterKey, PREVIEW_DEBOUNCE_MS);
  const debouncedFilter: EnrichmentFilter = JSON.parse(
    debouncedFilterKey,
  ) as EnrichmentFilter;
  const previewQuery = useQuery({
    queryKey: ["enrichment-preview", debouncedFilterKey],
    queryFn: () => previewEnrichmentJob(debouncedFilter),
    enabled: open,
    retry: false,
  });

  // Reset transient error state whenever the dialog closes. The setState
  // call lives inline rather than in a useEffect because react-hooks
  // forbids setState-in-effect for synchronization patterns; reading
  // `open` and resetting derived state on close is the
  // "compute-during-render" alternative the rule prescribes.
  if (!open && error !== null) {
    setError(null);
  }

  const toggleMissing = (value: EnrichmentMissingField) => {
    setMissing((prev) =>
      prev.includes(value) ? prev.filter((v) => v !== value) : [...prev, value],
    );
  };

  const handleEnqueue = async () => {
    setSubmitting(true);
    setError(null);
    try {
      const res = await enqueueEnrichmentJob(filter);
      onEnqueued?.(res.data.jobId);
      onOpenChange(false);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to enqueue";
      setError(msg);
    } finally {
      setSubmitting(false);
    }
  };

  const previewCount = previewQuery.data?.data.count;
  const usingExplicitIDs = bookIds && bookIds.length > 0;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>Bulk enrich metadata</DialogTitle>
          <DialogDescription>
            Run external metadata providers (OpenLibrary, Google Books, LOC) for
            the books matching this filter. Only one bulk job runs at a time.
          </DialogDescription>
        </DialogHeader>

        {usingExplicitIDs ? (
          <p className="text-sm text-muted-foreground">
            Will enrich {bookIds.length} selected book(s).
          </p>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <label className="flex flex-col gap-1 text-sm">
              <span className="font-medium text-foreground">Media type</span>
              <Select
                value={mediaType}
                onChange={(e) => setMediaType(e.target.value as MediaType | "")}
              >
                <option value="">Any</option>
                {CANONICAL_MEDIA_TYPES.map((mt) => (
                  <option key={mt} value={mt}>
                    {mt}
                  </option>
                ))}
              </Select>
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="font-medium text-foreground">Source</span>
              <Select
                value={source}
                onChange={(e) => setSource(e.target.value)}
              >
                <option value="">Any</option>
                {sourcesQuery.data?.data.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.displayName}
                  </option>
                ))}
              </Select>
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="font-medium text-foreground">
                Author contains
              </span>
              <Input
                value={authorContains}
                onChange={(e) => setAuthorContains(e.target.value)}
                placeholder="e.g. Tolkien"
              />
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="font-medium text-foreground">
                Title contains
              </span>
              <Input
                value={titleContains}
                onChange={(e) => setTitleContains(e.target.value)}
                placeholder="e.g. ring"
              />
            </label>
            <fieldset className="col-span-1 sm:col-span-2 flex flex-col gap-2 text-sm">
              <legend className="font-medium text-foreground">
                Missing fields (any)
              </legend>
              <div className="flex flex-wrap gap-3">
                {MISSING_FIELDS.map((m) => (
                  <label
                    key={m.value}
                    className="flex items-center gap-2 text-sm"
                  >
                    <input
                      type="checkbox"
                      checked={missing.includes(m.value)}
                      onChange={() => toggleMissing(m.value)}
                    />
                    {m.label}
                  </label>
                ))}
              </div>
            </fieldset>
          </div>
        )}

        <div
          className="text-sm text-muted-foreground"
          data-testid="preview-count"
        >
          {previewQuery.isFetching ? (
            "Counting..."
          ) : previewCount === undefined ? (
            "Will enrich ? books"
          ) : (
            <>Will enrich {previewCount} books</>
          )}
        </div>

        {error && (
          <p className="text-sm text-destructive" role="alert">
            {error}
          </p>
        )}

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            Cancel
          </Button>
          <Button
            onClick={handleEnqueue}
            disabled={
              submitting || (previewCount !== undefined && previewCount === 0)
            }
          >
            {submitting ? "Submitting..." : "Start enrichment"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default EnrichmentFilterDialog;
