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
import SourceBadge from "@/components/SourceBadge";
import MediaTypeBadge from "@/components/MediaTypeBadge";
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
import {
  formatRelativeTime,
  formatDate,
  isLoanActive,
  loanTypeBadgeVariant,
} from "@/lib/format";
import type { Book, Loan, MediaType } from "@/lib/types";
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";

// Media-type Dashboard strip metadata. Kept tight to this file because
// Dashboard is the only place that renders the full strip; the badge
// component owns its own icon table, and the coverage test asserts the
// two stay in sync.
const MEDIA_TYPE_STRIP: Record<MediaType, { label: string; icon: LucideIcon }> =
  {
    digital: { label: "Digital", icon: Tablet },
    physical: { label: "Physical", icon: BookMarked },
    both: { label: "Both", icon: LibraryIcon },
    unknown: { label: "Unknown", icon: HelpCircle },
  };

interface StatCardProps {
  title: string;
  icon: LucideIcon;
  count: number | undefined;
  isLoading: boolean;
  isError: boolean;
}

function StatCard({
  title,
  icon: Icon,
  count,
  isLoading,
  isError,
}: StatCardProps) {
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
        <CardTitle className="text-sm font-medium">{title}</CardTitle>
        <Icon className="h-4 w-4 text-muted-foreground" />
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-8 w-16" />
        ) : isError ? (
          <p className="text-sm text-destructive">Failed to load</p>
        ) : (
          <div className="text-3xl font-bold">{count ?? 0}</div>
        )}
        <p className="text-sm text-muted-foreground">{title}</p>
      </CardContent>
    </Card>
  );
}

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

function RecentBookRow({ book }: { book: Book }) {
  return (
    <Link to={`/books/${book.id}`} className="block">
      <div className="flex items-start justify-between gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium leading-snug">{book.title}</p>
          {book.subtitle && (
            <p className="truncate text-sm text-muted-foreground">
              {book.subtitle}
            </p>
          )}
          {/* Badge cluster: SourceBadge + MediaTypeBadge render
              side-by-side here and in the Currently-Reading / Want-to-Read
              shelves below. The MediaTypeBadge is omitted on pre-PR-3
              payloads (book.mediaType undefined) so a stale client that
              hasn't reloaded after the upgrade doesn't crash. */}
          {(book.source || book.mediaType) && (
            <div className="mt-1 flex flex-wrap items-center gap-1">
              {book.source && <SourceBadge source={book.source} />}
              {book.mediaType && <MediaTypeBadge mediaType={book.mediaType} />}
            </div>
          )}
        </div>
        <span className="shrink-0 text-xs text-muted-foreground">
          {formatRelativeTime(book.createdAt)}
        </span>
      </div>
    </Link>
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
  return (
    <div className="flex items-start justify-between gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <LoanTypeBadge type={loan.type} />
          <LoanStatusBadge loan={loan} />
        </div>
        <p className="mt-1 text-sm text-muted-foreground">
          Checked out {formatDate(loan.dateOut)}
          {loan.expectedReturnDate && (
            <> &middot; Due {formatDate(loan.expectedReturnDate)}</>
          )}
        </p>
      </div>
    </div>
  );
}

function Dashboard() {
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

  const mediaTypeCountsQuery = useQuery({
    queryKey: ["books", "media-type-counts"],
    queryFn: getMediaTypeCounts,
  });

  return (
    <div className="space-y-6" data-testid="dashboard-root">
      <div>
        <h1 className="text-3xl font-bold text-foreground">Dashboard</h1>
        <p className="text-muted-foreground">
          Welcome to Lit Ledger. Here&apos;s an overview of your collection.
        </p>
      </div>

      {/* Stats Cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard
          title="Total Books"
          icon={BookOpen}
          count={booksCount.data?.meta.total}
          isLoading={booksCount.isLoading}
          isError={booksCount.isError}
        />
        <StatCard
          title="Total Authors"
          icon={Users}
          count={authorsCount.data?.meta.total}
          isLoading={authorsCount.isLoading}
          isError={authorsCount.isError}
        />
        <StatCard
          title="Active Loans"
          icon={ArrowLeftRight}
          count={loansCount.data?.meta.total}
          isLoading={loansCount.isLoading}
          isError={loansCount.isError}
        />
        <StatCard
          title="Contacts"
          icon={UserCheck}
          count={contactsCount.data?.meta.total}
          isLoading={contactsCount.isLoading}
          isError={contactsCount.isError}
        />
      </div>

      {/* By Source Stat Strip --
          One card per surfaced registry entry. Counts come from
          /api/books/source-counts, which always returns an entry for every
          registered source (so zero-count states render as `0`). When the
          registry is still loading we skip rendering entirely rather than
          flashing an empty strip. */}
      {surfacedSources.length > 0 && (
        <div data-testid="dashboard-source-strip" className="space-y-2">
          <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
            <Layers className="h-4 w-4" />
            <span>By source</span>
          </div>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {surfacedSources.map((source) => {
              const count = sourceCountMap.get(source.id) ?? 0;
              const href = `/library?source=${encodeURIComponent(source.id)}`;
              return (
                <Link
                  key={source.id}
                  to={href}
                  data-testid={`source-stat-${source.id}`}
                  data-source={source.id}
                  className="block focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                >
                  <StatCard
                    title={source.displayName}
                    icon={Layers}
                    count={count}
                    isLoading={sourceCountsQuery.isLoading}
                    isError={sourceCountsQuery.isError}
                  />
                </Link>
              );
            })}
          </div>
        </div>
      )}

      {/* By Media Type Stat Strip --
          One card per canonical MediaType value, zero-baselined by the
          backend so the layout is stable even on a fresh install. Each
          card click-throughs into /library with the corresponding
          ?mediaType= filter pre-applied.

          Error handling: a counts-query failure collapses the entire
          strip to a single placeholder rather than repeating the same
          "Failed to load" message inside each of the four StatCards —
          repeating it reads as four independent failures. The testids
          per-card are still emitted so coverage tests can assert the
          four-value surface exists even when counts resolve to zero
          (see media-type-coverage.test.tsx). */}
      <div data-testid="dashboard-media-type-strip" className="space-y-2">
        <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
          <Layers className="h-4 w-4" />
          <span>By media type</span>
        </div>
        {mediaTypeCountsQuery.isError ? (
          <Card data-testid="media-type-strip-error">
            <CardContent className="py-6">
              <p className="text-sm text-destructive">
                Failed to load media-type counts.
              </p>
            </CardContent>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {CANONICAL_MEDIA_TYPES.map((mt) => {
              const meta = MEDIA_TYPE_STRIP[mt];
              const count =
                mediaTypeCountsQuery.data != null
                  ? mediaTypeCountsQuery.data[mt]
                  : undefined;
              const href = `/library?mediaType=${encodeURIComponent(mt)}`;
              return (
                <Link
                  key={mt}
                  to={href}
                  data-testid={`media-type-stat-${mt}`}
                  data-media-type={mt}
                  className="block focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                >
                  <StatCard
                    title={meta.label}
                    icon={meta.icon}
                    count={count}
                    isLoading={mediaTypeCountsQuery.isLoading}
                    isError={false}
                  />
                </Link>
              );
            })}
          </div>
        )}
      </div>

      {/* Reading Shelves */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Currently Reading */}
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BookOpen className="h-4 w-4 text-green-600" />
              Currently Reading
              {readingStatusCounts.data?.reading != null && (
                <Badge variant="secondary" className="ml-auto">
                  {readingStatusCounts.data.reading}
                </Badge>
              )}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {currentlyReading.isLoading ? (
              <RecentBooksSkeleton />
            ) : currentlyReading.isError ? (
              <p className="text-sm text-destructive">Failed to load.</p>
            ) : currentlyReading.data &&
              currentlyReading.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {currentlyReading.data.data.map((book) => (
                  <Link
                    to={`/books/${book.id}`}
                    className="block"
                    key={book.id}
                  >
                    <div className="flex items-start gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
                      <p className="truncate font-medium leading-snug">
                        {book.title}
                      </p>
                      <div className="ml-auto flex shrink-0 items-center gap-1">
                        {book.source && <SourceBadge source={book.source} />}
                        {book.mediaType && (
                          <MediaTypeBadge mediaType={book.mediaType} />
                        )}
                      </div>
                    </div>
                  </Link>
                ))}
              </div>
            ) : (
              <p className="py-4 text-center text-sm text-muted-foreground">
                No books currently being read.
              </p>
            )}
          </CardContent>
        </Card>

        {/* Want to Read */}
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BookMarked className="h-4 w-4 text-blue-600" />
              Want to Read
              {readingStatusCounts.data?.want_to_read != null && (
                <Badge variant="secondary" className="ml-auto">
                  {readingStatusCounts.data.want_to_read}
                </Badge>
              )}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {wantToRead.isLoading ? (
              <RecentBooksSkeleton />
            ) : wantToRead.isError ? (
              <p className="text-sm text-destructive">Failed to load.</p>
            ) : wantToRead.data && wantToRead.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {wantToRead.data.data.map((book) => (
                  <Link
                    to={`/books/${book.id}`}
                    className="block"
                    key={book.id}
                  >
                    <div className="flex items-start gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
                      <p className="truncate font-medium leading-snug">
                        {book.title}
                      </p>
                      <div className="ml-auto flex shrink-0 items-center gap-1">
                        {book.source && <SourceBadge source={book.source} />}
                        {book.mediaType && (
                          <MediaTypeBadge mediaType={book.mediaType} />
                        )}
                      </div>
                    </div>
                  </Link>
                ))}
              </div>
            ) : (
              <p className="py-4 text-center text-sm text-muted-foreground">
                No books in your want-to-read list.
              </p>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Recently Added Books & Recent Loans */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        {/* Recently Added Books */}
        <Card className="lg:col-span-7">
          <CardHeader>
            <CardTitle>Recently Added</CardTitle>
          </CardHeader>
          <CardContent>
            {recentBooks.isLoading ? (
              <RecentBooksSkeleton />
            ) : recentBooks.isError ? (
              <p className="text-sm text-destructive">
                Failed to load recent books.
              </p>
            ) : recentBooks.data && recentBooks.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {recentBooks.data.data.map((book) => (
                  <RecentBookRow key={book.id} book={book} />
                ))}
              </div>
            ) : (
              <div className="flex flex-col items-center justify-center py-8 text-center">
                <BookOpen className="mb-3 h-10 w-10 text-muted-foreground" />
                <p className="mb-4 text-sm text-muted-foreground">
                  No books yet. Add your first book to get started!
                </p>
                <Link to="/books/new" className={buttonVariants()}>
                  Add Book
                </Link>
              </div>
            )}
          </CardContent>
        </Card>

        {/* Recent Loans */}
        <Card className="lg:col-span-5">
          <CardHeader>
            <CardTitle>Recent Loans</CardTitle>
          </CardHeader>
          <CardContent>
            {recentLoans.isLoading ? (
              <RecentLoansSkeleton />
            ) : recentLoans.isError ? (
              <p className="text-sm text-destructive">
                Failed to load recent loans.
              </p>
            ) : recentLoans.data && recentLoans.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {recentLoans.data.data.map((loan) => (
                  <RecentLoanRow key={loan.id} loan={loan} />
                ))}
              </div>
            ) : (
              <div className="flex flex-col items-center justify-center py-8 text-center">
                <ArrowLeftRight className="mb-3 h-10 w-10 text-muted-foreground" />
                <p className="text-sm text-muted-foreground">No loans yet.</p>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export default Dashboard;
