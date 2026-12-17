import { useMemo } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useQueries } from "@tanstack/react-query";
import { Users, ExternalLink } from "lucide-react";

import { listCalibreOverlap, getBook, getCalibreLibraries } from "@/lib/api";
import type { Book, CalibreLibrary, CalibreOverlapRow } from "@/lib/types";

import { Button, buttonVariants } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";

// Sort overlap rows by libraryCount DESC, then (after title resolution) by
// bookTitle ASC. Tie-break by bookId for a deterministic order even when
// titles are missing.
function sortOverlap(
  rows: CalibreOverlapRow[],
  titles: Map<number, string>,
): CalibreOverlapRow[] {
  return [...rows].sort((a, b) => {
    if (b.libraryCount !== a.libraryCount) {
      return b.libraryCount - a.libraryCount;
    }
    const ta = titles.get(a.bookId) ?? "";
    const tb = titles.get(b.bookId) ?? "";
    const cmp = ta.localeCompare(tb);
    if (cmp !== 0) return cmp;
    return a.bookId - b.bookId;
  });
}

function overlapBookLabel(row: CalibreOverlapRow, book: Book | undefined) {
  return book?.title?.trim() || `book ${row.bookId}`;
}

function overlapCountLabel(row: CalibreOverlapRow, book: Book | undefined) {
  const unit = row.libraryCount === 1 ? "Calibre library" : "Calibre libraries";
  return `${overlapBookLabel(row, book)} appears in ${row.libraryCount} ${unit} (book ${row.bookId})`;
}

function overlapLibraryLabel(
  row: CalibreOverlapRow,
  book: Book | undefined,
  libId: number,
  lib: CalibreLibrary | undefined,
) {
  const libraryName = lib?.name ?? `library ${libId}`;
  return `${overlapBookLabel(row, book)} is present in ${libraryName} (library ${libId}, book ${row.bookId})`;
}

function overlapHistoryLabel(row: CalibreOverlapRow, book: Book | undefined) {
  return `View history for ${overlapBookLabel(row, book)} (book ${row.bookId})`;
}

function CalibreOverlap() {
  const navigate = useNavigate();

  const overlapQuery = useQuery({
    queryKey: ["calibre-overlap"],
    queryFn: listCalibreOverlap,
  });
  const librariesQuery = useQuery({
    queryKey: ["calibre-libraries"],
    queryFn: getCalibreLibraries,
  });

  const rows = useMemo(() => overlapQuery.data ?? [], [overlapQuery.data]);

  const bookQueries = useQueries({
    queries: rows.map((row) => ({
      queryKey: ["book", row.bookId],
      queryFn: () => getBook(row.bookId),
      staleTime: 5 * 60 * 1000,
      retry: false,
    })),
  });

  const { titleMap, bookMap } = useMemo(() => {
    const titles = new Map<number, string>();
    const books = new Map<number, Book | undefined>();
    bookQueries.forEach((q, i) => {
      const row = rows[i];
      if (!row) return;
      const book = q.data?.data;
      books.set(row.bookId, book);
      if (book?.title) titles.set(row.bookId, book.title);
    });
    return { titleMap: titles, bookMap: books };
  }, [rows, bookQueries]);

  const libraryMap = useMemo(() => {
    const m = new Map<number, CalibreLibrary>();
    (librariesQuery.data?.data ?? []).forEach((lib) => {
      m.set(lib.id, lib);
    });
    return m;
  }, [librariesQuery.data]);

  const sortedRows = useMemo(
    () => sortOverlap(rows, titleMap),
    [rows, titleMap],
  );

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center justify-between">
        <h1 className="text-3xl font-bold text-foreground">Library Overlap</h1>
        <Button
          variant="outline"
          onClick={() => navigate("/calibre/libraries")}
        >
          Back to libraries
        </Button>
      </div>

      <p className="text-sm text-muted-foreground">
        Books present in two or more registered Calibre libraries. Each row
        links to the per-book history, including versions (distinct file hashes)
        and observations.
      </p>

      {overlapQuery.isLoading ? (
        <div aria-busy="true">
          <Skeleton className="h-48 w-full" />
        </div>
      ) : overlapQuery.isError ? (
        <DataErrorState
          message="Couldn't load overlap data."
          onRetry={() => overlapQuery.refetch()}
        />
      ) : sortedRows.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border py-20 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <Users className="h-8 w-8 text-muted-foreground" />
          </div>
          <p className="text-sm text-muted-foreground">
            No books appear in more than one library yet.
          </p>
        </div>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Book ID</TableHead>
              <TableHead>Title</TableHead>
              <TableHead className="text-right">Libraries</TableHead>
              <TableHead>Present in</TableHead>
              <TableHead className="text-right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sortedRows.map((row) => {
              const book = bookMap.get(row.bookId);
              return (
                <TableRow key={row.bookId}>
                  <TableCell className="font-mono text-xs">
                    {row.bookId}
                  </TableCell>
                  <TableCell className="font-medium">
                    {book?.title ?? (
                      <span className="text-muted-foreground italic">
                        (unknown)
                      </span>
                    )}
                  </TableCell>
                  <TableCell className="text-right">
                    <Badge
                      variant="secondary"
                      aria-label={overlapCountLabel(row, book)}
                    >
                      {row.libraryCount}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1">
                      {row.libraryIds.map((libId) => {
                        const lib = libraryMap.get(libId);
                        return (
                          <Badge
                            key={libId}
                            variant="outline"
                            aria-label={overlapLibraryLabel(
                              row,
                              book,
                              libId,
                              lib,
                            )}
                          >
                            {lib?.name ?? `#${libId}`}
                          </Badge>
                        );
                      })}
                    </div>
                  </TableCell>
                  <TableCell className="text-right">
                    <Link
                      to={`/books/${row.bookId}?history=open`}
                      aria-label={overlapHistoryLabel(row, book)}
                      className={buttonVariants({
                        variant: "ghost",
                        size: "sm",
                      })}
                    >
                      View history
                      <ExternalLink className="ml-1 h-4 w-4" />
                    </Link>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </div>
  );
}

export default CalibreOverlap;
