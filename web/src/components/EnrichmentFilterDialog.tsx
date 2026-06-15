import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  enqueueEnrichmentJob,
  getConfig,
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
import { useAuth } from "@/lib/auth-context";
import { adminLibraryTargets } from "@/lib/library-targets";

// PREVIEW_DEBOUNCE_MS is the trailing-edge wait before the assembled
// filter is allowed into the React Query key. 400ms is the same value
// used by PathInputWithBrowser and is conservative enough that fast
// typing settles to a single preview request without feeling laggy.
const PREVIEW_DEBOUNCE_MS = 400;

// Defaults mirror the Go-side `metadata.DefaultBulkConfidenceFloor`
// and `services.MergeStrategyBlankWins` constants. The dialog falls
// back to these only when /api/config does not return per-process
// overrides — operators who edited the settings page see THEIR values
// reflected, not the literals here.
const DEFAULT_CONFIDENCE_FLOOR = 0.85;
const DEFAULT_MERGE_STRATEGY: "blank-wins" | "confident-overwrite" =
  "blank-wins";

const CONFIDENCE_FLOOR_KEY = "enrichment.bulk.confidence_floor";
const MERGE_STRATEGY_KEY = "enrichment.bulk.merge_strategy";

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
import { SliderWithInput } from "@/components/ui/slider-with-input";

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
  const { principal, status: authStatus } = useAuth();
  const libraryTargets = useMemo(
    () => adminLibraryTargets(principal),
    [principal],
  );
  const [mediaType, setMediaType] = useState<MediaType | "">("");
  const [source, setSource] = useState("");
  const [authorContains, setAuthorContains] = useState("");
  const [titleContains, setTitleContains] = useState("");
  const [missing, setMissing] = useState<EnrichmentMissingField[]>([]);
  const [libraryId, setLibraryId] = useState<number | undefined>();
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  // Per-job policy overrides. The dialog seeds these from /api/config
  // (per-process settings) on first open; the user-changed sentinel
  // (initialized null until the user touches the control) is what
  // gates whether the override flows into the POST body — unchanged
  // values are omitted so the server falls back to the registered
  // settings.
  const [floor, setFloor] = useState<number | null>(null);
  const [strategy, setStrategy] = useState<
    "blank-wins" | "confident-overwrite" | null
  >(null);

  const sourcesQuery = useQuery({
    queryKey: ["sources"],
    queryFn: getSources,
    enabled: open,
  });

  // Seed the policy controls from the per-process settings. Keys are
  // read individually (not via /api/config list) so each query can
  // resolve independently and an unrelated /api/config error does not
  // break the dialog.
  const floorConfigQuery = useQuery({
    queryKey: ["app-config", CONFIDENCE_FLOOR_KEY],
    queryFn: () => getConfig(CONFIDENCE_FLOOR_KEY),
    enabled: open,
    retry: false,
  });
  const strategyConfigQuery = useQuery({
    queryKey: ["app-config", MERGE_STRATEGY_KEY],
    queryFn: () => getConfig(MERGE_STRATEGY_KEY),
    enabled: open,
    retry: false,
  });

  const resolvedFloor = (() => {
    const raw = floorConfigQuery.data?.data.value;
    if (typeof raw !== "string") return DEFAULT_CONFIDENCE_FLOOR;
    const parsed = parseFloat(raw);
    return Number.isFinite(parsed) && parsed >= 0 && parsed <= 1
      ? parsed
      : DEFAULT_CONFIDENCE_FLOOR;
  })();
  const resolvedStrategy: "blank-wins" | "confident-overwrite" = (() => {
    const raw = strategyConfigQuery.data?.data.value;
    if (raw === "blank-wins" || raw === "confident-overwrite") return raw;
    return DEFAULT_MERGE_STRATEGY;
  })();
  const displayFloor = floor ?? resolvedFloor;
  const displayStrategy = strategy ?? resolvedStrategy;
  const selectedLibraryId =
    libraryId !== undefined &&
    libraryTargets.some((target) => target.id === libraryId)
      ? libraryId
      : libraryTargets[0]?.id;
  const targetLibraryId =
    principal?.instanceAdmin === true ? undefined : selectedLibraryId;
  const noLibraryAdminTargets =
    authStatus === "authenticated" &&
    principal?.instanceAdmin !== true &&
    libraryTargets.length === 0;
  const targetReady =
    authStatus === "authenticated" &&
    (principal?.instanceAdmin === true || targetLibraryId !== undefined);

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
    queryKey: [
      "enrichment-preview",
      targetLibraryId ?? null,
      debouncedFilterKey,
    ],
    queryFn: () =>
      previewEnrichmentJob(debouncedFilter, {
        ...(targetLibraryId !== undefined
          ? { libraryId: targetLibraryId }
          : {}),
      }),
    enabled: open && targetReady,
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
    if (!targetReady) {
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      // Only send per-job overrides when the user actually changed
      // the control from the resolved default. Omitting the field
      // tells the server to fall back to the per-process setting,
      // which is the friendlier default (an admin can move the floor
      // for everyone without touching the dialog).
      const overrides: {
        libraryId?: number;
        confidenceFloor?: number;
        mergeStrategy?: "blank-wins" | "confident-overwrite";
      } = {};
      if (targetLibraryId !== undefined) overrides.libraryId = targetLibraryId;
      if (floor !== null) overrides.confidenceFloor = floor;
      if (strategy !== null) overrides.mergeStrategy = strategy;
      const res = await enqueueEnrichmentJob(filter, overrides);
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
  const usingExplicitBookIds = bookIds && bookIds.length > 0;
  const startDisabled =
    submitting ||
    !targetReady ||
    filterKey !== debouncedFilterKey ||
    previewQuery.isFetching ||
    previewCount === undefined ||
    previewCount === 0;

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

        {usingExplicitBookIds ? (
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

        {libraryTargets.length > 0 && (
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium text-foreground">Library</span>
            <Select
              value={String(selectedLibraryId)}
              onChange={(e) => setLibraryId(Number(e.target.value))}
            >
              {libraryTargets.map((target) => (
                <option key={target.id} value={target.id}>
                  {target.label}
                </option>
              ))}
            </Select>
          </label>
        )}

        {noLibraryAdminTargets && (
          <p
            className="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning-foreground"
            role="status"
          >
            Library admin access is required to run enrichment jobs.
          </p>
        )}

        <fieldset className="flex flex-col gap-3 border-t pt-4 text-sm">
          <legend className="font-medium text-foreground">Quality</legend>
          <label className="flex flex-col gap-1">
            <span>Confidence floor</span>
            <SliderWithInput
              value={displayFloor}
              onValueChange={setFloor}
              onReset={() => setFloor(null)}
              min={0}
              max={1}
              step={0.01}
              decimals={2}
              aria-label="Confidence floor"
              data-testid="confidence-floor-control"
              inputTestId="confidence-floor-input"
              resetLabel="Reset to default"
            />
            <span className="text-xs text-muted-foreground">
              Books whose best match scores below this floor are skipped
              (audited as low-confidence). 0.0 disables the check.
            </span>
          </label>
          <fieldset
            className="flex flex-col gap-2"
            data-testid="merge-strategy-fieldset"
          >
            <legend className="font-medium">Merge strategy</legend>
            <label className="flex items-center gap-2">
              <input
                type="radio"
                name="mergeStrategy"
                value="blank-wins"
                checked={displayStrategy === "blank-wins"}
                onChange={() => setStrategy("blank-wins")}
              />
              Fill empty fields only (safe)
            </label>
            <label className="flex items-center gap-2">
              <input
                type="radio"
                name="mergeStrategy"
                value="confident-overwrite"
                checked={displayStrategy === "confident-overwrite"}
                onChange={() => setStrategy("confident-overwrite")}
              />
              Overwrite curated values when score &ge; floor
            </label>
          </fieldset>
        </fieldset>

        <div
          className="text-sm text-muted-foreground"
          data-testid="preview-count"
        >
          {noLibraryAdminTargets ? (
            "No administered libraries available"
          ) : previewQuery.isFetching ? (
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
          <Button onClick={handleEnqueue} disabled={startDisabled}>
            {submitting ? "Submitting..." : "Start enrichment"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default EnrichmentFilterDialog;
