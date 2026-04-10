import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import {
  BookOpen,
  BookMarked,
  Users,
  ArrowLeftRight,
  UserCheck,
  type LucideIcon,
} from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { buttonVariants } from '@/components/ui/button'
import { getBooks, getAuthors, getLoans, getContacts, getReadingStatusCounts } from '@/lib/api'
import { formatRelativeTime, formatDate, isLoanActive, loanTypeBadgeVariant } from '@/lib/format'
import type { Book, Loan } from '@/lib/types'

interface StatCardProps {
  title: string
  icon: LucideIcon
  count: number | undefined
  isLoading: boolean
  isError: boolean
}

function StatCard({ title, icon: Icon, count, isLoading, isError }: StatCardProps) {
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
  )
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
  )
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
  )
}

function RecentBookRow({ book }: { book: Book }) {
  return (
    <Link to={`/books/${book.id}`} className="block">
      <div className="flex items-start justify-between gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium leading-snug">{book.title}</p>
          {book.subtitle && (
            <p className="truncate text-sm text-muted-foreground">{book.subtitle}</p>
          )}
        </div>
        <span className="shrink-0 text-xs text-muted-foreground">
          {formatRelativeTime(book.createdAt)}
        </span>
      </div>
    </Link>
  )
}

function LoanTypeBadge({ type }: { type: string }) {
  return <Badge variant={loanTypeBadgeVariant(type)}>{type}</Badge>
}

function LoanStatusBadge({ loan }: { loan: Loan }) {
  if (isLoanActive(loan)) {
    return (
      <Badge className="border-transparent bg-green-100 text-green-800">
        Active
      </Badge>
    )
  }
  return (
    <Badge variant="secondary">Returned</Badge>
  )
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
  )
}

function Dashboard() {
  const booksCount = useQuery({
    queryKey: ['books', 'count'],
    queryFn: () => getBooks({ limit: 1 }),
  })

  const authorsCount = useQuery({
    queryKey: ['authors', 'count'],
    queryFn: () => getAuthors({ limit: 1 }),
  })

  const loansCount = useQuery({
    queryKey: ['loans', 'count'],
    queryFn: () => getLoans({ limit: 1 }),
  })

  const contactsCount = useQuery({
    queryKey: ['contacts', 'count'],
    queryFn: () => getContacts({ limit: 1 }),
  })

  const readingStatusCounts = useQuery({
    queryKey: ['readingStatus', 'counts'],
    queryFn: getReadingStatusCounts,
  })

  const currentlyReading = useQuery({
    queryKey: ['books', 'reading'],
    queryFn: () => getBooks({ readingStatus: 'reading', limit: 5 }),
  })

  const wantToRead = useQuery({
    queryKey: ['books', 'want_to_read'],
    queryFn: () => getBooks({ readingStatus: 'want_to_read', limit: 5 }),
  })

  const recentBooks = useQuery({
    queryKey: ['books', 'recent'],
    queryFn: () => getBooks({ limit: 5, sort: '-created' }),
  })

  const recentLoans = useQuery({
    queryKey: ['loans', 'recent'],
    queryFn: () => getLoans({ limit: 5 }),
  })

  return (
    <div className="space-y-6">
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

      {/* Reading Shelves */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Currently Reading */}
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BookOpen className="h-4 w-4 text-green-600" />
              Currently Reading
              {readingStatusCounts.data?.reading != null && (
                <Badge variant="secondary" className="ml-auto">{readingStatusCounts.data.reading}</Badge>
              )}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {currentlyReading.isLoading ? (
              <RecentBooksSkeleton />
            ) : currentlyReading.isError ? (
              <p className="text-sm text-destructive">Failed to load.</p>
            ) : currentlyReading.data && currentlyReading.data.data.length > 0 ? (
              <div className="divide-y divide-border">
                {currentlyReading.data.data.map((book) => (
                  <Link to={`/books/${book.id}`} className="block" key={book.id}>
                    <div className="flex items-start gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
                      <p className="truncate font-medium leading-snug">{book.title}</p>
                    </div>
                  </Link>
                ))}
              </div>
            ) : (
              <p className="py-4 text-center text-sm text-muted-foreground">No books currently being read.</p>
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
                <Badge variant="secondary" className="ml-auto">{readingStatusCounts.data.want_to_read}</Badge>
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
                  <Link to={`/books/${book.id}`} className="block" key={book.id}>
                    <div className="flex items-start gap-4 rounded-md px-2 py-3 transition-colors hover:bg-muted/50">
                      <p className="truncate font-medium leading-snug">{book.title}</p>
                    </div>
                  </Link>
                ))}
              </div>
            ) : (
              <p className="py-4 text-center text-sm text-muted-foreground">No books in your want-to-read list.</p>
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
  )
}

export default Dashboard
