/**
 * EnrichmentPanel renders the Metadata Enrichment section on the Book
 * detail page. The "Apply to Book" block is a per-field source selector
 * with a current-vs-proposed diff preview; see
 * `.llm/skills/metadata-enrichment-ux.md` for the invariant.
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Sparkles,
  Check,
  AlertCircle,
  Clock,
  ChevronDown,
  ChevronUp,
  Loader2,
  ArrowRight,
} from "lucide-react";

import { enrichBook, getBookMetadataSources, updateBook } from "@/lib/api";
import { routeCoverValue } from "@/lib/cover-routing";
import type {
  Book,
  BookMetadata,
  EnrichmentResult,
  SourceResult,
  CreateBookRequest,
} from "@/lib/types";
import { formatRelativeTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  APPLICABLE_FIELD_KEYS,
  type ApplicableFieldKey,
  type SourceSelection,
  collectSourceValues,
  compareValues,
  currentBookValue,
  defaultSelectionForField,
  deriveEffectiveResult,
  fieldHasAnyValue,
  fieldLabel,
  formatValue,
  rawFieldValue,
  readPreferredSource,
  resolveSelectedValue,
  sourceDisplayName,
  writePreferredSource,
} from "@/lib/enrichment";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Banner } from "@/components/ui/banner";
import { Separator } from "@/components/ui/separator";
import { Select } from "@/components/ui/select";
import SafeHtml from "@/components/SafeHtml";
import CoverPreview from "@/components/CoverPreview";
import CandidatePicker from "@/components/CandidatePicker";
import { collectCandidateGroups } from "@/lib/candidates";

interface EnrichmentPanelProps {
  bookId: number;
  book: Book;
}

// deriveEffectiveResult lives in `@/lib/enrichment` so the panel
// file can stay pure-component (Vite fast-refresh requires component
// modules to export only components). See that helper's doc comment
// for the per-input behaviour.

/** Returns the non-empty metadata field names for a BookMetadata object. */
function getPopulatedFields(meta: BookMetadata): string[] {
  const fields: string[] = [];
  if (meta.title) fields.push("title");
  if (meta.subtitle) fields.push("subtitle");
  if (meta.description) fields.push("description");
  if (meta.authors && meta.authors.length > 0) fields.push("authors");
  if (meta.publishers && meta.publishers.length > 0) fields.push("publishers");
  if (meta.publicationDate) fields.push("publicationDate");
  if (meta.language) fields.push("language");
  if (meta.pageCount != null) fields.push("pageCount");
  if (meta.categories && meta.categories.length > 0) fields.push("categories");
  if (meta.coverUrl) fields.push("coverUrl");
  if (meta.isbn10) fields.push("isbn10");
  if (meta.isbn13) fields.push("isbn13");
  if (meta.lccn) fields.push("lccn");
  if (meta.oclc) fields.push("oclc");
  if (meta.openLibraryId) fields.push("openLibraryId");
  if (meta.googleId) fields.push("googleId");
  return fields;
}

function SourceStatusBadge({ result }: { result: SourceResult }) {
  if (result.error) {
    return (
      <Badge variant="destructive" className="gap-1">
        <AlertCircle className="h-3 w-3" />
        Error
      </Badge>
    );
  }
  if (result.metadata) {
    return (
      <Badge
        variant="secondary"
        className="gap-1 bg-success-bg text-foreground"
      >
        <Check className="h-3 w-3" />
        Found
      </Badge>
    );
  }
  return (
    <Badge variant="outline" className="gap-1">
      No data
    </Badge>
  );
}

function SourceDetailRow({ result }: { result: SourceResult }) {
  const [expanded, setExpanded] = useState(false);
  const fields = result.metadata ? getPopulatedFields(result.metadata) : [];

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium">
            {sourceDisplayName(result.source)}
          </span>
          <SourceStatusBadge result={result} />
        </div>
        {fields.length > 0 && (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setExpanded(!expanded)}
            className="h-7 px-2"
            aria-label={
              expanded ? "Collapse source details" : "Expand source details"
            }
          >
            {expanded ? (
              <ChevronUp className="h-3.5 w-3.5" />
            ) : (
              <ChevronDown className="h-3.5 w-3.5" />
            )}
          </Button>
        )}
      </div>

      {result.error && (
        <p className="text-xs text-destructive">{result.error}</p>
      )}

      {expanded && result.metadata && fields.length > 0 && (
        <div className="ml-4 space-y-3 rounded border border-border bg-muted/30 p-3">
          {result.metadata.coverUrl && (
            <div>
              <p className="text-xs font-medium text-muted-foreground mb-1">
                Cover
              </p>
              <CoverPreview
                url={result.metadata.coverUrl}
                alt={result.metadata.title ?? "cover"}
                size="sm"
              />
            </div>
          )}
          <div>
            <p className="text-xs font-medium text-muted-foreground mb-2">
              Fields provided ({fields.length})
            </p>
            <div className="flex flex-wrap gap-1.5">
              {fields.map((f) => (
                <Badge key={f} variant="outline" className="text-xs">
                  {fieldLabel(f)}
                </Badge>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * ValueCell renders a single raw value using field-appropriate rules.
 * Description → SafeHtml; coverUrl → CoverPreview; arrays → comma-joined
 * text; everything else → truncated text. An empty value renders an em
 * dash so the column is never visually blank (which reads as a layout bug).
 */
function ValueCell({
  fieldKey,
  value,
  strike = false,
  bookTitle,
}: {
  fieldKey: ApplicableFieldKey;
  value: string | string[] | number | null;
  strike?: boolean;
  bookTitle: string;
}) {
  if (
    value == null ||
    (Array.isArray(value) && value.length === 0) ||
    value === ""
  ) {
    return (
      <span className={cn("text-muted-foreground", strike && "line-through")}>
        —
      </span>
    );
  }
  if (fieldKey === "coverUrl" && typeof value === "string") {
    return <CoverPreview url={value} alt={bookTitle || "cover"} size="sm" />;
  }
  if (fieldKey === "description" && typeof value === "string") {
    return (
      <SafeHtml
        html={value}
        className={cn("text-xs", strike && "line-through opacity-70")}
      />
    );
  }
  const text = formatValue(value, fieldKey);
  return (
    <span
      className={cn(
        "text-sm break-words",
        strike && "line-through text-muted-foreground",
      )}
    >
      {text}
    </span>
  );
}

function ChangeBadge({ comparison }: { comparison: "unchanged" | "changed" }) {
  if (comparison === "unchanged") {
    return (
      <Badge
        variant="secondary"
        className="text-[10px]"
        aria-label="Unchanged — proposed value matches the current value"
      >
        Unchanged
      </Badge>
    );
  }
  return (
    <Badge
      variant="default"
      className="text-[10px]"
      aria-label="Will change — applying this selection will update the book"
    >
      Will change
    </Badge>
  );
}

function EnrichmentPanel({ bookId, book }: EnrichmentPanelProps) {
  const queryClient = useQueryClient();
  const [enrichmentResult, setEnrichmentResult] =
    useState<EnrichmentResult | null>(null);
  const [fieldSources, setFieldSources] = useState<
    Record<string, SourceSelection>
  >({});
  const [showApplySuccess, setShowApplySuccess] = useState(false);
  const [applyError, setApplyError] = useState<string | null>(null);
  // selectedCandidateKey is the dedup key of the candidate the user
  // picked in the CandidatePicker. null means "use the default top-1
  // (or the original merge)" — i.e. no override active. When this
  // changes, the per-field grid is re-derived so source rows reflect
  // the chosen candidate's BookMetadata for any source that returned it.
  const [selectedCandidateKey, setSelectedCandidateKey] = useState<
    string | null
  >(null);
  // Tracks the user's localStorage-remembered preferred source so the H2
  // "your preferred source didn't populate this field" helper can re-render
  // when handleSelectChange writes to storage.
  const [preferredSource, setPreferredSourceState] = useState<string | null>(
    () => readPreferredSource(),
  );
  // Seeding the defaults must run exactly once per enrichmentResult mutation.
  // Using a ref rather than a useEffect dep lets us avoid re-seeding on every
  // fieldSources change (which would otherwise fight the user's manual picks).
  const seededForRef = useRef<EnrichmentResult | null>(null);

  const sourcesQuery = useQuery({
    queryKey: ["books", bookId, "metadata-sources"],
    queryFn: () => getBookMetadataSources(bookId),
  });

  const enrichMutation = useMutation({
    mutationFn: () => enrichBook(bookId),
    onSuccess: (response) => {
      const result = response.data;
      setEnrichmentResult(result);
      // Default to the top-1 candidate (collectCandidateGroups
      // returns groups sorted by confidence desc; the first one is
      // the default). null = "use default" — the picker treats null
      // as "first group selected" so we don't need to pre-compute.
      setSelectedCandidateKey(null);
      void queryClient.invalidateQueries({
        queryKey: ["books", bookId, "metadata-sources"],
      });
    },
  });

  const applyMutation = useMutation({
    mutationFn: (data: CreateBookRequest) => updateBook(bookId, data),
    onSuccess: (response) => {
      // Fix 3 made the Update handler return the full bookDetailDTO shape
      // (cover, formats, editions, hasCover) — i.e. the same envelope
      // `getBook` produces. Writing the response straight into the
      // ["books", bookId] cache means the BookDetail page re-renders
      // with the post-apply field values (hasCover, formats, ...)
      // immediately, instead of flashing stale data while the
      // invalidation triggers a refetch round-trip.
      queryClient.setQueryData(["books", bookId], response);
      // Fix 2: three invalidations cover every cache surface a successful
      // apply needs to refresh:
      //   1. ["books"] — the Library list query. React Query treats a
      //      shorter key as a prefix match, so this also invalidates the
      //      single-book query under ["books", bookId]; the explicit
      //      single-book invalidate below is therefore redundant but kept
      //      for grep-ability and to make the intent obvious to the next
      //      reader. (If you remove either, run `EnrichmentPanel.test.tsx`'s
      //      "Fix 2 invalidation" cases — they assert both keys are hit.)
      //   2. ["books", bookId] — explicit single-book detail re-fetch (see
      //      the prefix-match note above).
      //   3. ["books", bookId, "metadata-sources"] — the metadata-sources
      //      panel query. enrichMutation.onSuccess invalidates this; apply
      //      must too so a re-enrich after apply re-derives correctly
      //      against the post-apply book state.
      // Plus the cover-image cache bust: the BookCover component renders
      // `<img src="/api/books/{id}/cover?v={updatedAt}">`. The Update
      // handler advances `updatedAt` (BookRepository.Update sets
      // `models.Now()` on every write); the new value is in `response`,
      // gets written into the cache via setQueryData, and the next render
      // produces a fresh src URL — bypassing the browser's
      // `Cache-Control: private, max-age=3600` for the cover endpoint.
      void queryClient.invalidateQueries({ queryKey: ["books"] });
      void queryClient.invalidateQueries({ queryKey: ["books", bookId] });
      void queryClient.invalidateQueries({
        queryKey: ["books", bookId, "metadata-sources"],
      });
      setEnrichmentResult(null);
      setFieldSources({});
      seededForRef.current = null;
      setSelectedCandidateKey(null);
      setApplyError(null);
      setShowApplySuccess(true);
    },
  });

  // Seed fieldSources whenever a new enrichmentResult lands. Keyed by
  // object identity so re-rendering with the same result does not wipe
  // the user's selections.
  //
  // M1: preserve prior manual selections across re-enrich cycles when they
  // remain valid against the new result (keep | merged | a source still
  // populating the field). Only overwrite when the prior selection would
  // point at a source that no longer exists for this field.
  //
  // The seeding is intentionally driven off the ORIGINAL
  // enrichmentResult (not the effectiveResult); a candidate-picker
  // selection re-derives the per-source values but should not wipe
  // a manual per-field source pick.
  useEffect(() => {
    if (!enrichmentResult) return;
    if (seededForRef.current === enrichmentResult) return;
    seededForRef.current = enrichmentResult;
    const preferred = readPreferredSource();
    setPreferredSourceState(preferred);
    setFieldSources((prev) => {
      const next: Record<string, SourceSelection> = {};
      for (const key of APPLICABLE_FIELD_KEYS) {
        if (!fieldHasAnyValue(enrichmentResult, key)) continue;
        const prior = prev[key];
        if (prior) {
          if (prior.kind === "keep") {
            next[key] = prior;
            continue;
          }
          if (prior.kind === "merged") {
            if (rawFieldValue(enrichmentResult.merged, key) != null) {
              next[key] = prior;
              continue;
            }
          } else if (prior.kind === "source") {
            const stillHas = enrichmentResult.sources.some(
              (s) =>
                s.source === prior.sourceKey &&
                rawFieldValue(s.metadata, key) != null,
            );
            if (stillHas) {
              next[key] = prior;
              continue;
            }
          }
        }
        next[key] = defaultSelectionForField(
          key,
          enrichmentResult,
          book,
          preferred,
        );
      }
      return next;
    });
  }, [enrichmentResult, book]);

  useEffect(() => {
    if (!showApplySuccess) return;
    const timer = setTimeout(() => setShowApplySuccess(false), 4000);
    return () => clearTimeout(timer);
  }, [showApplySuccess]);

  function handleEnrich() {
    enrichMutation.mutate();
  }

  function handleSelectChange(fieldKey: ApplicableFieldKey, raw: string) {
    let selection: SourceSelection;
    if (raw === "keep") selection = { kind: "keep" };
    else if (raw === "merged") selection = { kind: "merged" };
    else selection = { kind: "source", sourceKey: raw };

    setFieldSources((prev) => ({ ...prev, [fieldKey]: selection }));
    if (selection.kind === "source") {
      writePreferredSource(selection.sourceKey);
      setPreferredSourceState(selection.sourceKey);
    } else {
      // Explicit Keep/Merged picks clear any previously remembered preferred
      // source so subsequent books/rows don't resurrect a stale preference.
      writePreferredSource(null);
      setPreferredSourceState(null);
    }
  }

  function buildApplyPayload(sourceOfTruth: EnrichmentResult | null): {
    payload: CreateBookRequest;
    changeCount: number;
  } {
    const payload: CreateBookRequest = {
      title: book.title,
      subtitle: book.subtitle,
      description: book.description,
      pageCount: book.pageCount,
      language: book.language,
      publicationDate: book.publicationDate,
      coverImagePath: book.coverImagePath,
    };
    let changeCount = 0;
    for (const key of APPLICABLE_FIELD_KEYS) {
      const selection = fieldSources[key];
      if (!selection) continue;
      const resolved = resolveSelectedValue(
        selection,
        key,
        sourceOfTruth,
        book,
      );
      // H1: when the user picked a non-keep selection but the chosen source
      // doesn't populate this field, resolveSelectedValue returns null. The
      // write branches below would no-op (resolved isn't string/number) but
      // compareValues(current, null) can still count it as "removed" and
      // inflate changeCount. Treat as effective "keep" so the Apply button
      // label and payload stay in sync.
      if (selection.kind !== "keep" && resolved == null) continue;
      const current = currentBookValue(book, key);
      const comp = compareValues(current, resolved);
      if (comp === "unchanged") continue;
      changeCount++;
      if (key === "coverUrl") {
        // The metadata `coverUrl` field is a single string the user picked;
        // `routeCoverValue` splits it across `coverImageUrl` (URL-shaped) and
        // `coverImagePath` (path-shaped) so a remote cover does not land in
        // the local-path column (the original bug). The non-chosen field is
        // explicitly cleared so a stale value doesn't outlive the new pick.
        // Passing a non-string (defensive — covers should always resolve as
        // strings) routes through as a "clear both" so we never write
        // `undefined` into the payload.
        const routing = routeCoverValue(
          typeof resolved === "string" ? resolved : null,
        );
        payload.coverImagePath = routing.coverImagePath ?? null;
        payload.coverImageUrl = routing.coverImageUrl ?? null;
      } else if (key === "pageCount") {
        if (typeof resolved === "number") payload.pageCount = resolved;
      } else if (typeof resolved === "string") {
        payload[key] = resolved;
      }
    }
    return { payload, changeCount };
  }

  function handleApply() {
    if (!enrichmentResult) return;
    const { payload, changeCount } = buildApplyPayload(effectiveResult);
    if (changeCount === 0) return;
    if (!payload.title || payload.title.trim() === "") {
      setApplyError("Cannot apply changes: book title would be empty.");
      return;
    }
    setApplyError(null);
    applyMutation.mutate(payload);
  }

  const existingSources = sourcesQuery.data?.data ?? [];

  // Effective enrichment result: when the user has picked a non-
  // default candidate from the picker, re-derive the per-source
  // metadata so source rows reflect the chosen candidate's
  // BookMetadata for any source that returned it. Sources that did
  // NOT return the chosen candidate stay untouched (their original
  // top candidate is still useful as a per-field signal). The
  // `merged` field also rolls up to the chosen candidate.
  //
  // Manual useMemo: the React Compiler is NOT enabled in this
  // project — `vite.config.ts` does not pass any
  // `babel-plugin-react-compiler` config to `@vitejs/plugin-react`,
  // and a `grep -r react-compiler web/ --exclude-dir=node_modules`
  // confirms no compiler config exists. Without auto-memoization,
  // an inline call returns a fresh object each render and busts the
  // downstream useMemo deps for `rows` / `changeCount`. Keying on
  // [enrichmentResult, selectedCandidateKey] is sufficient because
  // deriveEffectiveResult is a pure function of those two inputs.
  //
  // The eslint disable below silences a *compiler-mode* lint
  // (`react-hooks/preserve-manual-memoization`) that warns when the
  // compiler attempts to preserve an existing useMemo but cannot.
  // Since the compiler isn't actually running at build time, the
  // useMemo IS effective at runtime; the warning is noise here.
  // eslint-disable-next-line react-hooks/preserve-manual-memoization
  const effectiveResult = useMemo(
    () => deriveEffectiveResult(enrichmentResult, selectedCandidateKey),
    [enrichmentResult, selectedCandidateKey],
  );

  const candidateGroups = useMemo(
    () => (enrichmentResult ? collectCandidateGroups(enrichmentResult) : []),
    [enrichmentResult],
  );

  // Rows to render: every applicable field that has a value on either the
  // merged result or any source. Stable order per APPLICABLE_FIELD_KEYS.
  // Driven by effectiveResult so re-deriving on candidate selection
  // updates which rows render.
  const rows = useMemo<ApplicableFieldKey[]>(() => {
    if (!effectiveResult) return [];
    return APPLICABLE_FIELD_KEYS.filter((k) =>
      fieldHasAnyValue(effectiveResult, k),
    );
  }, [effectiveResult]);

  const { changeCount } = useMemo(() => {
    if (!effectiveResult) return { changeCount: 0 };
    return buildApplyPayload(effectiveResult);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [effectiveResult, fieldSources, book]);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>Metadata Enrichment</CardTitle>
          <Button
            variant="outline"
            size="sm"
            onClick={handleEnrich}
            disabled={enrichMutation.isPending}
            className="gap-1.5"
          >
            {enrichMutation.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Sparkles className="h-4 w-4" />
            )}
            {enrichMutation.isPending
              ? "Searching..."
              : "Enrich from External Sources"}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {enrichMutation.isError && (
          <Banner
            tone="error"
            title={`Failed to fetch metadata: ${enrichMutation.error.message}`}
            data-testid="enrichment-fetch-error"
          />
        )}

        {showApplySuccess && (
          <Banner
            tone="success"
            title="Changes applied successfully."
            data-testid="enrichment-apply-success"
          />
        )}

        {enrichmentResult && (
          <div className="space-y-4">
            {/* Source summary strip */}
            <section
              className="space-y-3"
              aria-labelledby="enrichment-sources-heading"
            >
              <h3
                id="enrichment-sources-heading"
                className="text-sm font-medium text-foreground"
              >
                Sources
              </h3>
              <ul
                aria-labelledby="enrichment-sources-heading"
                className="m-0 list-none space-y-2 p-0"
                data-testid="enrichment-source-summary"
              >
                {enrichmentResult.sources.map((source) => (
                  <li
                    key={source.source}
                    aria-label={`${sourceDisplayName(source.source)} source summary`}
                  >
                    <SourceDetailRow result={source} />
                  </li>
                ))}
              </ul>
            </section>

            {/* Candidate Picker (Phase 1): renders ABOVE the per-
                field grid. Mounts only when at least one source
                returned candidates. Selecting a non-default
                candidate re-derives effectiveResult, which the
                per-field grid below consumes. */}
            {candidateGroups.length > 0 && (
              <CandidatePicker
                result={enrichmentResult}
                selectedKey={
                  selectedCandidateKey ?? candidateGroups[0]?.dedupKey ?? null
                }
                onSelect={(key) => setSelectedCandidateKey(key)}
              />
            )}

            {rows.length > 0 && effectiveResult && (
              <>
                <Separator />
                <section
                  className="space-y-3"
                  data-testid="enrichment-apply-block"
                  aria-labelledby="enrichment-apply-heading"
                >
                  <h3
                    id="enrichment-apply-heading"
                    className="text-sm font-medium text-foreground"
                  >
                    Apply to Book
                  </h3>
                  <p
                    id="enrichment-apply-description"
                    className="text-xs text-muted-foreground"
                  >
                    Pick a source per field. The current value is on the left;
                    the proposed value is on the right.
                  </p>

                  {/* Responsive: table on sm+ screens, stacked cells below. */}
                  <div className="overflow-x-auto">
                    <table
                      className="w-full border-collapse text-sm"
                      aria-labelledby="enrichment-apply-heading"
                      aria-describedby="enrichment-apply-description"
                      data-testid="enrichment-apply-table"
                    >
                      <thead className="hidden sm:table-header-group">
                        <tr className="text-left">
                          <th
                            scope="col"
                            className="py-2 pr-3 text-xs font-medium text-muted-foreground"
                          >
                            Field
                          </th>
                          <th
                            scope="col"
                            className="py-2 pr-3 text-xs font-medium text-muted-foreground"
                          >
                            Current
                          </th>
                          <th
                            scope="col"
                            className="py-2 pr-3 text-xs font-medium text-muted-foreground"
                          >
                            Source
                          </th>
                          <th
                            scope="col"
                            className="py-2 text-xs font-medium text-muted-foreground"
                          >
                            Proposed
                          </th>
                        </tr>
                      </thead>
                      <tbody>
                        {rows.map((fieldKey) => {
                          const stateSelection = fieldSources[fieldKey] ?? {
                            kind: "keep" as const,
                          };
                          const sourceEntries = collectSourceValues(
                            effectiveResult,
                            fieldKey,
                          );
                          const mergedHas =
                            rawFieldValue(effectiveResult.merged, fieldKey) !=
                            null;
                          // M4: coerce the state selection to a locally valid
                          // selection so the <select> is never fed a value
                          // that isn't present in its options (which would
                          // trigger the React controlled-input warning).
                          let selection: SourceSelection = stateSelection;
                          if (selection.kind === "merged" && !mergedHas) {
                            selection = { kind: "keep" };
                          } else if (selection.kind === "source") {
                            const chosenKey = selection.sourceKey;
                            const stillPresent = sourceEntries.some(
                              (s) => s.sourceKey === chosenKey,
                            );
                            if (!stillPresent) {
                              selection = { kind: "keep" };
                            }
                          }
                          const current = currentBookValue(book, fieldKey);
                          const proposed = resolveSelectedValue(
                            selection,
                            fieldKey,
                            effectiveResult,
                            book,
                          );
                          const comparison = compareValues(current, proposed);
                          const selectValue =
                            selection.kind === "keep"
                              ? "keep"
                              : selection.kind === "merged"
                                ? "merged"
                                : selection.sourceKey;
                          const isChanged = comparison !== "unchanged";
                          const labelId = `enrichment-field-${fieldKey}`;
                          const selectId = `enrichment-select-${fieldKey}`;
                          const selectPurposeId = `${selectId}-purpose`;
                          // H2: show an explicit hint when the user's
                          // preferred source does not populate this field,
                          // rather than silently falling through.
                          const preferredMissing =
                            preferredSource != null &&
                            preferredSource !== "" &&
                            !sourceEntries.some(
                              (s) => s.sourceKey === preferredSource,
                            );
                          return (
                            <tr
                              key={fieldKey}
                              className="border-t border-border flex flex-col gap-2 py-3 sm:table-row sm:py-0"
                              data-testid={`enrichment-row-${fieldKey}`}
                            >
                              <th
                                scope="row"
                                id={labelId}
                                className="pr-3 text-left text-sm font-medium text-foreground sm:py-3 sm:align-top sm:w-[12ch]"
                              >
                                {fieldLabel(fieldKey)}
                              </th>
                              <td className="pr-3 sm:py-3 sm:align-top sm:w-[30%]">
                                <div className="sm:hidden text-xs text-muted-foreground">
                                  Current
                                </div>
                                <ValueCell
                                  fieldKey={fieldKey}
                                  value={current}
                                  bookTitle={book.title}
                                  strike={isChanged && current != null}
                                />
                              </td>
                              <td className="pr-3 sm:py-3 sm:align-top sm:w-[20%]">
                                <div className="sm:hidden text-xs text-muted-foreground">
                                  Source
                                </div>
                                <label
                                  id={selectPurposeId}
                                  htmlFor={selectId}
                                  className="sr-only"
                                >
                                  source
                                </label>
                                <Select
                                  id={selectId}
                                  aria-labelledby={`${labelId} ${selectPurposeId}`}
                                  data-testid={`enrichment-select-${fieldKey}`}
                                  value={selectValue}
                                  onChange={(e) =>
                                    handleSelectChange(fieldKey, e.target.value)
                                  }
                                >
                                  <option value="keep">Keep current</option>
                                  {mergedHas && (
                                    <option value="merged">Merged</option>
                                  )}
                                  {sourceEntries.map((s) => (
                                    <option
                                      key={s.sourceKey}
                                      value={s.sourceKey}
                                    >
                                      {s.displayName}
                                    </option>
                                  ))}
                                </Select>
                                {preferredMissing && (
                                  <span
                                    className="text-xs text-muted-foreground"
                                    data-testid="preferred-source-missing"
                                  >
                                    Your preferred source (
                                    {sourceDisplayName(
                                      preferredSource as string,
                                    )}
                                    ) didn&apos;t provide this field.
                                  </span>
                                )}
                              </td>
                              <td className="sm:py-3 sm:align-top">
                                <div className="sm:hidden text-xs text-muted-foreground">
                                  Proposed
                                </div>
                                {selection.kind === "keep" ? (
                                  <span className="text-xs text-muted-foreground">
                                    (unchanged)
                                  </span>
                                ) : (
                                  <div className="flex items-start gap-2">
                                    <ArrowRight
                                      className="h-3.5 w-3.5 mt-1 text-muted-foreground shrink-0"
                                      aria-hidden="true"
                                    />
                                    <div className="flex flex-col gap-1">
                                      <ValueCell
                                        fieldKey={fieldKey}
                                        value={proposed}
                                        bookTitle={book.title}
                                      />
                                      <ChangeBadge
                                        comparison={
                                          isChanged ? "changed" : "unchanged"
                                        }
                                      />
                                    </div>
                                  </div>
                                )}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>

                  <div
                    role="group"
                    aria-label="Apply enrichment changes"
                    className="flex items-center gap-2"
                  >
                    <Button
                      size="sm"
                      onClick={handleApply}
                      disabled={changeCount === 0 || applyMutation.isPending}
                      data-testid="enrichment-apply-button"
                    >
                      {applyMutation.isPending ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin mr-1.5" />
                      ) : (
                        <Check className="h-3.5 w-3.5 mr-1.5" />
                      )}
                      {changeCount === 0
                        ? "Apply Changes"
                        : `Apply ${changeCount} ${changeCount === 1 ? "Change" : "Changes"}`}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setEnrichmentResult(null);
                        setFieldSources({});
                        seededForRef.current = null;
                        setSelectedCandidateKey(null);
                      }}
                      disabled={applyMutation.isPending}
                    >
                      Dismiss
                    </Button>
                  </div>
                  {changeCount === 0 && rows.length > 0 && (
                    <p
                      className="sr-only"
                      data-testid="apply-disabled-explanation"
                    >
                      No changes selected. Pick a source for at least one field
                      to enable Apply.
                    </p>
                  )}
                  {applyMutation.isError && (
                    <Banner
                      tone="error"
                      title={`Failed to apply changes: ${applyMutation.error.message}`}
                      data-testid="enrichment-apply-mutation-error"
                    />
                  )}
                  {applyError && (
                    <Banner
                      tone="error"
                      title={applyError}
                      data-testid="enrichment-apply-error"
                    />
                  )}
                </section>
              </>
            )}
          </div>
        )}

        {/* Previously fetched sources */}
        {existingSources.length > 0 && !enrichmentResult && (
          <section
            className="space-y-3"
            aria-labelledby="enrichment-previous-heading"
          >
            <div className="flex items-center gap-2">
              <Clock className="h-4 w-4 text-muted-foreground" />
              <h3
                id="enrichment-previous-heading"
                className="text-sm font-medium text-muted-foreground"
              >
                Previous Enrichments
              </h3>
            </div>
            <ul
              aria-labelledby="enrichment-previous-heading"
              className="m-0 list-none space-y-2 p-0"
              data-testid="enrichment-previous-sources"
            >
              {existingSources.map((source) => (
                <li
                  key={source.id}
                  aria-label={`${sourceDisplayName(source.source)} previous enrichment`}
                  className="flex items-center justify-between text-sm"
                >
                  <span>{sourceDisplayName(source.source)}</span>
                  <span className="text-xs text-muted-foreground">
                    {formatRelativeTime(source.fetchedAt)}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        )}

        {!enrichmentResult &&
          existingSources.length === 0 &&
          !enrichMutation.isPending && (
            <p className="text-sm text-muted-foreground">
              Fetch metadata from Open Library, Google Books, and Library of
              Congress to enrich this book&apos;s details.
            </p>
          )}
      </CardContent>
    </Card>
  );
}

export default EnrichmentPanel;
