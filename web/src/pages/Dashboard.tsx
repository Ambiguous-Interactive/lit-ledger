import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import {
  BookOpen,
  BookMarked,
  Users,
  ArrowLeftRight,
  UserCheck,
  Layers,
  Tablet,
  Library as LibraryIcon,
  HelpCircle,
  type LucideIcon,
} from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { buttonVariants } from "@/components/ui/button";
import { StatCard } from "@/components/StatCard";
import { LinkedListRow } from "@/components/LinkedListRow";
import SourceBadge from "@/components/SourceBadge";
import MediaTypeBadge from "@/components/MediaTypeBadge";
import EmptyState from "@/components/EmptyState";
import DataErrorState from "@/components/DataErrorState";
import {
  getBooks,
  getAuthors,
  getLoans,
  getContacts,
  getReadingStatusCounts,
  getBookSourceCounts,
  getMediaTypeCounts,
} from "@/lib/api";
import { useSources } from "@/lib/sources";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import {
  formatRelativeTime,
  formatDate,
  isLoanActive,
  loanTypeBadgeVariant,
} from "@/lib/format";
import type { Book, Loan, MediaType } from "@/lib/types";
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";

// Dashboard strip metadata (label + icon per MediaType). Parallel to the
// MEDIA_TYPE_META table in `web/src/components/MediaTypeBadge.tsx`, which
// owns the badge-side source of truth; `media-type-coverage.test.tsx`
// asserts the two stay in sync so adding a new type silently drops nothing.
const MEDIA_TYPE_STRIP: Record<MediaType, { label: string; icon: LucideIcon }> =
  {
    digital: { label: "Digital", icon: Tablet },
    physical: { label: "Physical", icon: BookMarked },
    both: { label: "Both", icon: LibraryIcon },
    unknown: { label: "Unknown", icon: HelpCircle },
  };

function RecentBooksSkeleton() {
  return (
    <div className="space-y-4">
      {Array.from({ length: 3 }).map((_, i) => (
        <div key={i} className="space-y-2">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  );
}

function RecentLoansSkeleton() {
  return (
    <div className="space-y-4">
      {Array.from({ length: 3 }).map((_, i) => (
        <div key={i} className="space-y-2">
          <div className="flex items-center gap-2">
            <Skeleton className="h-5 w-14 rounded-full" />
            <Skeleton className="h-4 w-24" />
          </div>
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  );
}

function BookShelfRow({ book }: { book: Book }) {
  const badges =
    book.source || book.mediaType ? (
      <>
        {book.source && <SourceBadge source={book.source} />}
        {book.mediaType && <MediaTypeBadge mediaType={book.mediaType} />}
      </>
    ) : undefined;
  return (
    <LinkedListRow
      to={`/books/${book.id}`}
      primary={book.title}
      secondary={book.subtitle}
      badges={badges}
      trailing={formatRelativeTime(book.createdAt)}
    />
  );
}

function LoanTypeBadge({ type }: { type: string }) {
  return <Badge variant={loanTypeBadgeVariant(type)}>{type}</Badge>;
}

function LoanStatusBadge({ loan }: { loan: Loan }) {
  if (isLoanActive(loan)) {
    return (
      <Badge className="border-transparent bg-green-100 text-green-800">
        Active
      </Badge>
    );
  }
  return <Badge variant="secondary">Returned</Badge>;
}

function RecentLoanRow({ loan }: { loan: Loan }) {
  const primary = (
    <div className="flex flex-wrap items-center gap-2">
      <LoanTypeBadge type={loan.type} />
      <LoanStatusBadge loan={loan} />
    </div>
  );
  const secondary = (
    <>
      Checked out {formatDate(loan.dateOut)}
      {loan.expectedReturnDate && (
        <> &middot; Due {formatDate(loan.expectedReturnDate)}</>
      )}
    </>
  );
  return (
    <LinkedListRow
      to={`/contacts/${loan.contactId}`}
      primary={primary}
      secondary={secondary}
    />
  );
}

/**
 * Wraps a reading-status count `<Badge>` in a `<Link>` so the shelf
 * header itself becomes navigable. Anchor-wrapping is the affordance;
 * underline on a pill-shaped badge reads visually wrong, so only the
 * focus-visible ring is applied here.
 */
function CountBadgeLink({
  to,
  count,
}: {
  to: string;
  count: number | null | undefined;
}) {
  if (count == null) return null;
  return (
    <Link
      to={to}
      className="ml-auto rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2"
    >
      <Badge variant="secondary">{count}</Badge>
    </Link>
  );
}

function Dashboard() {
  // Realtime invalidation: the dashboard surfaces aggregate stats
  // pulled from `books`, `loans`, and `jobs` (the active-job affordance
  // is implicit through the recent-loans / recent-books cards). The hook
  // invalidates the corresponding query keys whenever the bus emits, so
  // the page reflects changes from any other tab without polling.
  useRealtimeInvalidate(["books", "loans", "jobs"]);

  const booksCount = useQuery({
    queryKey: ["books", "count"],
    queryFn: () => getBooks({ limit: 1 }),
  });

  const authorsCount = useQuery({
    queryKey: ["authors", "count"],
    queryFn: () => getAuthors({ limit: 1 }),
  });

  const loansCount = useQuery({
    queryKey: ["loans", "count"],
    queryFn: () => getLoans({ limit: 1 }),
  });

  const contactsCount = useQuery({
    queryKey: ["contacts", "count"],
    queryFn: () => getContacts({ limit: 1 }),
  });

  const readingStatusCounts = useQuery({
    queryKey: ["readingStatus", "counts"],
    queryFn: getReadingStatusCounts,
  });

  const currentlyReading = useQuery({
    queryKey: ["books", "reading"],
    queryFn: () => getBooks({ readingStatus: "reading", limit: 5 }),
  });

  const wantToRead = useQuery({
    queryKey: ["books", "want_to_read"],
    queryFn: () => getBooks({ readingStatus: "want_to_read", limit: 5 }),
  });

  const recentBooks = useQuery({
    queryKey: ["books", "recent"],
    queryFn: () => getBooks({ limit: 5, sort: "-created" }),
  });

  const recentLoans = useQuery({
    queryKey: ["loans", "recent"],
    queryFn: () => getLoans({ limit: 5 }),
  });

  const { surfaced: surfacedSources } = useSources();
  const sourceCountsQuery = useQuery({
    queryKey: ["books", "source-counts"],
    queryFn: getBookSourceCounts,
  });
  const sourceCountMap = new Map<string, number>(
    (sourceCountsQuery.data?.data ?? []).map((row) => [row.source, row.count]),
  );
  const visibleSources = surfacedSources.filter(
    (s) => (sourceCountMap.get(s.id) ?? 0) > 0,
  );
  const showSourceStrip =
    sourceCountsQuery.isLoading ||
    sourceCountsQuery.isError ||
    visibleSources.length > 0;

  const mediaTypeCountsQuery = useQuery({
    queryKey: ["books", "media-type-counts"],
    queryFn: getMediaTypeCounts,
  });

  // Only filter zero-count media-types once data resolves; while loading
  // we still want to render all four canonical slots as skeletons so the
  // strip's layout doesn't flicker when the response lands.
  const visibleMediaTypes: readonly MediaType[] =
    mediaTypeCountsQuery.data != null
      ? CANONICAL_MEDIA_TYPES.filter(
          (mt) => (mediaTypeCountsQuery.data[mt] ?? 0) > 0,
        )
      : CANONICAL_MEDIA_TYPES;
  const showMediaTypeStrip =
    mediaTypeCountsQuery.isLoading ||
    mediaTypeCountsQuery.isError ||
    visibleMediaTypes.length > 0;

  return (
    <div className="space-y-6" data-testid="dashboard-root">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="ll-serif text-[2.375rem] font-medium leading-tight text-foreground">
            Dashboard
          </h1>
          <p className="text-muted-foreground">
            Welcome to Lit Ledger. Here&apos;s an overview of your collection.
          </p>
        </div>
        <Link
          to="/books/new"
          data-testid="dashboard-header-add-book"
          className={buttonVariants()}
        >
          Add Book
        </Link>
      </div>

      {/* Summary strip — every card is a link into the natural destination
          for that number. There is no authors index yet so Authors falls
          back to /library (see plan). */}
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <StatCard
          data-testid="stat-card-books"
          to="/library"
          title="Total Books"
          icon={BookOpen}
          count={booksCount.data?.meta.total}
          isLoading={booksCount.isLoading}
          isError={booksCount.isError}
          showWhenZero
        />
        <StatCard
          data-testid="stat-card-authors"
          to="/library"
          title="Total Authors"
          icon={Users}
          count={authorsCount.data?.meta.total}
          isLoading={authorsCount.isLoading}
          isError={authorsCount.isError}
          hideWhenZero
        />
        <StatCard
          data-testid="stat-card-loans"
          to="/loans"
          title="Active Loans"
          icon={ArrowLeftRight}
          count={loansCount.data?.meta.total}
          isLoading={loansCount.isLoading}
          isError={loansCount.isError}
          hideWhenZero
        />
        <StatCard
          data-testid="stat-card-contacts"
          to="/contacts"
          title="Contacts"
          icon={UserCheck}
          count={contactsCount.data?.meta.total}
          isLoading={contactsCount.isLoading}
          isError={contactsCount.isError}
          hideWhenZero
        />
      </div>

      {/* By Source Stat Strip --
          Each card hides when its source has zero books, so the strip stays
          clean on a fresh install. Discoverability for a zero-count source
          lives in Settings, not the Dashboard. The whole strip collapses
          when no source has any books AND the query is neither loading nor
          errored — its header without any cards reads as noise. */}
      {showSourceStrip && (
        <div data-testid="dashboard-source-strip" className="space-y-2">
          <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
            <Layers className="h-4 w-4" />
            <span>By source</span>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            {surfacedSources.map((source) => {
              const count = sourceCountMap.get(source.id) ?? 0;
              const href = `/library?source=${encodeURIComponent(source.id)}`;
              return (
                <StatCard
                  key={source.id}
                  data-testid={`stat-card-source-${source.id}`}
                  to={href}
                  title={source.displayName}
                  icon={Layers}
                  count={count}
                  isLoading={sourceCountsQuery.isLoading}
                  isError={sourceCountsQuery.isError}
                  hideWhenZero
                />
              );
            })}
          </div>
        </div>
      )}

      {/* By Media Type Stat Strip --
          Filters out zero-count categories once the data resolves so empty
          buckets stop cluttering a fresh-install Dashboard. During the
          loading window we still render the full canonical set as
          skeletons so the strip's size doesn't shift when data lands.

          Error handling: a counts-query failure collapses the entire
          strip to a single DataErrorState rather than repeating the
          same indicator inside each of the four StatCards — repeating
          reads as four independent failures. */}
      {showMediaTypeStrip && (
        <div data-testid="dashboard-media-type-strip" className="space-y-2">
          <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
            <Layers className="h-4 w-4" />
            <span>By media type</span>
          </div>
          {mediaTypeCountsQuery.isError ? (
            <Card data-testid="media-type-strip-error">
              <CardContent className="py-6">
                <DataErrorState onRetry={mediaTypeCountsQuery.refetch} />
              </CardContent>
            </Card>
          ) : (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
              {visibleMediaTypes.map((mt) => {
                const meta = MEDIA_TYPE_STRIP[mt];
                const count =
                  mediaTypeCountsQuery.data != null
                    ? mediaTypeCountsQuery.data[mt]
                    : undefined;
                const href = `/library?mediaType=${encodeURIComponent(mt)}`;
                return (
                  <StatCard
                    key={mt}
                    data-testid={`stat-card-media-type-${mt}`}
                    to={href}
                    title={meta.label}
                    icon={meta.icon}
                    count={count}
                    isLoading={mediaTypeCountsQuery.isLoading}
                    isError={false}
                    hideWhenZero
                  />
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* Reading Shelves */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Currently Reading */}
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BookOpen className="h-4 w-4 text-green-600" />
              Currently Reading
              <CountBadgeLink
                to="/library?readingStatus=reading"
                count={readingStatusCounts.data?.reading}
              />
            </CardTitle>
          </CardHeader>
          <CardContent>
            {currentlyReading.isLoading ? (
              <RecentBooksSkeleton />
            ) : currentlyReading.isError ? (
              <DataErrorState onRetry={currentlyReading.refetch} />
            ) : currentlyReading.data &&
              currentlyReading.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {currentlyReading.data.data.map((book) => (
                  <BookShelfRow key={book.id} book={book} />
                ))}
              </div>
            ) : (
              <EmptyState
                icon={BookOpen}
                title="No books currently being read"
                compact
              />
            )}
          </CardContent>
        </Card>

        {/* Want to Read */}
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BookMarked className="h-4 w-4 text-blue-600" />
              Want to Read
              <CountBadgeLink
                to="/library?readingStatus=want_to_read"
                count={readingStatusCounts.data?.want_to_read}
              />
            </CardTitle>
          </CardHeader>
          <CardContent>
            {wantToRead.isLoading ? (
              <RecentBooksSkeleton />
            ) : wantToRead.isError ? (
              <DataErrorState onRetry={wantToRead.refetch} />
            ) : wantToRead.data && wantToRead.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {wantToRead.data.data.map((book) => (
                  <BookShelfRow key={book.id} book={book} />
                ))}
              </div>
            ) : (
              <EmptyState
                icon={BookMarked}
                title="No books in your want-to-read list"
                compact
              />
            )}
          </CardContent>
        </Card>
      </div>

      {/* Recently Added Books & Recent Loans — symmetric 2-col layout. */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {/* Recently Added Books */}
        <Card>
          <CardHeader>
            <CardTitle>Recently Added</CardTitle>
          </CardHeader>
          <CardContent>
            {recentBooks.isLoading ? (
              <RecentBooksSkeleton />
            ) : recentBooks.isError ? (
              <DataErrorState onRetry={recentBooks.refetch} />
            ) : recentBooks.data && recentBooks.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {recentBooks.data.data.map((book) => (
                  <BookShelfRow key={book.id} book={book} />
                ))}
              </div>
            ) : (
              <EmptyState
                icon={BookOpen}
                title="No books yet"
                description="Add your first book to get started."
                action={{ label: "Add Book", to: "/books/new" }}
              />
            )}
          </CardContent>
        </Card>

        {/* Recent Loans — every row links to the contact who holds the
            loan; ContactDetail already surfaces per-contact loans + the
            return action. */}
        <Card>
          <CardHeader>
            <CardTitle>Recent Loans</CardTitle>
          </CardHeader>
          <CardContent>
            {recentLoans.isLoading ? (
              <RecentLoansSkeleton />
            ) : recentLoans.isError ? (
              <DataErrorState onRetry={recentLoans.refetch} />
            ) : recentLoans.data && recentLoans.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {recentLoans.data.data.map((loan) => (
                  <RecentLoanRow key={loan.id} loan={loan} />
                ))}
              </div>
            ) : (
              <EmptyState icon={ArrowLeftRight} title="No loans yet" />
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export default Dashboard;
