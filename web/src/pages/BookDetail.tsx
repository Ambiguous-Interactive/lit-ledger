import { useState } from "react";
import {
  useParams,
  Link,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  Download,
  History,
  Pencil,
  Trash2,
  Users,
  FolderTree,
  Tag,
} from "lucide-react";

import {
  getBook,
  getBookLoans,
  deleteBook,
  getBookRelationships,
  getAuthors,
  getCategories,
  getTags,
} from "@/lib/api";
import type { BookFormat, Edition } from "@/lib/types";
import BookCover from "@/components/BookCover";
import EnrichmentPanel from "@/components/EnrichmentPanel";
import SafeHtml from "@/components/SafeHtml";
import DataErrorState from "@/components/DataErrorState";
import {
  formatDate,
  formatRelativeTime,
  isLoanActive,
  loanTypeBadgeVariant,
} from "@/lib/format";

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024)
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

import { Button, buttonVariants } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import SourceBadge from "@/components/SourceBadge";
import MediaTypeBadge from "@/components/MediaTypeBadge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Separator } from "@/components/ui/separator";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { CalibreBookHistoryDialog } from "@/components/CalibreBookHistoryDialog";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

function BookDetailSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Skeleton className="h-9 w-9" />
        <Skeleton className="h-8 w-64" />
      </div>
      <div className="grid gap-6 lg:grid-cols-[280px_1fr]">
        <Skeleton className="h-72 rounded-lg" />
        <Card>
          <CardHeader>
            <Skeleton className="h-6 w-32" />
          </CardHeader>
          <CardContent className="space-y-3">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-3/4" />
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="h-4 w-2/3" />
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

function BookDetail() {
  const { id } = useParams<{ id: string }>();
  const bookId = Number(id);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  // Realtime invalidation: `books` events refresh metadata, while `loans`
  // events refresh the per-book loan history through its loans-prefixed key.
  useRealtimeInvalidate(["books", "loans"]);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  // `?history=open` is produced by the Phase 3 redirect from the retired
  // `/calibre/books/:bookId/history` route so old bookmarks still surface
  // the history view in-page. The dialog's open state is kept in local
  // state (seeded from the URL on first render) so user-toggled opens
  // from the in-page button don't need a URL write; closing from either
  // entry point removes the `history` param so the URL reflects reality.
  const [searchParams, setSearchParams] = useSearchParams();
  const historyParamOnMount = searchParams.get("history") === "open";
  const [historyOpen, setHistoryOpen] = useState(historyParamOnMount);
  const handleHistoryOpenChange = (nextOpen: boolean) => {
    setHistoryOpen(nextOpen);
    if (!nextOpen && searchParams.get("history") === "open") {
      const next = new URLSearchParams(searchParams);
      next.delete("history");
      setSearchParams(next, { replace: true });
    }
  };

  const bookQuery = useQuery({
    queryKey: ["books", bookId],
    queryFn: () => getBook(bookId),
    enabled: !isNaN(bookId),
  });

  const deleteMutation = useMutation({
    mutationFn: () => deleteBook(bookId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["books"] });
      void navigate("/library");
    },
  });

  const relationshipsQuery = useQuery({
    queryKey: ["books", bookId, "relationships"],
    queryFn: () => getBookRelationships(bookId),
    enabled: !isNaN(bookId),
  });

  const bookLoansQuery = useQuery({
    queryKey: ["loans", "book", bookId],
    queryFn: () => getBookLoans(bookId),
    enabled: !isNaN(bookId) && !!bookQuery.data?.data,
  });

  const authorsQuery = useQuery({
    queryKey: ["authors"],
    queryFn: () => getAuthors({ limit: 1000 }),
    enabled:
      !isNaN(bookId) && (relationshipsQuery.data?.authors.length ?? 0) > 0,
  });

  const categoriesQuery = useQuery({
    queryKey: ["categories"],
    queryFn: () => getCategories(),
    enabled:
      !isNaN(bookId) && (relationshipsQuery.data?.categoryIds.length ?? 0) > 0,
  });

  const tagsQuery = useQuery({
    queryKey: ["tags"],
    queryFn: () => getTags(),
    enabled:
      !isNaN(bookId) && (relationshipsQuery.data?.tagIds.length ?? 0) > 0,
  });

  if (isNaN(bookId)) {
    return (
      <div className="space-y-4">
        <Link
          to="/library"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </div>
    );
  }

  if (bookQuery.isLoading) {
    return <BookDetailSkeleton />;
  }

  if (bookQuery.isError) {
    return (
      <div className="space-y-4">
        <Link
          to="/library"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <DataErrorState
          message="Couldn't load book details."
          onRetry={() => bookQuery.refetch()}
        />
      </div>
    );
  }

  const book = bookQuery.data?.data;
  if (!book) {
    return (
      <div className="space-y-4">
        <Link
          to="/library"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3">
          <Link
            to="/library"
            className={buttonVariants({ variant: "ghost", size: "icon" })}
            aria-label="Back to Library"
          >
            <ArrowLeft className="h-4 w-4" />
            <span className="sr-only">Back to Library</span>
          </Link>
          <h1 className="text-3xl font-bold text-foreground">{book.title}</h1>
          {book.source && <SourceBadge source={book.source} />}
          {book.mediaType && <MediaTypeBadge mediaType={book.mediaType} />}
        </div>

        <div className="flex items-center gap-2">
          {book.source === "calibre" && (
            <Button
              variant="outline"
              onClick={() => setHistoryOpen(true)}
              data-testid="book-calibre-history-trigger"
            >
              <History className="h-4 w-4" />
              Calibre history
            </Button>
          )}
          <Link
            to={`/books/${book.id}/edit`}
            className={buttonVariants({ variant: "outline" })}
          >
            <Pencil className="h-4 w-4" />
            Edit
          </Link>
          <Button
            variant="destructive"
            onClick={() => setDeleteDialogOpen(true)}
          >
            <Trash2 className="h-4 w-4" />
            Delete
          </Button>
        </div>
      </div>

      {/* Main content */}
      <div className="grid gap-6 lg:grid-cols-[280px_1fr]">
        {/* Cover routes uniformly through /api/books/{id}/cover — the
            backend owns scheme validation, traversal defence, and the
            symlink-escape guard. Rendering book.coverImageUrl directly
            from a source-supplied field would re-open SSRF. See
            BookCover.tsx and the book-cover handler in internal/api. */}
        <BookCover
          book={book}
          alt={book.subtitle ? `${book.title}: ${book.subtitle}` : book.title}
          size="detail"
        />

        {/* Metadata card */}
        <Card>
          <CardHeader>
            <CardTitle>Book Details</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Title
                </p>
                <p className="text-sm">{book.title}</p>
              </div>
              {book.subtitle && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">
                    Subtitle
                  </p>
                  <p className="text-sm">{book.subtitle}</p>
                </div>
              )}
              {book.language && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">
                    Language
                  </p>
                  <Badge variant="secondary">{book.language}</Badge>
                </div>
              )}
              {book.pageCount != null && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">
                    Page Count
                  </p>
                  <p className="text-sm">{book.pageCount}</p>
                </div>
              )}
              {book.publicationDate && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">
                    Publication Date
                  </p>
                  <p className="text-sm">{formatDate(book.publicationDate)}</p>
                </div>
              )}
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Added
                </p>
                <p className="text-sm">{formatRelativeTime(book.createdAt)}</p>
              </div>
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Updated
                </p>
                <p className="text-sm">{formatRelativeTime(book.updatedAt)}</p>
              </div>
            </div>

            <Separator />
            <div>
              <p className="text-sm font-medium text-muted-foreground">
                Description
              </p>
              <div className="mt-1 text-sm">
                <SafeHtml
                  html={book.description || ""}
                  fallback="No description available"
                />
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Authors, Categories & Tags */}
      {relationshipsQuery.data && (
        <Card>
          <CardHeader>
            <CardTitle>Authors, Categories & Tags</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            {/* Authors */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <Users className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">
                  Authors
                </p>
              </div>
              {relationshipsQuery.data.authors.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.authors.map((ba) => {
                    const author = (authorsQuery.data?.data ?? []).find(
                      (a) => a.id === ba.authorId,
                    );
                    return (
                      <Badge key={ba.authorId} variant="secondary">
                        {author?.name ?? `Author #${ba.authorId}`}
                      </Badge>
                    );
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">
                  No authors linked.
                </p>
              )}
            </div>

            {/* Categories */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <FolderTree className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">
                  Categories
                </p>
              </div>
              {relationshipsQuery.data.categoryIds.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.categoryIds.map((catId) => {
                    const category = (categoriesQuery.data?.data ?? []).find(
                      (c) => c.id === catId,
                    );
                    return (
                      <Badge key={catId} variant="secondary">
                        {category?.name ?? `Category #${catId}`}
                      </Badge>
                    );
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">
                  No categories linked.
                </p>
              )}
            </div>

            {/* Tags */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <Tag className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">
                  Tags
                </p>
              </div>
              {relationshipsQuery.data.tagIds.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.tagIds.map((tagId) => {
                    const tag = (tagsQuery.data?.data ?? []).find(
                      (t) => t.id === tagId,
                    );
                    return (
                      <Badge key={tagId} variant="secondary" className="gap-1">
                        {tag?.color && (
                          <span
                            className="inline-block h-2 w-2 rounded-full"
                            style={{ backgroundColor: tag.color }}
                          />
                        )}
                        {tag?.name ?? `Tag #${tagId}`}
                      </Badge>
                    );
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">No tags linked.</p>
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {/* Metadata Enrichment */}
      <EnrichmentPanel bookId={bookId} book={book} />

      {/* Available as — PR-4 cross-source edition strip. Renders one row
          per (source, format) pair, combining digital + physical editions
          on a single card. Hidden entirely when the book has no editions
          (pre-migration-021 rows that have not been re-synced).

          Redundancy rules (M-3): three signals carry two bits of
          information (source, physical/digital). We compress them:
            - format badge is hidden when format==='other' (carries no
              user-facing content).
            - physical/digital pill is hidden when the SourceBadge
              already conveys it — calibre is always digital, the
              current LibraryThing ingest is always physical. Future
              "ambiguous" sources (manual, csv) still show the pill
              because their media type really is row-dependent.

          Download rules (M-4): the /formats/:format/download endpoint
          only has a row for formats that come from book_formats. The
          'other' catch-all edition has no matching row and would 404.
          Restrict the Download button to the known-downloadable whitelist. */}
      {book.editions && book.editions.length > 0 && (
        <Card data-testid="available-as-strip">
          <CardHeader>
            <CardTitle>Available as</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="divide-y divide-border">
              {book.editions.map((ed: Edition) => {
                const unambiguousSources = new Set(["calibre", "librarything"]);
                const sourceImpliesMediaType = ed.sourceId
                  ? unambiguousSources.has(ed.sourceId)
                  : false;
                const showFormatBadge = !!ed.format && ed.format !== "other";
                const showMediaPill = !sourceImpliesMediaType;
                const downloadable = new Set([
                  "epub",
                  "pdf",
                  "mobi",
                  "azw3",
                  "cbz",
                  "cbr",
                  "djvu",
                ]);
                const canDownload =
                  !ed.isPhysical && !!ed.format && downloadable.has(ed.format);
                return (
                  <li
                    key={ed.id}
                    className="flex items-center justify-between gap-4 py-2"
                    data-testid={`edition-row-${ed.id}`}
                  >
                    <div className="flex items-center gap-3">
                      {showFormatBadge && (
                        <Badge variant="secondary" className="uppercase">
                          {ed.format}
                        </Badge>
                      )}
                      {ed.sourceId && <SourceBadge source={ed.sourceId} />}
                      {showMediaPill && (
                        <Badge
                          variant={ed.isPhysical ? "outline" : "default"}
                          data-testid={`edition-media-${ed.isPhysical ? "physical" : "digital"}`}
                        >
                          {ed.isPhysical ? "physical" : "digital"}
                        </Badge>
                      )}
                    </div>
                    {canDownload && (
                      <a
                        href={`/api/books/${book.id}/formats/${ed.format}/download`}
                        className={buttonVariants({
                          variant: "outline",
                          size: "sm",
                        })}
                        download
                      >
                        <Download className="h-4 w-4" />
                        Download
                      </a>
                    )}
                  </li>
                );
              })}
            </ul>
          </CardContent>
        </Card>
      )}

      {/* Editions & Copies — rendered from book.formats (Wave 4 Slice E).
          Empty list preserves the legacy "No editions yet" affordance so
          users of installs without Calibre formats see the same copy. */}
      <Card>
        <CardHeader>
          <CardTitle>Editions & Copies</CardTitle>
        </CardHeader>
        <CardContent>
          {book.formats && book.formats.length > 0 ? (
            <ul className="divide-y divide-border">
              {book.formats.map((fmt: BookFormat) => (
                <li
                  key={fmt.id}
                  className="flex items-center justify-between gap-4 py-2"
                >
                  <div className="flex items-center gap-3">
                    <Badge variant="secondary" className="uppercase">
                      {fmt.format}
                    </Badge>
                    {fmt.sizeBytes ? (
                      <span className="text-sm text-muted-foreground">
                        {formatBytes(fmt.sizeBytes)}
                      </span>
                    ) : null}
                  </div>
                  <a
                    href={`/api/books/${book.id}/formats/${fmt.format}/download`}
                    className={buttonVariants({
                      variant: "outline",
                      size: "sm",
                    })}
                    download
                  >
                    <Download className="h-4 w-4" />
                    Download
                  </a>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-sm text-muted-foreground">No editions yet.</p>
          )}
        </CardContent>
      </Card>

      <Card data-testid="book-loan-history">
        <CardHeader>
          <div className="flex items-center justify-between">
            <CardTitle>Loan History</CardTitle>
            <Link
              to="/loans"
              className={buttonVariants({ variant: "link", size: "sm" })}
            >
              View all loans
            </Link>
          </div>
        </CardHeader>
        <CardContent>
          {bookLoansQuery.isLoading ? (
            <div className="space-y-3">
              {Array.from({ length: 2 }).map((_, i) => (
                <Skeleton key={i} className="h-10 w-full" />
              ))}
            </div>
          ) : bookLoansQuery.isError ? (
            <DataErrorState
              message="Couldn't load loan history."
              onRetry={() => bookLoansQuery.refetch()}
              compact
            />
          ) : (bookLoansQuery.data?.data ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No loan history available for this book yet.
            </p>
          ) : (
            <ul className="divide-y divide-border">
              {(bookLoansQuery.data?.data ?? []).map((loan) => {
                const active = isLoanActive(loan);
                return (
                  <li
                    key={loan.id}
                    className="flex flex-wrap items-center gap-3 py-2 text-sm"
                  >
                    <Badge variant={loanTypeBadgeVariant(loan.type)}>
                      {loan.type}
                    </Badge>
                    <Link
                      to={`/contacts/${loan.contactId}`}
                      className="font-medium text-primary underline-offset-2 hover:underline"
                    >
                      Contact #{loan.contactId}
                    </Link>
                    <span className="text-muted-foreground">
                      Checked out {formatDate(loan.dateOut)}
                    </span>
                    <Badge
                      variant={active ? "outline" : "secondary"}
                      className={
                        active
                          ? "border-transparent bg-success-bg text-foreground"
                          : undefined
                      }
                    >
                      {active ? "Active" : "Returned"}
                    </Badge>
                  </li>
                );
              })}
            </ul>
          )}
        </CardContent>
      </Card>

      <CalibreBookHistoryDialog
        bookId={book.id}
        open={historyOpen}
        onOpenChange={handleHistoryOpenChange}
      />

      {/* Delete confirmation dialog */}
      <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Book</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete &ldquo;{book.title}&rdquo;? This
              action cannot be undone.
            </DialogDescription>
          </DialogHeader>
          {deleteMutation.isError && (
            <p className="text-sm text-destructive">
              Failed to delete book. Please try again.
            </p>
          )}
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteDialogOpen(false)}
              disabled={deleteMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => deleteMutation.mutate()}
              disabled={deleteMutation.isPending}
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

export default BookDetail;
