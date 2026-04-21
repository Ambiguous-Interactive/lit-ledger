import { useState, useCallback, useEffect } from "react";
import { useSearchParams, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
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
} from "lucide-react";

import { getBooks, search } from "@/lib/api";
import type { Book, BookFilters, ListResponse, MediaType } from "@/lib/types";
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";
import { formatRelativeTime } from "@/lib/format";

import BookCard from "@/components/BookCard";
import BookGrid from "@/components/BookGrid";
import FilterPanel from "@/components/FilterPanel";
import NoSearchResults from "@/components/NoSearchResults";
import SourceBadge from "@/components/SourceBadge";
import { Button } from "@/components/ui/button";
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

function buildNonSearchParams(filters: BookFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.category) params.set("category", String(filters.category));
  if (filters.tag) params.set("tag", String(filters.tag));
  if (filters.language) params.set("language", filters.language);
  if (filters.sort) params.set("sort", filters.sort);
  if (filters.readingStatus) params.set("readingStatus", filters.readingStatus);
  if (filters.sources && filters.sources.length > 0) {
    for (const s of filters.sources) {
      params.append("source", s);
    }
  }
  if (filters.mediaTypes && filters.mediaTypes.length > 0) {
    for (const mt of filters.mediaTypes) {
      params.append("mediaType", mt);
    }
  }
  return params;
}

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
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const q = searchParams.get("q") ?? "";

  const [viewMode, setViewMode] = useState<ViewMode>("grid");
  const [page, setPage] = useState(0);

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

  const limit = viewMode === "grid" ? 12 : 20;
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
  const { data, isLoading, isError } = useQuery<ListResponse<Book>>({
    queryKey: ["books", { limit, offset, q, ...filters }],
    queryFn: () =>
      q
        ? search(q, { limit, offset })
        : getBooks({ limit, offset, ...filters }),
  });

  const books = data?.data ?? [];
  const total = data?.meta?.total ?? 0;
  const showing = books.length;
  const rangeStart = total === 0 ? 0 : offset + 1;
  const rangeEnd = offset + showing;
  const hasNext = rangeEnd < total;
  const hasPrev = page > 0;

  // ----- Search handlers -----
  const handleSearchSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const fd = new FormData(e.currentTarget);
    const value = (fd.get("q") as string).trim();
    setPage(0);
    if (value) {
      // When searching, only keep the q param (filters are hidden during search)
      setSearchParams({ q: value });
    } else {
      setSearchParams(buildNonSearchParams(filters));
    }
  };

  const clearSearch = () => {
    setPage(0);
    setSearchParams(buildNonSearchParams(filters));
  };

  // ----- Render -----
  return (
    <div className="flex flex-col gap-6">
      {/* Header row */}
      <div className="flex items-center justify-between">
        <h1 className="text-3xl font-bold text-foreground">Library</h1>
        <Button onClick={() => navigate("/books/new")}>
          <Plus className="mr-1 h-4 w-4" /> Add Book
        </Button>
      </div>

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
        {q && (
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

      {q && (
        <p className="text-sm text-muted-foreground">
          Search results for&nbsp;
          <span className="font-medium text-foreground">&lsquo;{q}&rsquo;</span>
        </p>
      )}

      {/* Filter panel - hidden when searching via FTS */}
      {!q && (
        <FilterPanel filters={filters} onFiltersChange={handleFiltersChange} />
      )}

      {/* View toggle + pagination info */}
      <div className="flex items-center justify-between">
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

        {!isLoading && total > 0 && (
          <span className="text-sm text-muted-foreground">
            Showing {rangeStart}&ndash;{rangeEnd} of {total} books
          </span>
        )}
      </div>

      {/* Content area */}
      {isLoading ? (
        viewMode === "grid" ? (
          <GridSkeleton />
        ) : (
          <ListSkeleton />
        )
      ) : isError ? (
        <p className="py-10 text-center text-sm text-destructive">
          Failed to load books. Please try again later.
        </p>
      ) : books.length === 0 && q ? (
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
      ) : viewMode === "grid" ? (
        <BookGrid>
          {books.map((book) => (
            <BookCard key={book.id} book={book} />
          ))}
        </BookGrid>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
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
    </div>
  );
}

export default Library;
