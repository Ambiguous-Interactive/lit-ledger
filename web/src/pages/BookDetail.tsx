import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import {
  useParams,
  Link,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import type { LibraryEPUBAsset } from "@lit-ledger/domain";
import {
  ArrowLeft,
  BookOpen,
  History,
  Pencil,
  Trash2,
  Users,
  FolderTree,
  Tag,
} from "lucide-react";

import {
  getBook,
  getBookEPUBAssets,
  getBookLoans,
  deleteBook,
  getBookRelationships,
  getAuthors,
  getCategories,
  getTags,
} from "@/lib/api";
import type { BookFormat, Edition } from "@/lib/types";
import { useAuth } from "@/lib/auth-context";
import EnrichmentPanel from "@/components/EnrichmentPanel";
import EmptyState from "@/components/EmptyState";
import SafeHtml from "@/components/SafeHtml";
import DataErrorState from "@/components/DataErrorState";
import { PageShell } from "@/components/page-shell";
import { BookCover } from "@/components/ui/book-cover";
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

import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Banner } from "@/components/ui/banner";
import SourceBadge from "@/components/SourceBadge";
import MediaTypeBadge from "@/components/MediaTypeBadge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Separator } from "@/components/ui/separator";
import { KV, KVList } from "@/components/ui/kv";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { CalibreBookHistoryDialog } from "@/components/CalibreBookHistoryDialog";
import { DownloadFormatButton } from "@/components/DownloadFormatButton";
import { PrivateEPUBUpload } from "@/components/PrivateEPUBUpload";
import { RemoveEPUBCopyDialog } from "@/components/RemoveEPUBCopyDialog";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

const legacyEditionFormats = new Set([
  "epub",
  "pdf",
  "mobi",
  "azw3",
  "cbz",
  "cbr",
  "djvu",
]);

function isEPUBEdition(edition: Edition) {
  return !edition.isPhysical && edition.format === "epub";
}

function BookDetailBackAction() {
  return (
    <Button variant="ghost" size="icon" asChild>
      <Link to="/library" aria-label="Back to Library">
        <ArrowLeft className="h-4 w-4" />
        <span className="sr-only">Back to Library</span>
      </Link>
    </Button>
  );
}

function BookDetailFallbackShell({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  return (
    <PageShell
      kind="book-detail"
      data-testid="book-detail-root"
      eyebrow="Book detail"
      title={title}
      actions={<BookDetailBackAction />}
    >
      {children}
    </PageShell>
  );
}

function BookDetailSkeleton() {
  return (
    <BookDetailFallbackShell title="Loading book">
      <div
        aria-busy="true"
        data-testid="book-detail-loading-skeleton"
        className="grid gap-6 lg:grid-cols-[280px_1fr]"
      >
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
    </BookDetailFallbackShell>
  );
}

function RelationshipLoadingRow({
  icon,
  label,
}: {
  icon: ReactNode;
  label: string;
}) {
  return (
    <div>
      <div className="mb-2 flex items-center gap-2">
        {icon}
        <p className="text-sm font-medium text-muted-foreground">{label}</p>
      </div>
      <Skeleton className="h-7 w-40" />
    </div>
  );
}

function RelationshipsLoadingState() {
  return (
    <div
      aria-busy="true"
      data-testid="book-relationships-loading"
      className="space-y-4"
    >
      <RelationshipLoadingRow
        icon={<Users className="h-4 w-4 text-muted-foreground" />}
        label="Authors"
      />
      <RelationshipLoadingRow
        icon={<FolderTree className="h-4 w-4 text-muted-foreground" />}
        label="Categories"
      />
      <RelationshipLoadingRow
        icon={<Tag className="h-4 w-4 text-muted-foreground" />}
        label="Tags"
      />
    </div>
  );
}

function BookDetail() {
  const { id } = useParams<{ id: string }>();
  const bookId = Number(id);
  const { principal, authorizationScope } = useAuth();
  const readerId = principal?.user.id;
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  // Realtime invalidation: `books` events refresh metadata, while `loans`
  // events refresh the per-book loan history through its loans-prefixed key.
  useRealtimeInvalidate(["books", "loans"]);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [epubRemoval, setEPUBRemoval] = useState<{
    bookId: number;
    scopeId: number;
    assetId: string;
    label: string;
    trigger: HTMLButtonElement;
  }>();
  const [epubRemovalResult, setEPUBRemovalResult] = useState<{
    bookId: number;
    scopeId: number;
    outcome: "removed" | "unconfirmed";
  }>();
  const [removalRouteId, setRemovalRouteId] = useState(id);
  if (removalRouteId !== id) {
    setRemovalRouteId(id);
    setEPUBRemoval(undefined);
    setEPUBRemovalResult(undefined);
  }
  const availableAsTitle = useRef<HTMLDivElement>(null);
  const removalStatus = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    removalStatus.current?.focus();
  }, [epubRemovalResult]);
  const [publicationAcknowledgment, setPublicationAcknowledgment] = useState<{
    bookId: number;
    scopeId: number;
    catalogVersion: number | undefined;
  }>();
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

  const bookQueryKey = ["books", bookId] as const;
  const bookQuery = useQuery({
    queryKey: bookQueryKey,
    queryFn: () => getBook(bookId),
    enabled: !isNaN(bookId),
  });
  const hasEPUBEdition =
    bookQuery.data?.data?.editions?.some(isEPUBEdition) ?? false;
  const canLoadPublishedEPUBs =
    hasEPUBEdition && readerId !== undefined && !!authorizationScope;
  const epubQueryKey = [
    "books",
    bookId,
    "epub-assets",
    readerId,
    authorizationScope?.id,
  ] as const;
  const publishedEPUBsQuery = useQuery({
    queryKey: epubQueryKey,
    queryFn: ({ signal }) => {
      if (!authorizationScope) throw new Error("No validated reader session");
      return getBookEPUBAssets(
        bookId,
        AbortSignal.any([signal, authorizationScope.signal]),
      );
    },
    enabled: canLoadPublishedEPUBs,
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
      <BookDetailFallbackShell title="Book not found">
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </BookDetailFallbackShell>
    );
  }

  if (bookQuery.isLoading) {
    return <BookDetailSkeleton />;
  }

  if (bookQuery.isError) {
    const showPublicationAcknowledgment =
      authorizationScope &&
      !authorizationScope.signal.aborted &&
      publicationAcknowledgment?.scopeId === authorizationScope.id &&
      publicationAcknowledgment.bookId === bookId &&
      publicationAcknowledgment.catalogVersion ===
        queryClient.getQueryState(bookQueryKey)?.dataUpdateCount;
    return (
      <BookDetailFallbackShell title="Book unavailable">
        {showPublicationAcknowledgment && (
          <p role="status">EPUB published. Retry to see the updated catalog.</p>
        )}
        <DataErrorState
          message="Couldn't load book details."
          onRetry={() => bookQuery.refetch()}
        />
      </BookDetailFallbackShell>
    );
  }

  const book = bookQuery.data?.data;
  if (!book) {
    return (
      <BookDetailFallbackShell title="Book not found">
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </BookDetailFallbackShell>
    );
  }

  const refreshBookForReview = async (signal: AbortSignal) => {
    const previous = queryClient.getQueryState(bookQueryKey);
    if (previous?.fetchStatus !== "idle") return false;
    try {
      // A transient failure here should stay in the upload dialog.
      const refreshed = await getBook(book.id, signal);
      signal.throwIfAborted();
      if (
        refreshed?.data?.id !== book.id ||
        refreshed.data.libraryId !== book.libraryId ||
        queryClient.getQueryState(bookQueryKey) !== previous
      ) {
        return false;
      }
      queryClient.setQueryData(bookQueryKey, refreshed);
      return true;
    } catch {
      signal.throwIfAborted();
      return false;
    }
  };

  const headerDescription =
    book.subtitle || book.source || book.mediaType ? (
      <div className="flex flex-wrap items-center gap-2">
        {book.subtitle && <span>{book.subtitle}</span>}
        {book.source && <SourceBadge source={book.source} />}
        {book.mediaType && <MediaTypeBadge mediaType={book.mediaType} />}
      </div>
    ) : undefined;
  const bookLibraryRole = principal?.libraryRoles[String(book.libraryId)];
  const canRemoveEPUB =
    !!authorizationScope &&
    !authorizationScope.signal.aborted &&
    !!(principal?.instanceAdmin || bookLibraryRole === "library_admin");
  const selectedEPUB =
    canRemoveEPUB &&
    epubRemoval?.bookId === bookId &&
    epubRemoval.scopeId === authorizationScope?.id
      ? epubRemoval
      : undefined;
  const showEPUBRemovalStatus =
    epubRemovalResult?.bookId === bookId &&
    epubRemovalResult.scopeId === authorizationScope?.id &&
    !authorizationScope.signal.aborted;
  const refreshEPUBCopies = () =>
    queryClient.invalidateQueries({ queryKey: epubQueryKey, exact: true });
  const reportEPUBRemoval = (outcome: "removed" | "unconfirmed") => {
    if (!authorizationScope || authorizationScope.signal.aborted) return;
    setEPUBRemoval(undefined);
    setEPUBRemovalResult({ bookId, scopeId: authorizationScope.id, outcome });
    void refreshEPUBCopies();
  };
  const canStageEPUB =
    Number.isSafeInteger(book.libraryId) &&
    book.libraryId > 0 &&
    (principal?.instanceAdmin ||
      bookLibraryRole === "library_admin" ||
      bookLibraryRole === "contributor");
  const showRelationshipsCard =
    relationshipsQuery.isLoading ||
    relationshipsQuery.isError ||
    !!relationshipsQuery.data;
  const authorsById = new Map(
    authorsQuery.data?.data.map((author) => [author.id, author.name]),
  );
  const linkedAuthors = relationshipsQuery.data?.authors ?? [];
  const catalogAuthors = linkedAuthors.flatMap(({ authorId }) => {
    const name = authorsById.get(authorId);
    return name ? [name] : [];
  });
  const epubCopiesByEdition = new Map<number, LibraryEPUBAsset[]>();
  if (canLoadPublishedEPUBs && publishedEPUBsQuery.isSuccess) {
    for (const asset of publishedEPUBsQuery.data.data) {
      const copies = epubCopiesByEdition.get(asset.editionId);
      if (copies) copies.push(asset);
      else epubCopiesByEdition.set(asset.editionId, [asset]);
    }
  }
  const epubCopyNumbers = new Map<string, number>();
  for (const edition of book.editions ?? []) {
    if (!isEPUBEdition(edition)) continue;
    for (const asset of epubCopiesByEdition.get(edition.id) ?? []) {
      epubCopyNumbers.set(asset.id, epubCopyNumbers.size + 1);
    }
  }

  return (
    <PageShell
      kind="book-detail"
      data-testid="book-detail-root"
      eyebrow="Book detail"
      title={book.title}
      description={headerDescription}
      actions={
        <>
          <BookDetailBackAction />
          {canStageEPUB && principal && authorizationScope && (
            <PrivateEPUBUpload
              key={`${authorizationScope.id}:${book.libraryId}:${book.id}`}
              book={{
                id: book.id,
                title: book.title,
                authors: catalogAuthors,
                authorsIncomplete:
                  !relationshipsQuery.isSuccess ||
                  catalogAuthors.length !== linkedAuthors.length,
                editions: (book.editions ?? []).filter(isEPUBEdition),
              }}
              libraryId={book.libraryId}
              userId={principal.user.id}
              authorizationSignal={authorizationScope.signal}
              onRefreshBook={refreshBookForReview}
              onPublished={() => {
                setPublicationAcknowledgment({
                  bookId,
                  scopeId: authorizationScope.id,
                  catalogVersion:
                    queryClient.getQueryState(bookQueryKey)?.dataUpdateCount,
                });
                void queryClient.invalidateQueries({ queryKey: ["books"] });
              }}
            />
          )}
          {(book.source === "calibre" ||
            book.editions?.some(
              (edition) => edition.sourceId === "calibre",
            )) && (
            <Button
              variant="outline"
              onClick={() => setHistoryOpen(true)}
              data-testid="book-calibre-history-trigger"
            >
              <History className="h-4 w-4" />
              Calibre history
            </Button>
          )}
          <Button variant="outline" asChild>
            <Link to={`/books/${book.id}/edit`}>
              <Pencil className="h-4 w-4" />
              Edit
            </Link>
          </Button>
          <Button
            variant="destructive"
            onClick={() => setDeleteDialogOpen(true)}
          >
            <Trash2 className="h-4 w-4" />
            Delete
          </Button>
        </>
      }
    >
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
            <KVList
              className="grid gap-4 sm:grid-cols-2"
              data-testid="book-detail-kv-list"
            >
              <KV label="Title" value={book.title} />
              {book.subtitle && <KV label="Subtitle" value={book.subtitle} />}
              {book.language && (
                <KV
                  label="Language"
                  value={<Badge variant="secondary">{book.language}</Badge>}
                />
              )}
              {book.pageCount != null && (
                <KV label="Page Count" value={book.pageCount} mono />
              )}
              {book.publicationDate && (
                <KV
                  label="Publication Date"
                  value={formatDate(book.publicationDate)}
                />
              )}
              <KV label="Added" value={formatRelativeTime(book.createdAt)} />
              <KV label="Updated" value={formatRelativeTime(book.updatedAt)} />
            </KVList>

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
      {showRelationshipsCard && (
        <Card>
          <CardHeader>
            <CardTitle>Authors, Categories & Tags</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            {relationshipsQuery.isLoading && !relationshipsQuery.data ? (
              <RelationshipsLoadingState />
            ) : relationshipsQuery.data ? (
              <>
                {/* Authors */}
                <div>
                  <div className="mb-2 flex items-center gap-2">
                    <Users className="h-4 w-4 text-muted-foreground" />
                    <p className="text-sm font-medium text-muted-foreground">
                      Authors
                    </p>
                  </div>
                  {relationshipsQuery.data.authors.length > 0 ? (
                    <ul
                      role="list"
                      aria-label="Linked authors"
                      className="flex flex-wrap gap-2"
                    >
                      {relationshipsQuery.data.authors.map((ba) => {
                        return (
                          <li key={ba.authorId}>
                            <Badge variant="secondary">
                              {authorsById.get(ba.authorId) ??
                                `Author #${ba.authorId}`}
                            </Badge>
                          </li>
                        );
                      })}
                    </ul>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      No authors linked.
                    </p>
                  )}
                </div>

                {/* Categories */}
                <div>
                  <div className="mb-2 flex items-center gap-2">
                    <FolderTree className="h-4 w-4 text-muted-foreground" />
                    <p className="text-sm font-medium text-muted-foreground">
                      Categories
                    </p>
                  </div>
                  {relationshipsQuery.data.categoryIds.length > 0 ? (
                    <ul
                      role="list"
                      aria-label="Linked categories"
                      className="flex flex-wrap gap-2"
                    >
                      {relationshipsQuery.data.categoryIds.map((catId) => {
                        const category = (
                          categoriesQuery.data?.data ?? []
                        ).find((c) => c.id === catId);
                        return (
                          <li key={catId}>
                            <Badge variant="secondary">
                              {category?.name ?? `Category #${catId}`}
                            </Badge>
                          </li>
                        );
                      })}
                    </ul>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      No categories linked.
                    </p>
                  )}
                </div>

                {/* Tags */}
                <div>
                  <div className="mb-2 flex items-center gap-2">
                    <Tag className="h-4 w-4 text-muted-foreground" />
                    <p className="text-sm font-medium text-muted-foreground">
                      Tags
                    </p>
                  </div>
                  {relationshipsQuery.data.tagIds.length > 0 ? (
                    <ul
                      role="list"
                      aria-label="Linked tags"
                      className="flex flex-wrap gap-2"
                    >
                      {relationshipsQuery.data.tagIds.map((tagId) => {
                        const tag = (tagsQuery.data?.data ?? []).find(
                          (t) => t.id === tagId,
                        );
                        return (
                          <li key={tagId}>
                            <Badge variant="secondary" className="gap-1">
                              {tag?.color && (
                                <span
                                  className="inline-block h-2 w-2 rounded-full"
                                  style={{ backgroundColor: tag.color }}
                                />
                              )}
                              {tag?.name ?? `Tag #${tagId}`}
                            </Badge>
                          </li>
                        );
                      })}
                    </ul>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      No tags linked.
                    </p>
                  )}
                </div>
              </>
            ) : relationshipsQuery.isError ? (
              <DataErrorState
                message="Couldn't load authors, categories, and tags."
                onRetry={() => relationshipsQuery.refetch()}
                compact
              />
            ) : null}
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

          Reviewed local EPUBs use their own attachment ID. Connector files
          continue through the existing book format download. */}
      {book.editions && book.editions.length > 0 && (
        <Card data-testid="available-as-strip">
          <CardHeader>
            <CardTitle ref={availableAsTitle} tabIndex={-1}>
              Available as
            </CardTitle>
          </CardHeader>
          <CardContent>
            {showEPUBRemovalStatus && (
              <p
                ref={removalStatus}
                tabIndex={-1}
                role="status"
                className="mb-2 text-sm"
              >
                {epubRemovalResult.outcome === "removed"
                  ? "EPUB copy removed."
                  : "Removal outcome is unconfirmed. Check the EPUB list."}
              </p>
            )}
            {selectedEPUB && authorizationScope && (
              <RemoveEPUBCopyDialog
                assetId={selectedEPUB.assetId}
                label={selectedEPUB.label}
                authorizationSignal={authorizationScope.signal}
                onCancel={() => {
                  setEPUBRemoval(undefined);
                  if (selectedEPUB.trigger.isConnected)
                    selectedEPUB.trigger.focus();
                  else availableAsTitle.current?.focus();
                }}
                onStoppedWaiting={() => reportEPUBRemoval("unconfirmed")}
                onRemoved={() => {
                  void queryClient.cancelQueries({
                    queryKey: epubQueryKey,
                    exact: true,
                  });
                  queryClient.setQueryData(
                    epubQueryKey,
                    (current: typeof publishedEPUBsQuery.data) => {
                      if (!current) return current;
                      const data = current.data.filter(
                        (asset) => asset.id !== selectedEPUB.assetId,
                      );
                      return {
                        data,
                        meta: {
                          total: data.length,
                          limit: data.length,
                          offset: 0,
                        },
                      };
                    },
                  );
                  reportEPUBRemoval("removed");
                }}
                onUnavailable={() => void refreshEPUBCopies()}
              />
            )}
            <ul
              role="list"
              aria-label="Available editions"
              className="divide-y divide-border"
            >
              {book.editions.map((ed: Edition) => {
                const unambiguousSources = new Set(["calibre", "librarything"]);
                const sourceImpliesMediaType = ed.sourceId
                  ? unambiguousSources.has(ed.sourceId)
                  : false;
                const showFormatBadge = !!ed.format && ed.format !== "other";
                const showMediaPill = !sourceImpliesMediaType;
                const canDownloadLegacy =
                  !ed.isPhysical &&
                  !!ed.format &&
                  legacyEditionFormats.has(ed.format) &&
                  (ed.format !== "epub" || ed.sourceId === "calibre") &&
                  (ed.sourceId !== "calibre" ||
                    book.calibreDownloadFormats == null ||
                    book.calibreDownloadFormats.includes(ed.format));
                const epubCopies = isEPUBEdition(ed)
                  ? epubCopiesByEdition.get(ed.id)
                  : undefined;
                return (
                  <li
                    key={ed.id}
                    className="py-2"
                    data-testid={`edition-row-${ed.id}`}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div className="flex flex-wrap items-center gap-3">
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
                      {canDownloadLegacy && ed.format && (
                        <DownloadFormatButton
                          bookId={book.id}
                          format={ed.format}
                          bookTitle={book.title}
                        />
                      )}
                    </div>
                    {epubCopies && authorizationScope && (
                      <ul
                        role="list"
                        aria-label="Uploaded EPUB copies"
                        className="mt-2 space-y-2"
                      >
                        {epubCopies.map((asset) => {
                          const copyNumber =
                            epubCopyNumbers.size > 1
                              ? epubCopyNumbers.get(asset.id)
                              : undefined;
                          const copySuffix = copyNumber
                            ? ` copy ${copyNumber}`
                            : "";
                          const label = `Uploaded EPUB${copySuffix}`;
                          return (
                            <li
                              key={`${authorizationScope.id}:${asset.id}`}
                              className="flex flex-wrap items-center justify-between gap-2"
                            >
                              <div className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
                                <span>{label}</span>
                                <span>{formatBytes(asset.sizeBytes)}</span>
                                <time dateTime={asset.publishedAt}>
                                  {formatDate(asset.publishedAt)}
                                </time>
                              </div>
                              <div className="flex flex-wrap items-center gap-2">
                                <DownloadFormatButton
                                  assetId={asset.id}
                                  authorizationSignal={
                                    authorizationScope.signal
                                  }
                                  bookTitle={book.title}
                                  copyNumber={copyNumber}
                                />
                                {canRemoveEPUB && (
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    aria-label={`Remove uploaded EPUB${copySuffix}`}
                                    onClick={(event) => {
                                      setEPUBRemovalResult(undefined);
                                      setEPUBRemoval({
                                        bookId,
                                        scopeId: authorizationScope.id,
                                        assetId: asset.id,
                                        label,
                                        trigger: event.currentTarget,
                                      });
                                    }}
                                  >
                                    Remove
                                  </Button>
                                )}
                              </div>
                            </li>
                          );
                        })}
                      </ul>
                    )}
                  </li>
                );
              })}
            </ul>
            {canLoadPublishedEPUBs && publishedEPUBsQuery.isLoading && (
              <p role="status" className="mt-2 text-sm text-muted-foreground">
                Loading uploaded EPUBs…
              </p>
            )}
            {canLoadPublishedEPUBs && publishedEPUBsQuery.isError && (
              <DataErrorState
                message="Couldn't load uploaded EPUBs."
                onRetry={() => publishedEPUBsQuery.refetch()}
                compact
              />
            )}
          </CardContent>
        </Card>
      )}

      {/* Editions & Copies — rendered from book.formats (Wave 4 Slice E).
          Empty list preserves the legacy "No editions yet" affordance so
          users of installs without Calibre formats see the same copy. */}
      {(!!book.formats?.length || !hasEPUBEdition) && (
        <Card>
          <CardHeader>
            <CardTitle>Editions & Copies</CardTitle>
          </CardHeader>
          <CardContent>
            {book.formats && book.formats.length > 0 ? (
              <ul
                role="list"
                aria-label="Edition copies"
                className="divide-y divide-border"
              >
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
                    <DownloadFormatButton
                      bookId={book.id}
                      format={fmt.format}
                      bookTitle={book.title}
                    />
                  </li>
                ))}
              </ul>
            ) : (
              <EmptyState icon={BookOpen} title="No editions yet." compact />
            )}
          </CardContent>
        </Card>
      )}

      <Card data-testid="book-loan-history">
        <CardHeader>
          <div className="flex items-center justify-between">
            <CardTitle>Loan History</CardTitle>
            <Button variant="link" size="sm" asChild>
              <Link to="/loans">View all loans</Link>
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {bookLoansQuery.isLoading ? (
            <div
              role="status"
              aria-label="Loading loan history"
              aria-busy="true"
              data-testid="book-loan-history-loading"
              className="space-y-3"
            >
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
            <EmptyState
              icon={History}
              title="No loan history available for this book yet."
              compact
            />
          ) : (
            <ul
              role="list"
              aria-label="Loan history"
              className="divide-y divide-border"
            >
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
            <Banner
              tone="error"
              title="Failed to delete book. Please try again."
            />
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
    </PageShell>
  );
}

export default BookDetail;
