import { useState } from "react";
import { Link } from "react-router-dom";
import {
  keepPreviousData,
  useQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { ArrowLeftRight } from "lucide-react";
import PageShell from "@/components/page-shell";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { getLoans, returnLoan } from "@/lib/api";
import { cn } from "@/lib/utils";
import { formatDate, loanTypeBadgeVariant, isLoanActive } from "@/lib/format";
import type { Loan } from "@/lib/types";

const loansPageSize = 20;
const pageButtonClassName =
  "aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-card aria-disabled:active:translate-y-0";

const loanCellClassName = "p-0 @2xl:px-4 @2xl:py-3";
const compactLabelClassName =
  "mb-0.5 block text-xs text-muted-foreground @2xl:hidden";

function isOverdue(loan: Loan): boolean {
  if (!isLoanActive(loan) || !loan.expectedReturnDate) return false;
  return new Date(loan.expectedReturnDate) < new Date();
}

function LoansTableSkeleton() {
  return (
    <div
      role="status"
      aria-label="Loading active loans"
      aria-busy="true"
      data-testid="loans-loading"
      className="space-y-3"
    >
      <Skeleton className="h-10 w-full" />
      {Array.from({ length: 5 }).map((_, i) => (
        <Skeleton key={i} className="h-12 w-full" />
      ))}
    </div>
  );
}

function Loans() {
  const queryClient = useQueryClient();
  // Realtime invalidation: `loans` events fire on check-out / return /
  // edit; `books` events matter because each row links to a book and the
  // page surfaces book identity through the loan record. Either topic's
  // event causes the active-loans list to refetch — no polling.
  useRealtimeInvalidate(["loans", "books"]);
  const [page, setPage] = useState(0);
  const [confirmedReturnId, setConfirmedReturnId] = useState<number | null>(
    null,
  );
  const offset = page * loansPageSize;

  const loansQuery = useQuery({
    queryKey: ["loans", "active", offset],
    queryFn: () => getLoans({ limit: loansPageSize, offset }),
    // Returns can move loans between pages while this offset is unobserved.
    staleTime: 0,
    placeholderData: keepPreviousData,
  });

  const returnMutation = useMutation({
    mutationFn: (loanId: number) => returnLoan(loanId),
    onSuccess: ({ data: { contactId } }, loanId) => {
      setConfirmedReturnId(loanId);
      void queryClient.invalidateQueries({
        queryKey: ["contacts", contactId, "loans"],
        exact: true,
      });
      return queryClient.invalidateQueries({ queryKey: ["loans"] });
    },
  });

  // Hide the confirmed return without marking any cached page as refreshed.
  const serverLoans = loansQuery.data?.data ?? [];
  const loans = serverLoans.filter((loan) => loan.id !== confirmedReturnId);
  const returnedLoanStillInSnapshot = loans.length < serverLoans.length;
  const total = loansQuery.data?.meta.total ?? 0;
  const lastPage = Math.max(0, Math.ceil(total / loansPageSize) - 1);
  // The return can settle before a paused refresh replaces this snapshot.
  const needsPageResponse =
    !loansQuery.isFetchedAfterMount ||
    (returnedLoanStillInSnapshot && loans.length === 0);
  const isOfflinePage = loansQuery.isPaused && needsPageResponse;
  const isLoadingPage =
    loansQuery.isPending ||
    loansQuery.isPlaceholderData ||
    (loansQuery.isFetching && needsPageResponse);
  const hasCurrentPage =
    loansQuery.isSuccess &&
    !isOfflinePage &&
    !isLoadingPage &&
    !returnedLoanStillInSnapshot;
  const canGoPrevious = page > 0;
  const canGoNext = hasCurrentPage && page < lastPage;
  const rowRange =
    loans.length === 1 ? offset + 1 : `${offset + 1}–${offset + loans.length}`;

  // A return or membership change can remove the page we were viewing.
  if (hasCurrentPage && loansQuery.fetchStatus === "idle" && page > lastPage) {
    setPage(lastPage);
  }

  return (
    <PageShell
      kind="loans"
      data-testid="loans-root"
      eyebrow="Loan tracking"
      title="Active Loans"
      description={
        hasCurrentPage ? (
          <>
            {total} active {total === 1 ? "loan" : "loans"}. Returned loans can
            be viewed on individual contact pages.
          </>
        ) : loansQuery.isSuccess &&
          returnedLoanStillInSnapshot &&
          !isLoadingPage &&
          !isOfflinePage ? (
          <span role="status">
            {loansQuery.isPaused
              ? "Reconnect to update active loans."
              : "Updating active loans…"}
          </span>
        ) : undefined
      }
    >
      <div data-testid="loans-body" className="@container space-y-3">
        {(total > loansPageSize || page > 0) && (
          <nav
            aria-label="Active loan pages"
            className="flex flex-wrap items-center justify-between gap-2"
          >
            <p role="status" className="text-sm text-muted-foreground">
              {isOfflinePage
                ? null
                : isLoadingPage
                  ? "Loading loans…"
                  : hasCurrentPage && loans.length > 0
                    ? `Showing ${rowRange} of ${total} loans`
                    : null}
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className={pageButtonClassName}
                aria-disabled={!canGoPrevious}
                onClick={() => {
                  if (canGoPrevious) setPage(page - 1);
                }}
              >
                Previous
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className={pageButtonClassName}
                aria-disabled={!canGoNext}
                onClick={() => {
                  if (canGoNext) setPage(page + 1);
                }}
              >
                Next
              </Button>
            </div>
          </nav>
        )}
        {isOfflinePage ? (
          <DataErrorState message="Reconnect to load active loans." />
        ) : isLoadingPage ? (
          <LoansTableSkeleton />
        ) : loansQuery.isError ? (
          <DataErrorState
            message="Couldn't load loans."
            onRetry={() => loansQuery.refetch()}
          />
        ) : loans.length === 0 ? (
          <EmptyState icon={ArrowLeftRight} title="No active loans" />
        ) : (
          // Keep table roles when the compact layout changes the CSS display.
          <Table
            role="table"
            aria-label="Active loans"
            data-testid="loans-table"
            className="block @2xl:table"
          >
            <TableHeader role="rowgroup" className="sr-only @2xl:not-sr-only">
              <TableRow role="row">
                <TableHead scope="col">Type</TableHead>
                <TableHead scope="col">Book #</TableHead>
                <TableHead scope="col">Contact</TableHead>
                <TableHead scope="col">Date Out</TableHead>
                <TableHead scope="col">Expected Return</TableHead>
                <TableHead scope="col">Status</TableHead>
                <TableHead scope="col" className="text-right">
                  Actions
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody role="rowgroup" className="block @2xl:table-row-group">
              {loans.map((loan) => {
                const overdue = isOverdue(loan);
                const isReturning =
                  returnMutation.isPending &&
                  returnMutation.variables === loan.id;

                return (
                  <TableRow
                    key={loan.id}
                    role="row"
                    className={cn(
                      "grid grid-cols-2 items-center gap-x-3 gap-y-2 px-4 py-3 @2xl:table-row @2xl:p-0",
                      overdue && "border-l-2 border-l-warning bg-warning-bg/50",
                    )}
                  >
                    <TableCell role="cell" className={loanCellClassName}>
                      <Badge variant={loanTypeBadgeVariant(loan.type)}>
                        {loan.type}
                      </Badge>
                    </TableCell>
                    <TableCell
                      role="cell"
                      className={cn(
                        loanCellClassName,
                        "text-right @2xl:text-left",
                      )}
                    >
                      <span aria-hidden="true" className="@2xl:hidden">
                        Copy{" "}
                      </span>
                      <span className="font-mono text-xs">
                        #{loan.bookInstanceId}
                      </span>
                    </TableCell>
                    <TableCell
                      role="cell"
                      className={cn(loanCellClassName, "col-span-2")}
                    >
                      <Link
                        to={`/contacts/${loan.contactId}`}
                        className="text-primary underline-offset-4 hover:underline"
                      >
                        Contact #{loan.contactId}
                      </Link>
                    </TableCell>
                    <TableCell role="cell" className={loanCellClassName}>
                      <span
                        aria-hidden="true"
                        className={compactLabelClassName}
                      >
                        Date out
                      </span>
                      {formatDate(loan.dateOut)}
                    </TableCell>
                    <TableCell role="cell" className={loanCellClassName}>
                      <span
                        aria-hidden="true"
                        className={compactLabelClassName}
                      >
                        Due
                      </span>
                      {loan.expectedReturnDate
                        ? formatDate(loan.expectedReturnDate)
                        : "--"}
                    </TableCell>
                    <TableCell role="cell" className={loanCellClassName}>
                      {overdue ? (
                        <Badge variant="destructive">Overdue</Badge>
                      ) : (
                        <Badge className="border-transparent bg-success-bg text-foreground">
                          Active
                        </Badge>
                      )}
                    </TableCell>
                    <TableCell
                      role="cell"
                      className={cn(loanCellClassName, "text-right")}
                    >
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-11 @2xl:h-8"
                        disabled={
                          returnMutation.isPending ||
                          returnedLoanStillInSnapshot
                        }
                        onClick={() => returnMutation.mutate(loan.id)}
                      >
                        {isReturning ? "Returning..." : "Mark Returned"}
                      </Button>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </div>

      {returnMutation.isError && (
        <Banner
          tone="error"
          title="Failed to mark loan as returned. Please try again."
        />
      )}
    </PageShell>
  );
}

export default Loans;
