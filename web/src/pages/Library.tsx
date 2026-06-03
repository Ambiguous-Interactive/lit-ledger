import { useState, useCallback, useEffect, useRef } from "react";
import { Link, useSearchParams, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient, type Query } from "@tanstack/react-query";
import {
  Plus,
  Search,
  X,
  Grid3x3,
  List,
  Filter,
  ChevronLeft,
  ChevronRight,
  Library as LibraryIcon,
  Sparkles,
} from "lucide-react";

import { getActiveEnrichmentJob, getBooks, search } from "@/lib/api";
import type {
  Book,
  BookFilters,
  EnrichmentJob,
  ItemResponse,
  ListResponse,
  MediaType,
} from "@/lib/types";
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";
import { formatRelativeTime } from "@/lib/format";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

import BookCard from "@/components/BookCard";
import BookGrid from "@/components/BookGrid";
import FilterPanel from "@/components/FilterPanel";
import NoSearchResults from "@/components/NoSearchResults";
import SourceBadge from "@/components/SourceBadge";
import DataErrorState from "@/components/DataErrorState";
import EnrichmentFilterDialog from "@/components/EnrichmentFilterDialog";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";

// ---------------------------------------------------------------------------
// Sub-sections
// ---------------------------------------------------------------------------

function GridSkeleton() {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-6">
      {Array.from({ length: 6 }).map((_, i) => (
        <Card key={i} className="flex flex-col overflow-hidden">
          <Skeleton className="h-40 rounded-none" />
          <div className="flex flex-col gap-2 p-4">
            <Skeleton className="h-5 w-3/4" />
            <Skeleton className="h-4 w-1/2" />
            <div className="mt-4 flex justify-between">
              <Skeleton className="h-5 w-12 rounded-full" />
              <Skeleton className="h-4 w-16" />
            </div>
          </div>
        </Card>
      ))}
    </div>
  );
}

function ListSkeleton() {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          {/* Empty header to align with the multi-select checkbox column
              the live list renders. Keeps skeleton column widths stable
              when the data resolves. */}
          <TableHead className="w-8" />
          <TableHead>Title</TableHead>
          <TableHead>Subtitle</TableHead>
          <TableHead>Source</TableHead>
          <TableHead>Language</TableHead>
          <TableHead className="text-right">Pages</TableHead>
          <TableHead>Added</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {Array.from({ length: 8 }).map((_, i) => (
          <TableRow key={i}>
            <TableCell className="w-8">
              <Skeleton className="h-4 w-4" />
            </TableCell>
            <TableCell>
              <Skeleton className="h-4 w-40" />
            </TableCell>
            <TableCell>
              <Skeleton className="h-4 w-32" />
            </TableCell>
            <TableCell>
              <Skeleton className="h-5 w-16 rounded-full" />
            </TableCell>
            <TableCell>
              <Skeleton className="h-4 w-12" />
            </TableCell>
            <TableCell className="text-right">
              <Skeleton className="ml-auto h-4 w-10" />
            </TableCell>
            <TableCell>
              <Skeleton className="h-4 w-20" />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function EmptyLibrary({ onAdd }: { onAdd: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
        <LibraryIcon className="h-8 w-8 text-muted-foreground" />
      </div>
      <h2 className="text-xl font-semibold text-foreground">
        Your library is empty
      </h2>
      <p className="max-w-sm text-sm text-muted-foreground">
        Start building your collection by adding your first book.
      </p>
      <Button onClick={onAdd}>
        <Plus className="mr-1 h-4 w-4" /> Add your first book
      </Button>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Main Component
// ---------------------------------------------------------------------------

type ViewMode = "grid" | "list";

/**
 * Narrows a raw URL-param string to the MediaType union. Unknown values
 * are dropped silently from the user's perspective — the backend rejects
 * them, and silently dropping a malformed deep link is preferable to
 * popping a validation toast. In development (import.meta.env.DEV) a
 * console.warn surfaces the drop so bookmarks from a stale schema or a
 * typo'd hand-edited URL are discoverable without extra UI noise.
 */
const MEDIA_TYPE_SET: Set<string> = new Set(CANONICAL_MEDIA_TYPES);
function coerceMediaType(raw: string): MediaType | undefined {
  if (MEDIA_TYPE_SET.has(raw)) {
    return raw as MediaType;
  }
  if (import.meta.env.DEV && raw !== "") {
    console.warn(
      `[Library] dropping unknown ?mediaType=${JSON.stringify(raw)}; ` +
        `expected one of ${CANONICAL_MEDIA_TYPES.join(", ")}`,
    );
  }
  return undefined;
}

function Library() {
  // Subscribe to BOTH the `books` and `jobs` topics. `books` covers create /
  // update / delete and the per-row rewrites the bulk-enrichment worker
  // performs; `jobs` covers active-enrichment-job state transitions
  // (running → succeeded / failed). The hook turns each event into the
  // appropriate `queryClient.invalidateQueries` call, so the Enrich button
  // re-enables and the progress label refreshes the moment the worker
  // emits, with zero polling. See `web/src/lib/realtime.ts` for the
  // singleton contract and Phase-1B plan notes.
  useRealtimeInvalidate(["books", "jobs"]);

  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const q = searchParams.get("q") ?? "";
  // Library absorbs full-text search. When `?q=<term>` is present the page
  // switches into search mode: FilterPanel is hidden (filters do not stack
  // meaningfully with FTS relevance ranking) and the view is forced to grid
  // to match the original SearchPage layout. If `q` and filter params appear
  // together, `q` wins — filter params remain in the URL (so clearing `q`
  // restores them) but do not drive the current query.
  const searchMode = q.length > 0;

  const [viewMode, setViewMode] = useState<ViewMode>("grid");
  const [page, setPage] = useState(0);

  // Bulk enrichment affordances. selectedBookIds drives the contextual
  // action bar that appears when ≥1 grid card is checked; the filter
  // dialog opens with those ids when "Enrich selected" is clicked, or
  // with no ids (filter mode) from the toolbar's "Enrich Library" button.
  const [selectedBookIds, setSelectedBookIds] = useState<Set<number>>(
    () => new Set(),
  );
  const [enrichDialogOpen, setEnrichDialogOpen] = useState(false);
  const [enrichDialogBookIds, setEnrichDialogBookIds] = useState<
    number[] | undefined
  >(undefined);
  // Phase 1B: bulk-enrichment progress is delivered through the realtime
  // bus on the `jobs` topic (subscribed above). Until Phase 2 wires
  // `EnrichmentJobService` to publish `jobs` events on every progress /
  // status transition, a SHORT 2-second `refetchInterval` ON THE ACTIVE
  // JOB QUERY ONLY runs as a belt-and-suspenders so the Enrich button
  // never wedges in a stale "running" state if a publish is dropped. The
  // poll only ticks WHILE the job is active (`status === "running"`); a
  // settled / null response disables it so the page is dormant when no
  // job is in flight. Remove this fallback once Phase 2's
  // `EnrichmentJobService` consistently publishes via the bus.
  const activeEnrichJobQuery = useQuery({
    queryKey: ["enrichment-jobs", "active"],
    queryFn: getActiveEnrichmentJob,
    refetchInterval: (q: Query<ItemResponse<EnrichmentJob | null>>) =>
      q.state.data?.data?.status === "running" ? 2000 : false,
  });
  const activeEnrichJob = activeEnrichJobQuery.data?.data ?? null;
  const enrichDisabled = activeEnrichJob !== null;
  const enrichTooltip = activeEnrichJob
    ? `Enrichment running — ${activeEnrichJob.processedBooks} / ${activeEnrichJob.totalBooks} books`
    : "Run external metadata providers in bulk";

  // Belt-and-suspenders: SSE event drops under bulk-apply backpressure
  // are caught by this client-side terminal-transition invalidation.
  // The terminal `publishStatus` frame from the backend already invalidates
  // `["books"]` (see `enrichmentTerminalInvalidate`), but the per-subscriber
  // bus channel is bounded — when the bulk worker fires hundreds of frames
  // the terminal one CAN be shed. We catch the running -> terminal/null
  // transition on the active-job query state here as a redundant safety
  // net so the Library never wedges with a stale grid after a bulk run.
  const queryClient = useQueryClient();
  const prevEnrichStatusRef = useRef<string | null | undefined>(undefined);
  useEffect(() => {
    const prev = prevEnrichStatusRef.current;
    const curr = activeEnrichJob?.status ?? null;
    const isNonTerminal = (s: string | null | undefined) =>
      s === "running" || s === "queued";
    const isTerminalOrCleared = (s: string | null | undefined) =>
      s === null || s === "completed" || s === "failed" || s === "cancelled";
    if (
      prev !== undefined &&
      isNonTerminal(prev) &&
      isTerminalOrCleared(curr)
    ) {
      void queryClient.invalidateQueries({ queryKey: ["books"] });
    }
    prevEnrichStatusRef.current = curr;
  }, [activeEnrichJob?.status, queryClient]);

  const toggleSelected = useCallback((bookID: number) => {
    setSelectedBookIds((prev) => {
      const next = new Set(prev);
      if (next.has(bookID)) {
        next.delete(bookID);
      } else {
        next.add(bookID);
      }
      return next;
    });
  }, []);

  const clearSelection = useCallback(() => {
    setSelectedBookIds(new Set());
  }, []);

  const openEnrichDialog = useCallback((bookIds?: number[]) => {
    setEnrichDialogBookIds(bookIds);
    setEnrichDialogOpen(true);
  }, []);

  // Read filters from URL search params. `source` may appear as repeated
  // `?source=a&source=b` OR as a single comma-joined `?source=a,b` — accept
  // both so deep links from either form work. Emptied entries are discarded.
  const sourceValues = searchParams
    .getAll("source")
    .flatMap((v) => v.split(","))
    .map((v) => v.trim())
    .filter(Boolean);
  const mediaTypeValues: MediaType[] = searchParams
    .getAll("mediaType")
    .flatMap((v) => v.split(","))
    .map((v) => v.trim())
    .map(coerceMediaType)
    .filter((v): v is MediaType => v !== undefined);
  const filters: BookFilters = {
    category: searchParams.get("category")
      ? Number(searchParams.get("category"))
      : undefined,
    tag: searchParams.get("tag") ? Number(searchParams.get("tag")) : undefined,
    language: searchParams.get("language") || undefined,
    sort: searchParams.get("sort") || undefined,
    readingStatus: searchParams.get("readingStatus") || undefined,
    sources: sourceValues.length > 0 ? sourceValues : undefined,
    mediaTypes: mediaTypeValues.length > 0 ? mediaTypeValues : undefined,
  };

  const hasActiveFilters = Boolean(
    filters.category ||
    filters.tag ||
    filters.language ||
    filters.sort ||
    filters.readingStatus ||
    (filters.sources && filters.sources.length > 0) ||
    (filters.mediaTypes && filters.mediaTypes.length > 0),
  );

  // In search mode we only render a grid layout, so force the 12-per-page
  // grid size that the legacy SearchPage used.
  const effectiveViewMode: ViewMode = searchMode ? "grid" : viewMode;
  const limit = effectiveViewMode === "grid" ? 12 : 20;
  const offset = page * limit;

  // Reset page when search query changes
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- synchronizing derived state from URL params
    setPage(0);
  }, [q]);

  const handleFiltersChange = useCallback(
    (newFilters: BookFilters) => {
      setPage(0);
      // URLSearchParams supports repeated keys, which we use for `source` so
      // that both `?source=a&source=b` and the original comma-form deep links
      // survive a round-trip. Scalar fields stay single-valued.
      const params = new URLSearchParams();
      if (q) params.set("q", q);
      if (newFilters.category)
        params.set("category", String(newFilters.category));
      if (newFilters.tag) params.set("tag", String(newFilters.tag));
      if (newFilters.language) params.set("language", newFilters.language);
      if (newFilters.sort) params.set("sort", newFilters.sort);
      if (newFilters.readingStatus)
        params.set("readingStatus", newFilters.readingStatus);
      if (newFilters.sources && newFilters.sources.length > 0) {
        for (const s of newFilters.sources) {
          params.append("source", s);
        }
      }
      if (newFilters.mediaTypes && newFilters.mediaTypes.length > 0) {
        for (const mt of newFilters.mediaTypes) {
          params.append("mediaType", mt);
        }
      }
      setSearchParams(params);
    },
    [q, setSearchParams],
  );

  // Reset page when switching views
  const handleViewChange = useCallback((mode: ViewMode) => {
    setViewMode(mode);
    setPage(0);
  }, []);

  // ----- Data fetching -----
  // Split keys by mode so that filter-only param changes (mediaType, source,
  // sort, ...) preserved in the URL during search mode do not invalidate the
  // search query — and vice versa. The `mode` discriminator keeps the two
  // caches in separate buckets even if every other field happens to match.
  //
  // Phase 1B: the conditional 5 s books-poll that previously ran while a
  // bulk-enrichment job was in flight has been retired. Cover / description
  // rewrites the worker performs land as `books` events on the realtime bus
  // and `useRealtimeInvalidate(["books"])` (top of component) drives the
  // refresh. No polling fallback by design — the bus is the source of truth.
  const { data, isLoading, isError, refetch } = useQuery<ListResponse<Book>>({
    queryKey: searchMode
      ? ["books", { q, limit, offset, mode: "search" }]
      : ["books", { limit, offset, ...filters }],
    queryFn: () =>
      searchMode
        ? search(q, { limit, offset })
        : getBooks({ limit, offset, ...filters }),
  });

  const books = data?.data ?? [];
  const total = data?.meta.total ?? 0;
  const showing = books.length;
  const rangeStart = total === 0 ? 0 : offset + 1;
  const rangeEnd = offset + showing;
  const hasNext = rangeEnd < total;
  const hasPrev = page > 0;

  // ----- Search handlers -----
  // Merge `q` into the existing params rather than replacing the whole
  // search string. Filter params (mediaType, source, sort, ...) stay put
  // so a user on `/library?mediaType=physical` who submits "foo" lands
  // on `/library?mediaType=physical&q=foo`; clearing `q` later restores
  // the filtered view instead of dumping them onto unfiltered Library.
  const handleSearchSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const fd = new FormData(e.currentTarget);
    const value = (fd.get("q") as string).trim();
    setPage(0);
    const next = new URLSearchParams(searchParams);
    if (value) {
      next.set("q", value);
    } else {
      next.delete("q");
    }
    setSearchParams(next);
  };

  const clearSearch = () => {
    setPage(0);
    const next = new URLSearchParams(searchParams);
    next.delete("q");
    setSearchParams(next);
  };

  // Pre-built href for the "Back to Library" link — preserves any non-`q`
  // filter params so the link target restores the user's prior filter view.
  // Computed at render time so middle-click / right-click "open in new tab"
  // resolve to the same URL the SPA would navigate to.
  const backToLibraryHref = (() => {
    const next = new URLSearchParams(searchParams);
    next.delete("q");
    const str = next.toString();
    return str ? `/library?${str}` : "/library";
  })();

  // ----- Render -----
  return (
    <div className="flex flex-col gap-6">
      {/* Header row */}
      <div className="flex items-center justify-between">
        <h1 className="ll-serif text-[2.125rem] font-medium leading-tight text-foreground">
          {searchMode ? (
            <>
              Search: <span className="font-semibold">&lsquo;{q}&rsquo;</span>
            </>
          ) : (
            "Library"
          )}
        </h1>
        <div className="flex items-center gap-2">
          {searchMode && (
            // Anchor-based navigation so middle-click / right-click /
            // shift-click behave like ordinary links. Visual parity with
            // the previous Button comes from `buttonVariants`.
            <Link
              to={backToLibraryHref}
              className={buttonVariants({ variant: "outline" })}
            >
              <X className="mr-1 h-4 w-4" /> Back to Library
            </Link>
          )}
          <Button
            variant="outline"
            disabled={enrichDisabled}
            title={enrichTooltip}
            onClick={() => openEnrichDialog()}
            data-testid="enrich-library-btn"
          >
            <Sparkles className="mr-1 h-4 w-4" /> Enrich Library
          </Button>
          <Button onClick={() => navigate("/books/new")}>
            <Plus className="mr-1 h-4 w-4" /> Add Book
          </Button>
        </div>
      </div>

      {/* Multi-select action bar — visible only when ≥1 book is checked. */}
      {selectedBookIds.size > 0 && (
        <div
          className="flex items-center justify-between rounded-md border border-primary/40 bg-primary/5 p-3"
          data-testid="bulk-action-bar"
        >
          <span className="text-sm font-medium text-foreground">
            {selectedBookIds.size} selected
          </span>
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" onClick={clearSelection}>
              Clear
            </Button>
            <Button
              size="sm"
              disabled={enrichDisabled}
              title={enrichTooltip}
              onClick={() => openEnrichDialog(Array.from(selectedBookIds))}
            >
              <Sparkles className="mr-1 h-4 w-4" /> Enrich selected
            </Button>
          </div>
        </div>
      )}

      {/* Search bar */}
      <form onSubmit={handleSearchSubmit} className="flex items-center gap-2">
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            name="q"
            defaultValue={q}
            key={q} // re-mount when q changes externally
            placeholder="Search books..."
            className="pl-9"
          />
        </div>
        {searchMode && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            onClick={clearSearch}
            aria-label="Clear search"
          >
            <X className="h-4 w-4" />
          </Button>
        )}
      </form>

      {/* Filter panel - hidden when searching via FTS */}
      {!searchMode && (
        <FilterPanel filters={filters} onFiltersChange={handleFiltersChange} />
      )}

      {/* View toggle + pagination info — toggle hidden in search mode (grid-only). */}
      <div className="flex items-center justify-between">
        {searchMode ? (
          <span />
        ) : (
          <div className="flex items-center gap-1 rounded-md border border-border p-0.5">
            <Button
              variant={viewMode === "grid" ? "secondary" : "ghost"}
              size="sm"
              onClick={() => handleViewChange("grid")}
              aria-label="Grid view"
            >
              <Grid3x3 className="h-4 w-4" />
            </Button>
            <Button
              variant={viewMode === "list" ? "secondary" : "ghost"}
              size="sm"
              onClick={() => handleViewChange("list")}
              aria-label="List view"
            >
              <List className="h-4 w-4" />
            </Button>
          </div>
        )}

        {!isLoading && total > 0 && (
          <span className="text-sm text-muted-foreground">
            Showing {rangeStart}&ndash;{rangeEnd} of {total} books
          </span>
        )}
      </div>

      {/* Content area */}
      {isLoading ? (
        effectiveViewMode === "grid" ? (
          <GridSkeleton />
        ) : (
          <ListSkeleton />
        )
      ) : isError ? (
        <DataErrorState
          message="Couldn't load books."
          onRetry={() => refetch()}
        />
      ) : books.length === 0 && searchMode ? (
        <NoSearchResults query={q} onClear={clearSearch} />
      ) : books.length === 0 && hasActiveFilters ? (
        <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <Filter className="h-8 w-8 text-muted-foreground" />
          </div>
          <h2 className="text-xl font-semibold text-foreground">
            No matching books
          </h2>
          <p className="max-w-sm text-sm text-muted-foreground">
            No books match your current filters. Try adjusting or clearing your
            filters.
          </p>
          <Button variant="outline" onClick={() => handleFiltersChange({})}>
            Clear Filters
          </Button>
        </div>
      ) : books.length === 0 ? (
        <EmptyLibrary onAdd={() => navigate("/books/new")} />
      ) : effectiveViewMode === "grid" ? (
        <BookGrid>
          {books.map((book) => (
            <div key={book.id} className="relative">
              <span className="absolute left-2 top-2 z-10 inline-flex items-center gap-1 rounded-md bg-background/80 px-2 py-1 text-xs shadow-sm">
                <input
                  type="checkbox"
                  checked={selectedBookIds.has(book.id)}
                  onChange={() => toggleSelected(book.id)}
                  // Stop the click from bubbling to the wrapping <BookCard>
                  // <Link>, which would otherwise navigate to the detail
                  // page on every checkbox toggle. This is the "stop-
                  // propagation container" escape hatch documented in
                  // .llm/skills/ui-cursor-affordance.md, applied to the
                  // input itself (interactive element) so the lint rule
                  // jsx-a11y/no-noninteractive-element-interactions does
                  // not fire.
                  onClick={(e) => e.stopPropagation()}
                  aria-label={`Select ${book.title} for bulk action`}
                  data-testid={`book-select-${book.id}`}
                />
              </span>
              <BookCard book={book} />
            </div>
          ))}
        </BookGrid>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              {/* Empty header above the checkbox column. The column
                  exists so list-view users can multi-select for bulk
                  enrichment with the same affordance the grid offers
                  — the contextual action bar appears when ≥1 row is
                  selected regardless of view mode. */}
              <TableHead className="w-8" />
              <TableHead>Title</TableHead>
              <TableHead>Subtitle</TableHead>
              <TableHead>Source</TableHead>
              <TableHead>Language</TableHead>
              <TableHead className="text-right">Pages</TableHead>
              <TableHead>Added</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {books.map((book) => (
              <TableRow
                key={book.id}
                className="cursor-pointer"
                onClick={() => navigate(`/books/${book.id}`)}
              >
                <TableCell
                  className="w-8"
                  // Stop the row's navigate-on-click from firing when
                  // the user clicks the checkbox cell — the checkbox
                  // owns its own onClick stopPropagation, but the
                  // surrounding cell whitespace would still bubble.
                  onClick={(e) => e.stopPropagation()}
                >
                  <input
                    type="checkbox"
                    checked={selectedBookIds.has(book.id)}
                    onChange={() => toggleSelected(book.id)}
                    onClick={(e) => e.stopPropagation()}
                    aria-label={`Select ${book.title} for bulk action`}
                    data-testid={`book-select-${book.id}`}
                  />
                </TableCell>
                <TableCell className="font-medium">{book.title}</TableCell>
                <TableCell className="text-muted-foreground">
                  {book.subtitle ?? "\u2014"}
                </TableCell>
                <TableCell>
                  {book.source ? (
                    <SourceBadge source={book.source} />
                  ) : (
                    "\u2014"
                  )}
                </TableCell>
                <TableCell>
                  {book.language ? (
                    <Badge variant="secondary">{book.language}</Badge>
                  ) : (
                    "\u2014"
                  )}
                </TableCell>
                <TableCell className="text-right">
                  {book.pageCount ?? "\u2014"}
                </TableCell>
                <TableCell className="text-muted-foreground">
                  {formatRelativeTime(book.createdAt)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      {/* Pagination */}
      {!isLoading && total > limit && (
        <div className="flex items-center justify-end gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={!hasPrev}
            onClick={() => setPage((p) => p - 1)}
          >
            <ChevronLeft className="mr-1 h-4 w-4" /> Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={!hasNext}
            onClick={() => setPage((p) => p + 1)}
          >
            Next <ChevronRight className="ml-1 h-4 w-4" />
          </Button>
        </div>
      )}

      <EnrichmentFilterDialog
        open={enrichDialogOpen}
        onOpenChange={setEnrichDialogOpen}
        bookIds={enrichDialogBookIds}
        onEnqueued={() => {
          clearSelection();
          void activeEnrichJobQuery.refetch();
        }}
      />
    </div>
  );
}

export default Library;
